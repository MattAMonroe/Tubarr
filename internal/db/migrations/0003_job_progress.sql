-- Job progress tracking. progress is 0-100 while a job works through a
-- known list; -1 means indeterminate (e.g. fetching the video listing).
-- detail is a human-readable stage string for the UI.
ALTER TABLE download_jobs ADD COLUMN progress INTEGER NOT NULL DEFAULT -1;
ALTER TABLE download_jobs ADD COLUMN detail TEXT NOT NULL DEFAULT '';