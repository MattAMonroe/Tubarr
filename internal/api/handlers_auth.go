package api

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

type registerRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// authPolicy tells the UI whether to show registration. The first account
// can always be created (bootstrap admin).
func (s *Server) authPolicy(c *gin.Context) {
	var count int
	if err := s.db.GetContext(c.Request.Context(), &count,
		"SELECT COUNT(*) FROM users"); err != nil {
		errJSON(c, http.StatusInternalServerError, "policy lookup failed")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"open_registration": s.cfg.Auth.OpenRegistration || count == 0,
		"needs_bootstrap":   count == 0,
	})
}

func (s *Server) register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "username and password required")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernameRe.MatchString(req.Username) {
		errJSON(c, http.StatusBadRequest,
			"username must be 3-32 chars: letters, digits, dot, dash, underscore")
		return
	}
	if len(req.Password) < 8 {
		errJSON(c, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}

	var count int
	if err := s.db.GetContext(c.Request.Context(), &count,
		"SELECT COUNT(*) FROM users"); err != nil {
		errJSON(c, http.StatusInternalServerError, "registration check failed")
		return
	}
	if count > 0 && !s.cfg.Auth.OpenRegistration {
		errJSON(c, http.StatusForbidden, "registration is disabled")
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "hash failure")
		return
	}

	role := model.RoleUser
	if count == 0 {
		role = model.RoleAdmin // first account bootstraps as admin
	}
	user := model.User{
		ID:           db.NewID(),
		Username:     req.Username,
		PasswordHash: hash,
		Role:         role,
		CreatedAt:    nowUTC(),
	}
	if _, err := s.db.NamedExecContext(c.Request.Context(),
		`INSERT INTO users (id, username, password_hash, role, created_at)
		 VALUES (:id, :username, :password_hash, :role, :created_at)`, user); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") ||
			strings.Contains(err.Error(), "duplicate key") {
			errJSON(c, http.StatusConflict, "username taken")
			return
		}
		errJSON(c, http.StatusInternalServerError, "registration failed")
		return
	}

	if err := s.sessions.Create(c.Writer, user.ID); err != nil {
		errJSON(c, http.StatusInternalServerError, "session failure")
		return
	}
	c.JSON(http.StatusCreated, user)
}

func (s *Server) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, http.StatusBadRequest, "username and password required")
		return
	}
	var user model.User
	err := s.db.GetContext(c.Request.Context(), &user,
		"SELECT * FROM users WHERE username = ?", req.Username)
	if err != nil || !auth.VerifyPassword(user.PasswordHash, req.Password) {
		errJSON(c, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err := s.sessions.Create(c.Writer, user.ID); err != nil {
		errJSON(c, http.StatusInternalServerError, "session failure")
		return
	}
	c.JSON(http.StatusOK, user)
}

func (s *Server) logout(c *gin.Context) {
	s.sessions.Clear(c.Writer)
	c.Status(http.StatusNoContent)
}

func (s *Server) me(c *gin.Context) {
	c.JSON(http.StatusOK, auth.CurrentUser(c))
}
