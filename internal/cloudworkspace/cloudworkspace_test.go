package cloudworkspace

import (
	"archive/zip"
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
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

func makeZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range entries {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(content))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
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
	_, _ = WriteFile(mine, "a.txt", "12345", DefaultLimits(), 1<<20)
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

func TestBlockedIPCoversInternalAddresses(t *testing.T) {
	for _, internal := range []string{"127.0.0.1", "::1", "10.0.0.5", "172.16.3.4", "192.168.1.1", "169.254.169.254", "169.254.1.1", "0.0.0.0", "100.100.100.200", "fe80::1", "fc00::1", "224.0.0.1"} {
		if !BlockedIP(net.ParseIP(internal)) {
			t.Errorf("%s should be blocked", internal)
		}
	}
	for _, public := range []string{"140.82.112.4", "8.8.8.8", "2606:4700:4700::1111"} {
		if BlockedIP(net.ParseIP(public)) {
			t.Errorf("%s should be allowed", public)
		}
	}
	if !BlockedIP(nil) {
		t.Error("an unparsable address must be blocked")
	}
}

func TestDownloaderCannotReachInternalServers(t *testing.T) {
	var reached bool
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	defer internal.Close()
	downloader := NewGitHubDownloader() // the real client, with the connection guard
	downloader.BaseURL = internal.URL   // 127.0.0.1
	if _, err := downloader.Download(context.Background(), "a", "b", DefaultLimits()); err == nil {
		t.Fatal("the downloader connected to a loopback server")
	}
	if reached {
		t.Fatal("the internal server received a request")
	}
}

func TestDownloaderLimitsAndErrors(t *testing.T) {
	archive := makeZip(t, map[string]string{"repo-main/a.txt": "hello"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/missing/"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "/huge/"):
			_, _ = w.Write(bytes.Repeat([]byte("x"), 5000))
		case strings.Contains(r.URL.Path, "/redirect/"):
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
		default:
			_, _ = w.Write(archive)
		}
	}))
	defer server.Close()
	downloader := &GitHubDownloader{BaseURL: server.URL, Client: &http.Client{CheckRedirect: NewGitHubDownloader().Client.CheckRedirect}}

	data, err := downloader.Download(context.Background(), "owner", "repo", DefaultLimits())
	if err != nil || !bytes.Equal(data, archive) {
		t.Fatalf("download = %d bytes, %v", len(data), err)
	}
	if _, err := downloader.Download(context.Background(), "missing", "repo", DefaultLimits()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("404 = %v", err)
	}
	small := DefaultLimits()
	small.MaxZipBytes = 1000
	if _, err := downloader.Download(context.Background(), "huge", "repo", small); err == nil {
		t.Error("an oversized download was accepted")
	}
	if _, err := downloader.Download(context.Background(), "redirect", "repo", DefaultLimits()); err == nil {
		t.Error("a redirect to another host was followed")
	}
}

func TestDownloaderExplainsAnEmptyRepository(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/owner/empty/commits":
			w.WriteHeader(http.StatusConflict) // GitHub: "Git Repository is empty."
		case r.URL.Path == "/repos/owner/fresh/commits":
			w.WriteHeader(http.StatusOK) // it has commits, but its archive is not ready yet
		default:
			http.NotFound(w, r) // the archive of an empty repository, and of one that does not exist
		}
	}))
	defer server.Close()
	downloader := &GitHubDownloader{BaseURL: server.URL, APIURL: server.URL, Client: &http.Client{}}

	if _, err := downloader.Download(context.Background(), "owner", "empty", DefaultLimits()); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("an empty repository should say so, got %v", err)
	}
	if _, err := downloader.Download(context.Background(), "owner", "gone", DefaultLimits()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a missing repository should say not found, got %v", err)
	}
	if _, err := downloader.Download(context.Background(), "owner", "fresh", DefaultLimits()); err == nil || !strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "not found") {
		t.Errorf("a repository whose archive is not ready should ask to try again, got %v", err)
	}
	// If the lookup itself fails, the general message is still given.
	downloader.APIURL = "http://127.0.0.1:1"
	if _, err := downloader.Download(context.Background(), "owner", "empty", DefaultLimits()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a failed lookup should fall back to the general message, got %v", err)
	}
}
