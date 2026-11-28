-- The agent CLI process inside the pane is part of a binding: the pane's shell can stay while the CLI in it is
-- replaced, and that must not look like the same conversation.
ALTER TABLE memberships ADD COLUMN agent_pid INTEGER;
ALTER TABLE memberships ADD COLUMN agent_started TEXT;
