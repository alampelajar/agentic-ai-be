package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"agentic-ai-backend/config"
	"agentic-ai-backend/models"
)

// ============================================================
// AVAILABLE MODEL RESPONSE
// ============================================================

type availableModelResponse struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	ModelID     string `json:"model_id"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	IsActive    bool   `json:"is_active"`

	Provider struct {
		ID       uint   `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		BaseURL  string `json:"base_url"`
		IsSystem bool   `json:"is_system"`
	} `json:"provider"`
}

// ============================================================
// AGENT RESPONSE
// ============================================================

type agentResponse struct {
	ID          uint                     `json:"id"`
	Slug        string                   `json:"slug"`
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Status      string                   `json:"status"`
	IsActive    bool                     `json:"is_active"`
	Tasks       int64                    `json:"tasks"`
	Completed   int64                    `json:"completed"`
	Progress    int                      `json:"progress"`
	Models      []availableModelResponse `json:"models"`
}

// ============================================================
// GET AVAILABLE MODELS FOR AGENT
// ============================================================

func getAvailableModelsForAgent(
	userID uint,
	agentID uint,
) ([]availableModelResponse, error) {

	var aiModels []models.AIModel

	/*
		Query menggunakan nama tabel PostgreSQL secara eksplisit.

		PENTING:
		- ai_models       = tabel model AI
		- agent_models    = tabel relasi agent dengan model
		- a_iproviders    = tabel provider AI
	*/

	err := config.DB.
		Table("ai_models").
		Joins(`
			INNER JOIN agent_models
				ON agent_models.ai_model_id = ai_models.id
		`).
		Joins(`
			INNER JOIN a_iproviders
				ON a_iproviders.id = ai_models.provider_id
		`).
		Where(
			"agent_models.agent_id = ?",
			agentID,
		).
		Where(
			"ai_models.is_active = ?",
			true,
		).
		Where(
			"a_iproviders.is_active = ?",
			true,
		).
		Where(`
			ai_models.is_system = ?
			OR (ai_models.is_system = ? AND ai_models.user_id = ?)
		`,
			true,
			false,
			userID,
		).
		Order(
			"ai_models.is_system DESC",
		).
		Order(
			"ai_models.name ASC",
		).
		Find(&aiModels).
		Error

	if err != nil {
		return nil, err
	}

	result := make(
		[]availableModelResponse,
		0,
		len(aiModels),
	)

	for _, aiModel := range aiModels {

		var provider models.AIProvider

		err := config.DB.
			Table("a_iproviders").
			Where(
				"id = ?",
				aiModel.ProviderID,
			).
			First(&provider).
			Error

		if err != nil {
			return nil, err
		}

		item := availableModelResponse{
			ID:          aiModel.ID,
			Name:        aiModel.Name,
			ModelID:     aiModel.ModelID,
			Description: aiModel.Description,
			IsSystem:    aiModel.IsSystem,
			IsActive:    aiModel.IsActive,
		}

		item.Provider.ID = provider.ID
		item.Provider.Name = provider.Name
		item.Provider.Type = provider.Type
		item.Provider.BaseURL = provider.BaseURL
		item.Provider.IsSystem = provider.IsSystem

		result = append(
			result,
			item,
		)
	}

	return result, nil
}

// ============================================================
// AGENT TASK STATISTICS
// ============================================================
//
// Statistik task dihitung langsung dari tabel `tasks` berdasarkan:
// - tasks.user_id  = user yang sedang login
// - tasks.agent_id = agent yang sedang ditampilkan
//
// Active task = status `todo` atau `in progress`.
// Completed task = status `done`.
// Status `canceled` dan status lain tidak dihitung ke progress.
// ============================================================

type agentTaskStats struct {
	ActiveTasks    int64 `gorm:"column:active_tasks"`
	CompletedTasks int64 `gorm:"column:completed_tasks"`
}

func getAgentTaskStats(userID uint, agentID uint) (agentTaskStats, int, error) {
	var stats agentTaskStats

	err := config.DB.
		Table("tasks").
		Select(`
			COUNT(*) FILTER (
				WHERE status IN ('todo', 'in progress')
			) AS active_tasks,
			COUNT(*) FILTER (
				WHERE status = 'done'
			) AS completed_tasks
		`).
		Where(
			"user_id = ? AND agent_id = ?",
			userID,
			agentID,
		).
		Scan(&stats).
		Error

	if err != nil {
		return stats, 0, err
	}

	total := stats.ActiveTasks + stats.CompletedTasks
	progress := 0

	if total > 0 {
		progress = int((stats.CompletedTasks * 100) / total)
	}

	return stats, progress, nil
}

// ============================================================
// GET ALL AGENTS
// ============================================================

func GetAgents(c *gin.Context) {

	userID, ok := getCurrentUserID(c)

	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"ok":    false,
			"error": "User tidak ditemukan.",
		})
		return
	}

	var agents []models.Agent

	err := config.DB.
		Where(
			"is_active = ? AND (user_id IS NULL OR user_id = ?)",
			true,
			userID,
		).
		Order(
			"id ASC",
		).
		Find(&agents).
		Error

	if err != nil {

		c.Error(err)

		c.JSON(http.StatusInternalServerError, gin.H{
			"ok":    false,
			"error": "Gagal mengambil agent.",
		})
		return
	}

	result := make(
		[]agentResponse,
		0,
		len(agents),
	)

	for _, agent := range agents {

		availableModels, err :=
			getAvailableModelsForAgent(
				userID,
				agent.ID,
			)

		if err != nil {

			c.Error(err)

			c.JSON(http.StatusInternalServerError, gin.H{
				"ok":    false,
				"error": "Gagal mengambil model untuk agent.",
			})
			return
		}

		taskStats, progress, err :=
			getAgentTaskStats(
				userID,
				agent.ID,
			)

		if err != nil {

			c.Error(err)

			c.JSON(http.StatusInternalServerError, gin.H{
				"ok":    false,
				"error": "Gagal mengambil statistik task agent.",
			})
			return
		}

		result = append(
			result,
			agentResponse{
				ID:          agent.ID,
				Slug:        agent.Slug,
				Name:        agent.Name,
				Description: agent.Description,
				Status:      agent.Status,
				IsActive:    agent.IsActive,
				Tasks:       taskStats.ActiveTasks,
				Completed:   taskStats.CompletedTasks,
				Progress:    progress,
				Models:      availableModels,
			},
		)
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":     true,
		"agents": result,
	})
}

// ============================================================
// GET SINGLE AGENT
// ============================================================

// ============================================================
// AGENT PLAN REQUEST
// ============================================================

// ============================================================
// AGENT PLAN RESPONSE
// ============================================================

// ============================================================
// AGENT PLAN
// ============================================================
