-- Tower-level session list sort/group mode, manual display order, and recorded tmux session name (issue #11).
ALTER TABLE controllers ADD COLUMN session_sort TEXT NOT NULL DEFAULT 'created'
  CHECK (session_sort IN ('created', 'tmux', 'project', 'manual'));

ALTER TABLE sessions ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN tmux_session TEXT;
