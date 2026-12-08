package crawl

import (
	"strings"
	"testing"
)

// metadataPage 构造只有 title 与 description 的最小页面。
func metadataPage(title, description string) *parsedPage {
	return parseHTML(`<html><head><title>`+title+`</title>
<meta name="description" content="`+description+`"></head><body></body></html>`,
		"https://example.com/")
}

func TestEstimatePixelWidthCharacterClasses(t *testing.T) {
	narrow := EstimatePixelWidth("iiii")
	regular := EstimatePixelWidth("nnnn")
	wide := EstimatePixelWidth("WWWW")
	if !(narrow < regular && regular < wide) {
		t.Fatalf("窄字符 < 常规 < 宽大写 不成立: %d / %d / %d", narrow, regular, wide)
	}
	// 空格比常规字符窄，但不能为零。
	if space := EstimatePixelWidth(" "); space <= 0 || space >= regular {
		t.Fatalf("空格的估算宽度异常: %d", space)
	}
	if EstimatePixelWidth("") != 0 {
		t.Fatal("空文本宽度应为 0")
	}
}

func TestEstimatePixelWidthCJK(t *testing.T) {
	latinPerChar := float64(EstimatePixelWidth("abcde")) / 5
	cjkPerChar := float64(EstimatePixelWidth("中文字符宽")) / 5
	ratio := cjkPerChar / latinPerChar
	if ratio < 1.8 || ratio > 2.0 {
		t.Fatalf("CJK/常规 Latin 宽度比应在 1.8–2.0 之间，实得 %.2f", ratio)
	}
	// 全角标点按 CJK 宽度计算。
	if EstimatePixelWidth("，。") <= EstimatePixelWidth("a.") {
		t.Fatal("全角标点应显著宽于半角")
	}
}

func TestMetadataCJKTitleTooLong(t *testing.T) {
	// 中文 32 字：字符数未超过 60，但像素宽度已超过 Google 标题显示上限。
	check := CheckMetadata(metadataPage(strings.Repeat("中", 32), strings.Repeat("描", 40)))
	if check.TitleChars != 32 {
		t.Fatalf("TitleChars 统计不符: %d", check.TitleChars)
	}
	if check.TitlePixelWidth <= 600 {
		t.Fatalf("32 字中文标题的像素宽度应超过 600px，实得 %d", check.TitlePixelWidth)
	}
	if !check.TitleTooLong {
		t.Fatalf("中文 32 字标题应告警过长: %+v", check)
	}

	short := CheckMetadata(metadataPage(strings.Repeat("中", 20), strings.Repeat("描", 40)))
	if short.TitleTooLong {
		t.Fatalf("中文 20 字标题不应告警: %+v", short)
	}
}

func TestMetadataEnglishTitleBoundary(t *testing.T) {
	// 英文 55 字符：字符数与像素宽度都在阈值内，不能误报。
	check := CheckMetadata(metadataPage(strings.Repeat("a", 55), strings.Repeat("d", 120)))
	if check.TitleTooLong || check.DescriptionTooLong {
		t.Fatalf("英文 55 字符标题与 120 字符描述不应告警: %+v", check)
	}
	if check.TitleChars != 55 || check.DescriptionChars != 120 {
		t.Fatalf("字符数统计不符: %+v", check)
	}

	if long := CheckMetadata(metadataPage(strings.Repeat("a", 61), strings.Repeat("d", 120))); !long.TitleTooLong {
		t.Fatalf("英文 61 字符标题应告警: %+v", long)
	}
}

func TestMetadataPixelWidthExceedsRuneless(t *testing.T) {
	// 全大写 57 字符：字符数未超 60，但像素宽度超过 600px。
	title := strings.Repeat("W", 57)
	check := CheckMetadata(metadataPage(title, strings.Repeat("d", 100)))
	if check.TitleChars > titleCharLimit {
		t.Fatalf("用例前提不成立: %d", check.TitleChars)
	}
	if !check.TitleTooLong {
		t.Fatalf("宽字符标题应按像素宽度告警: %+v", check)
	}
}

func TestMetadataDescriptionBoundary(t *testing.T) {
	// 160 字符是旧语义边界：正好 160 不告警，161 告警。
	at := CheckMetadata(metadataPage(strings.Repeat("a", 30), strings.Repeat("d", 160)))
	if at.DescriptionTooLong {
		t.Fatalf("160 字符描述不应告警: %+v", at)
	}
	over := CheckMetadata(metadataPage(strings.Repeat("a", 30), strings.Repeat("d", 161)))
	if !over.DescriptionTooLong {
		t.Fatalf("161 字符描述应告警: %+v", over)
	}

	// 中文描述：80 字未超像素阈值，90 字超过。
	eighty := CheckMetadata(metadataPage("标题", strings.Repeat("描", 80)))
	if eighty.DescriptionTooLong {
		t.Fatalf("中文 80 字描述不应告警: %+v", eighty)
	}
	ninety := CheckMetadata(metadataPage("标题", strings.Repeat("描", 90)))
	if !ninety.DescriptionTooLong {
		t.Fatalf("中文 90 字描述应告警: %+v", ninety)
	}
	if ninety.DescriptionPixelWidth <= eighty.DescriptionPixelWidth {
		t.Fatalf("描述像素宽度应随长度增长: %d / %d", eighty.DescriptionPixelWidth, ninety.DescriptionPixelWidth)
	}
}

func TestMetadataMissingFields(t *testing.T) {
	check := CheckMetadata(parseHTML(`<html><head></head><body></body></html>`, "https://example.com/"))
	if !check.TitleMissing || !check.DescriptionMissing {
		t.Fatalf("缺失字段应被检出: %+v", check)
	}
	if check.TitleTooLong || check.DescriptionTooLong {
		t.Fatalf("缺失字段不应同时判过长: %+v", check)
	}
	if nilCheck := CheckMetadata(nil); !nilCheck.TitleMissing || !nilCheck.DescriptionMissing {
		t.Fatalf("nil 页面不应 panic 且应报告缺失: %+v", nilCheck)
	}
}
