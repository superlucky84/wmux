// Package templates manages declarative workflow and session-set presets for wmux (issue #9, DESIGN 13).
// Presets resolve role/alias targets and {{var}} placeholders into a controller.Plan that always goes
// through the standard human-approved Proposal flow before any instruction is registered.
package templates

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
)

// Template defines a reusable session set and/or multi-step workflow/handoff chain.
type Template struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Source      string        `json:"source,omitempty"` // "builtin", "global", or "project" (populated on load)
	Path        string        `json:"path,omitempty"`   // file path when loaded from disk
	Vars        []VarSpec     `json:"vars,omitempty"`
	Sessions    []SessionSpec `json:"sessions,omitempty"`
	Actions     []ActionSpec  `json:"actions,omitempty"`
}

// VarSpec declares a named template variable used as {{name}} inside bodies or project paths.
type VarSpec struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// SessionSpec describes one agent CLI session in a session-set preset.
type SessionSpec struct {
	Alias       string `json:"alias"`
	Provider    string `json:"provider"`
	Role        string `json:"role,omitempty"`
	ProjectRoot string `json:"project_root,omitempty"`
	Placement   string `json:"placement,omitempty"` // "window" (default) or "split"
}

// ActionSpec describes one workflow step (supporting either explicit alias Target or Role lookup).
type ActionSpec struct {
	Target   string        `json:"target,omitempty"`
	Role     string        `json:"role,omitempty"`
	Body     string        `json:"body"`
	When     string        `json:"when,omitempty"` // "now" (default), "after_response", "after_completion"
	Source   string        `json:"source,omitempty"`
	Attach   []string      `json:"attach,omitempty"`
	Handoffs []HandoffSpec `json:"handoffs,omitempty"`
}

// HandoffSpec describes one downstream handoff step in a chain.
type HandoffSpec struct {
	Target string `json:"target,omitempty"`
	Role   string `json:"role,omitempty"`
	Body   string `json:"body"`
}

// ValidateName ensures a template name is a safe filename stem (no path traversal or whitespace).
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: 프리셋 이름이 비어 있습니다", controller.ErrInvalid)
	}
	if len(name) > 64 {
		return fmt.Errorf("%w: 프리셋 이름은 64자 이하여야 합니다: %q", controller.ErrInvalid, name)
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			(i > 0 && (r == '-' || r == '_'))
		if !ok {
			return fmt.Errorf("%w: 프리셋 이름은 영문·숫자로 시작하고 영문·숫자·'-'·'_'만 사용할 수 있습니다: %q", controller.ErrInvalid, name)
		}
	}
	return nil
}

func validateVarName(name string) error {
	if name == "" || len(name) > 48 {
		return fmt.Errorf("변수 이름이 올바르지 않습니다: %q", name)
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && (r >= '0' && r <= '9' || r == '-'))
		if !ok {
			return fmt.Errorf("변수 이름에 허용되지 않은 문자가 있습니다: %q", name)
		}
	}
	return nil
}

