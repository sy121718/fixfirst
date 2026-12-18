package browser

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

// PixelDiffSummary 是两次同视口截图的像素级回归比较结果。
type PixelDiffSummary struct {
	ChangedPixels int             `json:"changedPixels"`
	Bounds        image.Rectangle `json:"bounds"`
	ExpectedPath  string          `json:"expectedPath,omitempty"`
	ActualPath    string          `json:"actualPath,omitempty"`
	DiffPath      string          `json:"diffPath,omitempty"`
}

// PixelDiff 比较两张 PNG 截图，返回差异像素数、最小外接框及透明底红标差异图。
func PixelDiff(before, after []byte) (int, image.Rectangle, *image.NRGBA, error) {
	a, err := png.Decode(bytes.NewReader(before))
	if err != nil {
		return 0, image.Rectangle{}, nil, fmt.Errorf("基线截图解码失败: %w", err)
	}
	if bytes.Equal(before, after) {
		return 0, image.Rectangle{}, nil, nil
	}
	b, err := png.Decode(bytes.NewReader(after))
	if err != nil {
		return 0, image.Rectangle{}, nil, fmt.Errorf("当前截图解码失败: %w", err)
	}
	if a.Bounds() != b.Bounds() {
		return 0, image.Rectangle{}, nil, fmt.Errorf("视口大小不一致: %v / %v", a.Bounds(), b.Bounds())
	}
	var rect image.Rectangle
	var diff *image.NRGBA
	count := 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			ar, ag, ab, aa := a.At(x, y).RGBA()
			br, bg, bb, ba := b.At(x, y).RGBA()
			if ar == br && ag == bg && ab == bb && aa == ba {
				continue
			}
			if diff == nil {
				diff = image.NewNRGBA(a.Bounds())
			}
			diff.SetNRGBA(x, y, color.NRGBA{R: 255, B: 96, A: 255})
			rect = rect.Union(image.Rect(x, y, x+1, y+1))
			count++
		}
	}
	return count, rect, diff, nil
}

// SavePixelDiff 对比截图并在有差异且指定 dir 时将 expected/actual/diff 落盘（0700/0600）。
func SavePixelDiff(dir, name string, before, after []byte) (PixelDiffSummary, error) {
	count, rect, diff, err := PixelDiff(before, after)
	if err != nil {
		return PixelDiffSummary{}, err
	}
	summary := PixelDiffSummary{ChangedPixels: count, Bounds: rect}
	if count == 0 || dir == "" {
		return summary, nil
	}
	base := filepath.Base(name)
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "visual-diff"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return summary, err
	}
	expPath := filepath.Join(dir, base+"-expected.png")
	actPath := filepath.Join(dir, base+"-actual.png")
	if err := os.WriteFile(expPath, before, 0o600); err != nil {
		return summary, err
	}
	if err := os.WriteFile(actPath, after, 0o600); err != nil {
		return summary, err
	}
	summary.ExpectedPath = expPath
	summary.ActualPath = actPath
	if diff != nil {
		var buf bytes.Buffer
		if err := png.Encode(&buf, diff); err != nil {
			return summary, err
		}
		diffPath := filepath.Join(dir, base+"-diff.png")
		if err := os.WriteFile(diffPath, buf.Bytes(), 0o600); err != nil {
			return summary, err
		}
		summary.DiffPath = diffPath
	}
	return summary, nil
}
