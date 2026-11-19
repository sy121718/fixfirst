package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
	"mygo-seo/internal/providers/google"
)

// LiveSiteSource 用本机 Google 令牌读取真实 Search Console 属性作为站点。
// ID 是本地稳定映射，不写入数据库；报告执行仍使用 site 作用域。
type LiveSiteSource struct{}

// ListSites 实现 SiteSource。
func (LiveSiteSource) ListSites(ctx context.Context) ([]Site, LoadStatus, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return nil, StatusError, err
	}
	tokenStore, err := oauth.StoreFromLocal(storeCfg)
	if err != nil {
		return nil, StatusDependencyMissing, nil
	}
	client := google.NewGSC(google.GSCConfig{
		TokenStore: tokenStore,
		SitesURL:   os.Getenv("SEO_GSC_SITES_URL"),
	})
	entries, err := client.ListSites(ctx)
	if err != nil {
		return nil, StatusError, err
	}
	sites := make([]Site, 0, len(entries))
	for index, entry := range entries {
		label := strings.TrimSuffix(strings.TrimPrefix(entry.SiteURL, "https://"), "/")
		label = strings.TrimPrefix(label, "http://")
		sites = append(sites, Site{
			ID:          int64(index + 1),
			WorkspaceID: 1, Key: entry.SiteURL, Domain: entry.SiteURL,
			Label: label, Connection: "GSC · " + entry.PermissionLevel,
			MissingSources: []string{"GA4 属性未绑定到此站点"},
		})
	}
	if len(sites) == 0 {
		return nil, StatusEmpty, nil
	}
	return sites, StatusReady, nil
}

// LiveSkillSource 列出本机 Skills 包；被排除的包显示为停用。
type LiveSkillSource struct{}

var deferredSkills = map[string]bool{
	"semrush": true, "relay-image-generation": true,
	"namecheap-dns": true, "alidns-dns": true,
}

// ListSkills 实现 SkillSource。
func (LiveSkillSource) ListSkills(context.Context) ([]Skill, LoadStatus, error) {
	root := os.Getenv("MYGO_SEO_SKILLS_ROOT")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, "project", "seo", ".agents", "skills")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, StatusDependencyMissing, nil
	}
	skills := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, entry.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		skills = append(skills, Skill{
			Name: entry.Name(), Version: hex.EncodeToString(sum[:])[:8],
			Enabled: !deferredSkills[entry.Name()], Scope: "本机",
			IndexState: "native",
		})
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	if len(skills) == 0 {
		return nil, StatusEmpty, nil
	}
	return skills, StatusReady, nil
}

// LiveSettingsSource 读取本机设置、OAuth 与连接状态。
type LiveSettingsSource struct{}

// LoadSettings 实现 SettingsSource。
func (LiveSettingsSource) LoadSettings(context.Context) (Settings, LoadStatus, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return Settings{}, StatusError, err
	}
	tokens, _ := storeCfg.LoadTokens()
	connections, _ := storeCfg.Connections()
	oauthState := "未登录"
	if tokens.AccessToken != "" || tokens.RefreshToken != "" {
		oauthState = "已登录"
		if tokens.Email != "" {
			oauthState += " · " + tokens.Email
		}
	}
	database := "未配置"
	if os.Getenv("MYGO_SEO_DSN") != "" {
		database = "已配置 PostgreSQL"
	}
	provider := "未连接"
	if len(connections) > 0 {
		provider = fmt.Sprintf("%d 个本地连接引用", len(connections))
	}
	return Settings{
		Database: database, Model: "未配置", Provider: provider,
		OAuth: oauthState, Browser: "HTTP 抓取（JS 渲染未启用）",
		Budget: "未配置", Schedules: "无常驻服务", Notifications: "未配置",
		Backup: "见运维文档", DataDeletion: "见运维文档",
	}, StatusReady, nil
}
