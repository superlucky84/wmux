-- The folder a session's CLI runs in, so resume and restart start it there again.
ALTER TABLE sessions ADD COLUMN project_root TEXT;
