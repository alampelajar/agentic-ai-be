package handlers

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"agentic-ai-backend/models"
)

var errCannotDeleteLastAdmin = errors.New("cannot delete the last admin account")

// purgeUserAccount removes a user and everything that belongs to them, inside tx.
// Shared system providers, models and agents are kept. It is used both when users
// delete their own account and when an administrator deletes one: deleting only the
// users row fails on the foreign keys of tasks and providers (and would leave the
// rest of the person's data behind).
//
// The caller records its own audit entry before calling, so it commits or rolls back
// together with the deletion.
func purgeUserAccount(tx *gorm.DB, user *models.User, audit *models.AuditLog) error {
	// Do not allow deletion of the final administrator account. An account already in
	// deletion no longer counts as an administrator, so its removal is not refused.
	if user.Role == "admin" && !user.DeletedAt.Valid {
		var adminCount int64
		if err := tx.Model(&models.User{}).Where("role = ?", "admin").Count(&adminCount).Error; err != nil {
			return err
		}
		if adminCount <= 1 {
			return errCannotDeleteLastAdmin
		}
	}

	// Resolve private providers, including soft-deleted rows.
	var providerIDs []uint
	if err := tx.Unscoped().Model(&models.AIProvider{}).
		Where("user_id = ? AND is_system = ?", user.ID, false).
		Pluck("id", &providerIDs).Error; err != nil {
		return err
	}

	// Delete non-system models created by the user or attached to their private providers.
	modelQuery := tx.Unscoped().Model(&models.AIModel{}).Where("is_system = ?", false)
	if len(providerIDs) > 0 {
		modelQuery = modelQuery.Where("(user_id = ? OR provider_id IN ?)", user.ID, providerIDs)
	} else {
		modelQuery = modelQuery.Where("user_id = ?", user.ID)
	}
	var modelIDs []uint
	if err := modelQuery.Pluck("id", &modelIDs).Error; err != nil {
		return err
	}

	if err := tx.Where("user_id = ?", user.ID).Delete(&models.AIModelCallLog{}).Error; err != nil {
		return err
	}

	// The user's own agents, with their model links.
	var agentIDs []uint
	if err := tx.Model(&models.Agent{}).Where("user_id = ?", user.ID).Pluck("id", &agentIDs).Error; err != nil {
		return err
	}
	if len(agentIDs) > 0 {
		if err := tx.Where("agent_id IN ?", agentIDs).Delete(&models.AgentModel{}).Error; err != nil {
			return err
		}
	}

	// Remove agent-model links first, then private models and providers.
	if len(modelIDs) > 0 {
		if err := tx.Where("ai_model_id IN ?", modelIDs).Delete(&models.AgentModel{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("id IN ?", modelIDs).Delete(&models.AIModel{}).Error; err != nil {
			return err
		}
	}
	if len(providerIDs) > 0 {
		if err := tx.Unscoped().Where("id IN ?", providerIDs).Delete(&models.AIProvider{}).Error; err != nil {
			return err
		}
	}
	if len(agentIDs) > 0 {
		if err := tx.Where("id IN ?", agentIDs).Delete(&models.Agent{}).Error; err != nil {
			return err
		}
	}

	// Websites, with their runs, versions and releases. Before this, they were left
	// behind, and a published one stayed online after its owner was gone. The folders
	// go after the commit (removeSiteFolders); the workspaces go below.
	var siteIDs []uint
	if err := tx.Model(&models.Site{}).Where("user_id = ?", user.ID).Pluck("id", &siteIDs).Error; err != nil {
		return err
	}
	var runIDs []uint
	if err := tx.Model(&models.AgentRun{}).Where("user_id = ?", user.ID).Pluck("id", &runIDs).Error; err != nil {
		return err
	}
	if len(runIDs) > 0 {
		if err := tx.Where("agent_run_id IN ?", runIDs).Delete(&models.AgentRunStep{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", runIDs).Delete(&models.AgentRun{}).Error; err != nil {
			return err
		}
	}
	if len(siteIDs) > 0 {
		if err := tx.Where("site_id IN ?", siteIDs).Delete(&models.SiteRelease{}).Error; err != nil {
			return err
		}
		if err := tx.Where("site_id IN ?", siteIDs).Delete(&models.SiteVersion{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", siteIDs).Delete(&models.Site{}).Error; err != nil {
			return err
		}
	}

	// Feedback tickets and their replies.
	var feedbackIDs []uint
	if err := tx.Model(&models.Feedback{}).Where("user_id = ?", user.ID).Pluck("id", &feedbackIDs).Error; err != nil {
		return err
	}
	if len(feedbackIDs) > 0 {
		if err := tx.Where("feedback_id IN ?", feedbackIDs).Delete(&models.FeedbackReply{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", feedbackIDs).Delete(&models.Feedback{}).Error; err != nil {
			return err
		}
	}

	if err := tx.Where("user_id = ?", user.ID).Delete(&models.RefreshToken{}).Error; err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", user.ID).Delete(&models.ExecutionJob{}).Error; err != nil {
		return err
	}
	if err := tx.Unscoped().Where("user_id = ?", user.ID).Delete(&models.CloudWorkspace{}).Error; err != nil {
		return err
	}
	// Pending e-mail codes for this address or user.
	if err := tx.Where("user_id = ? OR lower(email) = ?", user.ID, strings.ToLower(user.Email)).Delete(&models.OTPChallenge{}).Error; err != nil {
		return err
	}
	if err := tx.Create(audit).Error; err != nil {
		return err
	}
	return tx.Unscoped().Delete(user).Error
}
