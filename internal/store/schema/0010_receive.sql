-- A model-run receiver opts this membership into pull delivery for its own conversation.
ALTER TABLE memberships ADD COLUMN receive_conversation_id TEXT;
