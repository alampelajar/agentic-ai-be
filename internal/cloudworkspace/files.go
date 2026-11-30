package cloudworkspace

import (
	"bytes"
	"errors"

	"os"
	"path/filepath"

	"strings"
	"unicode/utf8"
)

const (
	maxPathLength = 512
	maxPathDepth  = 30
)

type TreeEntry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Type      string `json:"type"` // "file" or "dir"
	Size      int64  `json:"size"`
	Sensitive bool   `json:"sensitive,omitempty"`
	// Generated marks a dependency folder: listed so it is visible that it exists,
	// but never expanded (see IsGeneratedDir).
	Generated bool `json:"generated,omitempty"`
}

type Tree struct {
	Entries   []TreeEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

// LooksBinary reports content that is not text: a NUL byte or invalid UTF-8.
func LooksBinary(content []byte) bool {
	return bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content)
}

// WriteResult says what a write did to the workspace size.
type WriteResult struct {
	Created bool  `json:"created"`
	Size    int64 `json:"size"`
	Growth  int64 `json:"-"` // new size minus old size
}

// WriteFile stores a text file, creating folders as needed. budget is how many
// bytes the workspace may still grow by; a write that needs more fails with
// ErrQuota. The file is written to a temporary name and renamed, so a reader
// never sees half a file.
func WriteFile(filesDir, raw, content string, limits Limits, budget int64) (WriteResult, error) {
	absolute, rel, err := Resolve(filesDir, raw)
	if err != nil {
		return WriteResult{}, err
	}
	if rel == "" {
		return WriteResult{}, ErrIsDirectory
	}
	if len(rel) > maxPathLength || strings.Count(rel, "/") >= maxPathDepth {
		return WriteResult{}, ErrInvalidPath
	}
	if IsSecretPath(rel) {
		return WriteResult{}, ErrSecretFile
	}
	if IsGeneratedPath(rel) {
		return WriteResult{}, ErrGeneratedPath
	}
	data := []byte(content)
	if int64(len(data)) > limits.MaxFileWriteBytes {
		return WriteResult{}, ErrTooLarge
	}
	if LooksBinary(data) {
		return WriteResult{}, ErrBinary
	}

	var previous int64
	created := true
	if info, statErr := os.Lstat(absolute); statErr == nil {
		if info.IsDir() {
			return WriteResult{}, ErrIsDirectory
		}
		if !info.Mode().IsRegular() {
			return WriteResult{}, ErrInvalidPath
		}
		previous = info.Size()
		created = false
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return WriteResult{}, statErr
	}
	growth := int64(len(data)) - previous
	if growth > budget {
		return WriteResult{}, ErrQuota
	}

	directory := filepath.Dir(absolute)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return WriteResult{}, err
	}
	temp, err := os.CreateTemp(directory, ".write-*")
	if err != nil {
		return WriteResult{}, err
	}
	tempName := temp.Name()
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tempName)
		return WriteResult{}, errors.Join(writeErr, closeErr)
	}
	if err := os.Chmod(tempName, 0o640); err != nil {
		_ = os.Remove(tempName)
		return WriteResult{}, err
	}
	if err := os.Rename(tempName, absolute); err != nil {
		_ = os.Remove(tempName)
		return WriteResult{}, err
	}
	return WriteResult{Created: created, Size: int64(len(data)), Growth: growth}, nil
}
