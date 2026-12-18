package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/notify"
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
	grant := currentOverviewGrant()
	entries, err := client.ListSites(ctx)
	if err != nil {
		return nil, StatusError, err
	}
	if grant == "" || currentOverviewGrant() != grant {
		return nil, StatusDependencyMissing, fmt.Errorf("站点读取期间授权已变化，请重新读取")
	}
	bindings := map[string]string{}
	_ = storeCfg.Load("ga4-bindings.json", &bindings)
	sites := make([]Site, 0, len(entries))
	for index, entry := range entries {
		label := strings.TrimSuffix(strings.TrimPrefix(entry.SiteURL, "https://"), "/")
		label = strings.TrimPrefix(label, "http://")
		property := lookupGA4Binding(bindings, entry.SiteURL)
		site := Site{
			ID:          int64(index + 1),
			WorkspaceID: 1, Key: entry.SiteURL, Domain: entry.SiteURL,
			Label: label, Connection: "GSC · " + entry.PermissionLevel,
			GA4Property: property, GrantID: grant,
		}
		if property == "" {
			site.MissingSources = []string{"GA4 属性未绑定到此站点"}
		}
		sites = append(sites, site)
	}
	if len(sites) == 0 {
		return nil, StatusEmpty, nil
	}
	return sites, StatusReady, nil
}

func normalizeSiteHostKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "sc-domain:") {
		return strings.Trim(strings.ToLower(strings.TrimSpace(trimmed[len("sc-domain:"):])), "/")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return strings.TrimRight(strings.ToLower(trimmed), "/")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Host))
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		return host
	}
	return host + path
}

// lookupGA4Binding 优先按精确站点键读取 GA4 绑定；未命中时按同域名等价形式回退（尊重 BindingNone）。
func lookupGA4Binding(bindings map[string]string, siteURL string) string {
	if len(bindings) == 0 {
		return ""
	}
	if val, ok := bindings[siteURL]; ok {
		property := strings.TrimSpace(val)
		if property == dashboard.BindingNone {
			return ""
		}
		return property
	}
	targetNorm := normalizeSiteHostKey(siteURL)
	if targetNorm == "" {
		return ""
	}
	keys := make([]string, 0, len(bindings))
	for k := range bindings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if normalizeSiteHostKey(k) != targetNorm {
			continue
		}
		property := strings.TrimSpace(bindings[k])
		if property != "" && property != dashboard.BindingNone {
			return property
		}
	}
	return ""
}

// LiveSkillSource 列出内置 Skills 包，本机目录存在时补充或覆盖同名条目。
type LiveSkillSource struct{}

var deferredSkills = map[string]bool{
	"semrush": true, "relay-image-generation": true,
	"namecheap-dns": true, "alidns-dns": true,
}

// ListSkills 实现 SkillSource。内置条目随程序发行，不依赖本机旧仓库目录；
// 本机目录只用于开发覆盖，缺失时不影响内置清单。
func (LiveSkillSource) ListSkills(context.Context) ([]Skill, LoadStatus, error) {
	skills := builtinSkills()
	index := make(map[string]int, len(skills))
	for i, skill := range skills {
		index[skill.Name] = i
	}
	root := os.Getenv("MYGO_SEO_SKILLS_ROOT")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, "project", "seo", ".agents", "skills")
	}
	for _, local := range localSkills(root) {
		if i, ok := index[local.Name]; ok {
			skills[i] = local
			continue
		}
		index[local.Name] = len(skills)
		skills = append(skills, local)
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return skills, StatusReady, nil
}

// localSkills 读取本机 Skill 目录；目录不可用时返回空，不伪造条目。
func localSkills(root string) []Skill {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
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
		dependencies := []string(nil)
		if deferredSkills[entry.Name()] {
			dependencies = deferredDependency(entry.Name())
		}
		skills = append(skills, Skill{
			Name: entry.Name(), Version: hex.EncodeToString(sum[:])[:8],
			Enabled: !deferredSkills[entry.Name()], Scope: "本机",
			Description:  skillDescription(string(data)),
			Path:         filepath.Join(root, entry.Name()),
			Dependencies: dependencies,
			IndexState:   "native",
		})
	}
	return skills
}

// deferredDependency 返回被延后 Skill 缺少的凭据说明。
func deferredDependency(name string) []string {
	switch name {
	case "semrush":
		return []string{"Semrush 账号或 API 凭据"}
	case "relay-image-generation":
		return []string{"图片中继端点凭据"}
	case "namecheap-dns", "alidns-dns":
		return []string{"DNS 提供商凭据"}
	}
	return nil
}

// skillDescription 从 SKILL.md 提取首段说明，跳过 YAML frontmatter。
func skillDescription(text string) string {
	if strings.HasPrefix(strings.TrimSpace(text), "---") {
		trimmed := strings.TrimSpace(text)
		if end := strings.Index(trimmed[3:], "---"); end >= 0 {
			text = trimmed[3+end+3:]
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") {
			continue
		}
		if len([]rune(line)) > 160 {
			line = string([]rune(line)[:160]) + "…"
		}
		return line
	}
	return ""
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
	database := "SQLite（本机嵌入式）"
	provider := "未连接"
	if len(connections) > 0 {
		provider = fmt.Sprintf("%d 个本地连接引用", len(connections))
	}
	bindings := map[string]string{}
	_ = storeCfg.Load("ga4-bindings.json", &bindings)
	scheduleText := "无计划任务"
	scheduleCount := 0
	// 计划数只读统计，走只读连接池，避免与写连接争抢唯一写口。
	if db, err := localdb.OpenReadOnlyDefault(); err == nil {
		_ = db.QueryRow(`SELECT COUNT(*) FROM automation_schedules`).Scan(&scheduleCount)
	}
	if scheduleCount > 0 {
		scheduleText = fmt.Sprintf("%d 个本地计划", scheduleCount)
		if state := SchedulerStatus(); state.Running {
			scheduleText += " · 常驻执行器运行中"
		} else {
			scheduleText += " · 桌面内执行"
		}
	}
	notificationText := "未启用"
	if cfg, err := notify.Load(storeCfg.Path("notifications.json")); err == nil && cfg.Enabled {
		var channels []string
		if cfg.WebhookURL != "" {
			channels = append(channels, "Webhook")
		}
		if cfg.TelegramToken != "" {
			channels = append(channels, "Telegram")
		}
		if cfg.Email.Enabled {
			channels = append(channels, "邮件")
		}
		if len(channels) > 0 {
			notificationText = joinStrings(channels, " / ")
		}
	}
	return Settings{
		Database: database, Model: "未配置", Provider: provider,
		OAuth: oauthState, Browser: "HTTP 抓取（JS 渲染未启用）",
		Budget: "未配置", Schedules: scheduleText, Notifications: notificationText,
		Backup: "见运维文档", DataDeletion: "见运维文档",
		ConfigRoot: storeCfg.Root, GA4Bindings: bindings,
	}, StatusReady, nil
}
