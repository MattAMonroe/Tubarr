package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/config"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
)

type fakeTrigger struct {
	mu           sync.Mutex
	channelCalls []model.Channel
	dateAfters   []string
	playlistIDs  []string
}

func (f *fakeTrigger) TriggerChannelDownload(ch model.Channel, dateAfter string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channelCalls = append(f.channelCalls, ch)
	f.dateAfters = append(f.dateAfters, dateAfter)
	return "job-channel-1"
}

func (f *fakeTrigger) TriggerPlaylistDownload(pl model.Playlist) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.playlistIDs = append(f.playlistIDs, pl.ID)
	return "job-playlist-1"
}

type testEnv struct {
	server  *httptest.Server
	db      *sqlx.DB
	trigger *fakeTrigger
}

func setup(t *testing.T, openRegistration bool) *testEnv {
	t.Helper()

	database, err := db.Open("sqlite", filepath.Join(t.TempDir(), "api-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Downloads: config.Downloads{Dir: t.TempDir()},
		Worker: config.Worker{
			MaxConcurrent:        1,
			MaxAttempts:          3,
			DefaultCheckInterval: 6 * time.Hour,
			PollInterval:         time.Second,
		},
		Auth: config.Auth{
			OpenRegistration: openRegistration,
			SessionSecret:    "test-secret-value",
			SessionTTL:       time.Hour,
		},
	}

	trigger := &fakeTrigger{}
	sessions := auth.NewSessions(cfg.Auth.SessionSecret, cfg.Auth.SessionTTL)
	srv := NewServer(database, cfg,
		slog.New(slog.NewTextHandler(io.Discard, nil)), sessions, trigger)

	ts := httptest.NewServer(srv.NewRouter())
	t.Cleanup(ts.Close)
	return &testEnv{server: ts, db: database, trigger: trigger}
}

func (e *testEnv) client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func (e *testEnv) req(t *testing.T, c *http.Client, method, path string,
	body any) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, e.server.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return out
}

func (e *testEnv) register(t *testing.T, c *http.Client, user, pass string) map[string]any {
	t.Helper()
	res, data := e.req(t, c, "POST", "/api/auth/register",
		map[string]string{"username": user, "password": pass})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register %s: %d %s", user, res.StatusCode, data)
	}
	return decode(t, data)
}

func TestAuthFlow(t *testing.T) {
	e := setup(t, false)
	c := e.client(t)

	res, data := e.req(t, c, "GET", "/api/auth/policy", nil)
	if res.StatusCode != 200 {
		t.Fatalf("policy: %d", res.StatusCode)
	}
	policy := decode(t, data)
	if policy["needs_bootstrap"] != true {
		t.Errorf("needs_bootstrap = %v, want true", policy["needs_bootstrap"])
	}

	user := e.register(t, c, "admin", "password123")
	if user["role"] != model.RoleAdmin {
		t.Errorf("first user role = %v, want admin", user["role"])
	}

	res, data = e.req(t, c, "GET", "/api/auth/me", nil)
	if res.StatusCode != 200 || decode(t, data)["username"] != "admin" {
		t.Fatalf("me: %d %s", res.StatusCode, data)
	}

	// Registration closed once a user exists and open_registration=false.
	c2 := e.client(t)
	res, _ = e.req(t, c2, "POST", "/api/auth/register",
		map[string]string{"username": "intruder", "password": "password123"})
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("second register: %d, want 403", res.StatusCode)
	}

	// Wrong password.
	c3 := e.client(t)
	res, _ = e.req(t, c3, "POST", "/api/auth/login",
		map[string]string{"username": "admin", "password": "wrong"})
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("bad login: %d, want 401", res.StatusCode)
	}

	// Protected route without session.
	c4 := e.client(t)
	res, _ = e.req(t, c4, "GET", "/api/channels", nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous channels: %d, want 401", res.StatusCode)
	}
}

