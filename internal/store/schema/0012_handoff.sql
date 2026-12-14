-- NULL for ordinary instructions. A routed instruction holds its remaining
-- recipients, then the next instruction ID or the final agent report.
ALTER TABLE instructions ADD COLUMN handoff TEXT;
