-- Opt-in auto-relay on token/quota exhaustion and auto-promote for approved handoff chains (issue #19, DC-68~DC-74).
ALTER TABLE controllers ADD COLUMN auto_relay INTEGER NOT NULL DEFAULT 0 CHECK (auto_relay IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_relay_enabled_at TEXT;
ALTER TABLE controllers ADD COLUMN relay_threshold_pct INTEGER NOT NULL DEFAULT 5 CHECK (relay_threshold_pct BETWEEN 1 AND 30);
ALTER TABLE controllers ADD COLUMN relay_drain_timeout_sec INTEGER NOT NULL DEFAULT 45 CHECK (relay_drain_timeout_sec BETWEEN 10 AND 300);
ALTER TABLE controllers ADD COLUMN relay_order TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(relay_order) AND json_type(relay_order) = 'array');
ALTER TABLE controllers ADD COLUMN relay_max_hops INTEGER NOT NULL DEFAULT 5 CHECK (relay_max_hops BETWEEN 1 AND 20);
ALTER TABLE controllers ADD COLUMN relay_max_duration_min INTEGER NOT NULL DEFAULT 180 CHECK (relay_max_duration_min BETWEEN 10 AND 1440);
ALTER TABLE controllers ADD COLUMN relay_max_failures INTEGER NOT NULL DEFAULT 3 CHECK (relay_max_failures BETWEEN 1 AND 10);
ALTER TABLE controllers ADD COLUMN relay_halted_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE controllers ADD COLUMN relay_reset_at TEXT;
ALTER TABLE controllers ADD COLUMN relay_auto_launch INTEGER NOT NULL DEFAULT 0 CHECK (relay_auto_launch IN (0, 1));
ALTER TABLE controllers ADD COLUMN relay_launch_providers TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(relay_launch_providers) AND json_type(relay_launch_providers) = 'array');

ALTER TABLE controllers ADD COLUMN auto_promote INTEGER NOT NULL DEFAULT 0 CHECK (auto_promote IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_promote_after_sec INTEGER NOT NULL DEFAULT 30 CHECK (auto_promote_after_sec BETWEEN 5 AND 3600);
ALTER TABLE controllers ADD COLUMN auto_promote_enabled_at TEXT;

CREATE TABLE relay_runs (
  relay_id              TEXT PRIMARY KEY CHECK (length(relay_id) > 0),
  controller_id         TEXT NOT NULL REFERENCES controllers(controller_id),
  root_instruction_id   TEXT NOT NULL CHECK (length(root_instruction_id) > 0),
  source_instruction_id TEXT NOT NULL CHECK (length(source_instruction_id) > 0),
  source_session_id     TEXT NOT NULL CHECK (length(source_session_id) > 0),
  target_session_id     TEXT NOT NULL DEFAULT '',
  target_instruction_id TEXT NOT NULL DEFAULT '',
  prompt_instruction_id TEXT NOT NULL DEFAULT '',
  trigger_kind          TEXT NOT NULL CHECK (trigger_kind IN ('proactive_threshold', 'reactive_zero', 'reactive_limit_error', 'drain_timeout')),
  trigger_key           TEXT NOT NULL CHECK (length(trigger_key) > 0),
  trigger_detail        TEXT NOT NULL DEFAULT '',
  state                 TEXT NOT NULL CHECK (state IN ('draining', 'launching', 'relayed', 'completed_graceful', 'halted', 'failed')),
  hop_number            INTEGER NOT NULL DEFAULT 1 CHECK (hop_number >= 1),
  halt_reason           TEXT NOT NULL DEFAULT '',
  created_at            TEXT NOT NULL CHECK (length(created_at) > 0),
  updated_at            TEXT NOT NULL CHECK (length(updated_at) > 0),
  UNIQUE(source_instruction_id, trigger_key)
);

CREATE INDEX idx_relay_runs_controller_root ON relay_runs(controller_id, root_instruction_id, created_at);
CREATE INDEX idx_relay_runs_state ON relay_runs(controller_id, state, updated_at);
CREATE INDEX idx_relay_runs_prompt ON relay_runs(prompt_instruction_id);
