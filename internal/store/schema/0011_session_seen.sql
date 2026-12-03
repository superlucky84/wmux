-- Remember the latest reply the user has already viewed so newly finished sessions stand out from older ones.
ALTER TABLE sessions ADD COLUMN seen_reply_id TEXT;

UPDATE sessions
SET seen_reply_id = (
    SELECT r.reply_id
    FROM reply_snapshots r
    JOIN task_runs t ON t.task_run_id = r.task_run_id
    WHERE t.session_id = sessions.session_id
    ORDER BY r.captured_at DESC, r.reply_id DESC
    LIMIT 1
)
WHERE seen_reply_id IS NULL;
