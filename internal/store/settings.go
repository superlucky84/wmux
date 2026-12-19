package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// NotifyEventKinds lists all valid notification event categories in canonical display order.
var NotifyEventKinds = []string{"waiting", "response", "report", "error", "unknown"}

// NotifySettings is the notification part of settings.json (DESIGN 11.2, DC-37 recommendation).
type NotifySettings struct {
	Enabled bool     `json:"enabled"`
	Tmux    bool     `json:"tmux"`
	MacOS   bool     `json:"macos"`
	Events  []string `json:"events"` // waiting, response, report, error, unknown
}

// DefaultNotifySettings returns the default notification settings: enabled on tmux clients for all event kinds.
func DefaultNotifySettings() NotifySettings {
	return NotifySettings{
		Enabled: true,
		Tmux:    true,
		MacOS:   false,
		Events:  append([]string(nil), NotifyEventKinds...),
	}
}

// NormalizeNotifySettings validates event names and returns a deduplicated copy in canonical order.
func NormalizeNotifySettings(s NotifySettings) (NotifySettings, error) {
	seen := make(map[string]bool, len(s.Events))
	for _, raw := range s.Events {
		kind := strings.ToLower(strings.TrimSpace(raw))
		if !slices.Contains(NotifyEventKinds, kind) {
			return NotifySettings{}, fmt.Errorf("알 수 없는 알림 사건: %q (가능한 값: %s)", raw, strings.Join(NotifyEventKinds, ", "))
		}
		seen[kind] = true
	}
	events := make([]string, 0, len(seen))
	for _, kind := range NotifyEventKinds {
		if seen[kind] {
			events = append(events, kind)
		}
	}
	s.Events = events
	return s, nil
}

// ApplyNotifyToggle applies CLI or slash-command targets (tmux, macos, all, or event kinds) to s.
// Empty targets toggles the master Enabled switch.
func ApplyNotifyToggle(s NotifySettings, on bool, targets []string) (NotifySettings, error) {
	s, err := NormalizeNotifySettings(s)
	if err != nil {
		return NotifySettings{}, err
	}
	if len(targets) == 0 {
		s.Enabled = on
		return s, nil
	}
	events := make(map[string]bool, len(s.Events))
	for _, e := range s.Events {
		events[e] = true
	}
	for _, raw := range targets {
		tok := strings.ToLower(strings.TrimSpace(raw))
		switch tok {
		case "tmux":
			s.Tmux = on
		case "macos":
			s.MacOS = on
		case "all":
			if on {
				for _, k := range NotifyEventKinds {
					events[k] = true
				}
			} else {
				clear(events)
			}
		default:
			if !slices.Contains(NotifyEventKinds, tok) {
				return NotifySettings{}, fmt.Errorf("알 수 없는 알림 대상: %q (가능한 값: tmux, macos, all, %s)", raw, strings.Join(NotifyEventKinds, ", "))
			}
			if on {
				events[tok] = true
			} else {
				delete(events, tok)
			}
		}
	}
	s.Events = make([]string, 0, len(events))
	for _, k := range NotifyEventKinds {
		if events[k] {
			s.Events = append(s.Events, k)
		}
	}
	return NormalizeNotifySettings(s)
}

// SettingsPath returns the path to settings.json in the state folder.
func SettingsPath(home string) string {
	return filepath.Join(home, "settings.json")
}

// LoadNotifySettings reads notification settings from settings.json, returning defaults when absent.
// The bool reports whether explicit notification settings were stored in settings.json.
func LoadNotifySettings(home string) (NotifySettings, bool, error) {
	var file struct {
		Notifications *NotifySettings `json:"notifications"`
	}
	found, err := ReadPrivateJSON(SettingsPath(home), &file)
	if err != nil {
		return DefaultNotifySettings(), false, err
	}
	if !found || file.Notifications == nil {
		return DefaultNotifySettings(), false, nil
	}
	s := *file.Notifications
	s.Events = normalizeLoadedEvents(s.Events)
	return s, true, nil
}

// normalizeLoadedEvents lowercases, trims, and deduplicates loaded event names in canonical order while
// preserving unknown entries so subsequent validation reports them consistently instead of silently dropping them.
func normalizeLoadedEvents(raw []string) []string {
	seenKnown := make(map[string]bool, len(raw))
	seenUnknown := make(map[string]bool)
	var unknown []string
	for _, item := range raw {
		kind := strings.ToLower(strings.TrimSpace(item))
		if slices.Contains(NotifyEventKinds, kind) {
			seenKnown[kind] = true
			continue
		}
		if !seenUnknown[kind] {
			seenUnknown[kind] = true
			unknown = append(unknown, item)
		}
	}
	out := make([]string, 0, len(seenKnown)+len(unknown))
	for _, kind := range NotifyEventKinds {
		if seenKnown[kind] {
			out = append(out, kind)
		}
	}
	return append(out, unknown...)
}

// SaveNotifySettings validates and atomically updates only the "notifications" key in settings.json (0600).
func SaveNotifySettings(home string, s NotifySettings) (NotifySettings, error) {
	normalized, err := NormalizeNotifySettings(s)
	if err != nil {
		return NotifySettings{}, err
	}
	path := SettingsPath(home)
	raw := map[string]json.RawMessage{}
	if _, err := ReadPrivateJSON(path, &raw); err != nil {
		return NotifySettings{}, err
	}
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return NotifySettings{}, err
	}
	raw["notifications"] = encoded
	if err := WritePrivateJSON(path, raw); err != nil {
		return NotifySettings{}, err
	}
	return normalized, nil
}
