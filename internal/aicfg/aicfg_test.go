package aicfg

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	cfg := Config{
		Backend:        " Openai ",
		BaseURL:        "https://example.test/v1/",
		APIKey:         "secret",
		EmbeddingModel: "text-embedding-3-small",
	}
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	storeDir := os.Getenv("MYGO_SEO_HOME")
	info, err := os.Stat(filepath.Join(storeDir, FileName))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("配置权限为 %o，期望 600", mode)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Backend != "openai" {
		t.Fatalf("Backend = %q", loaded.Backend)
	}
	if loaded.BaseURL != "https://example.test/v1" {
		t.Fatalf("BaseURL = %q", loaded.BaseURL)
	}
	if loaded.APIKey != "secret" {
		t.Fatalf("APIKey 未正确保存")
	}
	if loaded.TimeoutSeconds != int(30*time.Second/time.Second) {
		t.Fatalf("TimeoutSeconds = %d", loaded.TimeoutSeconds)
	}
}

func TestReadiness(t *testing.T) {
	openAI := Config{Backend: "openai", EmbeddingModel: "e", ChatModel: "c"}
	if openAI.EmbeddingReady() || openAI.ChatReady() {
		t.Fatalf("缺少密钥的 OpenAI 配置不应就绪")
	}
	openAI.APIKey = "k"
	if !openAI.EmbeddingReady() || !openAI.ChatReady() {
		t.Fatalf("OpenAI 配置应就绪")
	}
	ollama := Config{Backend: "ollama", EmbeddingModel: "e", ChatModel: "c"}
	if !ollama.EmbeddingReady() || !ollama.ChatReady() {
		t.Fatalf("Ollama 无需密钥即可就绪")
	}
	if ollama.RerankReady() {
		t.Fatalf("未配置 RerankURL 时不应就绪")
	}
}
