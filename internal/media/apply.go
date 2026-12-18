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

// ApplyOptions controls how an existing destination file is handled.
type ApplyOptions struct {
	// Overwrite permits replacing an existing destination whose bytes differ.
	Overwrite bool
}

// ApplyResult describes the outcome of copying cached media to a system dir.
type ApplyResult struct {
	Destination    string
	GamelistPath   string
	Written        bool
	AlreadyPresent bool
}

// MediaDestination computes the absolute destination and the relative
// gamelist path for one ROM's media file. The result always stays inside
// systemDir; filenames are sanitized for cross-platform safety.
func MediaDestination(systemDir string, mediaType metadata.MediaType, romRelativePath, extension string) (string, string, error) {
	if !Known(mediaType) {
		return "", "", ErrUnsupported
	}
	extension = strings.ToLower(strings.TrimSpace(extension))
	if !safeExtension(extension) {
		return "", "", fmt.Errorf("%w: unsafe extension %q", ErrUnsupported, extension)
	}
	absSystemDir, err := filepath.Abs(systemDir)
	if err != nil {
		return "", "", fmt.Errorf("media: resolve system directory: %w", err)
	}
	subdir := mediaSubdir(mediaType)
	stem := romMediaStem(romRelativePath)
	fileName := stem + "-" + string(mediaType) + "." + extension
	relative := filepath.Join(subdir, fileName)
	destination := filepath.Join(absSystemDir, relative)
	relCheck, err := filepath.Rel(absSystemDir, destination)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", "", ErrUnsafePath
	}
	return destination, "./" + filepath.ToSlash(filepath.Join(subdir, fileName)), nil
}

func mediaSubdir(mediaType metadata.MediaType) string {
	switch mediaType {
	case metadata.MediaVideo:
		return "videos"
	case metadata.MediaManual, metadata.MediaMagazine:
		return "manuals"
	case metadata.MediaMap:
		return "maps"
	}
	if IsImage(mediaType) {
		return "images"
	}
	return "media"
}

func romMediaStem(romRelativePath string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(romRelativePath), "\\", "/")
	normalized = strings.TrimLeft(normalized, "/")
	parts := strings.Split(normalized, "/")
	if len(parts) == 0 {
		return "game"
	}
	base := parts[len(parts)-1]
	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		base = base[:dot]
	}
	var segments []string
	for _, part := range parts[:len(parts)-1] {
		if cleaned := sanitizeStemSegment(part); cleaned != "" {
			segments = append(segments, cleaned)
		}
	}
	if cleaned := sanitizeStemSegment(base); cleaned != "" {
		segments = append(segments, cleaned)
	}
	stem := strings.Join(segments, "-")
	if stem == "" {
		stem = "game"
	}
	if len(stem) > 80 {
		sum := sha256.Sum256([]byte(romRelativePath))
		suffix := "-" + hex.EncodeToString(sum[:4])
		limit := 80 - len(suffix)
		runes := []rune(stem)
		cut := 0
		bytesCount := 0
		for cut < len(runes) {
			size := len(string(runes[cut]))
			if bytesCount+size > limit {
				break
			}
			bytesCount += size
			cut++
		}
		stem = strings.TrimRight(string(runes[:cut]), " ._-") + suffix
	}
	return stem
}

func sanitizeStemSegment(value string) string {
	var builder strings.Builder
	lastUnderscore := false
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '.' || r == '-' || r == '(' || r == ')' || r == '[' || r == ']' || r == '+' {
			builder.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if r == '_' && !lastUnderscore {
			builder.WriteByte('_')
			lastUnderscore = true
			continue
		}
		if !lastUnderscore {
			builder.WriteByte('_')
			lastUnderscore = true
		}
	}
	cleaned := strings.Trim(builder.String(), " ._-")
	if cleaned == "." || cleaned == ".." {
		return ""
	}
	return cleaned
}

// ApplyFile copies data to destination inside systemDir. Existing identical
// files are reused; differing files require ApplyOptions.Overwrite. Symlinked
// directories or destinations are refused.
func ApplyFile(systemDir, destination string, data []byte, opts ApplyOptions) (ApplyResult, error) {
	if len(data) == 0 {
		return ApplyResult{}, fmt.Errorf("%w: empty data", ErrInvalidContent)
	}
	absSystemDir, err := filepath.Abs(systemDir)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("media: resolve system directory: %w", err)
	}
	info, err := os.Stat(absSystemDir)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("media: system directory unavailable: %w", err)
	}
	if !info.IsDir() {
		return ApplyResult{}, fmt.Errorf("%w: system directory is not a directory", ErrUnsafePath)
	}
	absDestination, err := filepath.Abs(destination)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("media: resolve destination: %w", err)
	}
	rel, err := filepath.Rel(absSystemDir, absDestination)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ApplyResult{}, ErrUnsafePath
	}
	gamelistPath := "./" + filepath.ToSlash(rel)

	if err := ensureSafeParent(absSystemDir, filepath.Dir(absDestination)); err != nil {
		return ApplyResult{}, err
	}

	if existing, err := os.Lstat(absDestination); err == nil {
		if existing.Mode()&os.ModeSymlink != 0 || !existing.Mode().IsRegular() {
			return ApplyResult{}, fmt.Errorf("%w: destination is not a regular file", ErrUnsafePath)
		}
		current, readErr := os.ReadFile(absDestination)
		if readErr != nil {
			return ApplyResult{}, fmt.Errorf("media: read destination: %w", readErr)
		}
		if bytes.Equal(current, data) {
			return ApplyResult{Destination: absDestination, GamelistPath: gamelistPath, AlreadyPresent: true}, nil
		}
		if !opts.Overwrite {
			return ApplyResult{}, ErrConflict
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ApplyResult{}, fmt.Errorf("media: inspect destination: %w", err)
	}

	parent := filepath.Dir(absDestination)
	temp, err := os.CreateTemp(parent, ".media-tmp-*")
	if err != nil {
		return ApplyResult{}, fmt.Errorf("media: create temp file: %w", err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = temp.Close()
			_ = os.Remove(tempPath)
		}
	}()
	if err := writeAll(temp, data); err != nil {
		return ApplyResult{}, fmt.Errorf("media: write temp file: %w", err)
	}
	if err := temp.Chmod(0o644); err != nil {
		return ApplyResult{}, fmt.Errorf("media: chmod temp file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return ApplyResult{}, fmt.Errorf("media: sync temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return ApplyResult{}, fmt.Errorf("media: close temp file: %w", err)
	}
	if err := os.Rename(tempPath, absDestination); err != nil {
		return ApplyResult{}, fmt.Errorf("media: replace destination: %w", err)
	}
	cleanup = false
	return ApplyResult{Destination: absDestination, GamelistPath: gamelistPath, Written: true}, nil
}

func ensureSafeParent(systemDir, targetDir string) error {
	rel, err := filepath.Rel(systemDir, targetDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ErrUnsafePath
	}
	if rel == "." {
		return nil
	}
	current := systemDir
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return ErrUnsafePath
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("media: inspect directory: %w", err)
			}
			if err := os.Mkdir(current, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return fmt.Errorf("media: create directory: %w", err)
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: directory component is a symlink", ErrUnsafePath)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: path component is not a directory", ErrUnsafePath)
		}
	}
	return nil
}
