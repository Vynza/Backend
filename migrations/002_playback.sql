BEGIN;
SET LOCAL lock_timeout = '4s';
SET LOCAL statement_timeout = '20s';
SET LOCAL search_path = public;
CREATE TABLE IF NOT EXISTS playback_state (
 user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 payload TEXT NOT NULL,
 revision BIGINT NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS listening_history_user_id_id ON listening_history(user_id,id);
ALTER TABLE playback_state ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON playback_state FROM anon, authenticated;
COMMIT;
