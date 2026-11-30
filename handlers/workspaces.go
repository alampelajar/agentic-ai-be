package handlers

import (
	"os"
	"path/filepath"

	"strings"
	"sync"

	"agentic-ai-backend/internal/cloudworkspace"
)

// Cloud Workspace (Phase 6). The API server keeps the files and the metadata and
// queues jobs; it never runs project code (see docs/phase6-cloud-workspace.md).

var (
	cloudMu         sync.Mutex
	cloudStorage    cloudworkspace.WorkspaceStorage
	cloudLimits     = cloudworkspace.DefaultLimits()
	cloudDownloader = cloudworkspace.NewGitHubDownloader()
)

// UseCloudWorkspaceStorage replaces the storage, limits and downloader. Tests call
// it; handlers fall back to CLOUD_WORKSPACE_ROOT otherwise. Every website keeps its
// files in a workspace of this storage.
func UseCloudWorkspaceStorage(storage cloudworkspace.WorkspaceStorage, limits cloudworkspace.Limits, downloader *cloudworkspace.GitHubDownloader) {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	cloudStorage, cloudLimits = storage, limits
	if downloader != nil {
		cloudDownloader = downloader
	}
}

func workspaceStorage() (cloudworkspace.WorkspaceStorage, cloudworkspace.Limits, error) {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	if cloudStorage == nil {
		root := strings.TrimSpace(os.Getenv("CLOUD_WORKSPACE_ROOT"))
		if root == "" {
			root = filepath.Join("data", "workspaces")
		}
		storage, err := cloudworkspace.NewLocalDevelopmentStorage(root)
		if err != nil {
			return nil, cloudLimits, err
		}
		cloudStorage = storage
	}
	return cloudStorage, cloudLimits, nil
}

// ---------------------------------------------------------------- operations
// The operations below are shared by the HTTP handlers and the agent tools, so a
// tool can do nothing the API would refuse.

// ------------------------------------------------------------------ handlers
