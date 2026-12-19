-- Optional short role tag/note per session for operator visibility and main-agent routing (issue #6).
ALTER TABLE sessions ADD COLUMN role TEXT;
