-- Settings can show a connection code again, so the server keeps the code itself.
-- A code from before is empty here until its browser reports the next time.
ALTER TABLE api_tokens ADD COLUMN token text;
