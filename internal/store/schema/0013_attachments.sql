-- Count also detects missing rows before any delivery is claimed.
ALTER TABLE instructions ADD COLUMN attachment_count INTEGER NOT NULL DEFAULT 0 CHECK (attachment_count >= 0);
CREATE TABLE instruction_attachments (
 instruction_id TEXT NOT NULL REFERENCES instructions(instruction_id) ON DELETE CASCADE,
 ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
 source_alias TEXT NOT NULL,
 reply_id TEXT NOT NULL REFERENCES reply_snapshots(reply_id),
 PRIMARY KEY (instruction_id,ordinal),
 UNIQUE (instruction_id,reply_id)
);
