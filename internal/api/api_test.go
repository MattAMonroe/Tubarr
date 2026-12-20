package api

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	artworkCalls []model.Channel
}

func (f *fakeTrigger) TriggerChannelArtwork(ch model.Channel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.artworkCalls = append(f.artworkCalls, ch)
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
	// Default earliest-download date is today (UTC).
	if ch["date_after"] != time.Now().UTC().Format("2006-01-02") {
		t.Errorf("date_after = %v, want today", ch["date_after"])
	}
	// Creating a channel kicks off an artwork fetch.
	if len(e.trigger.artworkCalls) != 1 {
		t.Errorf("artwork triggers = %d, want 1", len(e.trigger.artworkCalls))
	}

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

	_, data = e.req(t, c, "GET", "/api/channels/"+chID+"/playlists", nil)
	var pls []map[string]any
	json.Unmarshal(data, &pls)
	if len(pls) != 1 || pls[0]["name"] != "Documentaries" {
		t.Fatalf("playlists = %s", data)
	}

	// Trigger downloads: the channel's stored date_after is used.
	res, data = e.req(t, c, "POST", "/api/channels/"+chID+"/download", nil)
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("channel download: %d %s", res.StatusCode, data)
	}
	if decode(t, data)["job_id"] != "job-channel-1" {
		t.Errorf("job_id = %v", decode(t, data)["job_id"])
	}
	e.trigger.mu.Lock()
	if len(e.trigger.channelCalls) != 1 ||
		e.trigger.dateAfters[0] != ch["date_after"].(string) {
		t.Errorf("trigger calls = %+v, dateAfters = %v",
			e.trigger.channelCalls, e.trigger.dateAfters)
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

	// Bad date on create and update is rejected.
	res, _ = e.req(t, c, "POST", "/api/channels", map[string]any{
		"name": "Bad", "url": "https://x.example/@bad",
		"date_after": "not-a-date",
	})
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("bad date create: %d, want 400", res.StatusCode)
	}
	res, _ = e.req(t, c, "PUT", "/api/channels/"+chID, map[string]any{
		"name":       "Test Channel",
		"url":        "https://www.youtube.com/@test/videos",
		"date_after": "nope",
	})
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("bad date update: %d, want 400", res.StatusCode)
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

	_, data = e.req(t, c, "GET", "/api/videos?status=failed", nil)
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
	res, _ = e.req(t, c, "GET", "/api/jobs", nil)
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

