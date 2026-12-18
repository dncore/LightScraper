package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
)

// ImageInfo is the decoded format and dimensions of an image payload.
type ImageInfo struct {
	Format string
	Width  int
	Height int
}

// DecodeInfo validates and reports the image format and dimensions.
func DecodeInfo(data []byte) (ImageInfo, error) {
	if len(data) == 0 {
		return ImageInfo{}, errors.New("media: empty image data")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ImageInfo{}, fmt.Errorf("%w: %v", ErrInvalidContent, err)
	}
	return ImageInfo{Format: strings.ToLower(format), Width: config.Width, Height: config.Height}, nil
}

// FitWithin downscales a JPEG or PNG image so that its longest side is at most
// maxDimension pixels. Images already within the limit are returned unchanged.
// GIF images are returned unchanged to avoid breaking animations. The stdlib
// box filter keeps the implementation dependency-free.
func FitWithin(data []byte, maxDimension int) ([]byte, ImageInfo, error) {
	info, err := DecodeInfo(data)
	if err != nil {
		return nil, ImageInfo{}, err
	}
	if maxDimension <= 0 || (info.Width <= maxDimension && info.Height <= maxDimension) || info.Format == "gif" {
		copied := append([]byte(nil), data...)
		return copied, info, nil
	}
	source, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ImageInfo{}, fmt.Errorf("%w: %v", ErrInvalidContent, err)
	}
	width, height := fitDimensions(info.Width, info.Height, maxDimension)
	scaled := downscaleBox(source, width, height)

	var buffer bytes.Buffer
	switch format {
	case "png":
		if err := png.Encode(&buffer, scaled); err != nil {
			return nil, ImageInfo{}, fmt.Errorf("media: encode png: %w", err)
		}
	case "jpeg":
		if err := jpeg.Encode(&buffer, scaled, &jpeg.Options{Quality: 85}); err != nil {
			return nil, ImageInfo{}, fmt.Errorf("media: encode jpeg: %w", err)
		}
	default:
		return nil, ImageInfo{}, fmt.Errorf("%w: cannot resize format %s", ErrUnsupported, format)
	}
	outInfo := ImageInfo{Format: strings.ToLower(format), Width: width, Height: height}
	return buffer.Bytes(), outInfo, nil
}

func fitDimensions(width, height, maxDimension int) (int, int) {
	if width >= height {
		scaledWidth := maxDimension
		scaledHeight := int(float64(height)*float64(maxDimension)/float64(width) + 0.5)
		if scaledHeight < 1 {
			scaledHeight = 1
		}
		return scaledWidth, scaledHeight
	}
	scaledHeight := maxDimension
	scaledWidth := int(float64(width)*float64(maxDimension)/float64(height) + 0.5)
	if scaledWidth < 1 {
		scaledWidth = 1
	}
	return scaledWidth, scaledHeight
}

// downscaleBox averages all source pixels covered by each destination pixel.
func downscaleBox(src image.Image, dstWidth, dstHeight int) *image.RGBA {
	bounds := src.Bounds()
	srcWidth, srcHeight := bounds.Dx(), bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	for y := 0; y < dstHeight; y++ {
		y0 := y * srcHeight / dstHeight
		y1 := (y + 1) * srcHeight / dstHeight
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > srcHeight {
			y1 = srcHeight
		}
		for x := 0; x < dstWidth; x++ {
			x0 := x * srcWidth / dstWidth
			x1 := (x + 1) * srcWidth / dstWidth
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > srcWidth {
				x1 = srcWidth
			}
			var rSum, gSum, bSum, aSum uint64
			var count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, b, a := src.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					rSum += uint64(r)
					gSum += uint64(g)
					bSum += uint64(b)
					aSum += uint64(a)
					count++
				}
			}
			if count == 0 {
				continue
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(rSum / count >> 8),
				G: uint8(gSum / count >> 8),
				B: uint8(bSum / count >> 8),
				A: uint8(aSum / count >> 8),
			})
		}
	}
	return dst
}
