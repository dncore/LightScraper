package media

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

func bytesReader(data []byte) *strings.Reader {
	return strings.NewReader(string(data))
}

func TestMediaDestinationMapping(t *testing.T) {
	systemDir := t.TempDir()
	cases := []struct {
		mediaType metadata.MediaType
		subdir    string
		ext       string
	}{
		{metadata.MediaImage, "images", "png"},
		{metadata.MediaBoxart, "images", "jpg"},
		{metadata.MediaVideo, "videos", "mp4"},
		{metadata.MediaManual, "manuals", "pdf"},
		{metadata.MediaMap, "maps", "png"},
		{metadata.MediaMix, "images", "png"},
	}
	for _, tc := range cases {
		dest, rel, err := MediaDestination(systemDir, tc.mediaType, "sub/My Game (USA).nes", tc.ext)
		if err != nil {
			t.Fatalf("%s: %v", tc.mediaType, err)
		}
		if !strings.HasPrefix(rel, "./"+tc.subdir+"/") || !strings.HasSuffix(rel, "-"+string(tc.mediaType)+"."+tc.ext) {
			t.Errorf("%s rel=%q", tc.mediaType, rel)
		}
		if strings.Contains(rel, "sub/") {
			t.Errorf("subdirectory must be flattened: %q", rel)
		}
		if relCheck, err := filepath.Rel(systemDir, dest); err != nil || strings.HasPrefix(relCheck, "..") {
			t.Errorf("destination escapes systemDir: %s", dest)
		}
	}
}

func TestMediaDestinationSanitizesUnsafeAndLongNames(t *testing.T) {
	systemDir := t.TempDir()
	dest, rel, err := MediaDestination(systemDir, metadata.MediaImage, "../../etc/passwd.nes", "png")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rel, "..") {
		t.Fatalf("traversal survived sanitization: %s", rel)
	}
	if filepath.Dir(dest) != filepath.Join(systemDir, "images") {
		t.Fatalf("destination escaped images dir: %s", dest)
	}

	_, rel, err = MediaDestination(systemDir, metadata.MediaImage, "Écran 日本語 (J).nes", "png")
	if err != nil || !strings.Contains(rel, "Écran 日本語 (J)-image.png") {
		t.Fatalf("unicode name rel=%q err=%v", rel, err)
	}

	longName := strings.Repeat("あ", 200) + ".nes"
	_, rel, err = MediaDestination(systemDir, metadata.MediaImage, longName, "png")
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(rel) > 120 || len(filepath.Base(rel)) > 120 {
		t.Fatalf("long name not bounded: len=%d", len(rel))
	}

	if _, _, err := MediaDestination(systemDir, metadata.MediaImage, "game.nes", "../png"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsafe extension err=%v", err)
	}
	if _, _, err := MediaDestination(systemDir, metadata.MediaType("bogus"), "game.nes", "png"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported type err=%v", err)
	}
}

func TestApplyFileCreatesAndHandlesConflicts(t *testing.T) {
	systemDir := t.TempDir()
	data := makePNGColor(t)
	dest, gamelistPath, err := MediaDestination(systemDir, metadata.MediaImage, "nested/Game.nes", "png")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ApplyFile(systemDir, dest, data, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Written || result.AlreadyPresent || result.GamelistPath != gamelistPath {
		t.Fatalf("result=%+v", result)
	}
	onDisk, err := os.ReadFile(dest)
	if err != nil || !bytesEqual(onDisk, data) {
		t.Fatalf("written data mismatch: %v", err)
	}

	// Identical existing file is reused without writing.
	result, err = ApplyFile(systemDir, dest, data, ApplyOptions{})
	if err != nil || !result.AlreadyPresent || result.Written {
		t.Fatalf("reuse result=%+v err=%v", result, err)
	}

	// Different existing file is a conflict unless overwrite is explicit.
	other := makePNG(t, 8, 8, colorBlue, colorRed)
	if _, err := ApplyFile(systemDir, dest, other, ApplyOptions{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict err=%v", err)
	}
	still, _ := os.ReadFile(dest)
	if !bytesEqual(still, data) {
		t.Fatal("conflict modified existing file")
	}
	if _, err := ApplyFile(systemDir, dest, other, ApplyOptions{Overwrite: true}); err != nil {
		t.Fatalf("explicit overwrite: %v", err)
	}
	replaced, _ := os.ReadFile(dest)
	if !bytesEqual(replaced, other) {
		t.Fatal("overwrite did not replace file")
	}
}

func TestApplyFileRejectsSymlinkAndOutsidePaths(t *testing.T) {
	systemDir := t.TempDir()
	outside := t.TempDir()
	data := makePNGColor(t)

	// Destination outside systemDir.
	if _, err := ApplyFile(systemDir, filepath.Join(outside, "x.png"), data, ApplyOptions{}); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("outside err=%v", err)
	}

	// Symlink destination.
	target := filepath.Join(outside, "real.png")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(systemDir, "link.png")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := ApplyFile(systemDir, link, data, ApplyOptions{Overwrite: true}); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("symlink destination err=%v", err)
	}

	// Symlink directory component.
	if err := os.Symlink(outside, filepath.Join(systemDir, "images")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	dest := filepath.Join(systemDir, "images", "x.png")
	if _, err := ApplyFile(systemDir, dest, data, ApplyOptions{}); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("symlink directory err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "x.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("write escaped through symlinked directory")
	}
}

func TestApplyFileRejectsMissingSystemDirectoryAndEmptyData(t *testing.T) {
	if _, err := ApplyFile(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "x.png"), []byte{1}, ApplyOptions{}); err == nil {
		t.Fatal("missing system directory should fail")
	}
	if _, err := ApplyFile(t.TempDir(), filepath.Join(t.TempDir(), "x.png"), nil, ApplyOptions{}); !errors.Is(err, ErrInvalidContent) {
		t.Fatal("empty data should fail")
	}
}
