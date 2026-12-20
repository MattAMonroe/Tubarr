// Package worker runs the periodic channel/playlist checks and the
// bounded-concurrency download queue.
package worker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/psyonixmonroe/tubarr/internal/config"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
	"github.com/psyonixmonroe/tubarr/internal/ytdlp"
)

// MetadataSource is the yt-dlp surface the worker needs. *ytdlp.Client
// satisfies it; tests substitute a fake.
type MetadataSource interface {
	FlatMetadata(ctx context.Context, url string) (*ytdlp.FlatMeta, error)
	VideoMetadata(ctx context.Context, url string) (*ytdlp.VideoMeta, error)
	ChannelMetadata(ctx context.Context, url string) (*ytdlp.ChannelMeta, error)
	FetchImage(ctx context.Context, url string) ([]byte, error)
	Download(ctx context.Context, url, outPath string,
		opts ytdlp.FormatOptions, onProgress func(pct int)) error
}

type Worker struct {
	db           *sqlx.DB
	src          MetadataSource
	cfg          *config.Config
	log          *slog.Logger
	downloadsDir string

	inflight atomic.Int32
	ticking  atomic.Bool
	done     chan struct{} // download completions
}

func New(database *sqlx.DB, src MetadataSource, cfg *config.Config,
	log *slog.Logger) *Worker {
	return &Worker{
		db:           database,
		src:          src,
		cfg:          cfg,
		log:          log,
		downloadsDir: cfg.Downloads.Dir,
		done:         make(chan struct{}, cfg.Worker.MaxConcurrent),
	}
}

// Run blocks until ctx is cancelled. It resets stale downloads, then on
// every tick syncs due subscriptions and fills the download queue.
func (w *Worker) Run(ctx context.Context) error {
	if err := w.resetStale(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(w.downloadsDir, 0o755); err != nil {
		return fmt.Errorf("create downloads dir: %w", err)
	}

	ticker := time.NewTicker(w.cfg.Worker.PollInterval)
	defer ticker.Stop()

	w.log.Info("worker started",
		"poll_interval", w.cfg.Worker.PollInterval.String(),
		"max_concurrent", w.cfg.Worker.MaxConcurrent)

	for {
		select {
		case <-ctx.Done():
			w.log.Info("worker stopping, resetting in-flight downloads")
			if err := w.resetStale(context.WithoutCancel(ctx)); err != nil {
				w.log.Error("reset stale on shutdown", "err", err)
			}
			return nil
		case <-ticker.C:
			w.safeTick(ctx)
		case <-w.done:
			w.fillQueue(ctx)
		}
	}
}

func (w *Worker) safeTick(ctx context.Context) {
	if !w.ticking.CompareAndSwap(false, true) {
		return // previous tick still running
	}
	go func() {
		defer w.ticking.Store(false)
		w.syncDue(ctx)
		w.fillQueue(ctx)
	}()
}

// resetStale returns videos stuck in "downloading" (crash or shutdown) to
// the queue. yt-dlp .part files make re-downloads safe.
func (w *Worker) resetStale(ctx context.Context) error {
	res, err := w.db.ExecContext(ctx,
		"UPDATE videos SET status = ?, progress = 0 WHERE status = ?",
		model.StatusQueued, model.StatusDownloading)
	if err != nil {
		return fmt.Errorf("reset stale downloads: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		w.log.Info("reset stale downloads", "count", n)
	}
	return nil
}

// intervalDuration converts a stored check interval to a Duration,
// clamping to avoid int64 overflow on hostile values (a negative
// overflow would make every channel due on every tick).
func intervalDuration(seconds int) time.Duration {
	const maxSeconds = 30 * 24 * 60 * 60
	if seconds < 0 {
		seconds = 0
	}
	if seconds > maxSeconds {
		seconds = maxSeconds
	}
	return time.Duration(seconds) * time.Second
}

// due reports whether a subscription should be checked at now.
func due(lastChecked *string, interval time.Duration, now time.Time) bool {
	if lastChecked == nil || *lastChecked == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, *lastChecked)
	if err != nil {
		return true
	}
	return !now.Before(t.Add(interval))
}

func (w *Worker) syncDue(ctx context.Context) {
	now := time.Now().UTC()

	var channels []model.Channel
	if err := w.db.SelectContext(ctx, &channels,
		"SELECT * FROM channels ORDER BY created_at"); err != nil {
		w.log.Error("list channels", "err", err)
		return
	}
	for _, ch := range channels {
		if ctx.Err() != nil {
			return
		}
		if !due(ch.LastCheckedAt,
			intervalDuration(ch.CheckIntervalSeconds), now) {
			continue
		}
		// Periodic checks honor the channel's earliest-download date.
		w.syncChannel(ctx, ch, ch.DateAfter, "")
	}

	var playlists []model.Playlist
	if err := w.db.SelectContext(ctx, &playlists,
		"SELECT * FROM playlists ORDER BY created_at"); err != nil {
		w.log.Error("list playlists", "err", err)
		return
	}
	for _, pl := range playlists {
		if ctx.Err() != nil {
			return
		}
		if !due(pl.LastCheckedAt,
			intervalDuration(pl.CheckIntervalSeconds), now) {
			continue
		}
		w.syncPlaylist(ctx, pl, "")
	}
}

// TriggerChannelDownload starts an immediate channel sync in the
// background, optionally filtered to videos published on or after
// dateAfter (YYYY-MM-DD, empty = no filter). Returns the job ID.
func (w *Worker) TriggerChannelDownload(channel model.Channel, dateAfter string) string {
	job := w.createJob(model.JobKindChannelDownload, channel.ID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		w.syncChannel(ctx, channel, dateAfter, job.ID)
	}()
	return job.ID
}

// TriggerPlaylistDownload starts an immediate playlist sync in the
// background. Returns the job ID.
func (w *Worker) TriggerPlaylistDownload(pl model.Playlist) string {
	job := w.createJob(model.JobKindPlaylistDownload, pl.ID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		w.syncPlaylist(ctx, pl, job.ID)
	}()
	return job.ID
}

// TriggerChannelArtwork fetches a channel's artwork in the background,
// e.g. right after the channel is registered, ahead of its first check.
func (w *Worker) TriggerChannelArtwork(channel model.Channel) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		w.ensureChannelArtwork(ctx, channel)
	}()
}

