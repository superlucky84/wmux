-- wmux product schema v1. State names follow DESIGN section 7; the CHECK constraints back the transition checks in
-- application code. External provider acceptance is never part of these transactions (DESIGN section 12).

CREATE TABLE controllers (
  controller_id     TEXT PRIMARY KEY CHECK (length(controller_id) > 0),
  name              TEXT NOT NULL CHECK (length(name) > 0),
  main_provider     TEXT,
  main_model        TEXT,
  tmux_server       TEXT,
  automation_paused INTEGER NOT NULL DEFAULT 0 CHECK (automation_paused IN (0, 1)),
  paused_reason     TEXT,
  policy_generation INTEGER NOT NULL DEFAULT 1 CHECK (policy_generation > 0),
  sharing_enabled   INTEGER NOT NULL DEFAULT 0 CHECK (sharing_enabled IN (0, 1)),
  created_at        TEXT NOT NULL,
  deleted_at        TEXT
);

-- session_id is immutable; an alias points at one session and is never moved to another pane or session.
CREATE TABLE sessions (
  session_id    TEXT PRIMARY KEY CHECK (length(session_id) > 0),
  controller_id TEXT NOT NULL REFERENCES controllers (controller_id),
  alias         TEXT NOT NULL CHECK (length(alias) > 0),
  provider      TEXT NOT NULL CHECK (provider IN ('codex', 'claude', 'antigravity', 'fake')),
  created_at    TEXT NOT NULL,
  retired_at    TEXT
);
CREATE UNIQUE INDEX sessions_live_alias ON sessions (controller_id, alias) WHERE retired_at IS NULL;

-- Every join (invite or rejoin) is a new epoch. Requests bound to an older epoch are refused.
CREATE TABLE memberships (
  session_id             TEXT NOT NULL REFERENCES sessions (session_id),
  epoch                  INTEGER NOT NULL CHECK (epoch > 0),
  state                  TEXT NOT NULL CHECK (state IN ('active', 'excluded')),
  tmux_server            TEXT,
  pane_id                TEXT,
  pane_pid               INTEGER,
  pane_started           TEXT,
  native_conversation_id TEXT,
  joined_at              TEXT NOT NULL,
  ended_at               TEXT,
  PRIMARY KEY (session_id, epoch),
  CHECK ((state = 'active') = (ended_at IS NULL))
);
CREATE UNIQUE INDEX memberships_one_active ON memberships (session_id) WHERE state = 'active';

CREATE TABLE task_runs (
  task_run_id      TEXT PRIMARY KEY CHECK (length(task_run_id) > 0),
  session_id       TEXT NOT NULL,
  membership_epoch INTEGER NOT NULL,
  native_turn_id   TEXT,
  state            TEXT NOT NULL CHECK (state IN ('queued', 'active', 'needs_input', 'completion_pending', 'completed',
                                                  'failed', 'cancelled', 'needs_reconciliation')),
  completion_basis TEXT CHECK (completion_basis IN ('report', 'user_confirmation')),
  completion_reply TEXT,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  FOREIGN KEY (session_id, membership_epoch) REFERENCES memberships (session_id, epoch),
  CHECK ((state = 'completed') = (completion_basis IS NOT NULL)),
  CHECK ((state = 'completed') = (completion_reply IS NOT NULL))
);

-- An exact duplicate source event has its effect once per membership epoch.
CREATE TABLE observations (
  seq              INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id       TEXT NOT NULL,
  membership_epoch INTEGER NOT NULL,
  generation       INTEGER NOT NULL CHECK (generation > 0),
  source_event_id  TEXT NOT NULL CHECK (length(source_event_id) > 0),
  activity         TEXT NOT NULL CHECK (activity IN ('unknown', 'idle', 'working', 'waiting_input',
                                                     'waiting_permission', 'error', 'disconnected', 'exited')),
  task_run_id      TEXT REFERENCES task_runs (task_run_id),
  body_sha256      TEXT NOT NULL CHECK (length(body_sha256) = 64),
  observed_at      TEXT NOT NULL,
  FOREIGN KEY (session_id, membership_epoch) REFERENCES memberships (session_id, epoch),
  UNIQUE (session_id, membership_epoch, source_event_id)
);

