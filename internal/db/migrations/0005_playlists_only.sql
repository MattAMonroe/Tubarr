-- Playlists-only channels skip their uploads feed: only registered
-- playlists are synced and downloaded.
ALTER TABLE channels ADD COLUMN playlists_only INTEGER NOT NULL DEFAULT 0;