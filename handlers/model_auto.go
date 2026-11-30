package handlers

import (
	"time"

	"agentic-ai-backend/config"
	"agentic-ai-backend/models"
)

// recentFailRates is the share of failed calls per model since `window` ago. A model needs a few
// calls before its rate counts; system models count every user's calls, a person's own only theirs.
func recentFailRates(userID uint, window time.Duration) map[uint]float64 {
	var rows []struct {
		AIModelID uint
		Total     int
		Failed    int
	}
	config.DB.Model(&models.AIModelCallLog{}).
		Select("ai_model_id, COUNT(*) AS total, SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failed").
		Where("created_at > ? AND (is_system = ? OR user_id = ?)", time.Now().Add(-window), true, userID).
		Group("ai_model_id").Scan(&rows)
	rates := map[uint]float64{}
	for _, row := range rows {
		if row.Total >= 3 {
			rates[row.AIModelID] = float64(row.Failed) / float64(row.Total)
		}
	}
	return rates
}
