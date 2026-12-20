-- Channel-level earliest-download date: checks only queue videos
-- published on or after this date (YYYY-MM-DD). Empty means no filter.
ALTER TABLE channels ADD COLUMN date_after TEXT NOT NULL DEFAULT '';

-- Download queue priority: higher priority downloads first; ties are
-- ordered by created_at. Newly tracked videos get 0.
ALTER TABLE videos ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;