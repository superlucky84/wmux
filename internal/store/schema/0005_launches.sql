-- A new session launched by wmux. The intent is stored before the pane exists; the pane carries the launch ID as a
-- pane option, so a restart finds it instead of launching again. A launch is never repeated automatically.
CREATE TABLE launches (
  launch_id     TEXT PRIMARY KEY CHECK (length(launch_id) > 0),
  controller_id TEXT NOT NULL REFERENCES controllers (controller_id),
  provider      TEXT NOT NULL CHECK (provider IN ('codex', 'claude', 'antigravity')),
  project_root  TEXT NOT NULL,
  alias         TEXT NOT NULL CHECK (length(alias) > 0),
  native_id     TEXT,
  state         TEXT NOT NULL CHECK (state IN ('requested', 'spawned', 'bound', 'failed')),
  pane_id       TEXT,
  session_id    TEXT REFERENCES sessions (session_id),
  reason        TEXT,
  -- Set when the launch starts an existing session's conversation again (resume or restart).
  continues_session TEXT REFERENCES sessions (session_id),
  continues_epoch   INTEGER,
  continuation      TEXT CHECK (continuation IN ('resumed', 'restarted')),
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