// Validate checks the structural validity of a Template definition.
func (t Template) Validate() error {
	if err := ValidateName(t.Name); err != nil {
		return err
	}
	if len(t.Sessions) == 0 && len(t.Actions) == 0 {
		return fmt.Errorf("프리셋 %q에는 sessions 또는 actions 중 하나 이상이 필요합니다", t.Name)
	}
	seenVars := map[string]bool{}
	for _, v := range t.Vars {
		if err := validateVarName(v.Name); err != nil {
			return err
		}
		if seenVars[v.Name] {
			return fmt.Errorf("변수 %q가 중복 정의되었습니다", v.Name)
		}
		seenVars[v.Name] = true
	}
	seenAliases := map[string]bool{}
	for i, s := range t.Sessions {
		alias := strings.TrimSpace(s.Alias)
		if alias == "" || strings.ContainsFunc(alias, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return fmt.Errorf("sessions[%d].alias가 올바르지 않습니다: %q", i, s.Alias)
		}
		if seenAliases[alias] {
			return fmt.Errorf("sessions에 별칭 %q가 중복되었습니다", alias)
		}
		seenAliases[alias] = true
		switch s.Provider {
		case "claude", "codex", "antigravity":
		default:
			return fmt.Errorf("sessions[%d].provider는 claude, codex, antigravity 중 하나여야 합니다: %q", i, s.Provider)
		}
		if s.Placement != "" && s.Placement != "window" && s.Placement != "split" {
			return fmt.Errorf("sessions[%d].placement는 window 또는 split이어야 합니다: %q", i, s.Placement)
		}
		if role := strings.TrimSpace(s.Role); role != "" {
			if strings.ContainsFunc(role, unicode.IsControl) || utf8.RuneCountInString(role) > controller.MaxSessionRoleLen {
				return fmt.Errorf("sessions[%d].role이 올바르지 않습니다", i)
			}
		}
	}
	if len(t.Actions) > controller.MaxPlanActions {
		return fmt.Errorf("actions는 최대 %d개까지 지정할 수 있습니다", controller.MaxPlanActions)
	}
	totalSteps := len(t.Actions)
	for i, a := range t.Actions {
		if strings.TrimSpace(a.Target) == "" && strings.TrimSpace(a.Role) == "" {
			return fmt.Errorf("actions[%d]에는 target 또는 role이 필요합니다", i)
		}
		if strings.TrimSpace(a.Target) != "" && strings.TrimSpace(a.Role) != "" {
			return fmt.Errorf("actions[%d]에 target과 role을 동시에 지정할 수 없습니다", i)
		}
		if strings.TrimSpace(a.Body) == "" {
			return fmt.Errorf("actions[%d].body가 비어 있습니다", i)
		}
		switch a.When {
		case "", "now", "after_response", "after_completion":
		default:
			return fmt.Errorf("actions[%d].when이 올바르지 않습니다: %q", i, a.When)
		}
		if len(a.Attach) > 0 && a.When != "" && a.When != "now" {
			return fmt.Errorf("actions[%d]: attach는 when=now(기본값)에서만 사용할 수 있습니다", i)
		}
		totalSteps += len(a.Handoffs)
		if len(a.Handoffs) > 0 {
			if a.When != "" && a.When != "now" {
				return fmt.Errorf("actions[%d]: handoffs는 when=now(기본값)에서만 사용할 수 있습니다", i)
			}
			if len(a.Attach) > 0 {
				return fmt.Errorf("actions[%d]: handoffs와 attach는 함께 사용할 수 없습니다", i)
			}
			if 1+len(a.Handoffs) > controller.MaxPlanActions {
				return fmt.Errorf("actions[%d]: 인계 체인은 최대 %d단계까지 허용됩니다", i, controller.MaxPlanActions)
			}
		}
		for j, h := range a.Handoffs {
			if strings.TrimSpace(h.Target) == "" && strings.TrimSpace(h.Role) == "" {
				return fmt.Errorf("actions[%d].handoffs[%d]에는 target 또는 role이 필요합니다", i, j)
			}
			if strings.TrimSpace(h.Target) != "" && strings.TrimSpace(h.Role) != "" {
				return fmt.Errorf("actions[%d].handoffs[%d]에 target과 role을 동시에 지정할 수 없습니다", i, j)
			}
			if strings.TrimSpace(h.Body) == "" {
				return fmt.Errorf("actions[%d].handoffs[%d].body가 비어 있습니다", i, j)
			}
		}
	}
	if totalSteps > controller.MaxPlanActions {
		return fmt.Errorf("전체 actions와 handoffs 합계는 최대 %d단계까지 허용됩니다", controller.MaxPlanActions)
	}
	return nil
}

// Builtins returns ready-to-use starter workflow presets (overridable by user files with the same name).
func Builtins() []Template {
	return []Template{
		{
			Name:        "impl-review-docs",
			Description: "구현(backend) → 코드 리뷰(reviewer) → 문서화(docs) 3단계 인계 체인",
			Source:      "builtin",
			Vars: []VarSpec{
				{Name: "topic", Description: "구현할 기능 또는 작업 주제", Required: true},
			},
			Actions: []ActionSpec{
				{
					Role: "backend",
					When: "now",
					Body: "{{topic}} 기능을 구현하고 핵심 테스트를 실행해 주세요.",
					Handoffs: []HandoffSpec{
						{Role: "reviewer", Body: "{{topic}} 변경 사항의 버그·보안·테스트 누락을 리뷰하고 개선점을 정리해 주세요."},
						{Role: "docs", Body: "{{topic}} 구현 및 리뷰 결과를 바탕으로 README와 설계 문서를 최신화하고 최종 보고해 주세요."},
					},
				},
			},
		},
		{
			Name:        "impl-review",
			Description: "구현(backend) → 리뷰(reviewer) 2단계 인계 체인",
			Source:      "builtin",
			Vars: []VarSpec{
				{Name: "topic", Description: "구현 및 리뷰 대상 작업", Required: true},
			},
			Actions: []ActionSpec{
				{
					Role: "backend",
					When: "now",
					Body: "{{topic}} 작업을 구현하고 테스트를 통과시켜 주세요.",
					Handoffs: []HandoffSpec{
						{Role: "reviewer", Body: "{{topic}} 변경 사항을 검토하고 최종 보고해 주세요."},
					},
				},
			},
		},
	}
}

