-- Full yt-dlp stderr for failed downloads. videos.error keeps the short
-- summary shown in lists; error_log retains everything for the log view.
ALTER TABLE videos ADD COLUMN error_log TEXT NOT NULL DEFAULT '';