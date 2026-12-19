-- Opt-in tower-level options for issue #1:
-- 1. main_read_replies: allows the main agent to read bounded latest session replies (default OFF; DESIGN 12.6 #4).
-- 2. auto_complete: opt-in idle-grace automatic task completion (default OFF; DESIGN 16.2).
-- 3. completion_estimated: marks tasks auto-completed by idle grace where native background-work proof is unavailable.
ALTER TABLE controllers ADD COLUMN main_read_replies INTEGER NOT NULL DEFAULT 0 CHECK (main_read_replies IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_complete INTEGER NOT NULL DEFAULT 0 CHECK (auto_complete IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_complete_after_sec INTEGER NOT NULL DEFAULT 30 CHECK (auto_complete_after_sec >= 0);
ALTER TABLE controllers ADD COLUMN auto_complete_enabled_at TEXT;

ALTER TABLE task_runs ADD COLUMN completion_estimated INTEGER NOT NULL DEFAULT 0 CHECK (completion_estimated IN (0, 1));
