package phaseplan

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type Phase struct{ Number, Title, Body string }

var candidate = regexp.MustCompile(`(?i)^##[ \t]+phase\b`)
var heading = regexp.MustCompile(`(?i)^##[ \t]+phase[ \t]+((?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))*(?:[a-z]+[0-9]*)?)(?:[ \t:—–-].*)?$`)

// Match level-two Phase headings while ignoring fenced examples.
func Parse(text string) ([]Phase, error) {
	var phases []Phase
	seen := map[string]bool{}
	fence := ""
	active := false
	var body strings.Builder
	flush := func() {
		if active {
			phases[len(phases)-1].Body = body.String()
			body.Reset()
		}
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
		} else if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
		} else if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "##\t") || strings.HasPrefix(line, "# ") {
			flush()
			active = false
			if m := heading.FindStringSubmatch(line); m != nil {
				id := strings.ToUpper(m[1])
				if seen[id] {
					return nil, fmt.Errorf("중복된 Phase %s", m[1])
				}
				seen[id] = true
				phases = append(phases, Phase{Number: id, Title: line})
				active = true
			} else if candidate.MatchString(line) {
				return nil, fmt.Errorf("잘못된 Phase 번호 · %s", line)
			}
		}
		if active {
			body.WriteString(raw)
			body.WriteByte(10)
		}
	}
	flush()
	if fence != "" {
		return nil, errors.New("닫히지 않은 코드 블록")
	}
	if len(phases) == 0 {
		return nil, errors.New("## Phase N — 제목 형식의 단계가 필요합니다")
	}
	return phases, nil
}
