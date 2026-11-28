-- Pairing an invited pane with its conversation when the CLI's own commands do not run below the pane (Codex 0.172
-- runs `!` commands in its shared daemon). The tower issues a one-time code for the pane; a command typed in that
-- CLI claims the code with the conversation ID it inherited; the observer confirms the claim from the provider's
-- own record before the conversation is bound.
ALTER TABLE memberships ADD COLUMN pairing_code TEXT;
ALTER TABLE memberships ADD COLUMN pairing_issued TEXT;
ALTER TABLE memberships ADD COLUMN pairing_claim TEXT;
CREATE UNIQUE INDEX memberships_pairing_code ON memberships (pairing_code) WHERE pairing_code IS NOT NULL;
