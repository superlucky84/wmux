package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNotifySettingsLoadDefaultSaveAndPreserveOtherKeys(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")

	got, stored, err := LoadNotifySettings(home)
	if err != nil {
		t.Fatalf("load default: %v", err)
	}
	if stored {
		t.Fatal("expected default settings to report stored=false")
	}
	want := DefaultNotifySettings()
	if !got.Enabled || !got.Tmux || got.MacOS || !slices.Equal(got.Events, want.Events) {
		t.Fatalf("default mismatch: got %+v want %+v", got, want)
	}

	// Pre-populate settings.json with an unrelated top-level key and ensure SaveNotifySettings preserves it.
	if err := WritePrivateJSON(SettingsPath(home), map[string]any{"other_feature": map[string]any{"flag": true}}); err != nil {
		t.Fatalf("seed settings.json: %v", err)
	}
	saved, err := SaveNotifySettings(home, NotifySettings{
		Enabled: true,
		Tmux:    true,
		MacOS:   true,
		Events:  []string{"unknown", "report", "report", "waiting"},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !slices.Equal(saved.Events, []string{"waiting", "report", "unknown"}) {
		t.Fatalf("canonical order/dedup failed: %+v", saved.Events)
	}
	info, err := os.Stat(SettingsPath(home))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("settings.json perm = %o, want 0600", perm)
	}

	reloaded, stored, err := LoadNotifySettings(home)
	if err != nil || !stored {
		t.Fatalf("reload: stored=%v err=%v", stored, err)
	}
	if !reloaded.MacOS || !slices.Equal(reloaded.Events, []string{"waiting", "report", "unknown"}) {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}

	var raw map[string]json.RawMessage
	if found, err := ReadPrivateJSON(SettingsPath(home), &raw); err != nil || !found {
		t.Fatalf("read raw: found=%v err=%v", found, err)
	}
	if _, ok := raw["other_feature"]; !ok {
		t.Fatalf("unrelated top-level key was dropped: %v", raw)
	}
}

func TestNotifySettingsValidationAndToggle(t *testing.T) {
	if _, err := NormalizeNotifySettings(NotifySettings{Events: []string{"bogus"}}); err == nil {
		t.Fatal("expected error for unknown event kind")
	}

	s := DefaultNotifySettings()
	s, err := ApplyNotifyToggle(s, true, []string{"macos"})
	if err != nil || !s.MacOS || !s.Tmux {
		t.Fatalf("enable macos: %+v %v", s, err)
	}
	s, err = ApplyNotifyToggle(s, false, []string{"tmux", "response", "unknown"})
	if err != nil || s.Tmux || !slices.Equal(s.Events, []string{"waiting", "report", "error"}) {
		t.Fatalf("disable targets: %+v %v", s, err)
	}
	s, err = ApplyNotifyToggle(s, false, nil)
	if err != nil || s.Enabled {
		t.Fatalf("disable master: %+v %v", s, err)
	}
	s, err = ApplyNotifyToggle(s, false, []string{"all"})
	if err != nil || len(s.Events) != 0 || s.Events == nil {
		t.Fatalf("disable all events: %+v %v", s, err)
	}
	s, err = ApplyNotifyToggle(s, true, []string{"all"})
	if err != nil || !slices.Equal(s.Events, NotifyEventKinds) {
		t.Fatalf("enable all events: %+v %v", s, err)
	}
	if _, err := ApplyNotifyToggle(s, true, []string{"nope"}); err == nil {
		t.Fatal("expected error for unknown target")
	}

	// Pre-existing invalid event in settings fails consistently whether targets is empty or non-empty.
	bad := NotifySettings{Enabled: true, Tmux: true, Events: []string{"waiting", "legacy_bogus"}}
	if _, err := ApplyNotifyToggle(bad, false, nil); err == nil {
		t.Fatal("expected error for pre-existing invalid event with empty targets")
	}
	if _, err := ApplyNotifyToggle(bad, true, []string{"macos"}); err == nil {
		t.Fatal("expected error for pre-existing invalid event with non-empty targets")
	}
}

func TestNotifySettingsHandEditedNormalizationEmptyEventsAndSecurity(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")

	// Hand-edited mixed-case / duplicated events are normalized on load.
	if err := WritePrivateJSON(SettingsPath(home), map[string]any{
		"notifications": map[string]any{
			"enabled": true,
			"tmux":    true,
			"macos":   false,
			"events":  []string{" Report ", "WAITING", "report"},
		},
	}); err != nil {
		t.Fatalf("seed hand-edited settings: %v", err)
	}
	loaded, stored, err := LoadNotifySettings(home)
	if err != nil || !stored {
		t.Fatalf("load hand-edited: stored=%v err=%v", stored, err)
	}
	if !slices.Equal(loaded.Events, []string{"waiting", "report"}) {
		t.Fatalf("expected normalized events, got %+v", loaded.Events)
	}

	// Empty events slice serializes as JSON [] rather than null.
	if _, err := SaveNotifySettings(home, NotifySettings{Enabled: true, Tmux: true, Events: nil}); err != nil {
		t.Fatalf("save empty events: %v", err)
	}
	data, err := os.ReadFile(SettingsPath(home))
	if err != nil {
		t.Fatalf("read raw settings.json: %v", err)
	}
	if !json.Valid(data) || !containsSubstr(string(data), `"events": []`) && !containsSubstr(string(data), `"events":[]`) {
		t.Fatalf("expected empty JSON array for events, got:\n%s", string(data))
	}

	// Unsafe permissions (0644) are refused by SaveNotifySettings.
	if err := os.Chmod(SettingsPath(home), 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if _, err := SaveNotifySettings(home, DefaultNotifySettings()); err == nil {
		t.Fatal("expected SaveNotifySettings to refuse 0644 settings.json")
	}

	// Symlink settings.json is refused.
	symHome := filepath.Join(t.TempDir(), "sym-state")
	if err := EnsurePrivateDir(symHome); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "real.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, SettingsPath(symHome)); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveNotifySettings(symHome, DefaultNotifySettings()); err == nil {
		t.Fatal("expected SaveNotifySettings to refuse symlink settings.json")
	}
}

func TestKeySettingsLoadSavePreservesNotifications(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")
	// Default before any settings file exists: auto-bind enabled, effective key falls back to default.
	ks, found, err := LoadKeySettings(home)
	if err != nil || found || !ks.AutoBindEnabled() || ks.EffectiveKey("v") != "v" {
		t.Fatalf("default LoadKeySettings = (%+v, %v, %v)", ks, found, err)
	}
	// Save notifications first, then save KeySettings and verify both coexist.
	wantNotify := NotifySettings{Enabled: true, Tmux: true, MacOS: true, Events: []string{"waiting", "error"}}
	if _, err := SaveNotifySettings(home, wantNotify); err != nil {
		t.Fatal(err)
	}
	f := false
	if _, err := SaveKeySettings(home, KeySettings{Key: "F12", AutoBind: &f}); err != nil {
		t.Fatal(err)
	}
	gotKey, found, err := LoadKeySettings(home)
	if err != nil || !found || gotKey.EffectiveKey("v") != "F12" || gotKey.AutoBindEnabled() {
		t.Fatalf("LoadKeySettings = (%+v, %v, %v)", gotKey, found, err)
	}
	gotNotify, foundN, err := LoadNotifySettings(home)
	if err != nil || !foundN || !gotNotify.MacOS || len(gotNotify.Events) != 2 {
		t.Fatalf("notifications clobbered: (%+v, %v, %v)", gotNotify, foundN, err)
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexSubstr(s, sub) >= 0)
}

func indexSubstr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