func TestChannelDateAfterSetting(t *testing.T) {
	e := setup(t, false)
	c := e.client(t)
	e.register(t, c, "admin", "password123")

	res, data := e.req(t, c, "POST", "/api/channels", map[string]any{
		"name": "Dated", "url": "https://www.youtube.com/@dated",
		"date_after": "2020-05-04",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", res.StatusCode, data)
	}
	ch := decode(t, data)
	chID := ch["id"].(string)
	if ch["date_after"] != "2020-05-04" {
		t.Fatalf("date_after = %v", ch["date_after"])
	}

	// Single-channel fetch.
	res, data = e.req(t, c, "GET", "/api/channels/"+chID, nil)
	if res.StatusCode != 200 {
		t.Fatalf("get channel: %d", res.StatusCode)
	}
	if decode(t, data)["date_after"] != "2020-05-04" {
		t.Errorf("get date_after = %v", decode(t, data)["date_after"])
	}

	// Update changes the date; empty string clears it.
	res, data = e.req(t, c, "PUT", "/api/channels/"+chID, map[string]any{
		"name": "Dated", "url": "https://www.youtube.com/@dated",
		"date_after": "2021-01-01",
	})
	if res.StatusCode != 200 || decode(t, data)["date_after"] != "2021-01-01" {
		t.Fatalf("update: %d %s", res.StatusCode, data)
	}
	res, data = e.req(t, c, "PUT", "/api/channels/"+chID, map[string]any{
		"name": "Dated", "url": "https://www.youtube.com/@dated",
		"date_after": "",
	})
	if res.StatusCode != 200 || decode(t, data)["date_after"] != "" {
		t.Fatalf("clear: %d %s", res.StatusCode, data)
	}
}

func TestChannelPlaylistsOnlySetting(t *testing.T) {
	e := setup(t, false)
	c := e.client(t)
	e.register(t, c, "admin", "password123")

	// Defaults to off.
	res, data := e.req(t, c, "POST", "/api/channels", map[string]any{
		"name": "PL", "url": "https://www.youtube.com/@pl",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", res.StatusCode, data)
	}
	ch := decode(t, data)
	chID := ch["id"].(string)
	if ch["playlists_only"] != false {
		t.Fatalf("playlists_only = %v, want false", ch["playlists_only"])
	}

	// Turn on via update; the flag survives a fetch.
	res, data = e.req(t, c, "PUT", "/api/channels/"+chID, map[string]any{
		"name": "PL", "url": "https://www.youtube.com/@pl",
		"playlists_only": true,
	})
	if res.StatusCode != 200 || decode(t, data)["playlists_only"] != true {
		t.Fatalf("enable: %d %s", res.StatusCode, data)
	}
	res, data = e.req(t, c, "GET", "/api/channels/"+chID, nil)
	if res.StatusCode != 200 || decode(t, data)["playlists_only"] != true {
		t.Fatalf("get: %d %s", res.StatusCode, data)
	}

	// Turning it off again.
	res, data = e.req(t, c, "PUT", "/api/channels/"+chID, map[string]any{
		"name": "PL", "url": "https://www.youtube.com/@pl",
		"playlists_only": false,
	})
	if res.StatusCode != 200 || decode(t, data)["playlists_only"] != false {
		t.Fatalf("disable: %d %s", res.StatusCode, data)
	}
}

func TestQueueOrdering(t *testing.T) {
	e := setup(t, false)
	c := e.client(t)
	e.register(t, c, "admin", "password123")

	res, data := e.req(t, c, "POST", "/api/channels", map[string]any{
		"name": "Q", "url": "https://www.youtube.com/@q",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", res.StatusCode, data)
	}
	chID := decode(t, data)["id"].(string)

	a := insertVideo(t, e.db, chID, "qa", "A", model.StatusQueued)
	b := insertVideo(t, e.db, chID, "qb", "B", model.StatusQueued)
	d := insertVideo(t, e.db, chID, "qd", "D", model.StatusQueued)
	// Distinct created_at values keep the tie-break deterministic.
	for i, v := range []model.Video{a, b, d} {
		if _, err := e.db.Exec("UPDATE videos SET created_at = ? WHERE id = ?",
			fmt.Sprintf("2026-01-0%dT00:00:00Z", i+1), v.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Default queue order is creation order (oldest first).
	_, data = e.req(t, c, "GET", "/api/videos?status=queued&order=queue", nil)
	vlist := decode(t, data)
	items := vlist["items"].([]any)
	if items[0].(map[string]any)["yt_id"] != "qa" {
		t.Fatalf("queue order = %v, want qa first", items)
	}

	// Reorder: D, A, B.
	res, _ = e.req(t, c, "PUT", "/api/queue",
		map[string]any{"ids": []string{d.ID, a.ID, b.ID}})
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("reorder: %d", res.StatusCode)
	}
	_, data = e.req(t, c, "GET", "/api/videos?status=queued&order=queue", nil)
	vlist = decode(t, data)
	items = vlist["items"].([]any)
	got := []string{}
	for _, it := range items {
		got = append(got, it.(map[string]any)["yt_id"].(string))
	}
	if len(got) != 3 || got[0] != "qd" || got[1] != "qa" || got[2] != "qb" {
		t.Fatalf("reordered = %v, want [qd qa qb]", got)
	}

	// Unknown ids are rejected.
	res, _ = e.req(t, c, "PUT", "/api/queue",
		map[string]any{"ids": []string{a.ID, "nope"}})
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("reorder with bad id: %d, want 400", res.StatusCode)
	}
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
	_, data = e.req(t, c2, "GET", "/api/channels", nil)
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
	_, data = e.req(t, c2, "GET", "/api/videos", nil)
	vlist := decode(t, data)
	if vlist["total"].(float64) != 0 {
		t.Errorf("bob sees %v videos, want 0", vlist["total"])
	}
	res, _ = e.req(t, c2, "DELETE", "/api/videos/"+v.ID, nil)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("bob delete video: %d, want 403", res.StatusCode)
	}
}
