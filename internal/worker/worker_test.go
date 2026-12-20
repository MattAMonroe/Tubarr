package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/psyonixmonroe/tubarr/internal/config"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
	"github.com/psyonixmonroe/tubarr/internal/ytdlp"
)

// fakeSource implements MetadataSource with in-memory fixtures.
type fakeSource struct {
	flat       map[string]*ytdlp.FlatMeta
	videos     map[string]*ytdlp.VideoMeta
	chanMeta   map[string]*ytdlp.ChannelMeta
	imgs       map[string][]byte
	dlErrs     map[string]error
	gotOpts    []ytdlp.FormatOptions
	fetched    []string // URLs FlatMetadata was called with
	imgFetches int      // FetchImage call count
}

func (f *fakeSource) FlatMetadata(_ context.Context, url string) (*ytdlp.FlatMeta, error) {
	f.fetched = append(f.fetched, url)
	if m, ok := f.flat[url]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("no flat meta for %s", url)
}

func (f *fakeSource) VideoMetadata(_ context.Context, url string) (*ytdlp.VideoMeta, error) {
	if m, ok := f.videos[url]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("no video meta for %s", url)
}

func (f *fakeSource) ChannelMetadata(_ context.Context, url string) (*ytdlp.ChannelMeta, error) {
	if m, ok := f.chanMeta[url]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("no channel meta for %s", url)
}

func (f *fakeSource) FetchImage(_ context.Context, url string) ([]byte, error) {
	f.imgFetches++
	if d, ok := f.imgs[url]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("no image for %s", url)
}

func (f *fakeSource) Download(_ context.Context, url, outPath string,
	opts ytdlp.FormatOptions, onProgress func(int)) error {
	f.gotOpts = append(f.gotOpts, opts)
	if err, ok := f.dlErrs[url]; ok {
		return err
	}
	if onProgress != nil {
		onProgress(50)
		onProgress(100)
	}
	base := strings.TrimSuffix(outPath, ".%(ext)s")
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return err
	}
	return os.WriteFile(base+".webm", []byte("fake video"), 0o644)
}

func testDB(t *testing.T) *sqlx.DB {
	t.Helper()
	database, err := db.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO users (id, username, password_hash, role, created_at)
		 VALUES ('owner-1', 'owner', 'x', 'admin', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	return database
}

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	dir := t.TempDir()
	return &config.Config{
		Downloads: config.Downloads{Dir: dir},
		Worker: config.Worker{
			MaxConcurrent:        2,
			MaxAttempts:          3,
			DefaultCheckInterval: 6 * time.Hour,
			PollInterval:         time.Second,
		},
	}
}

