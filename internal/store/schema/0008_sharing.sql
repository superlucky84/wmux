-- Phase 5: when a pause began (what the user sends after it still goes), the tower's limit of autonomous round
-- trips, and the conversations between two member sessions that the limit counts.
ALTER TABLE controllers ADD COLUMN paused_at TEXT;
ALTER TABLE controllers ADD COLUMN autonomy_limit INTEGER NOT NULL DEFAULT 5 CHECK (autonomy_limit >= 0);

CREATE TABLE conversations (
  conversation_id TEXT PRIMARY KEY CHECK (length(conversation_id) > 0),
  controller_id   TEXT NOT NULL REFERENCES controllers (controller_id),
  session_low     TEXT NOT NULL REFERENCES sessions (session_id),
  session_high    TEXT NOT NULL REFERENCES sessions (session_id),
  messages        INTEGER NOT NULL DEFAULT 0 CHECK (messages >= 0),
  stopped_at      TEXT,
  stop_reason     TEXT,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL,
  CHECK (session_low < session_high),
  UNIQUE (controller_id, session_low, session_high)
);

ALTER TABLE instructions ADD COLUMN sender_session_id TEXT REFERENCES sessions (session_id);
ALTER TABLE instructions ADD COLUMN conversation_id TEXT REFERENCES conversations (conversation_id);
