package media

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

func sampleDownload(t *testing.T) Download {
	t.Helper()
	data := makePNGColor(t)
	return Download{
		Data: data, ContentType: "image/png", Extension: "png",
		SHA256: hashBytes(data), Size: int64(len(data)), Width: 8, Height: 8,
	}
}

func TestCachePutResolveReadRemove(t *testing.T) {
	cache, err := NewCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	download := sampleDownload(t)
	stored, err := cache.Put("nes", metadata.MediaImage, download)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored.RelativePath, "nes/") || !strings.HasSuffix(stored.RelativePath, ".png") {
		t.Fatalf("unexpected relative path: %s", stored.RelativePath)
	}
	if stored.SHA256 != download.SHA256 || stored.Size != download.Size || stored.Width != 8 {
		t.Fatalf("stored = %+v", stored)
	}
	full, err := cache.Resolve(stored.RelativePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("cache file mode = %o want 600", info.Mode().Perm())
	}
	readBack, err := cache.Read(stored.RelativePath)
	if err != nil || !bytesEqual(readBack, download.Data) {
		t.Fatalf("readback mismatch err=%v", err)
	}

	// Same content again reuses the same path.
	again, err := cache.Put("nes", metadata.MediaImage, download)
	if err != nil || again.RelativePath != stored.RelativePath {
		t.Fatalf("second put=%+v err=%v", again, err)
	}

	if err := cache.Remove(stored.RelativePath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(full); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file not removed: %v", err)
	}
	if err := cache.Remove(stored.RelativePath); err != nil {
		t.Fatalf("removing missing entry should be ok: %v", err)
	}
}

func TestCacheRepairsCorruptExistingEntry(t *testing.T) {
	cache, _ := NewCache(t.TempDir())
	download := sampleDownload(t)
	stored, err := cache.Put("snes", metadata.MediaImage, download)
	if err != nil {
		t.Fatal(err)
	}
	full, _ := cache.Resolve(stored.RelativePath)
	if err := os.WriteFile(full, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Put("snes", metadata.MediaImage, download); err != nil {
		t.Fatal(err)
	}
	readBack, _ := os.ReadFile(full)
	if !bytesEqual(readBack, download.Data) {
		t.Fatal("corrupt entry was not repaired")
	}
}

func TestCacheRejectsUnsafePathsAndInputs(t *testing.T) {
	cache, _ := NewCache(t.TempDir())
	for _, bad := range []string{"", "../escape.png", "nes/../../escape.png", "/abs/path.png"} {
		if _, err := cache.Resolve(bad); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("Resolve(%q) err=%v", bad, err)
		}
	}
	download := sampleDownload(t)
	if _, err := cache.Put("nes", metadata.MediaType("bogus"), download); !errors.Is(err, ErrUnsupported) {
		t.Errorf("bogus media type err=%v", err)
	}
	badExt := download
	badExt.Extension = "../png"
	if _, err := cache.Put("nes", metadata.MediaImage, badExt); !errors.Is(err, ErrUnsupported) {
		t.Errorf("bad extension err=%v", err)
	}
	empty := download
	empty.Data = nil
	empty.Size = 0
	if _, err := cache.Put("nes", metadata.MediaImage, empty); !errors.Is(err, ErrInvalidContent) {
		t.Errorf("empty err=%v", err)
	}
	mismatch := download
	mismatch.Size = 1
	if _, err := cache.Put("nes", metadata.MediaImage, mismatch); !errors.Is(err, ErrInvalidContent) {
		t.Errorf("size mismatch err=%v", err)
	}
	if _, err := NewCache(""); err == nil {
		t.Error("empty cache root should fail")
	}
}

func TestSafeSystemDirName(t *testing.T) {
	cases := map[string]string{
		"nes": "nes", "SNES": "snes", "sega mega drive": "sega_mega_drive",
		"../escape": "escape", "": "system",
	}
	for input, want := range cases {
		if got := SafeSystemDirName(input); got != want {
			t.Errorf("SafeSystemDirName(%q)=%q want %q", input, got, want)
		}
	}
	for _, input := range []string{"!!!", "..", "../../"} {
		if got := SafeSystemDirName(input); !strings.HasPrefix(got, "system-") {
			t.Errorf("SafeSystemDirName(%q)=%q want hashed system fallback", input, got)
		}
	}
	long := SafeSystemDirName(strings.Repeat("a", 200))
	if len(long) != 64 {
		t.Fatalf("long system name length=%d", len(long))
	}
}

func TestCacheRootIsAbsolute(t *testing.T) {
	cache, err := NewCache(filepath.Join("relative", "cache"))
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(cache.Root()) {
		t.Fatalf("root not absolute: %s", cache.Root())
	}
}
