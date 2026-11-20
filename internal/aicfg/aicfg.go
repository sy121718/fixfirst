// Package aicfg 保存桌面端 AI 提供方配置。
// 配置包含 API 密钥，只写入本地 0600 文件，不进入日志或仓库。
package aicfg

import (
	"strings"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/localcfg"
)

// FileName 是 AI 配置的本地文件名。
const FileName = "ai-config.json"

// Config 是 AI 提供方设置。
type Config struct {
	// Backend 是后端类型：openai 或 ollama。
	Backend string `json:"backend,omitempty"`
	// BaseURL 是后端基址；为空时使用后端默认值。
	BaseURL string `json:"baseUrl,omitempty"`
	// APIKey 是 OpenAI 兼容接口的密钥，不写入日志。
	APIKey string `json:"apiKey,omitempty"`
	// EmbeddingModel 是 embedding 模型名。
	EmbeddingModel string `json:"embeddingModel,omitempty"`
	// ChatModel 是对话模型名。
	ChatModel string `json:"chatModel,omitempty"`
	// RerankURL 是可选 rerank 接口地址。
	RerankURL string `json:"rerankUrl,omitempty"`
	// RerankModel 是可选 rerank 模型名。
	RerankModel string `json:"rerankModel,omitempty"`
	// DoclingVision 启用文档 OCR/视觉增强；默认关闭，启用后导入文档时会把
	// 扫描页/疑难页按需发送到配置的多模态模型。
	DoclingVision bool `json:"doclingVision,omitempty"`
	// TimeoutSeconds 是单次请求超时秒数，默认 30。
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
}

// Load 读取本地 AI 配置；文件不存在时返回零值。
func Load() (Config, error) {
	store, err := localcfg.Open()
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := store.Load(FileName, &cfg); err != nil {
		return Config{}, err
	}
	return cfg.Normalized(), nil
}

// Save 以 0600 原子写入本地 AI 配置。
func Save(cfg Config) error {
	store, err := localcfg.Open()
	if err != nil {
		return err
	}
	return store.Save(FileName, cfg.Normalized())
}

// Normalized 去掉首尾空白并填充默认后端与超时。
func (c Config) Normalized() Config {
	c.Backend = strings.ToLower(strings.TrimSpace(c.Backend))
	if c.Backend == "" {
		c.Backend = string(ai.BackendOpenAI)
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.EmbeddingModel = strings.TrimSpace(c.EmbeddingModel)
	c.ChatModel = strings.TrimSpace(c.ChatModel)
	c.RerankURL = strings.TrimSpace(c.RerankURL)
	c.RerankModel = strings.TrimSpace(c.RerankModel)
	if c.TimeoutSeconds <= 0 {
		c.TimeoutSeconds = int(ai.DefaultTimeout / time.Second)
	}
	return c
}

// ClientConfig 转换为 AI 客户端配置。
func (c Config) ClientConfig() ai.Config {
	c = c.Normalized()
	return ai.Config{
		Backend:        ai.Backend(c.Backend),
		BaseURL:        c.BaseURL,
		APIKey:         c.APIKey,
		EmbeddingModel: c.EmbeddingModel,
		ChatModel:      c.ChatModel,
		RerankURL:      c.RerankURL,
		RerankModel:    c.RerankModel,
		Timeout:        time.Duration(c.TimeoutSeconds) * time.Second,
	}
}

// EmbeddingReady 表示配置了可用的向量模型。
func (c Config) EmbeddingReady() bool {
	c = c.Normalized()
	if c.EmbeddingModel == "" {
		return false
	}
	return c.Backend == string(ai.BackendOllama) || c.APIKey != ""
}

// ChatReady 表示配置了可用的对话模型。
func (c Config) ChatReady() bool {
	c = c.Normalized()
	if c.ChatModel == "" {
		return false
	}
	return c.Backend == string(ai.BackendOllama) || c.APIKey != ""
}

// RerankReady 表示配置了 rerank 接口。
func (c Config) RerankReady() bool {
	return strings.TrimSpace(c.RerankURL) != ""
}