// Dir returns the global user template folder inside the wmux state home.
func Dir(home string) string {
	return filepath.Join(home, "templates")
}

// ParseJSON decodes a single Template from JSON strictly (rejecting unknown fields and trailing data).
func ParseJSON(data []byte) (Template, error) {
	var t Template
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return Template{}, fmt.Errorf("프리셋 JSON 파싱 실패: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Template{}, fmt.Errorf("프리셋 JSON 뒤에 불필요한 데이터가 있습니다")
	}
	t.Source = ""
	t.Path = ""
	if err := t.Validate(); err != nil {
		return Template{}, err
	}
	return t, nil
}

func readTemplateFile(path string, noFollow bool) ([]byte, error) {
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if noFollow {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("일반 파일이 아닙니다: %s", path)
	}
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("프리셋 파일이 너무 큽니다: %s", path)
	}
	return data, nil
}

func checkRealDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("프리셋 디렉터리가 일반 디렉터리가 아닙니다: %s", dir)
	}
	return nil
}

func loadDir(dir, source string, noFollow bool) ([]Template, error) {
	if noFollow {
		if err := checkRealDir(dir); err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Template
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), ".json")
		p := filepath.Join(dir, entry.Name())
		data, err := readTemplateFile(p, noFollow)
		if err != nil {
			continue
		}
		t, err := ParseJSON(data)
		if err != nil || t.Name != stem {
			continue
		}
		t.Source = source
		t.Path = p
		out = append(out, t)
	}
	return out, nil
}

// List loads presets in precedence order: project (.wmux/templates) > global (<home>/templates) > builtin.
func List(home, projectDir string) ([]Template, error) {
	byName := map[string]Template{}
	for _, b := range Builtins() {
		byName[b.Name] = b
	}
	if strings.TrimSpace(home) != "" {
		if globals, err := loadDir(Dir(home), "global", true); err == nil {
			for _, t := range globals {
				byName[t.Name] = t
			}
		}
	}
	if strings.TrimSpace(projectDir) != "" {
		if locals, err := loadDir(filepath.Join(projectDir, ".wmux", "templates"), "project", false); err == nil {
			for _, t := range locals {
				byName[t.Name] = t
			}
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]Template, 0, len(names))
	for _, name := range names {
		out = append(out, byName[name])
	}
	return out, nil
}

func loadExactFile(dir, name, source string, noFollow bool) (Template, bool, error) {
	if noFollow {
		if err := checkRealDir(dir); err != nil {
			if os.IsNotExist(err) {
				return Template{}, false, nil
			}
			return Template{}, true, err
		}
	}
	p := filepath.Join(dir, name+".json")
	if _, err := os.Lstat(p); err != nil {
		if os.IsNotExist(err) {
			return Template{}, false, nil
		}
		return Template{}, true, err
	}
	data, err := readTemplateFile(p, noFollow)
	if err != nil {
		return Template{}, true, err
	}
	t, err := ParseJSON(data)
	if err != nil {
		return Template{}, true, fmt.Errorf("%s: %w", p, err)
	}
	if t.Name != name {
		return Template{}, true, fmt.Errorf("%s: 파일명(%s)과 프리셋 name(%s)이 일치하지 않습니다", p, name, t.Name)
	}
	t.Source = source
	t.Path = p
	return t, true, nil
}

// Get finds a single preset by name across project > global > builtin.
// If a higher-precedence override file exists but is malformed, Get returns the error instead of silently falling back.
func Get(home, projectDir, name string) (Template, error) {
	if err := ValidateName(name); err != nil {
		return Template{}, err
	}
	if strings.TrimSpace(projectDir) != "" {
		if t, found, err := loadExactFile(filepath.Join(projectDir, ".wmux", "templates"), name, "project", false); err != nil {
			return Template{}, err
		} else if found {
			return t, nil
		}
	}
	if strings.TrimSpace(home) != "" {
		if t, found, err := loadExactFile(Dir(home), name, "global", true); err != nil {
			return Template{}, err
		} else if found {
			return t, nil
		}
	}
	for _, b := range Builtins() {
		if b.Name == name {
			return b, nil
		}
	}
	return Template{}, fmt.Errorf("%w: 프리셋 %q가 없습니다", controller.ErrNotFound, name)
}

