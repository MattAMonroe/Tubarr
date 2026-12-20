package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
)

type channelRequest struct {
	Name                 string `json:"name" binding:"required"`
	URL                  string `json:"url" binding:"required"`
	CheckIntervalSeconds int    `json:"check_interval_seconds"`
	MaxHeight            int    `json:"max_height"`
	Format               string `json:"format"`
	Subtitles            bool   `json:"subtitles"`
	// DateAfter, when set, is the earliest publication date to queue
	// (YYYY-MM-DD). On create it defaults to today; empty means no limit.
	DateAfter string `json:"date_after"`
	// PlaylistsOnly skips the channel's uploads feed entirely; only
	// registered playlists are synced and downloaded.
	PlaylistsOnly bool `json:"playlists_only"`
}

type playlistRequest struct {
	Name                 string `json:"name" binding:"required"`
	URL                  string `json:"url" binding:"required"`
	CheckIntervalSeconds int    `json:"check_interval_seconds"`
	MaxHeight            int    `json:"max_height"`
	Format               string `json:"format"`
	Subtitles            bool   `json:"subtitles"`
}

type channelDTO struct {
	model.Channel
	PlaylistCount int `json:"playlist_count"`
	VideoCount    int `json:"video_count"`
	DoneCount     int `json:"done_count"`
}

type playlistDTO struct {
	model.Playlist
	VideoCount int `json:"video_count"`
	DoneCount  int `json:"done_count"`
}

// maxCheckIntervalSeconds clamps per-item check intervals (30 days) so a
// hostile value cannot overflow time.Duration arithmetic in the worker.
const maxCheckIntervalSeconds = 30 * 24 * 60 * 60

func clampInterval(req, fallback int) int {
	if req <= 0 {
		req = fallback
	}
	if req > maxCheckIntervalSeconds {
		return maxCheckIntervalSeconds
	}
	return req
}

// getChannel returns a single channel with counts; backs the channel
// detail page.
func (s *Server) getChannel(c *gin.Context) {
	user := auth.CurrentUser(c)
	query := "SELECT * FROM channels WHERE id = ?"
	args := []any{c.Param("id")}
	if user.Role != model.RoleAdmin {
		query += " AND owner_id = ?"
		args = append(args, user.ID)
	}
	var ch model.Channel
	if err := s.db.GetContext(c.Request.Context(), &ch, query, args...); err != nil {
		errJSON(c, http.StatusNotFound, "channel not found")
		return
	}
	playlistCounts := countBy(c, s, "playlists", "channel_id")
	stats := s.videoStats(c)
	c.JSON(http.StatusOK, channelDTO{
		Channel:       ch,
		PlaylistCount: playlistCounts[ch.ID],
		VideoCount:    stats.byChannel[ch.ID],
		DoneCount:     stats.doneByChannel[ch.ID],
	})
}

func (s *Server) listChannels(c *gin.Context) {
	user := auth.CurrentUser(c)
	query := "SELECT * FROM channels"
	args := []any{}
	if user.Role != model.RoleAdmin {
		query += " WHERE owner_id = ?"
		args = append(args, user.ID)
	}
	// lower() instead of COLLATE NOCASE: portable across SQLite and
	// Postgres.
	query += " ORDER BY lower(name)"

	var channels []model.Channel
	if err := s.db.SelectContext(c.Request.Context(), &channels, query, args...); err != nil {
		s.dbError(c, "list channels", err)
		return
	}

	playlistCounts := countBy(c, s, "playlists", "channel_id")
	stats := s.videoStats(c)

	out := make([]channelDTO, 0, len(channels))
	for _, ch := range channels {
		out = append(out, channelDTO{
			Channel:       ch,
			PlaylistCount: playlistCounts[ch.ID],
			VideoCount:    stats.byChannel[ch.ID],
			DoneCount:     stats.doneByChannel[ch.ID],
		})
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) createChannel(c *gin.Context) {
	var req channelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "name and url are required")
		return
	}
	if !validURL(req.URL) {
		errJSON(c, http.StatusBadRequest, "url must start with http")
		return
	}
	dateAfter := strings.TrimSpace(req.DateAfter)
	if dateAfter == "" {
		// Default: only queue videos published from now on, so adding a
		// channel does not immediately download its whole history.
		dateAfter = time.Now().UTC().Format("2006-01-02")
	} else if !validDate(dateAfter) {
		errJSON(c, http.StatusBadRequest, "date_after must be YYYY-MM-DD")
		return
	}
	interval := clampInterval(req.CheckIntervalSeconds,
		int(s.cfg.Worker.DefaultCheckInterval.Seconds()))
	user := auth.CurrentUser(c)

	ch := model.Channel{
		ID:                   db.NewID(),
		Name:                 strings.TrimSpace(req.Name),
		URL:                  strings.TrimSpace(req.URL),
		OwnerID:              user.ID,
		CheckIntervalSeconds: interval,
		MaxHeight:            req.MaxHeight,
		Format:               strings.TrimSpace(req.Format),
		Subtitles:            req.Subtitles,
		DateAfter:            dateAfter,
		PlaylistsOnly:        req.PlaylistsOnly,
		CreatedAt:            nowUTC(),
	}
	_, err := s.db.NamedExecContext(c.Request.Context(),
		`INSERT INTO channels
		 (id, name, url, owner_id, check_interval_seconds, max_height,
		  format, subtitles, date_after, playlists_only, created_at)
		 VALUES (:id, :name, :url, :owner_id, :check_interval_seconds,
		  :max_height, :format, :subtitles, :date_after, :playlists_only,
		  :created_at)`, ch)
	if err != nil {
		s.dbError(c, "create channel", err)
		return
	}
	// Fetch avatar/banner artwork in the background, ahead of the
	// channel's first scheduled check.
	s.triggers.TriggerChannelArtwork(ch)
	c.JSON(http.StatusCreated, ch)
}

