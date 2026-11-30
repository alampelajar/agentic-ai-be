package cloudworkspace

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