-- A snapshot is fixed when captured; delivery never re-reads "the latest answer". The observation sequence and
-- generation at capture let completion require a later idle observation and no new direct input in between.
CREATE TABLE reply_snapshots (
  reply_id           TEXT PRIMARY KEY CHECK (length(reply_id) > 0),
  task_run_id        TEXT NOT NULL REFERENCES task_runs (task_run_id),
  native_turn_id     TEXT,
  content            TEXT NOT NULL,
  content_sha256     TEXT NOT NULL CHECK (length(content_sha256) = 64),
  truncated          INTEGER NOT NULL CHECK (truncated IN (0, 1)),
  observation_seq    INTEGER NOT NULL CHECK (observation_seq >= 0),
  generation         INTEGER NOT NULL CHECK (generation > 0),
  captured_at        TEXT NOT NULL
);
CREATE TRIGGER reply_snapshots_immutable BEFORE UPDATE ON reply_snapshots
BEGIN
  SELECT RAISE(ABORT, 'reply snapshots are immutable');
END;

CREATE TABLE instructions (
  instruction_id     TEXT PRIMARY KEY CHECK (length(instruction_id) > 0),
  controller_id      TEXT NOT NULL REFERENCES controllers (controller_id),
  origin             TEXT NOT NULL CHECK (origin IN ('user_direct', 'user_relay', 'user_rule', 'main_plan', 'autonomous')),
  target_session_id  TEXT NOT NULL,
  target_epoch       INTEGER NOT NULL,
  condition_kind     TEXT NOT NULL CHECK (condition_kind IN ('immediate', 'after_response', 'after_task_completion')),
  source_task_run_id TEXT REFERENCES task_runs (task_run_id),
  material_reply_id  TEXT REFERENCES reply_snapshots (reply_id),
  body               TEXT NOT NULL,
  revision           INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
  queue_position     INTEGER NOT NULL,
  state              TEXT NOT NULL CHECK (state IN ('registered', 'waiting_condition', 'waiting_target', 'dispatching',
                                                    'accepted', 'started', 'not_sent', 'delivery_unknown', 'cancelled')),
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  FOREIGN KEY (target_session_id, target_epoch) REFERENCES memberships (session_id, epoch),
  CHECK (condition_kind = 'immediate' OR source_task_run_id IS NOT NULL)
);
CREATE INDEX instructions_target_order ON instructions (target_session_id, queue_position, created_at);

-- An attempt is committed before the provider is asked to take it. While an attempt is in flight, accepted, or of
-- unknown outcome, the instruction cannot get another one; not_sent leaves it free to try again.
CREATE TABLE dispatch_attempts (
  attempt_id           TEXT PRIMARY KEY CHECK (length(attempt_id) > 0),
  instruction_id       TEXT NOT NULL REFERENCES instructions (instruction_id),
  instruction_revision INTEGER NOT NULL CHECK (instruction_revision > 0),
  membership_epoch     INTEGER NOT NULL CHECK (membership_epoch > 0),
  payload_sha256       TEXT NOT NULL CHECK (length(payload_sha256) = 64),
  method               TEXT NOT NULL CHECK (length(method) > 0),
  observation_seq      INTEGER NOT NULL DEFAULT 0 CHECK (observation_seq >= 0),
  state                TEXT NOT NULL CHECK (state IN ('dispatching', 'accepted', 'not_sent', 'delivery_unknown')),
  receipt_id           TEXT,
  reason               TEXT,
  started_at           TEXT NOT NULL,
  finished_at          TEXT,
  CHECK (state <> 'accepted' OR receipt_id IS NOT NULL),
  CHECK ((state = 'dispatching') = (finished_at IS NULL))
);
CREATE UNIQUE INDEX dispatch_attempts_one_unsettled ON dispatch_attempts (instruction_id)
  WHERE state IN ('dispatching', 'accepted', 'delivery_unknown');

-- Written in the same transaction as each state change; clients resume from seq and refetch a snapshot on a gap.
CREATE TABLE events (
  seq           INTEGER PRIMARY KEY AUTOINCREMENT,
  controller_id TEXT REFERENCES controllers (controller_id),
  kind          TEXT NOT NULL CHECK (length(kind) > 0),
  subject_id    TEXT,
  body          TEXT NOT NULL CHECK (json_valid(body)),
  created_at    TEXT NOT NULL
);
