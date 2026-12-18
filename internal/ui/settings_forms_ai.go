package ui

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
)

const aiSettingsAction = "settings-ai"

func (s *Shell) readAISettings() bool {
	cfg, err := aicfg.Load()
	if err != nil {
		s.aiLoaded, s.aiNotice = false, "读取 AI 配置失败。请检查本机 ai-config.json 后重试，不会覆盖原配置。"
		return false
	}
	if !s.aiLoaded {
		s.aiNotice = ""
	}
	s.aiConfig, s.aiLoaded = cfg, true
	return true
}

// renderSettingsAI 只展示已保存的可用能力；服务地址可能携带密钥，不进入摘要。
func renderSettingsAI(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.aiLoaded && s.aiNotice == "" {
		s.readAISettings()
	}
	if !s.aiLoaded {
		settingsReadFailure(c, t, s.aiNotice, s.readAISettings)
		return
	}
	busy := s.aiCheck.busy()
	result := s.aiCheck.result
	if busy {
		result = "正在测试已保存的配置…"
	} else if result == "" {
		result = "尚未测试"
	}
	cfg := s.aiConfig
	renderProviderSection(c, s, t)
	uiCard(c, t, func() {
		sectionHeading(c, t, "知识库向量与文档 OCR", "仅用于知识库 Embedding、Rerank 与 PDF 视觉解析（旧 ai-config.json）")
		backend := "当前后端不受支持"
		switch cfg.Backend {
		case string(ai.BackendOpenAI):
			backend = "OpenAI 兼容"
		case string(ai.BackendAnthropic):
			backend = "Anthropic 兼容"
		case string(ai.BackendOllama):
			backend = "Ollama"
		}
		metaRow(c, t, "后端", backend, ui.Color{})
		if cfg.EmbeddingReady() {
			metaRow(c, t, "向量", cfg.EmbeddingModel, t.Success)
		} else {
			metaRow(c, t, "向量", "未启用，使用本地特征向量", t.TextMuted)
		}
		if cfg.ChatReady() {
			metaRow(c, t, "问答", cfg.ChatModel, t.Success)
		} else {
			metaRow(c, t, "问答", "未启用，仅检索与引用", t.TextMuted)
		}
		if cfg.RerankReady() {
			metaRow(c, t, "Rerank", "已配置", t.Success)
		} else {
			metaRow(c, t, "Rerank", "未配置，使用本地混合打分", t.TextMuted)
		}
		if cfg.DoclingVision {
			metaRow(c, t, "文档 OCR/视觉", "已启用，按需发送扫描页/疑难页", t.Warning)
		} else {
			metaRow(c, t, "文档 OCR/视觉", "未启用，复杂文档只用纯 Go 规则", t.TextMuted)
		}
		metaRow(c, t, "最近连接测试", result, ui.Color{})
		settingsNote(c, s.aiNotice, t.TextMuted)
		if ui.Button(c, "配置 AI 提供方").Clicked() && s.readAISettings() {
			s.aiDraft, s.aiTimeout = s.aiConfig, strconv.Itoa(s.aiConfig.TimeoutSeconds)
			s.aiBackend = 2 // 未识别的已保存后端独占第三项，只能由用户显式替换。
			switch s.aiDraft.Backend {
			case string(ai.BackendOpenAI):
				s.aiBackend = 0
			case string(ai.BackendOllama):
				s.aiBackend = 1
			}
			s.openAction(aiSettingsAction)
		}
	})
	if !s.actionOpen(aiSettingsAction) {
		return
	}
	dirty := s.aiDraft != s.aiConfig || s.aiTimeout != strconv.Itoa(s.aiConfig.TimeoutSeconds)
	s.renderAction(c, actionSpec{ID: aiSettingsAction, Title: "AI 提供方配置", Drawer: true, Dirty: dirty}, func() {
		settingsNote(c, "使用时会向配置的服务发送文档分块、问题或引用资料；Ollama 默认使用本机地址。连接测试会先保存，再发送固定测试文本，可能产生模型费用。", t.Warning)
		settingsNote(c, s.aiNotice, t.TextMuted)
		settingsNote(c, "最近连接测试："+result, t.TextMuted)
		draft, problem := s.aiDraftConfig()
		settingsNote(c, problem, t.Warning)
		if problem == "" && !draft.EmbeddingReady() && !draft.ChatReady() && !draft.RerankReady() {
			settingsNote(c, "连接测试需要可用的向量、对话模型或 Rerank URL；OpenAI 兼容模型还需 API Key。", t.TextMuted)
		}
		formField(c, t, "AI 后端", func() {
			choices := []string{"OpenAI 兼容", "本地 Ollama"}
			if s.aiBackend == 2 {
				choices = append(choices, "未识别")
			}
			if segmented(c, &s.aiBackend, choices...).Label("AI 后端").Changed() {
				if s.aiBackend == 1 {
					s.aiDraft.Backend = string(ai.BackendOllama)
				} else {
					s.aiDraft.Backend = string(ai.BackendOpenAI)
				}
			}
		})
		hint := ai.DefaultOpenAIBaseURL + "/v1"
		if s.aiBackend == 1 {
			hint = ai.DefaultOllamaBaseURL
		}
		settingsInput(c, t, "API Base URL", &s.aiDraft.BaseURL, hint, false)
		settingsInput(c, t, "API Key", &s.aiDraft.APIKey, "sk-…", true)
		settingsInput(c, t, "Embedding 模型", &s.aiDraft.EmbeddingModel, "留空不启用向量模型", false)
		settingsInput(c, t, "对话模型", &s.aiDraft.ChatModel, "留空不启用问答", false)
		ui.Checkbox(c, &s.aiDraft.DoclingVision, "启用文档 OCR/视觉增强（按需发送扫描页/疑难页）")
		settingsNote(c, "需要支持图片输入的多模态对话模型；OCR 与视觉各自最多 20 页会发送到模型，可能产生模型费用。默认关闭。", t.Warning)
		settingsInput(c, t, "请求超时（秒）", &s.aiTimeout, "30", false)
		settingsInput(c, t, "Rerank URL", &s.aiDraft.RerankURL, "留空使用本地混合打分", false)
		settingsInput(c, t, "Rerank 模型", &s.aiDraft.RerankModel, "可选，如 bge-reranker-v2-m3", false)
		settingsNote(c, "配置仅保存在本机 ai-config.json（0600）。切换向量模型后需重建文档向量。", t.TextMuted)
	}, func() {
		draft, problem := s.aiDraftConfig()
		if primaryButton(c, "保存 AI 配置").Disabled(busy || problem != "").Clicked() {
			s.submitAISettings(c, draft, false)
		}
		testable := draft.EmbeddingReady() || draft.ChatReady() || draft.RerankReady()
		if ui.Button(c, "保存并测试连接").Disabled(busy || problem != "" || !testable).Clicked() {
			s.submitAISettings(c, draft, true)
		}
	})
}