func TestChannelPlaylistAndVideoFlow(t *testing.T) {
	e := setup(t, false)
	c := e.client(t)
	e.register(t, c, "admin", "password123")

	// Create channel.
	res, data := e.req(t, c, "POST", "/api/channels", map[string]any{
		"name": "Test Channel",
		"url":  "https://www.youtube.com/@test/videos",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create channel: %d %s", res.StatusCode, data)
	}
	ch := decode(t, data)
	chID := ch["id"].(string)

	// List channels with counts.
	res, data = e.req(t, c, "GET", "/api/channels", nil)
	if res.StatusCode != 200 {
		t.Fatalf("list channels: %d", res.StatusCode)
	}
	var channels []map[string]any
	json.Unmarshal(data, &channels)
	if len(channels) != 1 {
		t.Fatalf("channels = %d, want 1", len(channels))
	}

	// Create playlist under the channel.
	res, data = e.req(t, c, "POST", "/api/channels/"+chID+"/playlists", map[string]any{
		"name": "Documentaries",
		"url":  "https://www.youtube.com/playlist?list=PL1",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create playlist: %d %s", res.StatusCode, data)
	}
	pl := decode(t, data)
	plID := pl["id"].(string)

	res, data = e.req(t, c, "GET", "/api/channels/"+chID+"/playlists", nil)
	var pls []map[string]any
	json.Unmarshal(data, &pls)
	if len(pls) != 1 || pls[0]["name"] != "Documentaries" {
		t.Fatalf("playlists = %s", data)
	}

	// Trigger downloads.
	res, data = e.req(t, c, "POST", "/api/channels/"+chID+"/download",
		map[string]string{"date_after": "2026-01-01"})
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("channel download: %d %s", res.StatusCode, data)
	}
	if decode(t, data)["job_id"] != "job-channel-1" {
		t.Errorf("job_id = %v", decode(t, data)["job_id"])
	}
	e.trigger.mu.Lock()
	if len(e.trigger.channelCalls) != 1 ||
		e.trigger.dateAfters[0] != "2026-01-01" {
		t.Errorf("trigger calls = %+v", e.trigger)
	}
	e.trigger.mu.Unlock()

	res, _ = e.req(t, c, "POST", "/api/playlists/"+plID+"/download", map[string]any{})
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("playlist download: %d", res.StatusCode)
	}
	e.trigger.mu.Lock()
	if len(e.trigger.playlistIDs) != 1 || e.trigger.playlistIDs[0] != plID {
		t.Errorf("playlist triggers = %v", e.trigger.playlistIDs)
	}
	e.trigger.mu.Unlock()

	// Bad date rejected.
	res, _ = e.req(t, c, "POST", "/api/channels/"+chID+"/download",
		map[string]string{"date_after": "not-a-date"})
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("bad date: %d, want 400", res.StatusCode)
	}

	// Seed videos directly and exercise listing/retry/delete.
	vid := insertVideo(t, e.db, chID, "v1", "Done Video", model.StatusDone)
	failed := insertVideo(t, e.db, chID, "v2", "Failed Video", model.StatusFailed)

	res, data = e.req(t, c, "GET", "/api/videos", nil)
	if res.StatusCode != 200 {
		t.Fatalf("list videos: %d", res.StatusCode)
	}
	vlist := decode(t, data)
	if vlist["total"].(float64) != 2 {
		t.Errorf("total = %v, want 2", vlist["total"])
	}

	res, data = e.req(t, c, "GET", "/api/videos?status=failed", nil)
	vlist = decode(t, data)
	if vlist["total"].(float64) != 1 {
		t.Errorf("filtered total = %v, want 1", vlist["total"])
	}

	// Retry on a done video conflicts; retry on the failed one queues it.
	res, _ = e.req(t, c, "POST", "/api/videos/"+vid.ID+"/retry", nil)
	if res.StatusCode != http.StatusConflict {
		t.Errorf("retry done video: %d, want 409", res.StatusCode)
	}
	res, data = e.req(t, c, "POST", "/api/videos/"+failed.ID+"/retry", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("retry failed video: %d %s", res.StatusCode, data)
	}
	if decode(t, data)["status"] != model.StatusQueued {
		t.Errorf("retry status = %v, want queued", decode(t, data)["status"])
	}

	// Delete the failed video's row.
	res, _ = e.req(t, c, "DELETE", "/api/videos/"+failed.ID, nil)
	if res.StatusCode != http.StatusNoContent {
		t.Errorf("delete video: %d, want 204", res.StatusCode)
	}

	// Stats and jobs respond.
	res, data = e.req(t, c, "GET", "/api/stats", nil)
	if res.StatusCode != 200 {
		t.Fatalf("stats: %d %s", res.StatusCode, data)
	}
	res, data = e.req(t, c, "GET", "/api/jobs", nil)
	if res.StatusCode != 200 {
		t.Fatalf("jobs: %d", res.StatusCode)
	}
}

func insertVideo(t *testing.T, database *sqlx.DB, channelID, ytID, title,
	status string) model.Video {
	t.Helper()
	v := model.Video{
		ID: db.NewID(), ChannelID: channelID, YtID: ytID, Title: title,
		Position: 1, Status: status,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if _, err := database.NamedExec(
		`INSERT INTO videos (id, channel_id, playlist_id, yt_id, title, position,
		 status, error, created_at)
		 VALUES (:id, :channel_id, :playlist_id, :yt_id, :title, :position,
		 :status, 'synthetic error', :created_at)`, v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOwnershipEnforced(t *testing.T) {
	e := setup(t, true)

	c1 := e.client(t)
	e.register(t, c1, "alice", "password123")
	c2 := e.client(t)
	e.register(t, c2, "bob", "password123")

	res, data := e.req(t, c1, "POST", "/api/channels", map[string]any{
		"name": "Alice Channel", "url": "https://www.youtube.com/@alice",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", res.StatusCode, data)
	}
	chID := decode(t, data)["id"].(string)

	// Bob sees no channels.
	res, data = e.req(t, c2, "GET", "/api/channels", nil)
	var bobChannels []map[string]any
	json.Unmarshal(data, &bobChannels)
	if len(bobChannels) != 0 {
		t.Errorf("bob sees %d channels, want 0", len(bobChannels))
	}

	// Bob cannot delete or trigger Alice's channel.
	res, _ = e.req(t, c2, "DELETE", "/api/channels/"+chID, nil)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("bob delete: %d, want 403", res.StatusCode)
	}
	res, _ = e.req(t, c2, "POST", "/api/channels/"+chID+"/download", nil)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("bob trigger: %d, want 403", res.StatusCode)
	}

	// Bob cannot see or delete Alice's videos.
	v := insertVideo(t, e.db, chID, "alicevid", "Alice Video", model.StatusDone)
	res, data = e.req(t, c2, "GET", "/api/videos", nil)
	vlist := decode(t, data)
	if vlist["total"].(float64) != 0 {
		t.Errorf("bob sees %v videos, want 0", vlist["total"])
	}
	res, _ = e.req(t, c2, "DELETE", "/api/videos/"+v.ID, nil)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("bob delete video: %d, want 403", res.StatusCode)
	}
}
