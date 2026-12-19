package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"github.com/psyonixmonroe/tubarr/internal/model"
)

const contextUserKey = "auth.user"

// RequireAuth rejects requests without a valid session and loads the user
// into the gin context.
func RequireAuth(sessions *Sessions, db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := sessions.Read(c.Request)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized,
				gin.H{"error": "unauthorized"})
			return
		}
		var user model.User
		if err := db.GetContext(c.Request.Context(), &user,
			"SELECT id, username, password_hash, role, created_at FROM users WHERE id = ?",
			userID); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized,
				gin.H{"error": "unauthorized"})
			return
		}
		c.Set(contextUserKey, user)
		c.Next()
	}
}

// CurrentUser returns the user stored by RequireAuth.
func CurrentUser(c *gin.Context) model.User {
	if v, ok := c.Get(contextUserKey); ok {
		return v.(model.User)
	}
	return model.User{}
}