// ensureChannelArtwork downloads a channel's avatar and banner as
// Jellyfin-recognised sidecar art in the channel's download folder:
// poster.jpg and folder.jpg (primary image and folder preview, both
// from the avatar) plus fanart.jpg (backdrop, from the banner). It
// runs only while the poster is missing and never fails a sync.
func (w *Worker) ensureChannelArtwork(ctx context.Context, ch model.Channel) {
	dir, ok := ytdlp.JoinUnder(w.downloadsDir, ytdlp.SanitizeName(ch.Name))
	if !ok {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err == nil {
		return // artwork already on disk
	}
	meta, err := w.src.ChannelMetadata(ctx, ytdlp.ChannelFeedURL(ch.URL))
	if err != nil {
		w.log.Warn("channel artwork: metadata", "channel", ch.Name, "err", err)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.log.Warn("channel artwork: mkdir", "channel", ch.Name, "err", err)
		return
	}
	w.saveImage(ctx, filepath.Join(dir, "poster.jpg"), meta.AvatarURL(),
		"avatar", ch.Name)
	w.saveImage(ctx, filepath.Join(dir, "fanart.jpg"), meta.BannerURL(),
		"banner", ch.Name)
	// folder.jpg mirrors the poster: Jellyfin uses it as the folder
	// preview image in folder views.
	if data, err := os.ReadFile(filepath.Join(dir, "poster.jpg")); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "folder.jpg"), data, 0o644); err != nil {
			w.log.Warn("channel artwork: write folder.jpg",
				"channel", ch.Name, "err", err)
		}
	}
}

// saveImage fetches url (when non-empty) and writes it to path.
func (w *Worker) saveImage(ctx context.Context, path, url, kind, channel string) {
	if url == "" {
		return
	}
	data, err := w.src.FetchImage(ctx, url)
	if err != nil {
		w.log.Warn("channel artwork: "+kind, "channel", channel, "err", err)
		return
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		w.log.Warn("channel artwork: write "+kind, "channel", channel, "err", err)
	}
}

