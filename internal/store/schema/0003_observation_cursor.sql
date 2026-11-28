-- Where the observer of a membership stopped reading the provider's records, so a restart resumes there instead of
-- replaying or skipping events. And which task an accepted instruction started (RQ-35: "작업 시작").
ALTER TABLE memberships ADD COLUMN observe_cursor TEXT;
ALTER TABLE instructions ADD COLUMN started_task_run_id TEXT REFERENCES task_runs (task_run_id);
