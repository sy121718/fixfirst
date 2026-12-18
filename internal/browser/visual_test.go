package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

func makeSolidPNG(t *testing.T, w, h int, c color.NRGBA, mutate func(*image.NRGBA)) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	if mutate != nil {
		mutate(img)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPixelDiffAndSave(t *testing.T) {
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	blue := color.NRGBA{R: 0, G: 95, B: 204, A: 255}
	base := makeSolidPNG(t, 16, 16, white, nil)

	// 1. 完全一致时返回 0 差异
	count, rect, diff, err := PixelDiff(base, base)
	if err != nil || count != 0 || !rect.Empty() || diff != nil {
		t.Fatalf("相同截图不应有差异: count=%d rect=%v err=%v", count, rect, err)
	}

	// 2. 修改 2x2 区域时精确返回 4 像素和最小外接框，并写出 expected/actual/diff PNG
	changed := makeSolidPNG(t, 16, 16, white, func(img *image.NRGBA) {
		img.SetNRGBA(4, 5, blue)
		img.SetNRGBA(5, 5, blue)
		img.SetNRGBA(4, 6, blue)
		img.SetNRGBA(5, 6, blue)
	})
	dir := t.TempDir()
	summary, err := SavePixelDiff(dir, "homepage", base, changed)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ChangedPixels != 4 || summary.Bounds != image.Rect(4, 5, 6, 7) {
		t.Fatalf("像素差异统计异常: %+v", summary)
	}
	for _, path := range []string{summary.ExpectedPath, summary.ActualPath, summary.DiffPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("差异证据文件未写出 %s: %v", path, err)
		}
	}

	// 3. 视口大小不一致报错
	otherSize := makeSolidPNG(t, 8, 8, white, nil)
	if _, _, _, err := PixelDiff(base, otherSize); err == nil {
		t.Fatal("不同尺寸截图应报错")
	}
}

func TestBuildVisualAuditExpressionAndTool(t *testing.T) {
	// 1. 非法 M3 角色被拒绝
	if _, err := buildVisualAuditExpression("p", "invalid-role", false); err == nil {
		t.Fatal("未知 M3 角色必须报错")
	}
	expr, err := buildVisualAuditExpression(".seo-summary-card p", "body", true)
	if err != nil || !strings.Contains(expr, "inspectVisualPage") || !strings.Contains(expr, `".seo-summary-card p"`) {
		t.Fatalf("表达式构造异常: %v", err)
	}

	// 2. 通过模拟 CDP 桥端到端验证 browser.visual.audit
	mgr := NewManager(func(context.Context) (io.ReadWriteCloser, error) {
		clientSide, serverSide := net.Pipe()
		go func() {
			defer serverSide.Close()
			var hello Hello
			hello.Type = "hello"
			hello.Protocol = ProtocolVersion
			hello.Browser = "chrome"
			hello.Capabilities = []string{"cdp.session"}
			_ = WriteFrame(serverSide, hello)
			for {
				raw, err := ReadFrame(serverSide)
				if err != nil {
					return
				}
				var req Request
				if err := json.Unmarshal(raw, &req); err != nil {
					return
				}
				var payload any
				if req.Method == "cdp" {
					var p struct {
						Params struct {
							Expression string `json:"expression"`
						} `json:"params"`
					}
					_ = json.Unmarshal(req.Params, &p)
					if p.Params.Expression == "location.href" {
						payload = map[string]any{"result": map[string]any{"type": "string", "value": "https://example.com/blog/test/"}}
					} else {
						payload = map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
							"viewportWidth": 390,
							"scrollWidth":   420,
							"measured":      12,
							"cls":           0.14,
							"errors":        []string{"整页横向溢出 420 > 390", "a.btn[0] rgb(0, 132, 255) / rgb(255,255,255) 对比度 3.65 < 4.5"},
							"advice":        []string{"p[1] body 12px/14px，建议字号 >= 12px，行高 >= 1.35x"},
							"review":        []string{"h2[0] 复杂背景或文字阴影需人工/视觉模型复核"},
							"brokenImages":  []string{"https://example.com/missing.webp"},
							"layoutShifts":  []map[string]any{{"value": 0.14, "startTimeMs": 620, "sources": []string{"div.hero"}}},
						}}}
					}
				}
				_ = WriteFrame(serverSide, map[string]any{"id": req.ID, "result": payload})
			}
		}()
		return clientSide, nil
	})
	mgr.SetEnabled(true)
	defer mgr.SetEnabled(false)
	if _, err := mgr.Connect(context.Background()); err != nil {
		t.Fatalf("连接模拟浏览器桥失败: %v", err)
	}

	tools := &Tools{
		Manager: mgr,
		Policy:  NewPolicy(map[int64]bool{7: true}),
	}
	res, err := tools.visualAudit(context.Background(), contracts.Request{
		Params: json.RawMessage(`{"siteId":1,"tabId":7,"domain":"example.com","selector":"main","role":"body","checkInteractive":true}`),
	})
	if err != nil {
		t.Fatalf("visualAudit 调用失败: %v", err)
	}
	if res.Status != contracts.StatusPartial || len(res.Warnings) != 2 {
		t.Fatalf("有视觉硬错时应返回 partial 与错误列表: %+v", res)
	}
	var report VisualReport
	if err := json.Unmarshal(res.Data, &report); err != nil {
		t.Fatalf("解析报告失败: %v", err)
	}
	if report.Measured != 12 || report.CLS != 0.14 || len(report.BrokenImages) != 1 || len(report.LayoutShifts) != 1 {
		t.Fatalf("视觉报告字段异常: %+v", report)
	}
}
