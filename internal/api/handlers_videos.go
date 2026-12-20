package api

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/model"
	"github.com/psyonixmonroe/tubarr/internal/ytdlp"
)

const videoSelectCols = `v.id, v.channel_id, v.playlist_id, v.yt_id, v.title,
	v.position, v.priority, v.file_path, v.status, v.progress, v.attempts,
	v.error, v.published_at, v.downloaded_at, v.created_at,
	c.name AS channel_name, COALESCE(p.name, '') AS playlist_name`

const videoSelectFrom = ` FROM videos v
	JOIN channels c ON c.id = v.channel_id
	LEFT JOIN playlists p ON p.id = v.playlist_id`

// listVideos supports filtering by channel, playlist, status, and title
// search, with limit/offset pagination.
func (s *Server) listVideos(c *gin.Context) {
	user := auth.CurrentUser(c)
	q := c.Query("channel_id")
	pl := c.Query("playlist_id")
	status := c.Query("status")
	search := c.Query("q")

	where := []string{"1 = 1"}
	args := []any{}
	if user.Role != model.RoleAdmin {
		where = append(where, "c.owner_id = ?")
		args = append(args, user.ID)
	}
	if q != "" {
		where = append(where, "v.channel_id = ?")
		args = append(args, q)
	}
	if pl != "" {
		where = append(where, "v.playlist_id = ?")
		args = append(args, pl)
	}
	if status != "" {
		where = append(where, "v.status = ?")
		args = append(args, status)
	}
	if search != "" {
		where = append(where, "v.title LIKE ?")
		args = append(args, "%"+search+"%")
	}
	whereSQL := ""
	for i, w := range where {
		if i > 0 {
			whereSQL += " AND "
		}
		whereSQL += w
	}

	limit := 50
	if n, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && n > 0 {
		limit = n
	}
	if limit > 200 {
		limit = 200
	}
	offset := 0
	if n, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && n > 0 {
		offset = n
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM videos v JOIN channels c ON c.id = v.channel_id WHERE " + whereSQL
	if err := s.db.GetContext(c.Request.Context(), &total, countSQL, args...); err != nil {
		s.dbError(c, "count videos", err)
		return
	}

	query := "SELECT " + videoSelectCols + videoSelectFrom +
		" WHERE " + whereSQL
	if c.Query("order") == "queue" {
		// Claim order the worker will use: highest priority first.
		query += " ORDER BY v.priority DESC, v.created_at ASC"
	} else {
		query += " ORDER BY v.created_at DESC"
	}
	query += " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	videos := []model.Video{}
	if err := s.db.SelectContext(c.Request.Context(), &videos, query, args...); err != nil {
		s.dbError(c, "list videos", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":  videos,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// ownedVideo loads :id and enforces ownership through the parent channel.
func (s *Server) ownedVideo(c *gin.Context) (model.Video, bool) {
	var v model.Video
	err := s.db.GetContext(c.Request.Context(), &v,
		"SELECT "+videoSelectCols+videoSelectFrom+" WHERE v.id = ?", c.Param("id"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			errJSON(c, http.StatusNotFound, "video not found")
		} else {
			s.dbError(c, "load video", err)
		}
		return v, false
	}
	user := auth.CurrentUser(c)
	var ownerID string
	if err := s.db.GetContext(c.Request.Context(), &ownerID,
		"SELECT owner_id FROM channels WHERE id = ?", v.ChannelID); err != nil {
		errJSON(c, http.StatusInternalServerError, "ownership check failed")
		return v, false
	}
	if ownerID != user.ID && user.Role != model.RoleAdmin {
		errJSON(c, http.StatusForbidden, "forbidden")
		return v, false
	}
	return v, true
}

func (s *Server) deleteVideo(c *gin.Context) {
	v, ok := s.ownedVideo(c)
	if !ok {
		return
	}
	if v.FilePath != "" {
		if full, inside := ytdlp.JoinUnder(s.cfg.Downloads.Dir, v.FilePath); !inside {
			s.log.Warn("delete file outside downloads dir", "path", v.FilePath)
		} else if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			s.log.Warn("delete file", "path", full, "err", err)
		}
	}
	if _, err := s.db.ExecContext(c.Request.Context(),
		"DELETE FROM videos WHERE id = ?", v.ID); err != nil {
		s.dbError(c, "delete video", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) retryVideo(c *gin.Context) {
	v, ok := s.ownedVideo(c)
	if !ok {
		return
	}
	if v.Status != model.StatusFailed {
		errJSON(c, http.StatusConflict, "only failed videos can be retried")
		return
	}
	if _, err := s.db.ExecContext(c.Request.Context(),
		"UPDATE videos SET status = ?, error = '', error_log = '', progress = 0 WHERE id = ?",
		model.StatusQueued, v.ID); err != nil {
		s.dbError(c, "retry video", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": v.ID, "status": model.StatusQueued})
}

// videoLog returns the short error plus the full stored yt-dlp log for
// one video, backing the failure-log popup.
func (s *Server) videoLog(c *gin.Context) {
	v, ok := s.ownedVideo(c)
	if !ok {
		return
	}
	var rec struct {
		Error    string `db:"error"`
		ErrorLog string `db:"error_log"`
	}
	if err := s.db.GetContext(c.Request.Context(), &rec,
		"SELECT error, error_log FROM videos WHERE id = ?", v.ID); err != nil {
		s.dbError(c, "video log", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id":        v.ID,
		"title":     v.Title,
		"error":     rec.Error,
		"error_log": rec.ErrorLog,
	})
}

func (s *Server) listJobs(c *gin.Context) {
	limit := 50
	if n, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && n > 0 {
		limit = n
	}
	if limit > 200 {
		limit = 200
	}
	jobs := []model.DownloadJob{}
	if err := s.db.SelectContext(c.Request.Context(), &jobs,
		`SELECT id, kind, ref_id, status, progress, detail, started_at,
		 finished_at, error
		 FROM download_jobs ORDER BY started_at DESC, id LIMIT ?`, limit); err != nil {
		s.dbError(c, "list jobs", err)
		return
	}
	c.JSON(http.StatusOK, jobs)
}

func (s *Server) getJob(c *gin.Context) {
	var job model.DownloadJob
	if err := s.db.GetContext(c.Request.Context(), &job,
		`SELECT id, kind, ref_id, status, progress, detail, started_at,
		 finished_at, error
		 FROM download_jobs WHERE id = ?`, c.Param("id")); err != nil {
		errJSON(c, http.StatusNotFound, "job not found")
		return
	}
	logs := []model.JobLog{}
	if err := s.db.SelectContext(c.Request.Context(), &logs,
		"SELECT id, job_id, level, message, ts FROM job_log WHERE job_id = ? ORDER BY ts, id",
		job.ID); err != nil {
		s.dbError(c, "job log", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"job": job, "logs": logs})
}

// statsResponse is the dashboard bento payload.
type statsResponse struct {
	Channels     int                 `json:"channels"`
	Playlists    int                 `json:"playlists"`
	Videos       int                 `json:"videos"`
	Done         int                 `json:"done"`
	Downloading  int                 `json:"downloading"`
	Queued       int                 `json:"queued"`
	Failed       int                 `json:"failed"`
	StorageBytes int64               `json:"storage_bytes"`
	RecentJobs   []model.DownloadJob `json:"recent_jobs"`
	RecentVideos []model.Video       `json:"recent_videos"`
}

// stats backs the dashboard bento tiles.
func (s *Server) stats(c *gin.Context) {
	ctx := c.Request.Context()
	out := statsResponse{}

	if err := s.db.GetContext(ctx, &out.Channels,
		"SELECT COUNT(*) FROM channels"); err != nil {
		s.dbError(c, "stats channels", err)
		return
	}
	if err := s.db.GetContext(ctx, &out.Playlists,
		"SELECT COUNT(*) FROM playlists"); err != nil {
		s.dbError(c, "stats playlists", err)
		return
	}

	rows, err := s.db.QueryContext(ctx,
		"SELECT status, COUNT(*) FROM videos GROUP BY status")
	if err != nil {
		s.dbError(c, "stats videos", err)
		return
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			continue
		}
		out.Videos += n
		switch status {
		case model.StatusDone:
			out.Done = n
		case model.StatusDownloading:
			out.Downloading = n
		case model.StatusQueued:
			out.Queued = n
		case model.StatusFailed:
			out.Failed = n
		}
	}
	_ = rows.Close()

	fileRows, err := s.db.QueryContext(ctx,
		"SELECT file_path FROM videos WHERE status = ? AND file_path != ''",
		model.StatusDone)
	if err == nil {
		for fileRows.Next() {
			var rel string
			if err := fileRows.Scan(&rel); err != nil {
				continue
			}
			if full, inside := ytdlp.JoinUnder(s.cfg.Downloads.Dir, rel); inside {
				if fi, err := os.Stat(full); err == nil {
					out.StorageBytes += fi.Size()
				}
			}
		}
		_ = fileRows.Close()
	}

	if err := s.db.SelectContext(ctx, &out.RecentJobs,
		`SELECT id, kind, ref_id, status, progress, detail, started_at,
		 finished_at, error
		 FROM download_jobs ORDER BY started_at DESC, id LIMIT 5`); err != nil {
		s.log.Error("stats recent jobs", "err", err)
	}
	if err := s.db.SelectContext(ctx, &out.RecentVideos,
		"SELECT "+videoSelectCols+videoSelectFrom+
			" ORDER BY v.created_at DESC LIMIT 5"); err != nil {
		s.log.Error("stats recent videos", "err", err)
	}

	c.JSON(http.StatusOK, out)
}
