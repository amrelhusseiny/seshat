// Package backup writes and reads the on-disk snapshots that make an upgrade
// reversible. A snapshot is a consistent SQLite database, not a copy of the
// live files, so a running server can create one without losing WAL pages.
package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// ManifestName is the file that describes one backup directory.
const ManifestName = "manifest.json"

// Manifest identifies a backup and records the files that belong to it.
type Manifest struct {
	CreatedAt time.Time `json:"createdAt"`
	App       string    `json:"app,omitempty"`
	Driver    string    `json:"driver,omitempty"`
	Schema    string    `json:"schema,omitempty"`
	Files     []File    `json:"files"`
}

// File describes one file inside a backup directory.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// Timestamp returns a filename-safe UTC timestamp.
func Timestamp(t time.Time) string {
	return t.UTC().Format("20060102T150405Z")
}

// SafeName turns a database version into a filename component.
func SafeName(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, value)
}

// Snapshot writes a consistent copy of db to dest with SQLite's VACUUM INTO.
// It includes committed WAL pages and does not stop readers or writers.
func Snapshot(ctx context.Context, db *sql.DB, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errors.New("snapshot destination is required")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return errors.Wrap(err, "create snapshot directory")
	}
	// VACUUM INTO accepts a string literal only, not a bound parameter.
	quoted := strings.ReplaceAll(dest, "'", "''")
	if _, err := db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", quoted)); err != nil {
		return errors.Wrapf(err, "write snapshot %s", dest)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return errors.Wrapf(err, "restrict snapshot %s", dest)
	}
	return nil
}

// Copy copies one file and reports its size. The destination is owner-only.
func Copy(src, dst string) (File, error) {
	entry := File{Name: filepath.Base(dst)}
	in, err := os.Open(src)
	if err != nil {
		return entry, errors.Wrapf(err, "open %s", src)
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return entry, errors.Wrap(err, "create backup directory")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return entry, errors.Wrapf(err, "create %s", dst)
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash), in)
	closeErr := out.Close()
	if copyErr != nil {
		return entry, errors.Wrapf(copyErr, "copy %s", src)
	}
	if closeErr != nil {
		return entry, errors.Wrapf(closeErr, "close %s", dst)
	}
	entry.Size = written
	entry.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return entry, nil
}

// CopyTree copies every regular file below src into dst and returns their
// manifest entries. Symlinks are skipped so a backup cannot copy an arbitrary
// path outside the data directory.
func CopyTree(src, dst string) ([]File, error) {
	files := []File{}
	err := filepath.WalkDir(src, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if _, err := Copy(path, target); err != nil {
			return err
		}
		entryInfo, err := os.Stat(target)
		if err != nil {
			return err
		}
		files = append(files, File{Name: filepath.ToSlash(filepath.Join(filepath.Base(dst), rel)), Size: entryInfo.Size()})
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return files, nil
	}
	return files, err
}

// Describe returns the size and checksum of an existing backup file.
func Describe(path string) (File, error) {
	entry := File{Name: filepath.Base(path)}
	info, err := os.Stat(path)
	if err != nil {
		return entry, errors.Wrapf(err, "stat %s", path)
	}
	entry.Size = info.Size()
	file, err := os.Open(path)
	if err != nil {
		return entry, errors.Wrapf(err, "open %s", path)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return entry, errors.Wrapf(err, "hash %s", path)
	}
	entry.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return entry, nil
}

// WriteManifest writes the manifest atomically inside dir.
func WriteManifest(dir string, manifest Manifest) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.Wrap(err, "create backup directory")
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Name < manifest.Files[j].Name })
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return errors.Wrap(err, "encode backup manifest")
	}
	body = append(body, '\n')
	path := filepath.Join(dir, ManifestName)
	temp := path + ".tmp"
	if err := os.WriteFile(temp, body, 0o600); err != nil {
		return errors.Wrap(err, "write backup manifest")
	}
	if err := os.Rename(temp, path); err != nil {
		return errors.Wrap(err, "publish backup manifest")
	}
	return nil
}

// ReadManifest reads the manifest inside dir.
func ReadManifest(dir string) (*Manifest, error) {
	body, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return nil, errors.Wrap(err, "read backup manifest")
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, errors.Wrap(err, "decode backup manifest")
	}
	return &manifest, nil
}

// Prune keeps the newest keep files matching prefix in dir and removes the
// rest. A keep of zero or less leaves every file in place.
func Prune(dir, prefix string, keep int) error {
	if keep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return errors.Wrap(err, "read backup directory")
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.RemoveAll(filepath.Join(dir, names[0])); err != nil {
			return errors.Wrapf(err, "remove old backup %s", names[0])
		}
		names = names[1:]
	}
	return nil
}

// DefaultDir returns the backup directory for a data directory.
func DefaultDir(dataDir string) string {
	return filepath.Join(dataDir, "backups")
}
