package handlers

import (
	"os"
	"strings"
)

// Execution jobs (Phase 6). The API server only validates, queues, lists and
// cancels jobs. The separate execution worker (cmd/execution-worker) is the only
// process that runs a command, and only inside the sandbox.

// executionEnabled is false unless the operator turned execution on. Even then
// nothing runs unless a worker with a working sandbox is polling the queue.
func executionEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("CLOUD_EXECUTION_ENABLED")), "true")
}

type queueError struct {
	status  int
	message string
}

func (e *queueError) Error() string { return e.message }
