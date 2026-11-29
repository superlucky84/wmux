-- 0.1.1 (DC-48): an instruction the user confirmed to send now once its condition was met, and when the dispatcher
-- first asked for that confirmation (a limited path holds rules back until the user confirms).
ALTER TABLE instructions ADD COLUMN confirmed_at TEXT;
ALTER TABLE instructions ADD COLUMN confirm_requested_at TEXT;
