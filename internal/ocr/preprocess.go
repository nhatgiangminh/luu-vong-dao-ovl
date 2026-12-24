package ocr

import "image"

const (
	// Upscale small PoE2 ground label captures 2x so Windows.Media.Ocr sees tall, crisp glyphs.
	upscaleFactor = 2
	// Tight percentile clipping bounds (0.2% / 99.8%, ~75px on 420x90) filter stray HDR specular
	// outliers while preserving thin short currency text strokes (< 2% of capture area).
	lowClipFraction  = 0.002
	highClipFraction = 0.998
)

// PrepareForOCR converts src into two contrast-stretched, 2x-upscaled grayscale variants
// (normal and inverted) completely independent of custom loot filter RGB colors.
// It inspects the center strip luminance (where the ground label under the cursor sits)
// so `primary` always presents dark text on a bright background for optimal Windows.Media.Ocr accuracy,
// and `secondary` provides the opposite polarity fallback.
func PrepareForOCR(src image.Image) (primary *image.Gray, secondary *image.Gray) {
	if src == nil || src.Bounds().Empty() {
		empty := image.NewGray(image.Rectangle{})
		return empty, empty
	}

	// Step 1: Convert RGBA/any image (including sub-images with non-zero Bounds().Min)
	// into a 0-based grayscale buffer and collect a luminance histogram.
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	gray := image.NewGray(image.Rect(0, 0, w, h))
	var hist [256]int

	for y := 0; y < h; y++ {
		rowOff := y * gray.Stride
		for x := 0; x < w; x++ {
			r, g, b, _ := src.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			// Standard BT.601 luminance scaled back to [0, 255].
			lum := uint8((299*(r>>8) + 587*(g>>8) + 114*(b>>8)) / 1000)
			gray.Pix[rowOff+x] = lum
			hist[lum]++
		}
	}

	// Step 2: Stretch contrast between the 0.2nd and 99.8th luminance percentiles so both dim
	// dark-theme labels and bright HDR-mapped labels reach full black-to-white contrast without
	// erasing thin label strokes.
	totalPixels := w * h
	lo, hi := percentileBounds(hist, totalPixels)
	stretchGray(gray, lo, hi)

	// Step 3: Estimate background polarity from the inner center band (middle 50% W x 40% H)
	// after contrast stretching. Dark-background labels (Obsidian & Gold T2-T5, PoE2 defaults)
	// have mean < 128 and benefit from inversion; bright plates (T1 Gold, NeverSink white) have mean >= 128.
	centerMean := centerBandMean(gray)

	// Step 4: Upscale 2x with bilinear interpolation and produce the inverted twin.
	normal := upscaleBilinear2x(gray)
	inverted := invertGray(normal)

	if centerMean < 128 {
		return inverted, normal
	}
	return normal, inverted
}

func percentileBounds(hist [256]int, total int) (lo uint8, hi uint8) {
	if total <= 0 {
		return 0, 255
	}
	loTarget := int(float64(total) * lowClipFraction)
	hiTarget := int(float64(total) * highClipFraction)
	if hiTarget >= total {
		hiTarget = total - 1
	}

	acc := 0
	foundLo := false
	for v := 0; v < 256; v++ {
		acc += hist[v]
		if !foundLo && acc > loTarget {
			lo = uint8(v)
			foundLo = true
		}
		if acc > hiTarget {
			hi = uint8(v)
			break
		}
	}
	if hi <= lo {
		return 0, 255
	}
	return lo, hi
}

func stretchGray(img *image.Gray, lo, hi uint8) {
	span := int(hi) - int(lo)
	if span <= 0 {
		return
	}
	// Precompute a 256-entry LUT so stretching is O(N) with zero float divisions per pixel.
	var lut [256]uint8
	for v := 0; v < 256; v++ {
		switch {
		case v <= int(lo):
			lut[v] = 0
		case v >= int(hi):
			lut[v] = 255
		default:
			lut[v] = uint8(((v - int(lo)) * 255) / span)
		}
	}
	for i, px := range img.Pix {
		img.Pix[i] = lut[px]
	}
}

func centerBandMean(img *image.Gray) float64 {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == 0 || h == 0 {
		return 0
	}
	x0, x1 := w/4, (w*3)/4
	y0, y1 := (h*3)/10, (h*7)/10
	if x1 <= x0 {
		x0, x1 = 0, w
	}
	if y1 <= y0 {
		y0, y1 = 0, h
	}

	var sum int64
	var count int64
	for y := y0; y < y1; y++ {
		row := y * img.Stride
		for x := x0; x < x1; x++ {
			sum += int64(img.Pix[row+x])
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return float64(sum) / float64(count)
}

func upscaleBilinear2x(src *image.Gray) *image.Gray {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := sw*upscaleFactor, sh*upscaleFactor
	dst := image.NewGray(image.Rect(0, 0, dw, dh))

	for dy := 0; dy < dh; dy++ {
		sy := dy / upscaleFactor
		syNext := sy + 1
		if syNext >= sh {
			syNext = sh - 1
		}
		yOdd := dy%upscaleFactor == 1

		row0 := sy * src.Stride
		row1 := syNext * src.Stride
		dstRow := dy * dst.Stride

		for dx := 0; dx < dw; dx++ {
			sx := dx / upscaleFactor
			sxNext := sx + 1
			if sxNext >= sw {
				sxNext = sw - 1
			}
			xOdd := dx%upscaleFactor == 1

			c00 := int(src.Pix[row0+sx])
			if !xOdd && !yOdd {
				dst.Pix[dstRow+dx] = uint8(c00)
				continue
			}
			c10 := int(src.Pix[row0+sxNext])
			c01 := int(src.Pix[row1+sx])
			c11 := int(src.Pix[row1+sxNext])

			switch {
			case xOdd && !yOdd:
				dst.Pix[dstRow+dx] = uint8((c00 + c10) / 2)
			case !xOdd && yOdd:
				dst.Pix[dstRow+dx] = uint8((c00 + c01) / 2)
			default:
				dst.Pix[dstRow+dx] = uint8((c00 + c10 + c01 + c11) / 4)
			}
		}
	}
	return dst
}

func invertGray(src *image.Gray) *image.Gray {
	dst := image.NewGray(src.Bounds())
	for i, px := range src.Pix {
		dst.Pix[i] = 255 - px
	}
	return dst
}
