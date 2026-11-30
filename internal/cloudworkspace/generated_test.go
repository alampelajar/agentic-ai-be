package cloudworkspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// installed lays out what an install job leaves behind next to project files.
func installed(t *testing.T, files string) {
	t.Helper()
	for name, content := range map[string]string{
		"node_modules/left-pad/index.js":        "module.exports = 1",
		"node_modules/left-pad/package.json":    "{}",
		"web/node_modules/react/index.js":       "x",
		".pydeps/six.py":                        "x",
		"node_modules/.package-lock.json":       "{}",
		"src/node_modules_notes.txt":            "not a dependency folder",
		"src/pydeps.py":                         "not a dependency folder either",
		"vendor/github.com/google/uuid/uuid.go": "package uuid",
	} {
		path := filepath.Join(files, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGeneratedPathsAreRecognisedByNameNotBySubstring(t *testing.T) {
	for _, path := range []string{"node_modules", "node_modules/x/y.js", "web/node_modules/react", ".pydeps/six.py", "a/b/.pydeps"} {
		if !IsGeneratedPath(path) {
			t.Errorf("%q should be a generated path", path)
		}
	}
	for _, path := range []string{"", "src/main.go", "node_modules_notes.txt", "my_node_modules/x", "pydeps/x", ".pydeps2/x", "vendor/x", "src/node-modules/x"} {
		if IsGeneratedPath(path) {
			t.Errorf("%q must not be a generated path", path)
		}
	}
}

func TestRemoveGeneratedDeletesOnlyDependencyFolders(t *testing.T) {
	_, files, _ := newWorkspace(t)
	installed(t, files)
	// A symlink out of a dependency folder must be removed, never followed.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "precious.txt"), []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(files, "node_modules", "escape")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Skipf("symlinks are not available here: %v", err)
		}
		// Windows without the symlink privilege: a junction is the same escape route.
		if out, junctionErr := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); junctionErr != nil {
			t.Skipf("cannot create a symlink or junction here: %v %s", junctionErr, out)
		}
	}
	if err := RemoveGenerated(files); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"node_modules", "web/node_modules", ".pydeps"} {
		if _, err := os.Stat(filepath.Join(files, filepath.FromSlash(folder))); err == nil {
			t.Errorf("%s survived", folder)
		}
	}
	for _, kept := range []string{"src/node_modules_notes.txt", "src/pydeps.py", "vendor/github.com/google/uuid/uuid.go", "web"} {
		if _, err := os.Stat(filepath.Join(files, filepath.FromSlash(kept))); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(outside, "precious.txt")); err != nil || string(data) != "keep me" {
		t.Fatalf("the symlink target was touched: %q, %v", data, err)
	}
}
