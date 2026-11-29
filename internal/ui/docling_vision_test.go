package ui

import (
	"testing"

	"mygo-seo/internal/aicfg"
)

func TestLoadDoclingOptionsIsOptIn(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	if err := aicfg.Save(aicfg.Config{Backend: "openai", BaseURL: "https://preview.invalid", APIKey: "test-key", ChatModel: "vision-test"}); err != nil {
		t.Fatal(err)
	}
	options, err := loadDoclingOptions()
	if err != nil {
		t.Fatal(err)
	}
	if options.OCRHook != nil || options.PDFVisualHook != nil {
		t.Fatal("未启用 DoclingVision 时不应创建任何模型钩子")
	}

	if err := aicfg.Save(aicfg.Config{Backend: "openai", BaseURL: "https://preview.invalid", APIKey: "test-key", ChatModel: "vision-test", DoclingVision: true}); err != nil {
		t.Fatal(err)
	}
	options, err = loadDoclingOptions()
	if err != nil {
		t.Fatal(err)
	}
	if options.OCRHook == nil || options.PDFVisualHook == nil {
		t.Fatal("启用 DoclingVision 后应创建 OCR 与视觉钩子")
	}
	if options.MaxPDFVisualPages != doclingModelPageLimit {
		t.Fatalf("视觉页数上限 = %d，期望 %d", options.MaxPDFVisualPages, doclingModelPageLimit)
	}
}

func TestDoclingVisionRequiresChatModel(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	if err := aicfg.Save(aicfg.Config{Backend: "openai", BaseURL: "https://preview.invalid", APIKey: "test-key", DoclingVision: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDoclingOptions(); err == nil {
		t.Fatal("缺少对话模型时不应启用文档视觉增强")
	}
}
