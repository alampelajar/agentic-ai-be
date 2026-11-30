package main

import (
	"github.com/gin-gonic/gin"

	"agentic-ai-backend/handlers"
)

// backgroundFeaturePaths are the features that left the person's app when it became a
// website builder only (WEBSITE-BUILDER.md, section 20). They are served to admins only,
// under /api/admin; the person's app no longer has screens for them. A test checks that
// none of them is registered on the signed-in user's group again.
var backgroundFeaturePaths = []string{
	"/agent/plan", "/agents", "/agent-catalog", "/skills", "/memories", "/memory-settings",
	"/workspaces", "/executions", "/workspace-tools", "/delegations", "/tool-activities",
	"/chat", "/generator", "/ai/providers", "/ai/models", "/ai/combos",
}

// registerBackgroundFeatures puts what is left of those features on the admin group:
// the list of agents with their models, which the admin app shows. The rest (skills,
// memory, workspaces and their tools, the agent chat, the landing page generator,
// delegations, tool activities, model health and combos) had no screen anywhere and
// was removed on 2026-11-30; the website builder uses none of it.
func registerBackgroundFeatures(admin gin.IRoutes) {
	admin.GET("/agent-catalog", handlers.GetAgents)
}
