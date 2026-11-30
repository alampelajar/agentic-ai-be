package handlers

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Files attached to a chat message are kept under CHAT_ATTACHMENT_ROOT/<user>/<task>/, named by a
// random id (never by the name the person gave), so the conversation can show them after a reload.

func chatAttachmentRoot() string {
	if root := strings.TrimSpace(os.Getenv("CHAT_ATTACHMENT_ROOT")); root != "" {
		return root
	}
	return filepath.Join("data", "chat-attachments")
}

func removeUserAttachmentFiles(userID uint) {
	_ = os.RemoveAll(filepath.Join(chatAttachmentRoot(), strconv.FormatUint(uint64(userID), 10)))
}