// writeVideoPoster saves the video's YouTube thumbnail as
// <name>-poster.<ext> beside the media file: the sidecar name Jellyfin
// recognises for loose video files. Best-effort: failures are logged
// and never affect an already-completed download.
// absPath is the media file's full base name without extension.
func (w *Worker) writeVideoPoster(ctx context.Context, v model.Video, absPath string) {
	base := absPath
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
		if _, err := os.Stat(base + "-poster" + ext); err == nil {
			return // poster already on disk
		}
	}
	meta, err := w.src.VideoMetadata(ctx, "https://www.youtube.com/watch?v="+v.YtID)
	if err != nil {
		w.log.Warn("poster: metadata", "video", v.YtID, "err", err)
		return
	}
	imgURL := ytdlp.PickVideoThumbnail(meta.Thumbnails)
	if imgURL == "" {
		return
	}
	data, err := w.src.FetchImage(ctx, imgURL)
	if err != nil {
		w.log.Warn("poster: fetch", "video", v.YtID, "err", err)
		return
	}
	ext := strings.ToLower(path.Ext(strings.SplitN(imgURL, "?", 2)[0]))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		ext = ".jpg"
	}
	if err := os.WriteFile(base+"-poster"+ext, data, 0o644); err != nil {
		w.log.Warn("poster: write", "video", v.YtID, "err", err)
		return
	}
	w.log.Info("poster saved", "video", v.Title)
}

