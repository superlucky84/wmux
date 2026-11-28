//go:build unix

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"
)

// Draft is the unsent text of one tower's input box. Only the text and the cursor are kept (DC-46); scroll position
// and focus are not.
type Draft struct {
	Text   string `json:"text"`
	Cursor int    `json:"cursor"` // rune offset into Text
}

// DraftStore keeps one private file per tower under the state directory. A draft is only ever read or written by its
// own controller_id; instructions and events of other towers never touch it.
type DraftStore struct{ dir string }

// Drafts returns the draft store of a state directory.
func Drafts(home string) DraftStore { return DraftStore{dir: filepath.Join(home, "drafts")} }

var draftID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (d DraftStore) path(controllerID string) (string, error) {
	if !draftID.MatchString(controllerID) {
		return "", fmt.Errorf("invalid controller id for a draft: %q", controllerID)
	}
	return filepath.Join(d.dir, controllerID+".json"), nil
}

// Save replaces the tower's draft atomically. An empty draft deletes the file: a cleared input leaves nothing behind.
func (d DraftStore) Save(controllerID string, draft Draft) error {
	path, err := d.path(controllerID)
	if err != nil {
		return err
	}
	if draft.Text == "" {
		return d.Delete(controllerID)
	}
	if draft.Cursor < 0 || draft.Cursor > utf8.RuneCountInString(draft.Text) {
		return fmt.Errorf("draft cursor %d outside the text", draft.Cursor)
	}
	if err := EnsurePrivateDir(filepath.Dir(d.dir)); err != nil {
		return err
	}
	if err := EnsurePrivateDir(d.dir); err != nil {
		return err
	}
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(d.dir, "."+controllerID+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// Load returns the saved draft, if any. The caller shows it as restored and never submits it automatically.
func (d DraftStore) Load(controllerID string) (Draft, bool, error) {
	path, err := d.path(controllerID)
	if err != nil {
		return Draft{}, false, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return Draft{}, false, nil
	}
	if err := checkPrivate(path, false); err != nil {
		return Draft{}, false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Draft{}, false, err
	}
	var draft Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		return Draft{}, false, fmt.Errorf("draft of %s: %w", controllerID, err)
	}
	return draft, true, nil
}

// Delete removes the tower's draft (after submit, clear, or tower deletion). A missing draft is not an error.
func (d DraftStore) Delete(controllerID string) error {
	path, err := d.path(controllerID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