func newTestWorker(t *testing.T, database *sqlx.DB, src MetadataSource) *Worker {
	t.Helper()
	return New(database, src, testConfig(t),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func seedChannel(t *testing.T, database *sqlx.DB, url string) model.Channel {
	t.Helper()
	ch := model.Channel{
		ID:                   db.NewID(),
		Name:                 "Test Channel",
		URL:                  url,
		OwnerID:              "owner-1",
		CheckIntervalSeconds: 3600,
		CreatedAt:            nowUTC(),
	}
	_, err := database.NamedExec(
		`INSERT INTO channels (id, name, url, owner_id, check_interval_seconds,
		 max_height, format, subtitles, created_at)
		 VALUES (:id, :name, :url, :owner_id, :check_interval_seconds,
		 0, '', 0, :created_at)`, ch)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func seedVideo(t *testing.T, database *sqlx.DB, ch model.Channel,
	ytID, title string, position int) model.Video {
	t.Helper()
	v := model.Video{
		ID:        db.NewID(),
		ChannelID: ch.ID,
		YtID:      ytID,
		Title:     title,
		Position:  position,
		Status:    model.StatusQueued,
		CreatedAt: nowUTC(),
	}
	_, err := database.NamedExec(
		`INSERT INTO videos (id, channel_id, playlist_id, yt_id, title, position,
		 status, created_at)
		 VALUES (:id, :channel_id, :playlist_id, :yt_id, :title, :position,
		 :status, :created_at)`, v)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func videoByID(t *testing.T, database *sqlx.DB, id string) model.Video {
	t.Helper()
	var v model.Video
	err := database.Get(&v,
		`SELECT id, channel_id, playlist_id, yt_id, title, position, file_path,
		 status, progress, attempts, error, error_log, published_at,
		 downloaded_at, created_at
		 FROM videos WHERE id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const chURL = "https://www.youtube.com/@test/videos"

// Channel feeds list newest first; positions must run oldest = 1.
func TestSyncChannelPositions(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "c", URL: "https://w/c", Title: "Newest"},
			{ID: "b", URL: "https://w/b", Title: "Middle"},
			{ID: "a", URL: "https://w/a", Title: "Oldest"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	w.syncChannel(context.Background(), ch, "", "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos ORDER BY position")
	if len(videos) != 3 {
		t.Fatalf("got %d videos, want 3", len(videos))
	}
	want := []struct {
		ytID, title string
		pos         int
	}{{"a", "Oldest", 1}, {"b", "Middle", 2}, {"c", "Newest", 3}}
	for i, v := range videos {
		if v.YtID != want[i].ytID || v.Position != want[i].pos {
			t.Errorf("video %d = (%s, %d), want (%s, %d)",
				i, v.YtID, v.Position, want[i].ytID, want[i].pos)
		}
		if v.PlaylistID != nil {
			t.Error("channel videos must have NULL playlist_id (Uploads)")
		}
		if v.Status != model.StatusQueued {
			t.Errorf("status = %q, want queued", v.Status)
		}
	}
}

// A playlists-only channel must not fetch or queue its uploads feed;
// only its registered playlists sync (covered elsewhere).
func TestSyncPlaylistsOnlySkipsUploads(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "a", URL: "https://w/a", Title: "A"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	if _, err := database.Exec(
		"UPDATE channels SET playlists_only = 1 WHERE id = ?", ch.ID); err != nil {
		t.Fatal(err)
	}
	ch.PlaylistsOnly = true

	ctx := context.Background()
	w.syncChannel(ctx, ch, "", "")

	if len(src.fetched) != 0 {
		t.Errorf("uploads feed fetched %d time(s), want 0", len(src.fetched))
	}
	var n int
	if err := database.Get(&n, "SELECT COUNT(*) FROM videos"); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d videos queued, want 0", n)
	}
	var lastChecked *string
	if err := database.Get(&lastChecked,
		"SELECT last_checked_at FROM channels WHERE id = ?", ch.ID); err != nil {
		t.Fatal(err)
	}
	if lastChecked == nil || *lastChecked == "" {
		t.Error("last_checked_at must be set even when the feed is skipped")
	}

	// Flipping the flag back re-enables the feed.
	if _, err := database.Exec(
		"UPDATE channels SET playlists_only = 0 WHERE id = ?", ch.ID); err != nil {
		t.Fatal(err)
	}
	ch.PlaylistsOnly = false
	w.syncChannel(ctx, ch, "", "")
	if len(src.fetched) != 1 {
		t.Errorf("feed fetched %d time(s) after re-enable, want 1",
			len(src.fetched))
	}
}

// Channel artwork must land as Jellyfin-recognised sidecars in the
// channel folder: poster.jpg + folder.jpg from the avatar, fanart.jpg
// from the banner. A second run must not refetch.
func TestChannelArtworkSaved(t *testing.T) {
	database := testDB(t)
	feed := ytdlp.ChannelFeedURL(chURL)
	src := &fakeSource{
		chanMeta: map[string]*ytdlp.ChannelMeta{feed: {Thumbnails: []ytdlp.Thumbnail{
			{ID: "0", URL: "https://img/crop", Width: 1060, Height: 175},
			{ID: "banner_uncropped", URL: "https://img/banner"},
			{ID: "7", URL: "https://img/avatar900", Width: 900, Height: 900},
			{ID: "avatar_uncropped", URL: "https://img/avatar"},
		}}},
		imgs: map[string][]byte{
			"https://img/avatar": []byte("AVATAR"),
			"https://img/banner": []byte("BANNER"),
		},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	ctx := context.Background()
	w.ensureChannelArtwork(ctx, ch)

	dir := filepath.Join(w.downloadsDir, "Test Channel")
	for name, want := range map[string]string{
		"poster.jpg": "AVATAR",
		"folder.jpg": "AVATAR",
		"fanart.jpg": "BANNER",
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	before := src.imgFetches
	w.ensureChannelArtwork(ctx, ch)
	if src.imgFetches != before {
		t.Error("artwork refetched despite poster.jpg existing")
	}
}

// A completed download must save the video thumbnail as
// <name>-poster.<ext> beside the media file.
func TestVideoPosterSaved(t *testing.T) {
	database := testDB(t)
	watch := "https://www.youtube.com/watch?v=good"
	src := &fakeSource{
		flat: map[string]*ytdlp.FlatMeta{},
		videos: map[string]*ytdlp.VideoMeta{watch: {Thumbnails: []ytdlp.Thumbnail{
			{URL: "https://img/hq.jpg"},
			{URL: "https://img/maxresdefault.webp"},
		}}},
		imgs: map[string][]byte{
			"https://img/maxresdefault.webp": []byte("POSTER"),
		},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	seedVideo(t, database, ch, "good", "Good Video", 1)

	ctx := context.Background()
	got, ok := w.claimNext(ctx)
	if !ok {
		t.Fatal("claim found nothing")
	}
	w.executeDownload(ctx, got)

	data, err := os.ReadFile(filepath.Join(w.downloadsDir,
		"Test Channel", "Uploads", "01_Good Video-poster.webp"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "POSTER" {
		t.Errorf("poster = %q, want POSTER", data)
	}
}

func TestSyncDedupes(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "a", URL: "https://w/a", Title: "A"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	w.syncChannel(context.Background(), ch, "", "")
	w.syncChannel(context.Background(), ch, "", "")

	var count int
	database.Get(&count, "SELECT COUNT(*) FROM videos")
	if count != 1 {
		t.Fatalf("count = %d after two syncs, want 1", count)
	}
}

// Bare channel roots must be normalized to the Videos tab: a root URL
// enumerates channel tabs whose IDs are the channel ID, not videos.
func TestSyncChannelNormalizesRootURL(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		"https://www.youtube.com/@test/videos": {Entries: []ytdlp.FlatEntry{
			{ID: "a", URL: "https://w/a", Title: "A", Type: "url"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, "https://www.youtube.com/@test")

	w.syncChannel(context.Background(), ch, "", "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "a" {
		t.Fatalf("normalization failed: %+v", videos)
	}
}

// Channel tab listings (entries of type "playlist") must be skipped.
func TestSyncChannelSkipsPlaylistEntries(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "UCchanID", URL: "https://w/tab", Title: "Videos", Type: "playlist"},
			{ID: "a", URL: "https://w/a", Title: "A", Type: "url"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	w.syncChannel(context.Background(), ch, "", "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "a" {
		t.Fatalf("playlist entries not skipped: %+v", videos)
	}
	if videos[0].Position != 1 {
		t.Errorf("position = %d, want 1 (total must exclude tabs)",
			videos[0].Position)
	}
}

func TestSyncPlaylistSkipsNestedPlaylists(t *testing.T) {
	database := testDB(t)
	plURL := "https://www.youtube.com/playlist?list=PL1"
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		plURL: {Entries: []ytdlp.FlatEntry{
			{ID: "nested", URL: "https://w/n", Title: "Nested", Type: "playlist"},
			{ID: "p1", URL: "https://w/p1", Title: "First", Type: "url"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	pl := model.Playlist{
		ID: db.NewID(), ChannelID: ch.ID, Name: "PL", URL: plURL,
		OwnerID: "owner-1", CheckIntervalSeconds: 3600, CreatedAt: nowUTC(),
	}
	if _, err := database.NamedExec(
		`INSERT INTO playlists (id, channel_id, name, url, owner_id,
		 check_interval_seconds, max_height, format, subtitles, created_at)
		 VALUES (:id, :channel_id, :name, :url, :owner_id,
		 :check_interval_seconds, 0, '', 0, :created_at)`, pl); err != nil {
		t.Fatal(err)
	}

	w.syncPlaylist(context.Background(), pl, "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "p1" {
		t.Fatalf("nested playlist not skipped: %+v", videos)
	}
}

// syncDue must create real job rows for periodic checks; passing the
// job kind as the job ID produced orphan job_log rows (FK violation).
func TestSyncDueCreatesCheckJobs(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "a", URL: "https://w/a", Title: "A", Type: "url"},
		}},
	}}
	w := newTestWorker(t, database, src)
	seedChannel(t, database, chURL)

	w.syncDue(context.Background())

	var jobs int
	database.Get(&jobs,
		`SELECT COUNT(*) FROM download_jobs WHERE kind = 'check'`)
	if jobs != 1 {
		t.Fatalf("check jobs = %d, want 1", jobs)
	}
	var logs int
	database.Get(&logs, `SELECT COUNT(*) FROM job_log jl
		JOIN download_jobs j ON j.id = jl.job_id`)
	if logs == 0 {
		t.Fatal("job_log rows missing or orphaned")
	}
}

// A completed check job must report progress 100 and a detail string so
// the UI can tell finished from stuck.
func TestJobProgressReported(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		chURL: {Entries: []ytdlp.FlatEntry{
			{ID: "a", URL: "https://w/a", Title: "A", Type: "url"},
			{ID: "b", URL: "https://w/b", Title: "B", Type: "url"},
		}},
	}}
	w := newTestWorker(t, database, src)
	seedChannel(t, database, chURL)

	w.syncDue(context.Background())

	var job model.DownloadJob
	database.Get(&job, `SELECT * FROM download_jobs WHERE kind = 'check'`)
	if job.Status != model.JobDone {
		t.Fatalf("job status = %q", job.Status)
	}
	if job.Progress != 100 {
		t.Errorf("job progress = %d, want 100", job.Progress)
	}
	if job.Detail == "" {
		t.Error("job detail is empty")
	}
}

// Queued videos with higher priority are claimed first, regardless of
// created_at.
func TestClaimNextRespectsPriority(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	low := seedVideo(t, database, ch, "low", "Low", 1)
	high := seedVideo(t, database, ch, "high", "High", 2)
	database.Exec("UPDATE videos SET created_at = '2026-01-01T00:00:00Z' "+
		"WHERE id IN (?, ?)", low.ID, high.ID)
	database.Exec("UPDATE videos SET priority = 5 WHERE id = ?", high.ID)

	v, ok := w.claimNext(context.Background())
	if !ok {
		t.Fatal("claimNext found nothing")
	}
	if v.YtID != "high" {
		t.Errorf("claimed %s, want high (priority)", v.YtID)
	}
	v, ok = w.claimNext(context.Background())
	if !ok {
		t.Fatal("claimNext found nothing")
	}
	if v.YtID != "low" {
		t.Errorf("claimed %s, want low", v.YtID)
	}
}

// Periodic checks must honor the channel's date_after setting: videos
// published before the cutoff are not queued.
func TestSyncDueRespectsChannelDateAfter(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{
		flat: map[string]*ytdlp.FlatMeta{
			chURL: {Entries: []ytdlp.FlatEntry{
				{ID: "old", URL: "https://w/old", Title: "Old", Type: "url"},
				{ID: "new", URL: "https://w/new", Title: "New", Type: "url"},
			}},
		},
		videos: map[string]*ytdlp.VideoMeta{
			"https://w/old": {ID: "old", UploadDate: "20200101"},
			"https://w/new": {ID: "new", UploadDate: "20261201"},
		},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	database.Exec("UPDATE channels SET date_after = '2026-01-01' WHERE id = ?",
		ch.ID)

	w.syncDue(context.Background())

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "new" {
		t.Fatalf("date_after not honored by syncDue: %+v", videos)
	}
}

func TestSyncDateFilter(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{
		flat: map[string]*ytdlp.FlatMeta{
			chURL: {Entries: []ytdlp.FlatEntry{
				{ID: "old", URL: "https://w/old", Title: "Old"},
				{ID: "new", URL: "https://w/new", Title: "New"},
			}},
		},
		videos: map[string]*ytdlp.VideoMeta{
			"https://w/old": {ID: "old", UploadDate: "20260110"},
			"https://w/new": {ID: "new", UploadDate: "20260120"},
		},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	w.syncChannel(context.Background(), ch, "2026-01-15", "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "new" {
		t.Fatalf("date filter failed: %+v", videos)
	}
}

func TestSyncPlaylistPositions(t *testing.T) {
	database := testDB(t)
	plURL := "https://www.youtube.com/playlist?list=PL1"
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{
		plURL: {Entries: []ytdlp.FlatEntry{
			{ID: "p1", URL: "https://w/p1", Title: "First"},
			{ID: "p2", URL: "https://w/p2", Title: "Second"},
		}},
	}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	pl := model.Playlist{
		ID: db.NewID(), ChannelID: ch.ID, Name: "PL", URL: plURL,
		OwnerID: "owner-1", CheckIntervalSeconds: 3600, CreatedAt: nowUTC(),
	}
	_, err := database.NamedExec(
		`INSERT INTO playlists (id, channel_id, name, url, owner_id,
		 check_interval_seconds, max_height, format, subtitles, created_at)
		 VALUES (:id, :channel_id, :name, :url, :owner_id,
		 :check_interval_seconds, 0, '', 0, :created_at)`, pl)
	if err != nil {
		t.Fatal(err)
	}

	w.syncPlaylist(context.Background(), pl, "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos ORDER BY position")
	if len(videos) != 2 {
		t.Fatalf("got %d videos, want 2", len(videos))
	}
	if videos[0].Position != 1 || videos[0].YtID != "p1" {
		t.Errorf("first = (%s, %d), want (p1, 1)", videos[0].YtID, videos[0].Position)
	}
	if videos[0].PlaylistID == nil || *videos[0].PlaylistID != pl.ID {
		t.Error("playlist videos must carry playlist_id")
	}
}

func TestDownloadSuccess(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{}, dlErrs: map[string]error{}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	ch.MaxHeight = 1080
	database.Exec("UPDATE channels SET max_height = 1080 WHERE id = ?", ch.ID)
	v := seedVideo(t, database, ch, "abc123", "Some Title", 1)

	got, ok := w.claimNext(context.Background())
	if !ok {
		t.Fatal("claimNext found nothing")
	}
	w.executeDownload(context.Background(), got)

	after := videoByID(t, database, v.ID)
	if after.Status != model.StatusDone {
		t.Fatalf("status = %q, want done (err path?)", after.Status)
	}
	wantPath := filepath.Join("Test Channel", "Uploads", "01_Some Title.webm")
	if after.FilePath != wantPath {
		t.Errorf("file_path = %q, want %q", after.FilePath, wantPath)
	}
	if after.Progress != 100 {
		t.Errorf("progress = %d, want 100", after.Progress)
	}
	if len(src.gotOpts) != 1 || src.gotOpts[0].MaxHeight != 1080 {
		t.Errorf("format opts = %+v, want MaxHeight 1080", src.gotOpts)
	}
	// File must exist on disk under the downloads dir.
	full := filepath.Join(w.downloadsDir, wantPath)
	if _, err := os.Stat(full); err != nil {
		t.Errorf("downloaded file missing: %v", err)
	}
}

func TestDownloadRetryThenFail(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{
		flat:   map[string]*ytdlp.FlatMeta{},
		dlErrs: map[string]error{"https://www.youtube.com/watch?v=bad": fmt.Errorf("boom")},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	v := seedVideo(t, database, ch, "bad", "Bad Video", 1)

	ctx := context.Background()
	// max_attempts = 3: attempts 1 and 2 requeue, attempt 3 fails.
	for attempt := 1; attempt <= 2; attempt++ {
		got, ok := w.claimNext(ctx)
		if !ok {
			t.Fatalf("claim %d found nothing", attempt)
		}
		w.executeDownload(ctx, got)
		if s := videoByID(t, database, v.ID).Status; s != model.StatusQueued {
			t.Fatalf("attempt %d: status = %q, want queued", attempt, s)
		}
	}
	got, ok := w.claimNext(ctx)
	if !ok {
		t.Fatal("third claim found nothing")
	}
	w.executeDownload(ctx, got)
	after := videoByID(t, database, v.ID)
	if after.Status != model.StatusFailed {
		t.Fatalf("status = %q, want failed", after.Status)
	}
	if !strings.Contains(after.Error, "boom") {
		t.Errorf("error = %q, want it to contain boom", after.Error)
	}
}

// A retry must not trip over files left by the failed attempt: yt-dlp
// fragments, partials, subtitle sidecars, a stale final file and stale
// posters are removed before the new attempt runs; unrelated files in
// the folder survive.
func TestRetryRemovesStaleArtifacts(t *testing.T) {
	database := testDB(t)
	url := "https://www.youtube.com/watch?v=abc123"
	src := &fakeSource{
		flat:   map[string]*ytdlp.FlatMeta{},
		dlErrs: map[string]error{url: fmt.Errorf("boom")},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	v := seedVideo(t, database, ch, "abc123", "Some Title", 1)

	dir := filepath.Join(w.downloadsDir, "Test Channel", "Uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const keep = "keep-me.txt"
	preCreated := []string{
		"01_Some Title.webm",
		"01_Some Title.f137.webm.part",
		"01_Some Title.f137.webm.ytdl",
		"01_Some Title.en.vtt",
		"01_Some Title-poster.webp",
		keep,
	}
	for _, name := range preCreated {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	got, ok := w.claimNext(ctx)
	if !ok {
		t.Fatal("claim 1 found nothing")
	}
	w.executeDownload(ctx, got)
	if s := videoByID(t, database, v.ID).Status; s != model.StatusQueued {
		t.Fatalf("after failed attempt: status = %q, want queued", s)
	}
	for _, name := range preCreated {
		if name == keep {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("leftover from failed attempt: %q survived cleanup", name)
		}
	}

	delete(src.dlErrs, url)
	got, ok = w.claimNext(ctx)
	if !ok {
		t.Fatal("claim 2 found nothing")
	}
	w.executeDownload(ctx, got)

	if s := videoByID(t, database, v.ID).Status; s != model.StatusDone {
		t.Fatalf("status = %q, want done", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "01_Some Title.webm")); err != nil {
		t.Errorf("re-downloaded file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
		t.Errorf("unrelated file removed: %v", err)
	}
}

// A failed download must persist the full yt-dlp stderr in error_log
// while videos.error keeps the short truncated summary.
func TestFailedDownloadStoresFullLog(t *testing.T) {
	database := testDB(t)
	fullLog := strings.Repeat("[download] chunk line\n", 2000) +
		"ERROR: unable to download video data: HTTP 403"
	src := &fakeSource{
		flat:   map[string]*ytdlp.FlatMeta{},
		dlErrs: map[string]error{"https://www.youtube.com/watch?v=bad": &ytdlp.DownloadError{Err: errors.New("exit status 1"), Log: fullLog}},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	v := seedVideo(t, database, ch, "bad", "Bad Video", 1)

	ctx := context.Background()
	// max_attempts = 3: burn the retries so the video ends failed.
	for attempt := 1; attempt <= 3; attempt++ {
		got, ok := w.claimNext(ctx)
		if !ok {
			t.Fatalf("claim %d found nothing", attempt)
		}
		w.executeDownload(ctx, got)
	}
	after := videoByID(t, database, v.ID)
	if after.Status != model.StatusFailed {
		t.Fatalf("status = %q, want failed", after.Status)
	}
	if !strings.Contains(after.ErrorLog, "HTTP 403") {
		t.Error("error_log missing the full yt-dlp output")
	}
	if len(after.ErrorLog) < len(fullLog) {
		t.Errorf("error_log = %d bytes, want at least %d",
			len(after.ErrorLog), len(fullLog))
	}
	// The list-facing summary must stay short.
	if len(after.Error) > 800 {
		t.Errorf("error summary is %d bytes, want <= 800", len(after.Error))
	}

	// A successful re-download clears the stored log.
	delete(src.dlErrs, "https://www.youtube.com/watch?v=bad")
	if _, err := database.Exec(
		"UPDATE videos SET status = ? WHERE id = ?",
		model.StatusQueued, v.ID); err != nil {
		t.Fatal(err)
	}
	got, ok := w.claimNext(ctx)
	if !ok {
		t.Fatal("requeue found nothing")
	}
	w.executeDownload(ctx, got)
	after = videoByID(t, database, v.ID)
	if after.Status != model.StatusDone {
		t.Fatalf("status = %q, want done", after.Status)
	}
	if after.ErrorLog != "" || after.Error != "" {
		t.Error("error fields must be cleared after success")
	}
}

func TestResetStale(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{flat: map[string]*ytdlp.FlatMeta{}}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)
	v := seedVideo(t, database, ch, "stuck", "Stuck Video", 1)

	// Simulate a crash mid-download.
	if _, err := database.Exec(
		"UPDATE videos SET status = ?, progress = 50 WHERE id = ?",
		model.StatusDownloading, v.ID); err != nil {
		t.Fatal(err)
	}

	if err := w.resetStale(context.Background()); err != nil {
		t.Fatal(err)
	}

	after := videoByID(t, database, v.ID)
	if after.Status != model.StatusQueued {
		t.Errorf("status = %q, want queued", after.Status)
	}
	if after.Progress != 0 {
		t.Errorf("progress = %d, want 0", after.Progress)
	}
}

func TestIntervalDuration(t *testing.T) {
	const maxSeconds = 30 * 24 * 60 * 60
	tests := []struct {
		in   int
		want time.Duration
	}{
		{0, 0},
		{-1, 0},           // negative clamps to 0
		{3600, time.Hour}, // normal
		{maxSeconds, time.Duration(maxSeconds) * time.Second},
		{maxSeconds + 1, time.Duration(maxSeconds) * time.Second}, // clamped
	}
	for _, tt := range tests {
		if got := intervalDuration(tt.in); got != tt.want {
			t.Errorf("intervalDuration(%d) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestDue(t *testing.T) {
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	hrs := func(n int) string {
		return now.Add(-time.Duration(n) * time.Hour).Format(time.RFC3339)
	}
	s := hrs(2)

	tests := []struct {
		name      string
		lastCheck *string
		interval  time.Duration
		want      bool
	}{
		{"never checked", nil, time.Hour, true},
		{"empty timestamp", ptr(""), time.Hour, true},
		{"unparseable timestamp", ptr("not-a-date"), time.Hour, true},
		{"interval elapsed", &s, time.Hour, true},
		{"boundary inclusive", ptr(hrs(1)), time.Hour, true},
		{"interval not elapsed", &s, 3 * time.Hour, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := due(tt.lastCheck, tt.interval, now); got != tt.want {
				t.Errorf("due() = %v, want %v", got, tt.want)
			}
		})
	}
}

func ptr(s string) *string { return &s }

// blockingSource holds every Download call open until release is closed,
// tracking how many ran concurrently.
type blockingSource struct {
	mu       sync.Mutex
	inflight int
	maxSeen  int
	release  chan struct{}
	started  chan string
}

func (s *blockingSource) FlatMetadata(context.Context, string) (*ytdlp.FlatMeta, error) {
	return nil, fmt.Errorf("unused")
}

func (s *blockingSource) VideoMetadata(context.Context, string) (*ytdlp.VideoMeta, error) {
	return nil, fmt.Errorf("unused")
}

func (s *blockingSource) ChannelMetadata(context.Context, string) (*ytdlp.ChannelMeta, error) {
	return nil, fmt.Errorf("unused")
}

func (s *blockingSource) FetchImage(context.Context, string) ([]byte, error) {
	return nil, fmt.Errorf("unused")
}

func (s *blockingSource) Download(_ context.Context, url, _ string,
	_ ytdlp.FormatOptions, _ func(int)) error {

	s.mu.Lock()
	s.inflight++
	if s.inflight > s.maxSeen {
		s.maxSeen = s.inflight
	}
	s.mu.Unlock()
	s.started <- url
	<-s.release
	s.mu.Lock()
	s.inflight--
	s.mu.Unlock()
	return nil
}

// The download pool must never exceed MaxConcurrent in-flight downloads
// and must refill the queue as slots free up.
func TestPoolRespectsMaxConcurrent(t *testing.T) {
	database := testDB(t)
	cfg := testConfig(t)
	cfg.Worker.MaxConcurrent = 2
	src := &blockingSource{
		release: make(chan struct{}),
		started: make(chan string, 8),
	}
	w := New(database, src, cfg,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	ch := seedChannel(t, database, chURL)
	seedVideo(t, database, ch, "v1", "One", 1)
	seedVideo(t, database, ch, "v2", "Two", 2)
	seedVideo(t, database, ch, "v3", "Three", 3)

	ctx := context.Background()
	w.fillQueue(ctx)

	// Exactly MaxConcurrent downloads start; the third waits.
	for i := 0; i < 2; i++ {
		select {
		case <-src.started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for download start")
		}
	}
	var downloading, queued int
	if err := database.Get(&downloading,
		"SELECT COUNT(*) FROM videos WHERE status = ?",
		model.StatusDownloading); err != nil {
		t.Fatal(err)
	}
	if err := database.Get(&queued,
		"SELECT COUNT(*) FROM videos WHERE status = ?",
		model.StatusQueued); err != nil {
		t.Fatal(err)
	}
	if downloading != 2 || queued != 1 {
		t.Fatalf("downloading=%d queued=%d, want 2/1", downloading, queued)
	}

	// Release everything; once slots free, fillQueue picks up the third.
	close(src.release)
	deadline := time.Now().Add(5 * time.Second)
	for w.inflight.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	w.fillQueue(ctx)
	select {
	case <-src.started:
	case <-time.After(5 * time.Second):
		t.Fatal("queue did not refill after slots freed")
	}

	// All three finish as done.
	var done int
	deadline = time.Now().Add(5 * time.Second)
	for {
		if err := database.Get(&done,
			"SELECT COUNT(*) FROM videos WHERE status = ?",
			model.StatusDone); err != nil {
			t.Fatal(err)
		}
		if done == 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if done != 3 {
		t.Fatalf("done=%d, want 3", done)
	}
	if src.maxSeen > 2 {
		t.Fatalf("max concurrency observed = %d, limit is 2", src.maxSeen)
	}
}

// The date filter cutoff is inclusive: a video published exactly on
// dateAfter must be kept.
func TestSyncDateFilterInclusive(t *testing.T) {
	database := testDB(t)
	src := &fakeSource{
		flat: map[string]*ytdlp.FlatMeta{
			chURL: {Entries: []ytdlp.FlatEntry{
				{ID: "before", URL: "https://w/before", Title: "Before"},
				{ID: "exact", URL: "https://w/exact", Title: "Exact"},
			}},
		},
		videos: map[string]*ytdlp.VideoMeta{
			"https://w/before": {ID: "before", UploadDate: "20260114"},
			"https://w/exact":  {ID: "exact", UploadDate: "20260115"},
		},
	}
	w := newTestWorker(t, database, src)
	ch := seedChannel(t, database, chURL)

	w.syncChannel(context.Background(), ch, "2026-01-15", "")

	var videos []model.Video
	database.Select(&videos, "SELECT * FROM videos")
	if len(videos) != 1 || videos[0].YtID != "exact" {
		t.Fatalf("inclusive cutoff failed: %+v", videos)
	}
	if videos[0].PublishedAt != "20260115" {
		t.Errorf("published_at = %q, want 20260115", videos[0].PublishedAt)
	}
}
