package tmux

import "testing"

func TestSupportedVersionsStartAt34(t *testing.T) {
	for out, want := range map[string]bool{"tmux 3.3a": false, "tmux 3.4": true, "tmux 3.5a": true, "tmux 3.8": true,
		"tmux next-3.9": true, "tmux 2.9": false, "tmux 4.0": true} {
		major, minor, err := ParseVersion(out)
		if err != nil || Supported(major, minor) != want {
			t.Errorf("%s: %d.%d %v", out, major, minor, err)
		}
	}
	if _, _, err := ParseVersion("tmux master"); err == nil {
		t.Error("version without numbers accepted")
	}
}
