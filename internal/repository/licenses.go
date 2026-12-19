package repository

const LicenseSchema = `CREATE TABLE IF NOT EXISTS song_licenses (
 song_id BIGINT PRIMARY KEY REFERENCES songs(id) ON DELETE CASCADE,
 holder TEXT NOT NULL, evidence TEXT NOT NULL,
 expires_at BIGINT NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
 updated_at BIGINT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS cleanup_song_license AFTER DELETE ON songs
BEGIN
 DELETE FROM song_licenses WHERE song_id=OLD.id;
END;`
