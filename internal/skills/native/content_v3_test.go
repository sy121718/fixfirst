package native

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

func TestContentWriterAndAuditorSchemaV3(t *testing.T) {
	workDir := t.TempDir()
	registry := NewRegistry(Deps{WorkDir: workDir})
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	run := func(skill, params string) (contracts.Result, error) {
		return registry.Run(context.Background(), skill, Input{Scope: scope, Params: json.RawMessage(params)})
	}

	// 1. 初始化生成 Schema v3 骨架（run.json + brief.md + draft.html + publish-manifest.json）
	res, err := run("content-writer", `{"runDir":"v3-run","action":"init","site":"example.com","writer":"writer-a","articleFormat":"comparison"}`)
	if err != nil || res.Status != contracts.StatusComplete {
		t.Fatalf("v3 init 失败: %+v (%v)", res, err)
	}
	runDir := filepath.Join(workDir, "v3-run")
	if _, err := os.Stat(filepath.Join(runDir, "run.json")); err != nil {
		t.Fatalf("缺少 run.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "publish-manifest.json")); err != nil {
		t.Fatalf("缺少 publish-manifest.json: %v", err)
	}

	// 2. 写入完整合法的 v3 产物并通过 validate + 独立 auditor
	if err := writeContentJSON(filepath.Join(runDir, "run.json"), contentRunV3{
		SchemaVersion:  3,
		Status:         "draft",
		Site:           "example.com",
		ArticleFormat:  "comparison",
		People:         contentPeopleV3{Writer: "writer-a"},
		PolicySnapshot: map[string]string{"site.yaml": "sha256:abc", "README.md": "sha256:def"},
		UpdatedAt:      "2026-12-12T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeContentJSON(filepath.Join(runDir, "publish-manifest.json"), publishManifestV3{
		Title:             "Model A vs Model B Battery & Specs Comparison",
		MetaDescription:   strings.Repeat("Clear verified comparison of battery capacity and specs. ", 2),
		Slug:              "model-a-vs-model-b-comparison",
		FocusKeyword:      "model a vs model b",
		SecondaryKeywords: []string{"battery life", "charging speed"},
	}); err != nil {
		t.Fatal(err)
	}
	validHTML := `<div class="seo-summary-card"><p>Quick verdict: Model A lasts longer.</p></div><h2>Battery Capacity</h2><p>Model A carries a 1000mAh cell while Model B uses 800mAh.</p>`
	if err := os.WriteFile(filepath.Join(runDir, "draft.html"), []byte(validHTML), 0o644); err != nil {
		t.Fatal(err)
	}

	validated, err := run("content-writer", `{"runDir":"v3-run","action":"validate"}`)
	if err != nil || validated.Status != contracts.StatusComplete {
		t.Fatalf("合法 v3 产物应通过门禁: %+v (%v)", validated, err)
	}

	// 作者不能自审
	if _, err := run("content-auditor", `{"runDir":"v3-run","auditor":"writer-a","role":"auditor"}`); err == nil {
		t.Fatal("writer 自审必须失败")
	}
	// 独立审核通过
	audited, err := run("content-auditor", `{"runDir":"v3-run","auditor":"auditor-b","role":"auditor"}`)
	if err != nil || audited.Status != contracts.StatusComplete {
		t.Fatalf("独立审核应通过: %+v (%v)", audited, err)
	}

	// 3. 拦截正文 <h1>、残留 (C1) 与伪造亲测表述
	badHTML := `<h1>Bad</h1><p>We tested this device (C1).</p>`
	if err := os.WriteFile(filepath.Join(runDir, "draft.html"), []byte(badHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	badRes, err := run("content-writer", `{"runDir":"v3-run","action":"validate"}`)
	if err != nil || badRes.Status == contracts.StatusComplete {
		t.Fatalf("违规 v3 正文不应通过: %+v (%v)", badRes, err)
	}
	joined := strings.Join(badRes.Warnings, ";")
	for _, want := range []string{"<h1>", "(C1)", "第一人称实测"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("期望拦截 %q，实际错误: %s", want, joined)
		}
	}
}
