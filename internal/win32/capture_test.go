package win32

import (
	"image"
	"testing"
)

func TestClampCaptureRect(t *testing.T) {
	tests := []struct {
		name                           string
		cx, cy, w, h                   int
		vLeft, vTop, vWidth, vHeight   int
		want                           image.Rectangle
	}{
		{
			name:  "centered inside primary 1080p monitor",
			cx:    960, cy: 540, w: 420, h: 90,
			vLeft: 0, vTop: 0, vWidth: 1920, vHeight: 1080,
			want:  image.Rect(750, 495, 1170, 585),
		},
		{
			name:  "clamps top-left corner on single monitor",
			cx:    10, cy: 10, w: 420, h: 90,
			vLeft: 0, vTop: 0, vWidth: 1920, vHeight: 1080,
			want:  image.Rect(0, 0, 420, 90),
		},
		{
			name:  "clamps bottom-right corner on single monitor",
			cx:    1915, cy: 1075, w: 420, h: 90,
			vLeft: 0, vTop: 0, vWidth: 1920, vHeight: 1080,
			want:  image.Rect(1500, 990, 1920, 1080),
		},
		{
			name:  "supports negative multi-monitor left coordinates",
			cx:    -1900, cy: -100, w: 420, h: 90,
			vLeft: -1920, vTop: -200, vWidth: 3840, vHeight: 1280,
			want:  image.Rect(-1920, -145, -1500, -55),
		},
		{
			name:  "shrinks when requested box exceeds virtual desktop",
			cx:    100, cy: 50, w: 420, h: 90,
			vLeft: 0, vTop: 0, vWidth: 300, vHeight: 60,
			want:  image.Rect(0, 0, 300, 60),
		},
		{
			name:  "invalid dimensions return empty rectangle",
			cx:    100, cy: 50, w: 0, h: 90,
			vLeft: 0, vTop: 0, vWidth: 1920, vHeight: 1080,
			want:  image.Rectangle{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClampCaptureRect(tc.cx, tc.cy, tc.w, tc.h, tc.vLeft, tc.vTop, tc.vWidth, tc.vHeight)
			if got != tc.want {
				t.Fatalf("ClampCaptureRect() = %v, want %v", got, tc.want)
			}
		})
	}
}
