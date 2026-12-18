package media

import (
	"errors"
	"image"
	"testing"
)

func TestDecodeInfo(t *testing.T) {
	info, err := DecodeInfo(makeJPEG(t, 40, 20))
	if err != nil || info.Format != "jpeg" || info.Width != 40 || info.Height != 20 {
		t.Fatalf("jpeg info=%+v err=%v", info, err)
	}
	info, err = DecodeInfo(makeGIF(t, 12, 34))
	if err != nil || info.Format != "gif" || info.Width != 12 || info.Height != 34 {
		t.Fatalf("gif info=%+v err=%v", info, err)
	}
	if _, err := DecodeInfo([]byte("not image")); !errors.Is(err, ErrInvalidContent) {
		t.Fatalf("invalid err=%v", err)
	}
	if _, err := DecodeInfo(nil); err == nil {
		t.Fatal("empty image should fail")
	}
}

func TestFitWithinDownscalesPNGAndJPEG(t *testing.T) {
	original := makePNG(t, 800, 400, colorRed, colorBlue)
	out, info, err := FitWithin(original, 100)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 100 || info.Height != 50 || info.Format != "png" {
		t.Fatalf("info=%+v", info)
	}
	decoded, err := DecodeInfo(out)
	if err != nil || decoded.Width != 100 || decoded.Height != 50 {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	img, _, err := image.Decode(bytesReader(out))
	if err != nil {
		t.Fatal(err)
	}
	left := img.At(10, 25)
	right := img.At(90, 25)
	rL, _, bL, _ := left.RGBA()
	rR, _, bR, _ := right.RGBA()
	if !(rL > bL) || !(bR > rR) {
		t.Fatalf("colors were not preserved: left=%v right=%v", left, right)
	}

	jpegOut, jpegInfo, err := FitWithin(makeJPEG(t, 300, 600), 200)
	if err != nil {
		t.Fatal(err)
	}
	if jpegInfo.Width != 100 || jpegInfo.Height != 200 || jpegInfo.Format != "jpeg" {
		t.Fatalf("jpeg info=%+v", jpegInfo)
	}
	if decoded, err := DecodeInfo(jpegOut); err != nil || decoded.Width != 100 || decoded.Height != 200 {
		t.Fatalf("jpeg decoded=%+v err=%v", decoded, err)
	}
}

func TestFitWithinLeavesSmallAndGIFUnchanged(t *testing.T) {
	small := makePNG(t, 32, 16, colorRed, colorBlue)
	out, info, err := FitWithin(small, 100)
	if err != nil || info.Width != 32 || !bytesEqual(out, small) {
		t.Fatalf("small image changed: info=%+v err=%v", info, err)
	}
	gifBytes := makeGIF(t, 300, 300)
	out, info, err = FitWithin(gifBytes, 50)
	if err != nil || info.Width != 300 || !bytesEqual(out, gifBytes) {
		t.Fatalf("gif should be unchanged: info=%+v err=%v", info, err)
	}
	if _, _, err := FitWithin([]byte("junk"), 100); !errors.Is(err, ErrInvalidContent) {
		t.Fatalf("invalid image err=%v", err)
	}
	if _, _, err := FitWithin(makePNGColor(t), 0); err != nil {
		t.Fatalf("zero max dimension should pass through: %v", err)
	}
}

func TestFitWithinExtremeAspectRatio(t *testing.T) {
	width, height := fitDimensions(1000, 1, 10)
	if width != 10 || height != 1 {
		t.Fatalf("fitDimensions=%dx%d", width, height)
	}
	width, height = fitDimensions(1, 1000, 10)
	if width != 1 || height != 10 {
		t.Fatalf("fitDimensions=%dx%d", width, height)
	}
}
