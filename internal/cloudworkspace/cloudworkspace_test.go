package cloudworkspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newWorkspace(t *testing.T) (storage *LocalDevelopmentStorage, filesDir, metaDir string) {
	t.Helper()
	storage, err := NewLocalDevelopmentStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.Create(7)
	if err != nil {
		t.Fatal(err)
	}
	filesDir, _ = storage.FilesDir(7, ref)
	metaDir, _ = storage.MetaDir(7, ref)
	return storage, filesDir, metaDir
}

func TestCleanRelativeRefusesAnythingOutsideTheWorkspace(t *testing.T) {
	for _, bad := range []string{"/etc/passwd", `\windows\system32`, "C:/Windows", "c:\\x", "../secret", "a/../../b", "a/..", "..", "a\\..\\..\\b", "x\x00y"} {
		if _, err := CleanRelative(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for raw, want := range map[string]string{"": "", ".": "", "./a/b.txt": "a/b.txt", "a//b": "a/b", `src\main.go`: "src/main.go"} {
		if got, err := CleanRelative(raw); err != nil || got != want {
			t.Errorf("CleanRelative(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestSecretFilesAreRecognised(t *testing.T) {
	for _, secret := range []string{".env", "app/.env", ".env.local", "config/prod.env", "id_rsa", "keys/server.pem", "tls.key", ".npmrc", "credentials.json", ".netrc"} {
		if !IsSecretPath(secret) {
			t.Errorf("%q should be treated as secret", secret)
		}
	}
	for _, fine := range []string{"main.go", "src/env.go", "README.md", "environment.ts", "keyboard.ts"} {
		if IsSecretPath(fine) {
			t.Errorf("%q should not be treated as secret", fine)
		}
	}
}

func TestStorageKeepsUsersApart(t *testing.T) {
	storage, err := NewLocalDevelopmentStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, _ := storage.Create(1)
	mine, _ := storage.FilesDir(1, ref)
	theirs, _ := storage.FilesDir(2, ref) // the same reference under another user
	if mine == theirs {
		t.Fatal("two users share a directory")
	}
	if _, err := os.Stat(theirs); err == nil {
		t.Fatal("another user's path exists for a workspace they do not own")
	}
	for _, bad := range []string{"", "../x", "abc", strings.Repeat("g", 32), ref + "/../.."} {
		if _, err := storage.FilesDir(1, bad); err == nil {
			t.Errorf("reference %q was accepted", bad)
		}
	}
	if _, err := storage.FilesDir(0, ref); err == nil {
		t.Error("user 0 was accepted")
	}
	if err := os.WriteFile(filepath.Join(mine, "a.txt"), []byte("12345"), 0o640); err != nil {
		t.Fatal(err)
	}
	if bytes, files, err := storage.Usage(1, ref); err != nil || bytes != 5 || files != 1 {
		t.Errorf("usage = %d %d %v", bytes, files, err)
	}
	if err := storage.Delete(1, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); err == nil {
		t.Error("the workspace still exists after Delete")
	}
}
