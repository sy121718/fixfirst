// Package netproxy 统一解析本机代理并应用到 HTTP 客户端。
// 默认启用自动检测：优先系统代理，其次环境变量；可切换手动代理或关闭。
// 本包只负责 HTTP(S) 出站请求，不处理 SMTP 等原始 TCP 连接。
package netproxy

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"mygo-seo/internal/localcfg"
)

// FileName 是代理配置在本机配置目录中的文件名。
const FileName = "network.json"

// 代理模式。关闭代理使用 Enabled=false 表示，不单独设 direct 模式。
const (
	ModeAuto   = "auto"
	ModeManual = "manual"
)

// Config 是本机网络代理配置。
type Config struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode,omitempty"`
	URL     string `json:"url,omitempty"`
	Bypass  string `json:"bypass,omitempty"`
}

// Default 返回默认配置：启用自动检测。
func Default() Config {
	return Config{Enabled: true, Mode: ModeAuto}
}

// Normalized 规范化模式与空值；不修改代理地址内容，避免意外丢字符。
func (c Config) Normalized() Config {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode != ModeManual {
		c.Mode = ModeAuto
	}
	c.URL = strings.TrimSpace(c.URL)
	c.Bypass = strings.TrimSpace(c.Bypass)
	return c
}

// Validate 校验手动代理地址；自动与关闭模式不要求 URL。
// 错误信息不包含用户输入，避免代理凭据进入界面或日志。
func (c Config) Validate() error {
	c = c.Normalized()
	if !c.Enabled || c.Mode != ModeManual {
		return nil
	}
	_, err := parseProxyURL(c.URL)
	return err
}

// Load 读取本机 network.json；文件不存在时返回默认配置。
// 只处理读取与 JSON 错误，不因手动地址无效而失败，界面可继续编辑修正。
func Load() (Config, error) {
	store, err := localcfg.Open()
	if err != nil {
		return Default(), err
	}
	cfg := Default()
	if err := store.Load(FileName, &cfg); err != nil {
		return Default(), fmt.Errorf("读取网络代理配置失败: %w", err)
	}
	return cfg.Normalized(), nil
}

// Save 校验并原子写入 network.json（0600）。
func Save(cfg Config) error {
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		return err
	}
	store, err := localcfg.Open()
	if err != nil {
		return err
	}
	return store.Save(FileName, cfg)
}

func parseProxyURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("手动代理需要填写代理地址，例如 http://127.0.0.1:7897")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("代理地址必须是完整的 URL，例如 http://127.0.0.1:7897")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	switch u.Scheme {
	case "http", "https", "socks5":
	default:
		return nil, errors.New("代理地址只支持 http、https 或 socks5")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("代理地址不能包含路径")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("代理地址不能包含查询参数或片段")
	}
	u.Path = ""
	return u, nil
}
