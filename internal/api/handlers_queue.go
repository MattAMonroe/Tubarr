package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/model"
)

// setQueueOrder rewrites queue priorities from a client-provided order.
// The first ID gets the highest priority; reordered items always rank
// above newly tracked videos (priority 0), which sort last.
func (s *Server) setQueueOrder(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		errJSON(c, http.StatusBadRequest, "ids is required")
		return
	}
	if len(req.IDs) > 500 {
		errJSON(c, http.StatusBadRequest, "too many ids")
		return
	}
	user := auth.CurrentUser(c)

	tx, err := s.db.BeginTxx(c.Request.Context(), nil)
	if err != nil {
		s.dbError(c, "queue order", err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	n := len(req.IDs)
	for i, id := range req.IDs {
		// Ownership and queued-status enforced by the WHERE clause; a
		// non-matching row means the whole request is rejected.
		query := `UPDATE videos SET priority = ?
		 WHERE id = ? AND status = ?`
		args := []any{n - i, id, model.StatusQueued}
		if user.Role != model.RoleAdmin {
			query += ` AND channel_id IN
			 (SELECT id FROM channels WHERE owner_id = ?)`
			args = append(args, user.ID)
		}
		res, err := tx.ExecContext(c.Request.Context(), query, args...)
		if err != nil {
			s.dbError(c, "queue order", err)
			return
		}
		if rows, _ := res.RowsAffected(); rows != 1 {
			errJSON(c, http.StatusBadRequest,
				fmt.Sprintf("id %s is not a queued video you own", id))
			return
		}
	}
	if err := tx.Commit(); err != nil {
		s.dbError(c, "queue order", err)
		return
	}
	c.Status(http.StatusNoContent)
}
