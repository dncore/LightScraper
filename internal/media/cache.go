package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

// Cache stores validated media files under a single root directory using
// content-addressed relative paths.
type Cache struct {
	root string
}

// NewCache creates a cache rooted at root. The directory is created lazily on
// the first Put.
func NewCache(root string) (*Cache, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("media: cache root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("media: resolve cache root: %w", err)
	}
	return &Cache{root: abs}, nil
}

// Root returns the absolute cache root.
func (c *Cache) Root() string {
	return c.root
}

// Resolve maps a cache-relative path to an absolute path inside the root,
// rejecting traversal and absolute paths.
func (c *Cache) Resolve(relative string) (string, error) {
	if relative == "" {
		return "", ErrUnsafePath
	}
	normalized := filepath.FromSlash(relative)
	if filepath.IsAbs(normalized) || filepath.VolumeName(normalized) != "" ||
		strings.HasPrefix(relative, "/") || strings.HasPrefix(relative, "\\") || strings.Contains(relative, ":") {
		return "", ErrUnsafePath
	}
	full := filepath.Join(c.root, filepath.Clean(normalized))
	rel, err := filepath.Rel(c.root, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrUnsafePath
	}
	return full, nil
}

// Put writes download into the cache content-addressed by its SHA-256. When
// the same content already exists it is reused without rewriting.
func (c *Cache) Put(systemID string, mediaType metadata.MediaType, download Download) (StoredFile, error) {
	if !Known(mediaType) {
		return StoredFile{}, ErrUnsupported
	}
	if download.Size <= 0 || len(download.Data) == 0 {
		return StoredFile{}, fmt.Errorf("%w: empty media", ErrInvalidContent)
	}
	if len(download.Data) != int(download.Size) {
		return StoredFile{}, fmt.Errorf("%w: size mismatch", ErrInvalidContent)
	}
	sum := sha256.Sum256(download.Data)
	hash := hex.EncodeToString(sum[:])
	ext := strings.ToLower(strings.TrimSpace(download.Extension))
	if !safeExtension(ext) {
		return StoredFile{}, fmt.Errorf("%w: unsafe extension %q", ErrUnsupported, ext)
	}

	systemDir := SafeSystemDirName(systemID)
	relative := filepath.ToSlash(filepath.Join(systemDir, hash[:2], hash+"."+ext))
	full, err := c.Resolve(relative)
	if err != nil {
		return StoredFile{}, err
	}

	stored := StoredFile{
		RelativePath: relative,
		Extension:    ext,
		ContentType:  download.ContentType,
		SHA256:       hash,
		Size:         download.Size,
		Width:        download.Width,
		Height:       download.Height,
	}

	if existing, err := os.ReadFile(full); err == nil {
		if hashBytes(existing) == hash {
			return stored, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return StoredFile{}, fmt.Errorf("media: read cache entry: %w", err)
	}

	dir := filepath.Dir(full)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return StoredFile{}, fmt.Errorf("media: create cache directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".cache-tmp-*")
	if err != nil {
		return StoredFile{}, fmt.Errorf("media: create cache temp: %w", err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = temp.Close()
			_ = os.Remove(tempPath)
		}
	}()
	if err := writeAll(temp, download.Data); err != nil {
		return StoredFile{}, fmt.Errorf("media: write cache temp: %w", err)
	}
	if err := temp.Chmod(0o600); err != nil {
		return StoredFile{}, fmt.Errorf("media: chmod cache temp: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return StoredFile{}, fmt.Errorf("media: sync cache temp: %w", err)
	}
	if err := temp.Close(); err != nil {
		return StoredFile{}, fmt.Errorf("media: close cache temp: %w", err)
	}
	if err := os.Rename(tempPath, full); err != nil {
		return StoredFile{}, fmt.Errorf("media: commit cache entry: %w", err)
	}
	cleanup = false
	return stored, nil
}

// Read returns cached bytes for a stored relative path.
func (c *Cache) Read(relative string) ([]byte, error) {
	full, err := c.Resolve(relative)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}

// Remove deletes one cache entry. Missing entries are not an error.
func (c *Cache) Remove(relative string) error {
	full, err := c.Resolve(relative)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// SafeSystemDirName converts a system ID into a single safe directory name.
func SafeSystemDirName(systemID string) string {
	var builder strings.Builder
	changed := false
	for _, r := range strings.TrimSpace(systemID) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			builder.WriteRune(r)
		} else if r >= 'A' && r <= 'Z' {
			builder.WriteRune(unicode.ToLower(r))
			changed = true
		} else {
			builder.WriteByte('_')
			changed = true
		}
	}
	name := strings.Trim(builder.String(), "._-")
	if name == "" {
		name = "system"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	if changed && name == "system" {
		hash := sha256.Sum256([]byte(systemID))
		name = "system-" + hex.EncodeToString(hash[:4])
	}
	return name
}

func safeExtension(ext string) bool {
	if len(ext) < 1 || len(ext) > 5 {
		return false
	}
	for _, r := range ext {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func writeAll(file *os.File, data []byte) error {
	for len(data) > 0 {
		written, err := file.Write(data)
		if err != nil {
			return err
		}
		if written == 0 {
			return errors.New("short write")
		}
		data = data[written:]
	}
	return nil
}

// bytesEqual is a small helper used by tests and apply logic.
func bytesEqual(a, b []byte) bool {
	return bytes.Equal(a, b)
}
