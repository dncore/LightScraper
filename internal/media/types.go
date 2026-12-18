// Package media downloads, validates, caches, resizes and applies provider
// media to a system directory. It never follows user-controlled paths outside
// the configured cache or system directory and never overwrites an existing
// media file unless the caller explicitly opts in.
package media

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

var (
	ErrInvalidURL     = errors.New("media: invalid URL")
	ErrUnsafeURL      = errors.New("media: URL is not allowed")
	ErrNotFound       = errors.New("media: remote file not found")
	ErrRateLimited    = errors.New("media: remote rate limit exceeded")
	ErrUpstream       = errors.New("media: remote server error")
	ErrHTTPStatus     = errors.New("media: unexpected HTTP status")
	ErrTooLarge       = errors.New("media: file exceeds size limit")
	ErrInvalidContent = errors.New("media: content is not valid for this media type")
	ErrUnsupported    = errors.New("media: unsupported media type")
	ErrConflict       = errors.New("media: destination already exists with different content")
	ErrUnsafePath     = errors.New("media: path escapes destination directory")
)

// Download is a fully validated media payload.
type Download struct {
	Data        []byte
	ContentType string
	Extension   string
	SHA256      string
	Size        int64
	Width       int // images only, 0 otherwise
	Height      int // images only, 0 otherwise
}

// StoredFile describes one media file in the cache.
type StoredFile struct {
	// RelativePath is relative to the cache root and uses forward slashes.
	RelativePath string
	Extension    string
	ContentType  string
	SHA256       string
	Size         int64
	Width        int
	Height       int
}

// imageTypes lists media types that are decoded and validated as images.
var imageTypes = map[metadata.MediaType]bool{
	metadata.MediaImage:     true,
	metadata.MediaThumbnail: true,
	metadata.MediaMarquee:   true,
	metadata.MediaFanart:    true,
	metadata.MediaTitleshot: true,
	metadata.MediaBoxart:    true,
	metadata.MediaBoxback:   true,
	metadata.MediaWheel:     true,
	metadata.MediaCartridge: true,
	metadata.MediaBezel:     true,
	metadata.MediaMap:       true,
	metadata.MediaMix:       true,
}

// IsImage reports whether mediaType is validated as an image.
func IsImage(mediaType metadata.MediaType) bool {
	return imageTypes[mediaType]
}

// Known reports whether mediaType can be downloaded or cached.
func Known(mediaType metadata.MediaType) bool {
	return mediaType.IsValid()
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// NewDownload builds a Download from transformed bytes (for example after
// image resizing), computing its size and SHA-256.
func NewDownload(data []byte, contentType, extension string, width, height int) Download {
	copied := append([]byte(nil), data...)
	return Download{
		Data:        copied,
		ContentType: contentType,
		Extension:   extension,
		SHA256:      hashBytes(copied),
		Size:        int64(len(copied)),
		Width:       width,
		Height:      height,
	}
}
