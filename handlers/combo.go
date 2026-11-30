package handlers

import (
	"os"

	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"agentic-ai-backend/config"
	"agentic-ai-backend/models"
	"agentic-ai-backend/services"
)

// ============================================================
// SETTINGS
// ============================================================

const comboProviderType = "combo"

func envInt(name string, fallback int) int {
	if value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && value > 0 {
		return value
	}
	return fallback
}

func comboSystemDaily() int { return envInt("COMBO_SYSTEM_DAILY_LIMIT", 300) }

// The state a combo needs between requests lives in memory (see services.ComboHealth).
var (
	comboHealth     = services.NewComboHealth()
	comboRoundRobin = services.NewRoundRobin()
	comboSticky     = services.NewStickyChoices()
)

func isComboModel(model models.AIModel) bool {
	return strings.EqualFold(strings.TrimSpace(model.Provider.Type), comboProviderType)
}

// ============================================================
// RUNNING A COMBO
// ============================================================

func systemCallsToday(userID uint) int64 {
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var count int64
	config.DB.Model(&models.AIModelCallLog{}).
		Where("user_id = ? AND is_system = ? AND created_at >= ?", userID, true, startOfDay).
		Count(&count)
	return count
}

// ============================================================
// REQUESTS AND RESPONSES
// ============================================================

// ============================================================
// HANDLERS
// ============================================================

// removeModelFromCombos keeps combos honest when a model is deleted: it leaves them,
// and a combo left with no member is switched off.
func removeModelFromCombos(tx *gorm.DB, aiModelID uint) {
	var memberships []models.AIModelComboMember
	tx.Where("ai_model_id = ?", aiModelID).Find(&memberships)
	if len(memberships) == 0 {
		return
	}
	tx.Where("ai_model_id = ?", aiModelID).Delete(&models.AIModelComboMember{})
	for _, membership := range memberships {
		var left int64
		tx.Model(&models.AIModelComboMember{}).Where("combo_id = ?", membership.ComboID).Count(&left)
		if left == 0 {
			var combo models.AIModelCombo
			if tx.First(&combo, membership.ComboID).Error == nil {
				tx.Model(&models.AIModelCombo{}).Where("id = ?", combo.ID).Update("is_active", false)
				tx.Model(&models.AIModel{}).Where("id = ?", combo.AIModelID).Update("is_active", false)
			}
		}
	}
}