// syncChannel enumerates the channel and queues videos not yet known.
// dateAfter, when set, requires a full metadata fetch per candidate to
// read upload_date; periodic checks pass "" and skip those fetches.
// Playlists-only channels skip the uploads feed entirely; their
// registered playlists are synced separately.
func (w *Worker) syncChannel(ctx context.Context, ch model.Channel,
	dateAfter, jobID string) {

	// Artwork is best-effort and self-gating (skipped once poster.jpg
	// exists), so it is safe to attempt on every check.
	w.ensureChannelArtwork(ctx, ch)

	if ch.PlaylistsOnly {
		// Periodic checks record no job for the skip; a manual trigger
		// gets a job so the trigger reports a result.
		if jobID != "" {
			w.logJob(jobID, "info", "playlists-only mode: channel feed skipped")
			w.doneJob(jobID, "playlists only: nothing to check")
		}
		w.setLastChecked(ctx, "channels", ch.ID)
		return
	}

	if jobID == "" {
		jobID = w.createJob(model.JobKindCheck, ch.ID).ID
	}
	w.logJob(jobID, "info", fmt.Sprintf("checking channel %q", ch.Name))
	w.setJobProgress(jobID, -1, fmt.Sprintf("listing videos of %q", ch.Name))

	flat, err := w.src.FlatMetadata(ctx, ytdlp.ChannelFeedURL(ch.URL))
	if err != nil {
		w.failJob(jobID, err.Error())
		w.log.Error("channel check failed", "channel", ch.Name, "err", err)
		return // last_checked_at untouched: retry next tick
	}

	entries := videoEntries(flat.Entries)
	existing, err := w.existingYtIDs(ctx, ch.ID)
	if err != nil {
		w.failJob(jobID, err.Error())
		return
	}

	cutoff := strings.ReplaceAll(dateAfter, "-", "") // YYYYMMDD
	total := len(entries)
	inserted := 0
	w.setJobProgress(jobID, 0, fmt.Sprintf("checking %d videos", total))
	lastPct := 0

	for i, entry := range entries {
		if ctx.Err() != nil {
			w.failJob(jobID, "cancelled")
			return
		}
		if pct := 100 * (i + 1) / max(total, 1); pct-lastPct >= 5 || i == total-1 {
			lastPct = pct
			w.setJobProgress(jobID, pct,
				fmt.Sprintf("checked %d of %d videos", i+1, total))
		}
		if _, seen := existing[entry.ID]; seen {
			continue
		}
		// Channel feeds list newest first; oldest video gets position 1.
		position := total - i

		publishedAt := ""
		if cutoff != "" {
			meta, err := w.src.VideoMetadata(ctx, entry.URL)
			if err != nil {
				w.logJob(jobID, "warn",
					fmt.Sprintf("metadata %s: %v", entry.ID, err))
				continue
			}
			if meta.UploadDate < cutoff {
				continue
			}
			publishedAt = meta.UploadDate
			if meta.Title != "" {
				entry.Title = meta.Title
			}
		}

		res, err := w.db.ExecContext(ctx, insertVideoSQL,
			db.NewID(), ch.ID, nil, entry.ID, entry.Title, position,
			publishedAt, nowUTC())
		if err != nil {
			if isUniqueViolation(err) {
				continue // raced with another sync
			}
			w.failJob(jobID, err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
			existing[entry.ID] = struct{}{}
		}
	}

	w.setLastChecked(ctx, "channels", ch.ID)
	w.doneJob(jobID, fmt.Sprintf("found %d new videos", inserted))
	w.log.Info("channel check done",
		"channel", ch.Name, "new", inserted, "total_listed", total)
}

// syncPlaylist enumerates a playlist; position is the entry's order in
// the playlist (1-based).
func (w *Worker) syncPlaylist(ctx context.Context, pl model.Playlist,
	jobID string) {

	if jobID == "" {
		jobID = w.createJob(model.JobKindCheck, pl.ID).ID
	}
	w.logJob(jobID, "info", fmt.Sprintf("checking playlist %q", pl.Name))
	w.setJobProgress(jobID, -1, fmt.Sprintf("listing videos of %q", pl.Name))

	flat, err := w.src.FlatMetadata(ctx, pl.URL)
	if err != nil {
		w.failJob(jobID, err.Error())
		w.log.Error("playlist check failed", "playlist", pl.Name, "err", err)
		return
	}

	entries := videoEntries(flat.Entries)
	existing, err := w.existingYtIDs(ctx, pl.ChannelID)
	if err != nil {
		w.failJob(jobID, err.Error())
		return
	}

	total := len(entries)
	inserted := 0
	w.setJobProgress(jobID, 0, fmt.Sprintf("checking %d videos", total))
	lastPct := 0
	for i, entry := range entries {
		if ctx.Err() != nil {
			w.failJob(jobID, "cancelled")
			return
		}
		if pct := 100 * (i + 1) / max(total, 1); pct-lastPct >= 5 || i == total-1 {
			lastPct = pct
			w.setJobProgress(jobID, pct,
				fmt.Sprintf("checked %d of %d videos", i+1, total))
		}
		if _, seen := existing[entry.ID]; seen {
			continue
		}
		position := i + 1
		res, err := w.db.ExecContext(ctx, insertVideoSQL,
			db.NewID(), pl.ChannelID, &pl.ID, entry.ID, entry.Title,
			position, "", nowUTC())
		if err != nil {
			if isUniqueViolation(err) {
				continue
			}
			w.failJob(jobID, err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
			existing[entry.ID] = struct{}{}
		}
	}

	w.setLastChecked(ctx, "playlists", pl.ID)
	w.doneJob(jobID, fmt.Sprintf("found %d new videos", inserted))
	w.log.Info("playlist check done",
		"playlist", pl.Name, "new", inserted, "total_listed", len(entries))
}

// videoEntries drops nested playlists and channel tabs from a flat
// listing; only individual videos can be downloaded.
func videoEntries(entries []ytdlp.FlatEntry) []ytdlp.FlatEntry {
	out := make([]ytdlp.FlatEntry, 0, len(entries))
	for _, e := range entries {
		if e.Type == "playlist" {
			continue
		}
		out = append(out, e)
	}
	return out
}

const insertVideoSQL = `INSERT INTO videos
	(id, channel_id, playlist_id, yt_id, title, position, published_at, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (yt_id) DO NOTHING`

func (w *Worker) existingYtIDs(ctx context.Context, channelID string) (map[string]struct{}, error) {
	rows, err := w.db.QueryContext(ctx,
		"SELECT yt_id FROM videos WHERE channel_id = ?", channelID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]struct{}{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

func (w *Worker) setLastChecked(ctx context.Context, table, id string) {
	if _, err := w.db.ExecContext(ctx,
		"UPDATE "+table+" SET last_checked_at = ? WHERE id = ?",
		nowUTC(), id); err != nil {
		w.log.Error("update last_checked_at", "table", table, "err", err)
	}
}

// fillQueue claims queued videos until the concurrency limit is reached.
func (w *Worker) fillQueue(ctx context.Context) {
	for int(w.inflight.Load()) < w.cfg.Worker.MaxConcurrent {
		v, ok := w.claimNext(ctx)
		if !ok {
			return
		}
		w.inflight.Add(1)
		go func(v model.Video) {
			defer func() {
				w.inflight.Add(-1)
				w.done <- struct{}{}
			}()
			w.executeDownload(ctx, v)
		}(v)
	}
}

// claimNext atomically moves one queued video to downloading. The
// status-guarded UPDATE makes double-claims harmless on both databases.
func (w *Worker) claimNext(ctx context.Context) (model.Video, bool) {
	for attempt := 0; attempt < 8; attempt++ {
		var v model.Video
		err := w.db.GetContext(ctx, &v, videoSelectSQL+
			" WHERE status = ? ORDER BY priority DESC, created_at LIMIT 1",
			model.StatusQueued)
		if errors.Is(err, sql.ErrNoRows) {
			return model.Video{}, false
		}
		if err != nil {
			w.log.Error("claim select", "err", err)
			return model.Video{}, false
		}
		res, err := w.db.ExecContext(ctx,
			"UPDATE videos SET status = ?, attempts = attempts + 1 "+
				"WHERE id = ? AND status = ?",
			model.StatusDownloading, v.ID, model.StatusQueued)
		if err != nil {
			w.log.Error("claim update", "err", err)
			return model.Video{}, false
		}
		if n, _ := res.RowsAffected(); n == 1 {
			v.Status = model.StatusDownloading
			v.Attempts++
			return v, true
		}
	}
	return model.Video{}, false
}

const videoSelectSQL = `SELECT id, channel_id, playlist_id, yt_id, title,
	position, priority, file_path, status, progress, attempts, error,
	published_at, downloaded_at, created_at FROM videos`

func (w *Worker) executeDownload(ctx context.Context, v model.Video) {
	var channelName string
	if err := w.db.GetContext(ctx, &channelName,
		"SELECT name FROM channels WHERE id = ?", v.ChannelID); err != nil {
		w.log.Error("download: load channel", "video", v.YtID, "err", err)
		w.markFailed(ctx, v, err.Error(), "")
		return
	}
	playlistName := model.UploadsFolder
	if v.PlaylistID != nil {
		if err := w.db.GetContext(ctx, &playlistName,
			"SELECT name FROM playlists WHERE id = ?", *v.PlaylistID); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				w.log.Error("download: load playlist", "err", err)
			}
			// Missing playlist: fall back to Uploads folder.
			playlistName = model.UploadsFolder
		}
	}

	relDir := filepath.Join(
		ytdlp.SanitizeName(channelName), ytdlp.SanitizeName(playlistName))
	relPath := filepath.Join(relDir,
		fmt.Sprintf("%02d_%s", v.Position, ytdlp.SanitizeName(v.Title)))
	absPath, ok := ytdlp.JoinUnder(w.downloadsDir, relPath)
	if !ok {
		w.markFailed(ctx, v, "refusing to write outside downloads dir", "")
		return
	}

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		w.markFailed(ctx, v, err.Error(), "")
		return
	}

	// Retries and requeues start from a clean slate: remove fragments
	// and partials left by the previous attempt, plus any stale poster.
	w.cleanupArtifacts(absPath)

	opts := w.effectiveFormat(ctx, v)

	lastPct := -1
	onProgress := func(pct int) {
		if pct/5 == lastPct/5 {
			return
		}
		lastPct = pct
		// Best-effort: a missed progress tick is not worth failing over.
		_, _ = w.db.ExecContext(ctx,
			"UPDATE videos SET progress = ? WHERE id = ?", pct, v.ID)
	}

	url := "https://www.youtube.com/watch?v=" + v.YtID
	err := w.src.Download(ctx, url, absPath+".%(ext)s", opts, onProgress)
	if err != nil {
		var dlErr *ytdlp.DownloadError
		log := ""
		if errors.As(err, &dlErr) {
			log = dlErr.Log
		}
		w.markFailed(ctx, v, err.Error(), log)
		return
	}

	// Record the extension yt-dlp actually wrote. --merge-output-format
	// requests webm, but a single-format fallback can produce another
	// container; guessing wrong breaks delete and stats.
	filePath := relPath + ".webm"
	found := false
	for _, ext := range []string{".webm", ".mkv", ".mp4", ".m4v", ".mov"} {
		if _, err := os.Stat(filepath.Join(w.downloadsDir, relPath+ext)); err == nil {
			filePath = relPath + ext
			found = true
			break
		}
	}
	if !found {
		w.log.Warn("download finished but no output file found",
			"video", v.YtID, "expected", filePath)
	}
	if _, err := w.db.ExecContext(ctx,
		"UPDATE videos SET status = ?, progress = 100, file_path = ?, "+
			"error = '', error_log = '', downloaded_at = ? WHERE id = ?",
		model.StatusDone, filePath, nowUTC(), v.ID); err != nil {
		w.log.Error("mark done", "video", v.YtID, "err", err)
	}
	w.writeVideoPoster(ctx, v, absPath)
	w.log.Info("download complete", "video", v.Title, "path", filePath)
}

// cleanupArtifacts removes files left by earlier download attempts for
// the same output base: yt-dlp fragments and partials
// (<base>.f137.webm.part, <base>.webm.ytdl, subtitle sidecars) and
// posters written by a previous attempt (<base>-poster.<ext>). Stale
// files can make yt-dlp refuse to overwrite or linger as orphans.
// absPath is derived from a JoinUnder-validated path, so every entry
// read from its directory is inside the downloads dir.
func (w *Worker) cleanupArtifacts(absPath string) {
	dir := filepath.Dir(absPath)
	base := filepath.Base(absPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, base+".") &&
			!strings.HasPrefix(name, base+"-poster.") {
			continue
		}
		full := filepath.Join(dir, name)
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			w.log.Warn("cleanup artifact", "path", full, "err", err)
		}
	}
}

