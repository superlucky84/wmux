-- Session order 'recent': what waits for the user, new replies, then the newest reply first (DC-64). SQLite cannot
-- change a CHECK in place, so the column is replaced.
ALTER TABLE controllers ADD COLUMN session_sort_next TEXT NOT NULL DEFAULT 'created'
  CHECK (session_sort_next IN ('created', 'tmux', 'project', 'recent', 'manual'));
UPDATE controllers SET session_sort_next = session_sort;
ALTER TABLE controllers DROP COLUMN session_sort;
ALTER TABLE controllers RENAME COLUMN session_sort_next TO session_sort;