func (s *Server) updateChannel(c *gin.Context) {
	ch, ok := s.ownedChannel(c)
	if !ok {
		return
	}
	var req channelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "name and url are required")
		return
	}
	if !validURL(req.URL) {
		errJSON(c, http.StatusBadRequest, "url must start with http")
		return
	}
	dateAfter := strings.TrimSpace(req.DateAfter)
	if dateAfter != "" && !validDate(dateAfter) {
		errJSON(c, http.StatusBadRequest, "date_after must be YYYY-MM-DD")
		return
	}
	interval := clampInterval(req.CheckIntervalSeconds, ch.CheckIntervalSeconds)
	_, err := s.db.ExecContext(c.Request.Context(),
		`UPDATE channels SET name = ?, url = ?, check_interval_seconds = ?,
		 max_height = ?, format = ?, subtitles = ?, date_after = ?,
		 playlists_only = ?
		 WHERE id = ?`,
		strings.TrimSpace(req.Name), strings.TrimSpace(req.URL), interval,
		req.MaxHeight, strings.TrimSpace(req.Format), req.Subtitles,
		dateAfter, req.PlaylistsOnly, ch.ID)
	if err != nil {
		s.dbError(c, "update channel", err)
		return
	}
	ch.Name = strings.TrimSpace(req.Name)
	ch.URL = strings.TrimSpace(req.URL)
	ch.CheckIntervalSeconds = interval
	ch.MaxHeight = req.MaxHeight
	ch.Format = strings.TrimSpace(req.Format)
	ch.Subtitles = req.Subtitles
	ch.DateAfter = dateAfter
	ch.PlaylistsOnly = req.PlaylistsOnly
	c.JSON(http.StatusOK, ch)
}

func (s *Server) deleteChannel(c *gin.Context) {
	ch, ok := s.ownedChannel(c)
	if !ok {
		return
	}
	// Cascades remove playlists and video rows; files on disk are kept.
	if _, err := s.db.ExecContext(c.Request.Context(),
		"DELETE FROM channels WHERE id = ?", ch.ID); err != nil {
		s.dbError(c, "delete channel", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// downloadChannel starts a channel sync using the channel's stored
// earliest-download date setting.
func (s *Server) downloadChannel(c *gin.Context) {
	ch, ok := s.ownedChannel(c)
	if !ok {
		return
	}
	jobID := s.triggers.TriggerChannelDownload(ch, ch.DateAfter)
	c.JSON(http.StatusAccepted, gin.H{"job_id": jobID})
}

func (s *Server) listPlaylists(c *gin.Context) {
	if _, ok := s.ownedChannel(c); !ok {
		return
	}
	var playlists []model.Playlist
	if err := s.db.SelectContext(c.Request.Context(), &playlists,
		"SELECT * FROM playlists WHERE channel_id = ? ORDER BY name",
		c.Param("id")); err != nil {
		s.dbError(c, "list playlists", err)
		return
	}
	stats := s.videoStats(c)
	out := make([]playlistDTO, 0, len(playlists))
	for _, pl := range playlists {
		out = append(out, playlistDTO{
			Playlist:   pl,
			VideoCount: stats.byPlaylist[pl.ID],
			DoneCount:  stats.doneByPlaylist[pl.ID],
		})
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) createPlaylist(c *gin.Context) {
	ch, ok := s.ownedChannel(c)
	if !ok {
		return
	}
	var req playlistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "name and url are required")
		return
	}
	if !validURL(req.URL) {
		errJSON(c, http.StatusBadRequest, "url must start with http")
		return
	}
	interval := clampInterval(req.CheckIntervalSeconds,
		int(s.cfg.Worker.DefaultCheckInterval.Seconds()))
	user := auth.CurrentUser(c)

	pl := model.Playlist{
		ID:                   db.NewID(),
		ChannelID:            ch.ID,
		Name:                 strings.TrimSpace(req.Name),
		URL:                  strings.TrimSpace(req.URL),
		OwnerID:              user.ID,
		CheckIntervalSeconds: interval,
		MaxHeight:            req.MaxHeight,
		Format:               strings.TrimSpace(req.Format),
		Subtitles:            req.Subtitles,
		CreatedAt:            nowUTC(),
	}
	_, err := s.db.NamedExecContext(c.Request.Context(),
		`INSERT INTO playlists
		 (id, channel_id, name, url, owner_id, check_interval_seconds,
		  max_height, format, subtitles, created_at)
		 VALUES (:id, :channel_id, :name, :url, :owner_id,
		  :check_interval_seconds, :max_height, :format, :subtitles,
		  :created_at)`, pl)
	if err != nil {
		s.dbError(c, "create playlist", err)
		return
	}
	c.JSON(http.StatusCreated, pl)
}

func (s *Server) updatePlaylist(c *gin.Context) {
	pl, ok := s.ownedPlaylist(c)
	if !ok {
		return
	}
	var req playlistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "name and url are required")
		return
	}
	if !validURL(req.URL) {
		errJSON(c, http.StatusBadRequest, "url must start with http")
		return
	}
	interval := clampInterval(req.CheckIntervalSeconds, pl.CheckIntervalSeconds)
	_, err := s.db.ExecContext(c.Request.Context(),
		`UPDATE playlists SET name = ?, url = ?, check_interval_seconds = ?,
		 max_height = ?, format = ?, subtitles = ? WHERE id = ?`,
		strings.TrimSpace(req.Name), strings.TrimSpace(req.URL), interval,
		req.MaxHeight, strings.TrimSpace(req.Format), req.Subtitles, pl.ID)
	if err != nil {
		s.dbError(c, "update playlist", err)
		return
	}
	pl.Name = strings.TrimSpace(req.Name)
	pl.URL = strings.TrimSpace(req.URL)
	pl.CheckIntervalSeconds = interval
	pl.MaxHeight = req.MaxHeight
	pl.Format = strings.TrimSpace(req.Format)
	pl.Subtitles = req.Subtitles
	c.JSON(http.StatusOK, pl)
}

