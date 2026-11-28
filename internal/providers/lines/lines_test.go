package lines

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(parts, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadStreamsCompleteLinesAndLeavesThePartialOne(t *testing.T) {
	path := write(t, "a\n", "\n", "  b  \n", "par")
	got, end, err := Read(path, 0)
	if err != nil || len(got) != 2 || string(got[0].Data) != "a" || string(got[1].Data) != "b" || got[1].Offset != 3 || end != 9 {
		t.Fatalf("%+v %d %v", got, end, err)
	}
	if again, at, _ := Read(path, end); len(again) != 0 || at != end {
		t.Fatalf("partial line read: %+v %d", again, at)
	}
}

// A real Codex rollout passes 16MB: the whole file is read, not the first 16MB.
func TestReadGoesPastSixteenMegabytes(t *testing.T) {
	filler := strings.Repeat("x", 1<<20) + "\n"
	path := write(t, strings.Repeat(filler, 20), "last\n")
	got, end, err := Read(path, 0)
	if err != nil || len(got) != 21 || string(got[20].Data) != "last" || end != int64(20*len(filler)+5) {
		t.Fatalf("%d lines, end %d, %v", len(got), end, err)
	}
	if e, _ := End(path); e != end {
		t.Fatalf("End %d, Read %d", e, end)
	}
}

func TestALineTooLargeIsSteppedOverNotStuckOn(t *testing.T) {
	huge := strings.Repeat("y", MaxLine+10) + "\n"
	path := write(t, "before\n", huge, "after\n")
	got, end, err := Read(path, 0)
	if err != nil || len(got) != 3 || !got[1].Skipped || got[1].Data != nil || string(got[2].Data) != "after" ||
		got[2].Offset != int64(7+len(huge)) || end != int64(7+len(huge)+6) {
		t.Fatalf("%d lines %v end %d", len(got), err, end)
	}
	// Still being written: the large line is not reported until it ends.
	partial := write(t, "before\n", huge[:MaxLine+5])
	if got, end, _ := Read(partial, 0); len(got) != 1 || end != 7 {
		t.Fatalf("unfinished large line: %d lines end %d", len(got), end)
	}
}

func TestAShorterFileIsReportedAsRewound(t *testing.T) {
	path := write(t, "a\nb\n")
	if _, _, err := Read(path, 100); !errors.Is(err, ErrRewound) {
		t.Fatalf("err %v", err)
	}
}

func TestEndFindsTheLastCompleteLine(t *testing.T) {
	for content, want := range map[string]int64{"": 0, "abc": 0, "a\n": 2, "a\nbc": 2, "a\nb\n": 4} {
		if got, err := End(write(t, content)); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", content, got, err, want)
		}
	}
	long := strings.Repeat("z", 200<<10) // longer than one backward step, no newline after the first line
	if got, _ := End(write(t, "a\n", long)); got != 2 {
		t.Fatalf("long tail: %d", got)
	}
}

func FuzzRead(f *testing.F) {
	for _, seed := range []string{"", "\n", "a\nb", "{\"type\":\"x\"}\n\r\n", "\x00\xff\n"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "f")
		os.WriteFile(path, data, 0o600)
		got, end, err := Read(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(bytes.LastIndexByte(data, '\n') + 1)
		if e, _ := End(path); end != want || e != want {
			t.Fatalf("end %d End %d want %d", end, e, want)
		}
		for _, l := range got {
			if l.Offset < 0 || l.Offset >= end || bytes.IndexByte(l.Data, '\n') >= 0 {
				t.Fatalf("line %+v", l)
			}
		}
	})
}
