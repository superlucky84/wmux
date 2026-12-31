package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/store"
)

// Only a reusable configuration is persisted. Never restore a live binding,
// a token, document text, or an approval from the preview.
type plan struct {
	Version                     int
	Project, Folder, Phase      string
	External                    bool
	Designer, Builder, Reviewer store.EventModel
}

func (p plan) validate() error {
	if p.Version != 1 || p.Phase == "" || !filepath.IsAbs(p.Project) || !filepath.IsAbs(p.Folder) {
		return errors.New("프로젝트·문서 폴더·Phase를 확인하세요")
	}
	if p.Builder.Provider == "" {
		return errors.New("구현자가 필요합니다")
	}
	designer := p.Designer
	if p.External {
		if designer != (store.EventModel{}) {
			return errors.New("외부 설계자 설정 변경 불가")
		}
		// Validate only the two new roles.
		return (store.EventTeam{Designer: p.Builder, Reviewer: p.Reviewer}).Validate()
	}
	return (store.EventTeam{Designer: designer, Developer: p.Builder, Reviewer: p.Reviewer}).Validate()
}

var documents = []string{"REQUIREMENTS.md", "DESIGN.md", "IMPLEMENT.md", "MANUAL_TEST_CHECKLIST.md"}
var phaseHeading = regexp.MustCompile(`(?i)^##[ \t]+phase[ \t]+(0|[1-9][0-9]*)(?:[ \t:—–-].*)?$`)

type phaseChoice struct{ Number, Title string }
type preview struct {
	Files  []string
	Phases []phaseChoice
	hashes [4][32]byte
}

func phases(text string) ([]phaseChoice, error) {
	var result []phaseChoice
	seen := map[string]bool{}
	fence := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			continue
		}
		m := phaseHeading.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if seen[m[1]] {
			return nil, fmt.Errorf("중복 Phase %s", m[1])
		}
		seen[m[1]] = true
		result = append(result, phaseChoice{m[1], strings.TrimPrefix(line, "## ")})
	}
	if fence != "" {
		return nil, errors.New("닫히지 않은 코드 블록")
	}
	if len(result) == 0 {
		return nil, errors.New("## Phase N — 제목 형식이 필요합니다")
	}
	return result, nil
}

func readDoc(root *os.Root, name string) ([]byte, error) {
	st, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("일반 파일이 아닙니다")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" {
		return nil, errors.New("빈 파일, UTF-8 오류 또는 2 MiB 초과")
	}
	return data, nil
}

func inspectPlan(p plan) (preview, error) {
	var v preview
	if !filepath.IsAbs(p.Project) || !filepath.IsAbs(p.Folder) {
		return v, errors.New("절대 경로를 선택하세요")
	}
	root, err := os.OpenRoot(p.Project)
	if err != nil {
		return v, err
	}
	defer root.Close()
	rel, err := filepath.Rel(p.Project, p.Folder)
	if err != nil || !filepath.IsLocal(rel) {
		return v, errors.New("프로젝트 내부 문서 폴더를 선택하세요")
	}
	var issues []error
	for i, name := range documents {
		data, e := readDoc(root, filepath.Join(rel, name))
		if e == nil && name == "IMPLEMENT.md" {
			v.Phases, e = phases(string(data))
		}
		if e != nil {
			issues = append(issues, fmt.Errorf("%s · %w", name, e))
			v.Files = append(v.Files, "× "+name)
			continue
		}
		v.hashes[i] = sha256.Sum256(data)
		v.Files = append(v.Files, fmt.Sprintf("✓ %s  %d B", name, len(data)))
	}
	return v, errors.Join(issues...)
}

func (p plan) verify(old preview) error {
	now, err := inspectPlan(p)
	if err != nil {
		return err
	}
	if now.hashes != old.hashes {
		return errors.New("문서가 변경됐습니다. 다시 확인하세요")
	}
	return p.validateSelection(now)
}

func (p plan) validateSelection(now preview) error {
	if err := p.validate(); err != nil {
		return err
	}
	for _, phase := range now.Phases {
		if phase.Number == p.Phase {
			return nil
		}
	}
	return errors.New("선택한 Phase가 없습니다")
}

func savePlan(path string, p plan, v preview) error {
	if err := p.verify(v); err != nil {
		return err
	}
	return store.WritePrivateJSON(path, p)
}
func readPlan(path string) (plan, error) {
	var p plan
	ok, err := store.ReadPrivateJSON(path, &p)
	if err != nil {
		return plan{}, err
	}
	if !ok {
		return plan{}, os.ErrNotExist
	}
	return p, p.validate()
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
