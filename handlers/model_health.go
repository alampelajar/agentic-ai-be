package handlers

import (
	"os"

	"strconv"
	"strings"
	"time"

	"agentic-ai-backend/config"
	"agentic-ai-backend/models"
	"agentic-ai-backend/services"
)

// ============================================================
// SETTINGS
// ============================================================

func envInt(name string, fallback int) int {
	if value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && value > 0 {
		return value
	}
	return fallback
}

// systemModelDailyLimit is how many calls to the system's shared models one person may
// make a day (COMBO_SYSTEM_DAILY_LIMIT keeps its old name).
func systemModelDailyLimit() int { return envInt("COMBO_SYSTEM_DAILY_LIMIT", 300) }

// modelHealth rests a model that keeps failing, in memory (see services.ModelHealth).
var modelHealth = services.NewModelHealth()

// systemCallsToday counts the person's calls to system models since midnight.

func systemCallsToday(userID uint) int64 {
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var count int64
	config.DB.Model(&models.AIModelCallLog{}).
		Where("user_id = ? AND is_system = ? AND created_at >= ?", userID, true, startOfDay).
		Count(&count)
	return count
}
