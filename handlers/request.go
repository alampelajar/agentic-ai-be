package handlers

import (
	"github.com/gin-gonic/gin"
)

// getCurrentUserID is the signed-in user's id, set by the auth middleware.
func getCurrentUserID(c *gin.Context) (uint, bool) {
	value, exists := c.Get("user_id")
	if !exists {
		return 0, false
	}

	switch id := value.(type) {
	case uint:
		if id == 0 {
			return 0, false
		}
		return id, true

	case int:
		if id <= 0 {
			return 0, false
		}
		return uint(id), true

	case int64:
		if id <= 0 {
			return 0, false
		}
		return uint(id), true

	case float64:
		if id <= 0 {
			return 0, false
		}
		return uint(id), true
	}

	return 0, false
}
