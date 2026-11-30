package services


// Cloud Workspace tools (Phase 6). They live in the same ToolRegistry as every
// other tool; this file only adds their definitions and the rule for which agent
// may use which of them.

const (
	ToolWorkspaceListFiles    = "workspace.list_files"
	ToolWorkspaceReadFile     = "workspace.read_file"
	ToolWorkspaceWriteFile    = "workspace.write_file"
	ToolWorkspaceEditFile     = "workspace.edit_file"
	ToolWorkspaceGetChanges   = "workspace.get_changes"
	ToolWorkspaceRunTest      = "workspace.run_test"
	ToolWorkspaceBuild        = "workspace.build"
	ToolWorkspaceGetExecution = "workspace.get_execution"
	ToolWorkspaceInstall      = "workspace.install_dependencies"
	ToolWorkspacePublish      = "workspace.publish"
)



func init() {
	pathProperty := map[string]any{"type": "string", "description": "Path relative to the workspace root, for example src/main.go. Absolute paths and .. are refused."}
	targetProperty := func(values ...string) map[string]any {
		enum := make([]any, len(values))
		for i, value := range values {
			enum[i] = value
		}
		return map[string]any{"type": "string", "enum": enum, "description": "Which toolchain to use. Defaults to the workspace's default runtime."}
	}
	define := func(name, description, permission string, timeout int, properties map[string]any, required ...string) {
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		ToolRegistry[name] = ToolDefinition{Name: name, Description: description, RequiredPermission: permission, TimeoutSeconds: timeout, InputSchema: schema}
	}
	define(ToolWorkspaceListFiles, "List files and folders in the cloud workspace. Optional path selects a folder.", "workspace.read", 10, map[string]any{"path": map[string]any{"type": "string", "description": "Folder relative to the workspace root; leave empty for the root."}})
	define(ToolWorkspaceReadFile, "Read a text file from the cloud workspace.", "workspace.read", 10, map[string]any{"path": pathProperty}, "path")
	define(ToolWorkspaceEditFile, "Change part of an existing text file: old_text is replaced by new_text. old_text must appear exactly once in the file, so copy it exactly from workspace.read_file and include enough surrounding lines to make it unique. Prefer this over workspace.write_file for changes to an existing file: only the changed part is sent. For several changes, call it once per change. The user must approve every edit.", "workspace.write", 15, map[string]any{
		"path":     pathProperty,
		"old_text": map[string]any{"type": "string", "description": "The exact text to replace, as it is in the file now (whitespace and line breaks included)."},
		"new_text": map[string]any{"type": "string", "description": "The text to put in its place. Empty removes old_text."},
	}, "path", "old_text", "new_text")
	define(ToolWorkspaceWriteFile, "Create a new text file, or replace a whole file, in the cloud workspace. For a change to part of an existing file use workspace.edit_file instead. The user must approve every write.", "workspace.write", 15, map[string]any{"path": pathProperty, "content": map[string]any{"type": "string", "description": "The complete new content of the file."}}, "path", "content")
	define(ToolWorkspaceGetChanges, "List the files added, modified or deleted in the cloud workspace since it was created or imported.", "workspace.read", 10, map[string]any{})
	define(ToolWorkspaceRunTest, "Run the project's tests in the cloud sandbox. The user must approve each run. Returns a job id; use workspace.get_execution for the result.", "workspace.execute", 15, map[string]any{"target": targetProperty("go", "node", "python")})
	define(ToolWorkspaceBuild, "Build the project in the cloud sandbox. The user must approve each run. Returns a job id; use workspace.get_execution for the result.", "workspace.execute", 15, map[string]any{"target": targetProperty("go", "node")})
	define(ToolWorkspaceInstall, "Install the project's dependencies in the cloud sandbox (go mod tidy and vendor, npm install without scripts, pip install of pytest and requirements.txt as wheels). Needed before tests or builds of a project that has dependencies, because tests run without a network. Only the package registries are reachable and no project script runs. The user must approve each run. Returns a job id; use workspace.get_execution for the result.", "workspace.execute", 15, map[string]any{"target": targetProperty("go", "node", "python")})
	define(ToolWorkspacePublish, "Send the workspace's changes since the import to GitHub: one commit on a NEW branch with, by default, a pull request into the branch it came from. Only for a workspace imported from GitHub, and only when the user asks for it. The user must approve it and sees the exact files; nothing on GitHub is overwritten.", "workspace.publish", 150, map[string]any{
		"message":      map[string]any{"type": "string", "description": "The commit message: what changed and why."},
		"branch":       map[string]any{"type": "string", "description": "Name of the new branch. Leave empty to name it automatically. Never the branch the workspace came from."},
		"pull_request": map[string]any{"type": "string", "enum": []any{"open", "skip"}, "description": "open (default) opens a pull request; skip only pushes the branch."},
		"pr_title":     map[string]any{"type": "string", "description": "Pull request title. Defaults to the first line of the message."},
		"pr_body":      map[string]any{"type": "string", "description": "Pull request description."},
	}, "message")
	define(ToolWorkspaceGetExecution, "Read the status and output of a test, build or install job. wait_seconds (at most 20) waits for it to finish.", "workspace.read", 30, map[string]any{"job_id": map[string]any{"type": "integer", "description": "The job id returned by workspace.run_test, workspace.build or workspace.install_dependencies."}, "wait_seconds": map[string]any{"type": "integer", "description": "Seconds to wait for the job to finish, 0 to 20."}}, "job_id")
}