// effectiveFormat resolves download settings for a video: the owning
// playlist's settings when it belongs to one, otherwise the channel's.
func (w *Worker) effectiveFormat(ctx context.Context, v model.Video) ytdlp.FormatOptions {
	var (
		row struct {
			MaxHeight int    `db:"max_height"`
			Format    string `db:"format"`
			Subtitles bool   `db:"subtitles"`
		}
		err error
	)
	if v.PlaylistID != nil {
		err = w.db.GetContext(ctx, &row,
			"SELECT max_height, format, subtitles FROM playlists WHERE id = ?",
			*v.PlaylistID)
	} else {
		err = w.db.GetContext(ctx, &row,
			"SELECT c.max_height, c.format, c.subtitles FROM videos v "+
				"JOIN channels c ON c.id = v.channel_id WHERE v.id = ?", v.ID)
	}
	if err != nil {
		w.log.Error("resolve format settings", "video", v.YtID, "err", err)
	}
	return ytdlp.FormatOptions{
		MaxHeight: row.MaxHeight,
		Format:    row.Format,
		Subtitles: row.Subtitles,
	}
}

// maxErrorLogBytes caps the stored yt-dlp log; the tail is kept because
// that is where yt-dlp reports the failure.
const maxErrorLogBytes = 256 * 1024

// markFailed requeues the video while attempts remain, else marks failed.
// errorLog, when non-empty, is the full yt-dlp stderr retained for the
// video's log view. The status write outlives ctx: a cancelled download
// context must not prevent the terminal state from being recorded.
func (w *Worker) markFailed(ctx context.Context, v model.Video, msg, errorLog string) {
	if len(errorLog) > maxErrorLogBytes {
		errorLog = "...(log truncated)...\n" +
			errorLog[len(errorLog)-maxErrorLogBytes:]
	}
	status := model.StatusFailed
	if v.Attempts < w.cfg.Worker.MaxAttempts {
		status = model.StatusQueued
	}
	if _, err := w.db.ExecContext(context.WithoutCancel(ctx),
		"UPDATE videos SET status = ?, progress = 0, error = ?, error_log = ? WHERE id = ?",
		status, msg, errorLog, v.ID); err != nil {
		w.log.Error("mark failed", "video", v.YtID, "err", err)
	}
	w.log.Error("download failed", "video", v.Title, "attempts", v.Attempts,
		"status", status, "err", msg)
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "duplicate key value")
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }
