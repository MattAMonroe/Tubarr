// Package api implements the gin REST API and wires the embedded web UI.
package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/config"
	"github.com/psyonixmonroe/tubarr/internal/model"
	"github.com/psyonixmonroe/tubarr/internal/web"
)

// DownloadTrigger decouples handlers from the worker implementation.
type DownloadTrigger interface {
	TriggerChannelDownload(channel model.Channel, dateAfter string) string
	TriggerPlaylistDownload(pl model.Playlist) string
	TriggerChannelArtwork(channel model.Channel)
}

type Server struct {
	db       *sqlx.DB
	cfg      *config.Config
	log      *slog.Logger
	sessions *auth.Sessions
	triggers DownloadTrigger
}

func NewServer(database *sqlx.DB, cfg *config.Config, log *slog.Logger,
	sessions *auth.Sessions, triggers DownloadTrigger) *Server {
	return &Server{
		db:       database,
		cfg:      cfg,
		log:      log,
		sessions: sessions,
		triggers: triggers,
	}
}

// NewRouter builds the gin engine: JSON API under /api, embedded SPA
// everywhere else.
func (s *Server) NewRouter() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), s.requestLogger())

	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api")
	api.GET("/auth/policy", s.authPolicy)
	api.POST("/auth/register", s.register)
	api.POST("/auth/login", s.login)

	protected := api.Group("", auth.RequireAuth(s.sessions, s.db))
	protected.POST("/auth/logout", s.logout)
	protected.GET("/auth/me", s.me)
	protected.GET("/stats", s.stats)

	protected.GET("/channels", s.listChannels)
	protected.POST("/channels", s.createChannel)
	protected.GET("/channels/:id", s.getChannel)
	protected.PUT("/channels/:id", s.updateChannel)
	protected.DELETE("/channels/:id", s.deleteChannel)
	protected.POST("/channels/:id/download", s.downloadChannel)
	protected.GET("/channels/:id/playlists", s.listPlaylists)
	protected.POST("/channels/:id/playlists", s.createPlaylist)
	protected.PUT("/playlists/:id", s.updatePlaylist)
	protected.DELETE("/playlists/:id", s.deletePlaylist)
	protected.POST("/playlists/:id/download", s.downloadPlaylist)

	protected.GET("/videos", s.listVideos)
	protected.GET("/videos/:id/log", s.videoLog)
	protected.DELETE("/videos/:id", s.deleteVideo)
	protected.POST("/videos/:id/retry", s.retryVideo)
	protected.PUT("/queue", s.setQueueOrder)

	protected.GET("/jobs", s.listJobs)
	protected.GET("/jobs/:id", s.getJob)

	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})

	return r
}

// Handler returns the top-level HTTP handler: API routes are served by
// gin, everything else by the embedded SPA. The SPA is served outside
// gin because gin presets a 404 status on NoRoute, which would leak
// into the index.html fallback response.
func (s *Server) Handler() http.Handler {
	router := s.NewRouter()
	webHandler := web.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isAPI := r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
		if !isAPI && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			webHandler.ServeHTTP(w, r)
			return
		}
		router.ServeHTTP(w, r)
	})
}

func (s *Server) requestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		s.log.Info("http",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
	}
}

// ownedChannel loads the :id channel and enforces ownership. Admins pass.
func (s *Server) ownedChannel(c *gin.Context) (model.Channel, bool) {
	var ch model.Channel
	err := s.db.GetContext(c.Request.Context(), &ch,
		"SELECT * FROM channels WHERE id = ?", c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		return ch, false
	}
	user := auth.CurrentUser(c)
	if ch.OwnerID != user.ID && user.Role != model.RoleAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return ch, false
	}
	return ch, true
}

// ownedPlaylist loads the :id playlist and enforces ownership.
func (s *Server) ownedPlaylist(c *gin.Context) (model.Playlist, bool) {
	var pl model.Playlist
	err := s.db.GetContext(c.Request.Context(), &pl,
		"SELECT * FROM playlists WHERE id = ?", c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "playlist not found"})
		return pl, false
	}
	user := auth.CurrentUser(c)
	if pl.OwnerID != user.ID && user.Role != model.RoleAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return pl, false
	}
	return pl, true
}

func errJSON(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"error": msg})
}