func (s *Server) deletePlaylist(c *gin.Context) {
	pl, ok := s.ownedPlaylist(c)
	if !ok {
		return
	}
	if _, err := s.db.ExecContext(c.Request.Context(),
		"DELETE FROM playlists WHERE id = ?", pl.ID); err != nil {
		s.dbError(c, "delete playlist", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) downloadPlaylist(c *gin.Context) {
	pl, ok := s.ownedPlaylist(c)
	if !ok {
		return
	}
	jobID := s.triggers.TriggerPlaylistDownload(pl)
	c.JSON(http.StatusAccepted, gin.H{"job_id": jobID})
}

// countBy returns rows-per-<column> counts for a table.
func countBy(c *gin.Context, s *Server, table, column string) map[string]int {
	rows, err := s.db.QueryContext(c.Request.Context(),
		"SELECT "+column+", COUNT(*) FROM "+table+" GROUP BY "+column)
	if err != nil {
		s.log.Error("count by", "table", table, "err", err)
		return map[string]int{}
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err == nil {
			out[key] = n
		}
	}
	return out
}

// videoStats aggregates video counts per channel and playlist, overall
// and for completed downloads.
type videoStats struct {
	byChannel      map[string]int
	byPlaylist     map[string]int
	doneByChannel  map[string]int
	doneByPlaylist map[string]int
}

func (s *Server) videoStats(c *gin.Context) videoStats {
	st := videoStats{
		byChannel:      map[string]int{},
		byPlaylist:     map[string]int{},
		doneByChannel:  map[string]int{},
		doneByPlaylist: map[string]int{},
	}
	rows, err := s.db.QueryContext(c.Request.Context(),
		`SELECT channel_id, COALESCE(playlist_id, ''), status, COUNT(*)
		 FROM videos GROUP BY channel_id, playlist_id, status`)
	if err != nil {
		s.log.Error("video stats", "err", err)
		return st
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var channelID, playlistID, status string
		var n int
		if err := rows.Scan(&channelID, &playlistID, &status, &n); err != nil {
			continue
		}
		st.byChannel[channelID] += n
		if playlistID != "" {
			st.byPlaylist[playlistID] += n
		}
		if status == model.StatusDone {
			st.doneByChannel[channelID] += n
			if playlistID != "" {
				st.doneByPlaylist[playlistID] += n
			}
		}
	}
	return st
}

func (s *Server) dbError(c *gin.Context, op string, err error) {
	s.log.Error(op, "err", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": op + " failed"})
}

func validURL(raw string) bool {
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

func validDate(raw string) bool {
	if len(raw) != 10 || raw[4] != '-' || raw[7] != '-' {
		return false
	}
	_, err := time.Parse("2006-01-02", raw)
	return err == nil
}
