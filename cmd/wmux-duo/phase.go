//go:build duo

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/superlucky84/wmux/internal/phaseplan"
)

type phase struct{ number, title, body string }

func parsePhases(text string) ([]phase, error) {
	steps, err := phaseplan.Parse(text)
	var out []phase
	for _, v := range steps {
		out = append(out, phase{v.Number, v.Title, v.Body})
	}
	return out, err
}

func (f *flow) plan(path string) error {
	if f.pending.ID != "" || f.ticket != "" {
		return errors.New("기존 작업을 먼저 종료하세요")
	}
	if !strings.EqualFold(filepath.Base(path), "IMPLEMENT.md") {
		return errors.New("IMPLEMENT.md 경로를 지정하세요")
	}
	g, e := grant(f.root, implement, path)
	if e != nil {
		return e
	}
	if !g.exists {
		return errors.New("IMPLEMENT.md를 찾을 수 없습니다")
	}
	phases, e := parsePhases(g.before)
	if e != nil {
		return e
	}
	*f = flow{root: f.root, mode: f.mode, approved: g, phases: phases, index: -1, state: waiting, ticket: rand.Text()[:10], reviewed: request{Run: rand.Text()}, goal: "선택한 Phase의 요구사항을 구현한다."}
	return nil
}

func (f *flow) next(number string, paths []string) error {
	if !f.canAdvance() {
		return errors.New("현재 Phase 테스트 통과를 먼저 확인하세요")
	}
	if len(paths) == 0 {
		return errors.New("대상 파일을 선택하세요")
	}
	index := -1
	for i, p := range f.phases {
		if strings.EqualFold(p.number, number) && i > f.index {
			index = i
		}
	}
	if index < 0 {
		return errors.New("목록에서 진행할 Phase 번호를 선택하세요")
	}
	plan := f.approved
	if f.stage() == design {
		plan = f.files[0]
	}
	var grants []fileGrant
	total := 0
	for _, path := range paths {
		if strings.EqualFold(path, plan.path) || strings.EqualFold(filepath.Base(path), "IMPLEMENT.md") {
			return errors.New("계획 문서는 읽기 전용입니다")
		}
		for _, g := range grants {
			if strings.EqualFold(path, g.path) {
				return errors.New("중복 경로")
			}
		}
		g, e := grant(f.root, implement, path)
		if e != nil {
			return e
		}
		total += len(g.before)
		if total > maxText {
			return errors.New("Phase 입력 파일 합계는 128 KiB 이하로 지정하세요")
		}
		grants = append(grants, g)
	}
	f.approved = plan
	f.index = index
	f.files = grants
	f.revisions = 0
	f.ticket = ""
	f.feedback = ""
	f.phaseReviews = nil
	f.issue(f.reviewed.Run, f.reviewed.ID, f.author())
	return nil
}

func (f *flow) stage() string {
	if len(f.files) == 0 {
		return "plan"
	}
	return f.files[0].stage
}

func (f *flow) label() string {
	if f.stage() == implement {
		return f.phases[f.index].title
	}
	return f.stage()
}

func (f *flow) paths() string {
	if len(f.files) == 0 {
		return f.approved.path
	}
	return strings.Join(filePaths(f.files), " | ")
}
func filePaths(files []fileGrant) []string {
	paths := make([]string, len(files))
	for i, g := range files {
		paths[i] = g.path
	}
	return paths
}

func (f *flow) applyFiles(ctx context.Context, a reply) error {
	bodies := a.Files
	if a.Body != "" && len(f.files) == 1 && a.Files == nil {
		bodies = map[string]string{f.files[0].path: a.Body}
	} else if a.Body != "" || len(bodies) != len(f.files) {
		return errors.New("승인된 파일 목록과 응답이 다릅니다")
	}
	total := 0
	for _, g := range f.files {
		b := bodies[g.path]
		total += len(b)
		if !validText(b) || strings.TrimSpace(b) == "" || total > maxText {
			return fmt.Errorf("파일 내용 또는 Phase 용량 확인 필요: %s", g.path)
		}
	}
	var written []string
	for i, g := range f.files {
		body := bodies[g.path]
		if g.exists && g.before == body {
			continue
		}
		if e := f.current(); e != nil {
			return fmt.Errorf("%w · 적용된 파일 %q", e, written)
		}
		if e := g.apply(ctx, f.author(), body); e != nil {
			return fmt.Errorf("%w · 적용된 파일 %q", e, written)
		}
		f.files[i].before = body
		f.files[i].exists = true
		written = append(written, g.path)
	}
	return nil
}
