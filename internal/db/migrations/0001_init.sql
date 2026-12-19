-- Portable DDL: TEXT primary keys (UUIDs generated in Go) and INTEGER
-- flags work identically on SQLite and Postgres. Timestamps are RFC3339
-- UTC strings, which sort chronologically.

CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'user',
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channels (
    id                    TEXT PRIMARY KEY,
    name                  TEXT NOT NULL,
    url                   TEXT NOT NULL,
    owner_id              TEXT NOT NULL REFERENCES users(id),
    check_interval_seconds INTEGER NOT NULL DEFAULT 21600,
    max_height            INTEGER NOT NULL DEFAULT 0,
    format                TEXT NOT NULL DEFAULT '',
    subtitles             INTEGER NOT NULL DEFAULT 0,
    last_checked_at       TEXT,
    created_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS playlists (
    id                    TEXT PRIMARY KEY,
    channel_id            TEXT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name                  TEXT NOT NULL,
    url                   TEXT NOT NULL,
    owner_id              TEXT NOT NULL REFERENCES users(id),
    check_interval_seconds INTEGER NOT NULL DEFAULT 21600,
    max_height            INTEGER NOT NULL DEFAULT 0,
    format                TEXT NOT NULL DEFAULT '',
    subtitles             INTEGER NOT NULL DEFAULT 0,
    last_checked_at       TEXT,
    created_at            TEXT NOT NULL
);

-- One row per YouTube video, globally unique by yt_id. playlist_id NULL
-- means the video lives in the channel's "Uploads" folder.
CREATE TABLE IF NOT EXISTS videos (
    id            TEXT PRIMARY KEY,
    channel_id    TEXT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    playlist_id   TEXT REFERENCES playlists(id) ON DELETE SET NULL,
    yt_id         TEXT NOT NULL UNIQUE,
    title         TEXT NOT NULL,
    position      INTEGER NOT NULL DEFAULT 0,
    file_path     TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'queued',
    progress      INTEGER NOT NULL DEFAULT 0,
    attempts      INTEGER NOT NULL DEFAULT 0,
    error         TEXT NOT NULL DEFAULT '',
    published_at  TEXT NOT NULL DEFAULT '',
    downloaded_at TEXT,
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS download_jobs (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL,
    ref_id      TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'running',
    started_at  TEXT NOT NULL,
    finished_at TEXT,
    error       TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS job_log (
    id      TEXT PRIMARY KEY,
    job_id  TEXT NOT NULL REFERENCES download_jobs(id) ON DELETE CASCADE,
    level   TEXT NOT NULL DEFAULT 'info',
    message TEXT NOT NULL,
    ts      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_channels_last_checked ON channels(last_checked_at);
CREATE INDEX IF NOT EXISTS idx_playlists_last_checked ON playlists(last_checked_at);
CREATE INDEX IF NOT EXISTS idx_videos_status ON videos(status);
CREATE INDEX IF NOT EXISTS idx_videos_channel ON videos(channel_id);
CREATE INDEX IF NOT EXISTS idx_videos_playlist ON videos(playlist_id);
CREATE INDEX IF NOT EXISTS idx_videos_created ON videos(created_at);
CREATE INDEX IF NOT EXISTS idx_joblog_job ON job_log(job_id);
CREATE INDEX IF NOT EXISTS idx_jobs_started ON download_jobs(started_at);