// Save validates and atomically writes a preset to <home>/templates/<name>.json (0600, symlink-safe).
func Save(home string, t Template) (string, error) {
	t.Source = ""
	t.Path = ""
	if err := t.Validate(); err != nil {
		return "", err
	}
	if err := store.EnsurePrivateDir(home); err != nil {
		return "", err
	}
	dir := Dir(home)
	if err := store.EnsurePrivateDir(dir); err != nil {
		return "", err
	}
	target := filepath.Join(dir, t.Name+".json")
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return "", fmt.Errorf("심볼릭 링크 또는 비정규 파일에는 저장할 수 없습니다: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	encoded, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return "", err
	}
	encoded = append(encoded, '\n')
	tmp, err := os.CreateTemp(dir, "."+t.Name+".*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return "", fmt.Errorf("심볼릭 링크 또는 비정규 파일에는 저장할 수 없습니다: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return "", err
	}
	cleanup = false
	return target, nil
}

// Delete removes a user preset from <home>/templates/<name>.json.
func Delete(home, name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	dir := Dir(home)
	if err := checkRealDir(dir); err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: 사용자 프리셋 %q가 없습니다 (기본 내장 프리셋은 삭제할 수 없습니다)", controller.ErrNotFound, name)
		}
		return "", err
	}
	target := filepath.Join(dir, name+".json")
	fi, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("%w: 사용자 프리셋 %q가 없습니다 (기본 내장 프리셋은 삭제할 수 없습니다)", controller.ErrNotFound, name)
	}
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("심볼릭 링크 또는 비정규 파일은 삭제하지 않습니다: %s", target)
	}
	if err := os.Remove(target); err != nil {
		return "", err
	}
	return target, nil
}

