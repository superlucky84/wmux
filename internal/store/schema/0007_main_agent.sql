-- The main agent's conversation per tower and the plans it proposed. A plan is only a proposal until the user
-- confirms it; confirming registers its instructions with the proposal as the user's delegation.
CREATE TABLE main_messages (
  seq           INTEGER PRIMARY KEY AUTOINCREMENT,
  controller_id TEXT NOT NULL REFERENCES controllers (controller_id),
  role          TEXT NOT NULL CHECK (role IN ('user', 'main', 'system')),
  text          TEXT NOT NULL,
  proposal_id   TEXT,
  created_at    TEXT NOT NULL
);
CREATE INDEX main_messages_tower ON main_messages (controller_id, seq);

CREATE TABLE proposals (
  proposal_id   TEXT PRIMARY KEY CHECK (length(proposal_id) > 0),
  controller_id TEXT NOT NULL REFERENCES controllers (controller_id),
  state         TEXT NOT NULL CHECK (state IN ('proposed', 'confirmed', 'rejected', 'failed')),
  actions       TEXT NOT NULL,
  reason        TEXT,
  instructions  TEXT,
  created_at    TEXT NOT NULL,
  decided_at    TEXT
);

ALTER TABLE instructions ADD COLUMN delegation_id TEXT REFERENCES proposals (proposal_id);
