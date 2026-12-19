BEGIN;
CREATE TABLE IF NOT EXISTS public.song_licenses (
 song_id BIGINT PRIMARY KEY REFERENCES public.songs(id) ON DELETE CASCADE,
 holder TEXT NOT NULL, evidence TEXT NOT NULL,
 expires_at BIGINT NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
 updated_at BIGINT NOT NULL
);
ALTER TABLE public.song_licenses ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON TABLE public.song_licenses FROM anon, authenticated;
COMMIT;