// ResolveVars merges preset defaults with caller-supplied vars and checks that all required vars are present.
func ResolveVars(specs []VarSpec, supplied map[string]string) (map[string]string, error) {
	values := map[string]string{}
	for _, s := range specs {
		if !s.Required || s.Default != "" {
			values[s.Name] = s.Default
		}
	}
	for k, v := range supplied {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if err := validateVarName(k); err != nil {
			return nil, err
		}
		values[k] = v
	}
	var missing []string
	for _, s := range specs {
		if s.Required && strings.TrimSpace(values[s.Name]) == "" {
			missing = append(missing, s.Name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("필수 변수가 비어 있습니다: %s (예: %s=...)", strings.Join(missing, ", "), missing[0])
	}
	return values, nil
}

// Interpolate performs single-pass {{name}} substitution without re-expanding substituted values.
func Interpolate(text string, vars map[string]string) (string, error) {
	var b strings.Builder
	var missing []string
	seenMissing := map[string]bool{}
	for i := 0; i < len(text); {
		open := strings.Index(text[i:], "{{")
		if open < 0 {
			b.WriteString(text[i:])
			break
		}
		b.WriteString(text[i : i+open])
		start := i + open + 2
		closeIdx := strings.Index(text[start:], "}}")
		if closeIdx < 0 {
			b.WriteString(text[i+open:])
			break
		}
		varName := strings.TrimSpace(text[start : start+closeIdx])
		val, ok := vars[varName]
		if !ok {
			if !seenMissing[varName] {
				seenMissing[varName] = true
				missing = append(missing, varName)
			}
		} else {
			b.WriteString(val)
		}
		i = start + closeIdx + 2
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("채워지지 않은 프리셋 변수: %s", strings.Join(missing, ", "))
	}
	return b.String(), nil
}

// ResolveTarget resolves a step's explicit Target (alias) or Role against active tower sessions.
func ResolveTarget(sessions []controller.SessionSummary, target, role string) (string, error) {
	target = strings.TrimSpace(target)
	role = strings.TrimSpace(role)
	if target != "" {
		for _, s := range sessions {
			if s.Epoch > 0 && s.Alias == target {
				return s.Alias, nil
			}
		}
		return "", fmt.Errorf("별칭 %q인 활성 세션이 없습니다", target)
	}
	var matches []string
	for _, s := range sessions {
		if s.Epoch > 0 && s.Role != "" && strings.EqualFold(strings.TrimSpace(s.Role), role) {
			matches = append(matches, s.Alias)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("역할 [%s]인 활성 세션이 없습니다 (/role로 세션 역할을 지정하세요)", role)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("역할 [%s]인 활성 세션이 여러 개입니다(%s). 프리셋에서 target 별칭을 직접 지정하세요", role, strings.Join(matches, ", "))
	}
}

// ResolveSessions interpolates session project_root values and filters out aliases already active in sessions.
func ResolveSessions(t Template, vars map[string]string, existing []controller.SessionSummary, defaultRoot string) (toLaunch []SessionSpec, skipped []string, err error) {
	resolvedVars, err := ResolveVars(t.Vars, vars)
	if err != nil {
		return nil, nil, err
	}
	active := map[string]bool{}
	excluded := map[string]bool{}
	for _, s := range existing {
		if s.Epoch > 0 {
			active[s.Alias] = true
		} else {
			excluded[s.Alias] = true
		}
	}
	for _, spec := range t.Sessions {
		alias := strings.TrimSpace(spec.Alias)
		if active[alias] {
			skipped = append(skipped, alias)
			continue
		}
		if excluded[alias] {
			return nil, nil, fmt.Errorf("별칭 %q는 제외된 세션이 사용 중입니다 (/resume으로 재개하거나 목록에서 삭제한 뒤 다시 실행하세요)", alias)
		}
		root := strings.TrimSpace(spec.ProjectRoot)
		if root != "" {
			root, err = Interpolate(root, resolvedVars)
			if err != nil {
				return nil, nil, err
			}
		} else {
			root = defaultRoot
		}
		root = expandUserPath(root)
		if root == "" || !filepath.IsAbs(root) {
			return nil, nil, fmt.Errorf("세션 %s의 project_root가 절대 경로가 아닙니다: %q", alias, root)
		}
		placement := spec.Placement
		if placement == "" {
			placement = "window"
		}
		toLaunch = append(toLaunch, SessionSpec{
			Alias:       alias,
			Provider:    spec.Provider,
			Role:        strings.TrimSpace(spec.Role),
			ProjectRoot: filepath.Clean(root),
			Placement:   placement,
		})
	}
	return toLaunch, skipped, nil
}

func expandUserPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	return p
}

// BuildPlan resolves variables and session targets of a Template into a controller.Plan ready for Service.Propose.
func BuildPlan(t Template, vars map[string]string, sessions []controller.SessionSummary) (controller.Plan, error) {
	if len(t.Actions) == 0 {
		return controller.Plan{}, fmt.Errorf("프리셋 %q에 실행할 워크플로우 actions가 없습니다", t.Name)
	}
	resolvedVars, err := ResolveVars(t.Vars, vars)
	if err != nil {
		return controller.Plan{}, err
	}
	actions := make([]controller.PlanAction, 0, len(t.Actions))
	for i, a := range t.Actions {
		alias, err := ResolveTarget(sessions, a.Target, a.Role)
		if err != nil {
			return controller.Plan{}, fmt.Errorf("actions[%d]: %w", i, err)
		}
		body, err := Interpolate(a.Body, resolvedVars)
		if err != nil {
			return controller.Plan{}, fmt.Errorf("actions[%d]: %w", i, err)
		}
		if len(body) > controller.MaxPlanBody {
			return controller.Plan{}, fmt.Errorf("actions[%d] 본문이 %d바이트를 넘습니다", i, controller.MaxPlanBody)
		}
		when := a.When
		if when == "" {
			when = "now"
		}
		sourceAlias := ""
		if strings.TrimSpace(a.Source) != "" {
			sourceAlias, err = ResolveTarget(sessions, a.Source, "")
			if err != nil {
				return controller.Plan{}, fmt.Errorf("actions[%d].source: %w", i, err)
			}
		}
		var handoffs []controller.HandoffStep
		for j, h := range a.Handoffs {
			hAlias, err := ResolveTarget(sessions, h.Target, h.Role)
			if err != nil {
				return controller.Plan{}, fmt.Errorf("actions[%d].handoffs[%d]: %w", i, j, err)
			}
			hBody, err := Interpolate(h.Body, resolvedVars)
			if err != nil {
				return controller.Plan{}, fmt.Errorf("actions[%d].handoffs[%d]: %w", i, j, err)
			}
			if len(hBody) > controller.MaxPlanBody {
				return controller.Plan{}, fmt.Errorf("actions[%d].handoffs[%d] 본문이 %d바이트를 넘습니다", i, j, controller.MaxPlanBody)
			}
			handoffs = append(handoffs, controller.HandoffStep{Target: hAlias, Body: hBody})
		}
		actions = append(actions, controller.PlanAction{
			Type:     "send",
			Target:   alias,
			When:     when,
			Source:   sourceAlias,
			Body:     body,
			Attach:   append([]string(nil), a.Attach...),
			Handoffs: handoffs,
		})
	}
	reply := fmt.Sprintf("프리셋 '%s' 제안입니다.", t.Name)
	if t.Description != "" {
		reply = fmt.Sprintf("프리셋 '%s' (%s) 제안입니다.", t.Name, t.Description)
	}
	return controller.Plan{Reply: reply, Actions: actions}, nil
}
