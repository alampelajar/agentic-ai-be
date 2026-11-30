package cloudworkspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const baselineFile = "baseline.json"

// manifest maps each project file to the hash of its content.
func manifest(filesDir string, limits Limits) (map[string]string, error) {
	result := map[string]string{}
	err := filepath.WalkDir(filesDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && current != filesDir && IsGeneratedDir(entry.Name()) {
			return fs.SkipDir // installed dependencies are not the user's changes
		}
		if current == filesDir || !entry.Type().IsRegular() {
			return nil
		}
		relative, relErr := filepath.Rel(filesDir, current)
		if relErr != nil {
			return relErr
		}
		slash := filepath.ToSlash(relative)
		if IsSecretPath(slash) {
			return nil // never reported, so never hashed
		}
		if len(result) >= limits.MaxZipFiles {
			return errors.New("too many files to compare")
		}
		source, openErr := os.Open(current)
		if openErr != nil {
			return openErr
		}
		defer source.Close()
		digest := sha256.New()
		if _, copyErr := io.Copy(digest, source); copyErr != nil {
			return copyErr
		}
		result[slash] = hex.EncodeToString(digest.Sum(nil))
		return nil
	})
	return result, err
}

// SaveBaseline records the current files as the state changes are measured from.
func SaveBaseline(filesDir, metaDir string, limits Limits) error {
	current, err := manifest(filesDir, limits)
	if err != nil {
		return err
	}
	data, err := json.Marshal(current)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(metaDir, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(metaDir, baselineFile), data, 0o640)
}
