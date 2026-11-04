package probe

import (
	"bytes"
	"strings"
	"testing"
)

func TestSyntheticFixturePreservesUnicodeAndLineBoundaries(t *testing.T) {
	var output bytes.Buffer
	InputFixture(strings.NewReader("사용자 초안 + 관제 지시\n두 번째 입력\r\n"), &output)
	for _, expected := range []string{"WMUX_FIXTURE_READY", `WMUX_RECEIVED="사용자 초안 + 관제 지시"`, `WMUX_RECEIVED="두 번째 입력"`} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("missing %s in %s", expected, output.String())
		}
	}
}