// aiDraftConfig 校验原始输入后再规范化，错误时不替换字段或写盘。
func (s *Shell) aiDraftConfig() (aicfg.Config, string) {
	cfg := s.aiDraft.Normalized()
	if cfg.Backend != string(ai.BackendOpenAI) && cfg.Backend != string(ai.BackendOllama) {
		return cfg, "当前后端不受支持，请手动选择 AI 后端。"
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(s.aiTimeout), 10, 32)
	if err != nil || seconds <= 0 {
		return cfg, "请求超时必须是有效的正整数（秒）。"
	}
	cfg.TimeoutSeconds = int(seconds)
	if cfg.DoclingVision && !cfg.ChatReady() {
		return cfg, "启用文档 OCR/视觉增强需要配置对话模型。继续配置后再保存。"
	}
	for _, field := range []struct{ label, value string }{{"API Base URL", strings.TrimSpace(s.aiDraft.BaseURL)}, {"Rerank URL", cfg.RerankURL}} {
		if field.value != "" {
			u, err := url.Parse(field.value)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return cfg, field.label + " 必须是完整的 HTTP(S) 地址。"
			}
		}
	}
	return cfg, ""
}

func (s *Shell) submitAISettings(c *ui.Context, cfg aicfg.Config, test bool) {
	// 抽屉打开期间本机配置可能被其他入口更新，不能用旧草稿覆盖新凭据。
	if saved, err := aicfg.Load(); err != nil || saved != s.aiConfig {
		s.aiNotice = "本机 AI 配置已变化或无法读取，未保存。草稿已保留；重新打开可载入最新配置。"
		return
	}
	if err := aicfg.Save(cfg); err != nil {
		s.aiNotice = "保存 AI 配置失败，请检查本机目录权限后重试。草稿已保留。"
		return
	}
	s.aiConfig, s.aiDraft, s.aiTimeout = cfg, cfg, strconv.Itoa(cfg.TimeoutSeconds)
	if err := s.applyAIConfig(); err != nil {
		s.aiNotice = "配置已保存，但未能应用到知识库；请检查知识库状态，再重试。"
		return
	}
	s.aiNotice = "AI 配置已保存（0600）"
	if !test {
		s.closeAction()
		return
	}
	s.aiCheck.start(c, 90*time.Second, func(ctx context.Context) string { return testAIConfig(ctx, cfg) })
}
