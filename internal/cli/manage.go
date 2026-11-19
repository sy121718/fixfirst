package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/indexing"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/oauth"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/ahrefs"
	"mygo-seo/internal/providers/clicky"
	"mygo-seo/internal/providers/dataforseo"
	"mygo-seo/internal/providers/google"
	"mygo-seo/internal/providers/simpleanalytics"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
	"mygo-seo/internal/skills/native"
	"mygo-seo/internal/store"
)

type manageHandler func(args []string, stdout, stderr io.Writer) int

// runManaged 处理本地管理面与外部能力的显式降级；未识别的命令返回 false。
func runManaged(args []string, stdout, stderr io.Writer) (int, bool) {
	words := commandWords(args)
	if len(words) == 0 {
		return 0, false
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		fmt.Fprintf(stderr, "local_config_error: %v\n", err)
		return 3, true
	}
	switch words[0] {
	case "telemetry":
		return runTelemetry(storeCfg, words, args, stdout, stderr), true
	case "privacy":
		return runPrivacy(storeCfg, args, stdout, stderr), true
	case "cache":
		return runCache(storeCfg, words, args, stdout, stderr), true
	case "logs":
		return runLogs(storeCfg, words, args, stdout, stderr), true
	case "reset":
		return runReset(storeCfg, args, stdout, stderr), true
	case "feedback":
		return runFeedback(storeCfg, args, stdout, stderr), true
	case "doctor", "status":
		return runDoctor(storeCfg, words[0], args, stdout, stderr), true
	case "setup", "start", "init":
		return runOnboarding(storeCfg, words[0], args, stdout, stderr), true
	case "auth":
		return runAuth(storeCfg, words, args, stdout, stderr), true
	case "login", "logout":
		return runAccount(words[0], storeCfg, args, stdout, stderr), true
	case "providers":
		return runProviders(storeCfg, words, args, stdout, stderr), true
	case "analytics":
		return runAnalytics(storeCfg, words, args, stdout, stderr), true
	case "sites":
		return runSites(storeCfg, args, stdout, stderr), true
	case "site":
		return runSite(storeCfg, words, args, stdout, stderr), true
	case "mcp":
		return runMCP(storeCfg, words, args, stdout, stderr), true
	case "skill":
		return runSkill(words, args, stdout, stderr), true
	case "export":
		return runExport(words, args, stdout, stderr), true
	case "lint":
		return runLint(args, stdout, stderr), true
	case "data", "gsc-query":
		return runGSCData(words[0], args, stdout, stderr), true
	case "updates":
		return runUpdates(args, stdout, stderr), true
	case "research":
		return runResearch(words, "", "", args, stdout, stderr), true
	case "submit":
		return runSubmit(words, args, stdout, stderr), true
	case "crawl-queue":
		return managedMissing(args, stdout, stderr, "持久抓取队列"), true
	}
	return 0, false
}

// commandWords 提取命令词并跳过 flag 及其值。
func commandWords(args []string) []string {
	var words []string
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && index+1 < len(args) && !strings.HasPrefix(args[index+1], "-") {
				index++
			}
			continue
		}
		words = append(words, arg)
	}
	return words
}

func managedResult(args []string, stdout, stderr io.Writer, status string, data any, warnings []string) int {
	result := contracts.Result{Status: status, Warnings: warnings}
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		result.Data = raw
	}
	return writeResult(args, stdout, stderr, result)
}

func managedMissing(args []string, stdout, stderr io.Writer, what string) int {
	return managedResult(args, stdout, stderr, contracts.StatusDependencyMissing,
		map[string]any{"dependency": what}, []string{what + " 未配置；该能力保持 dependency_missing"})
}

func groupHelp(args []string, stdout, stderr io.Writer, name string, commands []string) int {
	if hasFlag(args, "--json") {
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"group": name, "commands": commands}, nil)
	}
	fmt.Fprintf(stdout, "%s 子命令:\n", name)
	for _, command := range commands {
		fmt.Fprintf(stdout, "  %s\n", command)
	}
	return 0
}

func saveSettings(storeCfg *localcfg.Store, settings localcfg.Settings) error {
	return storeCfg.SaveSettings(settings)
}

func runTelemetry(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "telemetry", []string{"status", "enable", "disable"})
	}
	settings, err := storeCfg.Settings()
	if err != nil {
		return managedErr(args, stdout, stderr, "local_config_error", err.Error(), 3)
	}
	switch words[1] {
	case "status":
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"telemetry": settings.Telemetry, "destination": "none", "mode": "local-only"}, nil)
	case "enable":
		settings.Telemetry = true
		if err := saveSettings(storeCfg, settings); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"telemetry": true, "note": "本项目不上传遥测；该开关只保留本地偏好"}, nil)
	case "disable":
		settings.Telemetry = false
		if err := saveSettings(storeCfg, settings); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"telemetry": false}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 telemetry 子命令", 2)
	}
}

func runPrivacy(storeCfg *localcfg.Store, args []string, stdout, stderr io.Writer) int {
	settings, err := storeCfg.Settings()
	if err != nil {
		return managedErr(args, stdout, stderr, "local_config_error", err.Error(), 3)
	}
	if hasFlag(args, "--accept") {
		settings.PrivacyAccepted = true
		if err := saveSettings(storeCfg, settings); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"privacyAccepted": settings.PrivacyAccepted,
		"telemetry":       "local-only",
		"note":            "不向上游发送遥测、反馈或业务数据",
	}, nil)
}

func runCache(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "cache", []string{"stats", "clear"})
	}
	switch words[1] {
	case "stats":
		files, bytes, err := storeCfg.DirStats("cache")
		if err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"files": files, "bytes": bytes, "root": storeCfg.Root}, nil)
	case "clear":
		if err := storeCfg.ClearDir("cache"); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"cleared": true}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 cache 子命令", 2)
	}
}

func runLogs(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "logs", []string{"prune"})
	}
	if words[1] != "prune" {
		return managedErr(args, stdout, stderr, "unknown_command", "未知 logs 子命令", 2)
	}
	days := 30
	if value, ok := flagValue(args, "--max-days"); ok {
		if _, err := fmt.Sscanf(value, "%d", &days); err != nil || days < 0 {
			return managedErr(args, stdout, stderr, "invalid_input", "--max-days 必须是非负整数", 2)
		}
	}
	removed, err := storeCfg.PruneLogs(time.Duration(days) * 24 * time.Hour)
	if err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete,
		map[string]any{"removed": removed, "maxDays": days}, nil)
}

func runReset(storeCfg *localcfg.Store, args []string, stdout, stderr io.Writer) int {
	if !hasFlag(args, "--confirm") {
		return managedErr(args, stdout, stderr, "approval_required", "reset 需要 --confirm；只清除本地配置，不删除 PostgreSQL 业务数据", 2)
	}
	for _, name := range []string{"settings.json", "accounts.json", "connections.json", "feedback.jsonl"} {
		_ = os.Remove(storeCfg.Path(name))
	}
	_ = storeCfg.ClearDir("cache")
	_ = storeCfg.ClearDir("logs")
	_ = storeCfg.ClearDir("sites")
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"reset": true, "postgresUntouched": true,
		"note": "本地配置、缓存、日志与站点清单已清除；数据库数据需按运维流程单独删除",
	}, nil)
}

func runFeedback(storeCfg *localcfg.Store, args []string, stdout, stderr io.Writer) int {
	message, ok := flagValue(args, "--message")
	if !ok || strings.TrimSpace(message) == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "缺少 --message", 2)
	}
	if err := storeCfg.AppendFeedback(message); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete,
		map[string]any{"stored": true, "sent": false}, []string{"反馈仅保存在本地，不发送到上游"})
}

func runDoctor(storeCfg *localcfg.Store, command string, args []string, stdout, stderr io.Writer) int {
	settings, _ := storeCfg.Settings()
	checks := map[string]any{
		"localRoot": storeCfg.Root, "onboarded": settings.Onboarded,
		"privacyAccepted": settings.PrivacyAccepted, "defaultAccount": settings.DefaultAccount,
	}
	status := contracts.StatusComplete
	warnings := []string{}
	if dsn := os.Getenv("MYGO_SEO_DSN"); dsn == "" {
		checks["postgres"] = "dependency_missing"
		status = contracts.StatusPartial
		warnings = append(warnings, "MYGO_SEO_DSN 未设置；数据库能力不可用")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		db, err := store.Open(ctx, dsn)
		if err != nil {
			checks["postgres"] = "unreachable"
			status = contracts.StatusDependencyMissing
			warnings = append(warnings, "PostgreSQL 不可达: "+err.Error())
		} else {
			db.Close()
			checks["postgres"] = "ok"
		}
	}
	if command == "status" {
		checks["command"] = "status"
	}
	return managedResult(args, stdout, stderr, status, checks, warnings)
}

func runOnboarding(storeCfg *localcfg.Store, command string, args []string, stdout, stderr io.Writer) int {
	settings, err := storeCfg.Settings()
	if err != nil {
		return managedErr(args, stdout, stderr, "local_config_error", err.Error(), 3)
	}
	settings.Onboarded = true
	if err := saveSettings(storeCfg, settings); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"command": command, "onboarded": true,
		"nextSteps": []string{
			"配置 Google OAuth 客户端与账号（auth setup-client / auth login）",
			"连接数据提供方（providers connect）",
			"设置 MYGO_SEO_DSN 并运行 cmd/migrate",
			"安装 MCP 客户端配置（mcp install）",
		},
	}, nil)
}

func runAuth(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "auth", []string{
			"login", "logout", "whoami", "status", "storage", "refresh", "accounts", "use", "setup-client",
		})
	}
	settings, err := storeCfg.Settings()
	if err != nil {
		return managedErr(args, stdout, stderr, "local_config_error", err.Error(), 3)
	}
	accounts, _ := storeCfg.Accounts()
	switch words[1] {
	case "login":
		return oauthLogin(storeCfg, settings, args, stdout, stderr)
	case "refresh":
		return oauthRefresh(storeCfg, settings, args, stdout, stderr)
	case "logout":
		_ = storeCfg.SaveAccounts(nil)
		_ = storeCfg.ClearTokens()
		settings.DefaultAccount = ""
		_ = saveSettings(storeCfg, settings)
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"logout": true}, nil)
	case "whoami":
		tokens, _ := storeCfg.LoadTokens()
		email := settings.DefaultAccount
		if email == "" {
			email = tokens.Email
		}
		if email == "" {
			return managedMissing(args, stdout, stderr, "当前账号（尚未登录）")
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"email": email}, nil)
	case "status":
		tokens, _ := storeCfg.LoadTokens()
		loggedIn := len(accounts) > 0 || tokens.AccessToken != "" || tokens.RefreshToken != ""
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"loggedIn": loggedIn, "accounts": len(accounts), "hasTokens": tokens.AccessToken != "" || tokens.RefreshToken != ""}, nil)
	case "storage":
		storage := settings.Auth.TokenStorage
		if storage == "" {
			storage = "local-config"
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"tokenStorage": storage, "clientId": settings.Auth.ClientID}, nil)
	case "accounts":
		return managedResult(args, stdout, stderr, contracts.StatusComplete, accounts, nil)
	case "use":
		if len(words) < 3 {
			return managedErr(args, stdout, stderr, "missing_argument", "缺少账号邮箱", 2)
		}
		found := false
		for index := range accounts {
			accounts[index].Default = accounts[index].Email == words[2]
			found = found || accounts[index].Default
		}
		if !found {
			return managedErr(args, stdout, stderr, "unknown_account", "本地没有该账号", 2)
		}
		settings.DefaultAccount = words[2]
		if err := storeCfg.SaveAccounts(accounts); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		_ = saveSettings(storeCfg, settings)
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"defaultAccount": words[2]}, nil)
	case "setup-client":
		clientID, ok := flagValue(args, "--client-id")
		if !ok || clientID == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "缺少 --client-id", 2)
		}
		settings.Auth.ClientID = clientID
		if ref, ok := flagValue(args, "--credential-ref"); ok {
			settings.Auth.CredentialRef = ref
		}
		if err := saveSettings(storeCfg, settings); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"clientId": clientID, "credentialRefStored": settings.Auth.CredentialRef != ""}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 auth 子命令", 2)
	}
}

func runAccount(command string, storeCfg *localcfg.Store, args []string, stdout, stderr io.Writer) int {
	if command == "login" {
		return managedMissing(args, stdout, stderr, "seoskill.dev 账号登录服务")
	}
	_ = storeCfg.SaveAccounts(nil)
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"logout": true}, nil)
}

type providerInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Actions     []string `json:"actions"`
}

var providerInfos = map[string]providerInfo{
	"dataforseo":       {"dataforseo", "关键词、SERP、竞品、外链与 AI 回答数据", []string{"keyword_metrics", "serp", "competitors", "backlinks", "ai_answers"}},
	"ahrefs":           {"ahrefs", "外链、关键词与竞品数据", []string{"backlinks", "ranked_keywords", "competitors"}},
	"bing":             {"bing", "Bing Webmaster 数据", []string{"traffic", "queries", "pages"}},
	"indexmysite":      {"indexmysite", "Index My Site 付费提交", []string{"quote", "submit", "status", "approve"}},
	"clicky":           {"clicky", "Clicky 统计", []string{"stats"}},
	"google":           {"google", "Google Search Console / GA4", []string{"properties", "report"}},
	"simple-analytics": {"simple-analytics", "Simple Analytics 统计", []string{"stats"}},
}

func runProviders(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "providers", []string{
			"list", "describe", "install", "remove", "connect", "status", "disconnect", "run", "doctor",
		})
	}
	sub := words[1]
	if info, ok := providerInfos[sub]; ok {
		if len(words) < 3 {
			return managedResult(args, stdout, stderr, contracts.StatusComplete, info, nil)
		}
		return providerAction(storeCfg, info.Name, words[2], args, stdout, stderr)
	}
	switch sub {
	case "list":
		connections, _ := storeCfg.Connections()
		var out []map[string]any
		for _, name := range sortedProviderNames() {
			conn := connections["provider:"+name]
			out = append(out, map[string]any{
				"name": name, "installed": conn.Installed, "connected": conn.Connected,
				"credentialRef": conn.CredentialRef != "",
			})
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, out, nil)
	case "describe":
		name := positionalOr(words, 2)
		info, ok := providerInfos[name]
		if !ok {
			return managedErr(args, stdout, stderr, "unknown_provider", "未知提供方", 2)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, info, nil)
	case "install", "remove":
		name := positionalOr(words, 2)
		if _, ok := providerInfos[name]; !ok {
			return managedErr(args, stdout, stderr, "unknown_provider", "未知提供方", 2)
		}
		connections, _ := storeCfg.Connections()
		conn := connections["provider:"+name]
		conn.Key, conn.Kind, conn.Provider = "provider:"+name, "provider", name
		conn.Installed = sub == "install"
		if !conn.Installed {
			conn.Connected = false
		}
		conn.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		connections[conn.Key] = conn
		if err := storeCfg.SaveConnections(connections); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	case "connect", "disconnect", "status":
		name := positionalOr(words, 2)
		return providerAction(storeCfg, name, sub, args, stdout, stderr)
	case "run":
		provider := positionalOr(words, 2)
		action := positionalOr(words, 3)
		if provider == "" || action == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "providers run 需要 <provider> <action>", 2)
		}
		return runResearch(words, provider, action, args, stdout, stderr)
	case "doctor":
		connections, _ := storeCfg.Connections()
		var issues []string
		for _, name := range sortedProviderNames() {
			conn := connections["provider:"+name]
			if conn.Connected && conn.CredentialRef == "" {
				issues = append(issues, name+" 已连接但缺少凭据引用")
			}
		}
		status := contracts.StatusComplete
		if len(issues) > 0 {
			status = contracts.StatusPartial
		}
		return managedResult(args, stdout, stderr, status, map[string]any{"issues": issues}, issues)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 providers 子命令", 2)
	}
}

func providerAction(storeCfg *localcfg.Store, name, action string, args []string, stdout, stderr io.Writer) int {
	if _, ok := providerInfos[name]; !ok {
		return managedErr(args, stdout, stderr, "unknown_provider", "未知提供方: "+name, 2)
	}
	connections, _ := storeCfg.Connections()
	key := "provider:" + name
	conn := connections[key]
	conn.Key, conn.Kind, conn.Provider = key, "provider", name
	switch action {
	case "connect":
		ref, _ := flagValue(args, "--credential-ref")
		if ref == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "connect 需要 --credential-ref（只保存引用，不保存明文）", 2)
		}
		conn.CredentialRef = ref
		conn.Connected = true
		conn.Installed = true
		conn.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		connections[key] = conn
		if err := storeCfg.SaveConnections(connections); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, []string{"仅保存凭据引用；真实连接仍为 live_pending"})
	case "disconnect":
		conn.Connected = false
		conn.CredentialRef = ""
		conn.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		connections[key] = conn
		if err := storeCfg.SaveConnections(connections); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	case "status":
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知提供方动作", 2)
	}
}

func runAnalytics(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "analytics", []string{"clicky", "google", "simple-analytics"})
	}
	provider := words[1]
	switch provider {
	case "clicky", "simple-analytics":
		if len(words) < 3 {
			return groupHelp(args, stdout, stderr, "analytics "+provider, []string{"connect", "status", "report", "disconnect"})
		}
		return analyticsAction(storeCfg, provider, words[2], args, stdout, stderr)
	case "google":
		if len(words) < 3 {
			return groupHelp(args, stdout, stderr, "analytics google", []string{"properties", "report"})
		}
		switch words[2] {
		case "report":
			return runGA4Report(args, stdout, stderr)
		case "properties":
			return runGA4Properties(args, stdout, stderr)
		default:
			return managedErr(args, stdout, stderr, "unknown_command", "未知 analytics google 子命令", 2)
		}
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 analytics 子命令", 2)
	}
}

func analyticsAction(storeCfg *localcfg.Store, provider, action string, args []string, stdout, stderr io.Writer) int {
	connections, _ := storeCfg.Connections()
	key := "analytics:" + provider
	conn := connections[key]
	conn.Key, conn.Kind, conn.Provider = key, "analytics", provider
	switch action {
	case "connect":
		ref, _ := flagValue(args, "--credential-ref")
		if ref == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "connect 需要 --credential-ref", 2)
		}
		conn.CredentialRef = ref
		conn.Connected = true
		conn.Installed = true
		if property, ok := flagValue(args, "--property"); ok {
			conn.Property = property
		}
		conn.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		connections[key] = conn
		if err := storeCfg.SaveConnections(connections); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	case "status":
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	case "disconnect":
		conn.Connected = false
		conn.CredentialRef = ""
		connections[key] = conn
		if err := storeCfg.SaveConnections(connections); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, conn, nil)
	case "report":
		return analyticsReport(storeCfg, provider, args, stdout, stderr)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 analytics 动作", 2)
	}
}

func runSites(storeCfg *localcfg.Store, args []string, stdout, stderr io.Writer) int {
	if tokenStore, err := oauth.StoreFromLocal(storeCfg); err == nil {
		client := google.NewGSC(google.GSCConfig{
			TokenStore: tokenStore,
			SitesURL:   os.Getenv("SEO_GSC_SITES_URL"),
		})
		entries, listErr := client.ListSites(context.Background())
		if listErr != nil {
			return managedErr(args, stdout, stderr, "provider_failed", listErr.Error(), 3)
		}
		status := contracts.StatusComplete
		if len(entries) == 0 {
			status = contracts.StatusEmpty
		}
		return managedResult(args, stdout, stderr, status, map[string]any{"sites": entries}, nil)
	}
	connections, _ := storeCfg.Connections()
	var sites []localcfg.Connection
	for _, conn := range connections {
		if conn.Kind == "gsc" || (conn.Kind == "analytics" && conn.Property != "") {
			sites = append(sites, conn)
		}
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Key < sites[j].Key })
	warnings := []string{}
	if len(sites) == 0 {
		warnings = append(warnings, "尚未登录 Google；sites 列表为空")
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, sites, warnings)
}

func runSite(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "site", []string{"new", "guide", "check"})
	}
	switch words[1] {
	case "new":
		domain := positionalOr(words, 2)
		if err := validateDomain(domain); err != nil {
			return managedErr(args, stdout, stderr, "invalid_input", err.Error(), 2)
		}
		path := filepath.Join(storeCfg.Root, "sites", domain+".json")
		if _, err := os.Stat(path); err == nil {
			return managedErr(args, stdout, stderr, "already_exists", "站点清单已存在", 2)
		}
		record := map[string]any{"domain": domain, "createdAt": time.Now().UTC().Format(time.RFC3339)}
		data, _ := json.MarshalIndent(record, "", "  ")
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, record, nil)
	case "guide":
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
			"steps": []string{"配置 OAuth 与 GSC 属性", "运行 setup-check", "建立索引基线", "配置预算与站点策略"},
		}, nil)
	case "check":
		domain := positionalOr(words, 2)
		if domain == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "缺少站点域名", 2)
		}
		if _, err := os.Stat(filepath.Join(storeCfg.Root, "sites", domain+".json")); err != nil {
			return managedResult(args, stdout, stderr, contracts.StatusPartial,
				map[string]any{"domain": domain, "onDisk": false}, []string{"站点清单不存在；先运行 site new"})
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"domain": domain, "onDisk": true}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 site 子命令", 2)
	}
}

func runMCP(storeCfg *localcfg.Store, words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "mcp", []string{"serve", "install"})
	}
	switch words[1] {
	case "serve":
		if hasFlag(args, "--json") || hasFlag(args, "--test") {
			return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
				"protocol": "stdio-jsonrpc", "protocolVersion": "2024-11-05",
				"tools": 15,
				"note":  "运行 `seoapp mcp serve`（不带 --json）启动 stdio 服务；作用域用 arguments.workspaceId/siteId 或环境变量提供",
			}, nil)
		}
		registry := contracts.NewRegistry()
		dispatcher := app.New(registry, nil)
		mcp.RegisterReportHandlers(dispatcher, reports.NewService(reports.ProductionDepsFromEnv()))
		server := mcp.New(registry, dispatcher)
		if err := mcp.Serve(context.Background(), os.Stdin, os.Stdout, server); err != nil {
			fmt.Fprintf(stderr, "mcp_serve_failed: %v\n", err)
			return 1
		}
		return 0
	case "install":
		clients := []string{}
		for _, name := range []string{"claude-desktop", "claude-code", "codex", "cursor"} {
			if hasFlag(args, "--"+name) {
				clients = append(clients, name)
			}
		}
		if hasFlag(args, "--all") {
			clients = []string{"claude-desktop", "claude-code", "codex", "cursor"}
		}
		settings, _ := storeCfg.Settings()
		settings.MCP.InstalledClients = clients
		if err := saveSettings(storeCfg, settings); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete,
			map[string]any{"installedClients": clients, "note": "仅记录本地安装清单；客户端配置文件变更需用户单独确认"}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 mcp 子命令", 2)
	}
}

func runSkill(words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "skill", []string{"list", "path", "install", "eval"})
	}
	root := os.Getenv("MYGO_SEO_SKILLS_ROOT")
	if root == "" {
		root = filepath.Join(os.Getenv("HOME"), "project", "seo", ".agents", "skills")
	}
	switch words[1] {
	case "list":
		entries, err := os.ReadDir(root)
		if err != nil {
			return managedMissing(args, stdout, stderr, "本地 Skills 目录")
		}
		var names []string
		for _, entry := range entries {
			if entry.IsDir() {
				if _, err := os.Stat(filepath.Join(root, entry.Name(), "SKILL.md")); err == nil {
					names = append(names, entry.Name())
				}
			}
		}
		sort.Strings(names)
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"root": root, "skills": names}, nil)
	case "path":
		name := positionalOr(words, 2)
		if name == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "缺少 Skill 名", 2)
		}
		path := filepath.Join(root, name)
		if _, err := os.Stat(path); err != nil {
			return managedErr(args, stdout, stderr, "unknown_skill", "Skill 不存在", 2)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"path": path}, nil)
	case "eval":
		name := positionalOr(words, 2)
		if name == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "缺少 Skill 名", 2)
		}
		params, _ := flagValue(args, "--params")
		if params == "" {
			params = "{}"
		}
		registry := native.NewRegistry(native.Deps{Reports: reports.NewService(reports.ProductionDepsFromEnv())})
		scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
		result, err := registry.Run(context.Background(), name, native.Input{Scope: scope, Params: json.RawMessage(params)})
		if err != nil {
			return managedErr(args, stdout, stderr, "skill_eval_failed", err.Error(), 3)
		}
		return writeResult(args, stdout, stderr, result)
	case "install":
		source, ok := flagValue(args, "--source")
		if !ok || source == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "install 需要 --source", 2)
		}
		if !hasFlag(args, "--confirm") {
			return managedErr(args, stdout, stderr, "approval_required", "安装 Skill 包需要 --confirm", 2)
		}
		name := filepath.Base(filepath.Clean(source))
		dest := filepath.Join(root, name)
		if _, err := os.Stat(dest); err == nil {
			return managedErr(args, stdout, stderr, "already_exists", "目标 Skill 已存在", 2)
		}
		if err := copyDir(source, dest); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{"installed": dest}, nil)
	default:
		return managedErr(args, stdout, stderr, "unknown_command", "未知 skill 子命令", 2)
	}
}

func runExport(words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "export", []string{"update-postmortem", "refresh-priorities"})
	}
	reportID := map[string]string{
		"update-postmortem":  "update-postmortem",
		"refresh-priorities": "refresh-priorities",
	}[words[1]]
	if reportID == "" {
		return managedErr(args, stdout, stderr, "unknown_command", "未知 export 子命令", 2)
	}
	site, ok := flagValue(args, "--site")
	if !ok || site == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "export 需要 --site", 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	service := reports.NewService(reports.ProductionDepsFromEnv())
	result, runErr := service.RunReport(context.Background(), scope, reportID,
		json.RawMessage(`{"site":`+strconv.Quote(site)+`}`))
	if runErr != nil {
		return managedErr(args, stdout, stderr, "export_failed", runErr.Error(), 3)
	}
	if output, ok := flagValue(args, "--output"); ok && output != "" {
		payload := map[string]any{"status": result.Status, "warnings": result.Warnings}
		if len(result.Data) > 0 {
			var data any
			if err := json.Unmarshal(result.Data, &data); err == nil {
				payload["data"] = data
			}
		}
		encoded, _ := json.MarshalIndent(payload, "", "  ")
		if err := os.WriteFile(output, append(encoded, '\n'), 0o600); err != nil {
			return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
		}
	}
	return writeResult(args, stdout, stderr, result)
}

func runGSCData(kind string, args []string, stdout, stderr io.Writer) int {
	site, ok := flagValue(args, "--site")
	if !ok || site == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "需要 --site", 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	deps := reports.ProductionDepsFromEnv()
	if deps.GSC == nil {
		return managedMissing(args, stdout, stderr, "GSC 访问令牌（SEO_GSC_ACCESS_TOKEN/PROPERTY）")
	}
	dimensions := []string{"query", "page"}
	if kind == "gsc-query" {
		dimensions = []string{"query"}
	}
	if raw, ok := flagValue(args, "--dimensions"); ok {
		dimensions = nil
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				dimensions = append(dimensions, trimmed)
			}
		}
	}
	days, _ := intFlag(args, "--days", 0)
	limit, _ := intFlag(args, "--limit", 0)
	startDate, _ := flagValue(args, "--start-date")
	endDate, _ := flagValue(args, "--end-date")
	searchType, _ := flagValue(args, "--type")
	data, dataErr := deps.GSC(context.Background(), scope, reports.GSCQuery{
		Site: site, Dimensions: dimensions, Days: days,
		StartDate: startDate, EndDate: endDate, SearchType: searchType,
		RowLimit: limit, Refresh: hasFlag(args, "--refresh"),
	})
	if dataErr != nil {
		return managedErr(args, stdout, stderr, "provider_failed", dataErr.Error(), 3)
	}
	return managedResult(args, stdout, stderr, data.Status, data, data.Warnings)
}

func runGA4Report(args []string, stdout, stderr io.Writer) int {
	property, ok := flagValue(args, "--property")
	if !ok || property == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "需要 --property", 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	deps := reports.ProductionDepsFromEnv()
	if deps.GA4 == nil {
		return managedMissing(args, stdout, stderr, "GA4 访问令牌（SEO_GA4_ACCESS_TOKEN/PROPERTY）")
	}
	dimensions := []string{"landingPage"}
	if raw, ok := flagValue(args, "--dimensions"); ok {
		dimensions = nil
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				dimensions = append(dimensions, trimmed)
			}
		}
	}
	limit, _ := intFlag(args, "--limit", 0)
	startDate, _ := flagValue(args, "--start-date")
	endDate, _ := flagValue(args, "--end-date")
	data, dataErr := deps.GA4(context.Background(), scope, reports.GA4Query{
		Property: property, Dimensions: dimensions, Limit: limit,
		StartDate: startDate, EndDate: endDate, Refresh: hasFlag(args, "--refresh"),
	})
	if dataErr != nil {
		return managedErr(args, stdout, stderr, "provider_failed", dataErr.Error(), 3)
	}
	return managedResult(args, stdout, stderr, data.Status, data, data.Warnings)
}

func intFlag(args []string, name string, fallback int) (int, bool) {
	value, ok := flagValue(args, name)
	if !ok {
		return fallback, false
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback, false
	}
	return parsed, true
}

func runLint(args []string, stdout, stderr io.Writer) int {
	text, _ := flagValue(args, "--text")
	if text == "" {
		if file, ok := flagValue(args, "--file"); ok {
			data, err := os.ReadFile(file)
			if err != nil {
				return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
			}
			text = string(data)
		}
	}
	if strings.TrimSpace(text) == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "需要 --text 或 --file", 2)
	}
	report := native.AnalyzeAIWriting(text)
	status := contracts.StatusComplete
	if len(report.Hits) > 0 {
		status = contracts.StatusPartial
	}
	return managedResult(args, stdout, stderr, status, report, report.Caveats)
}

func managedErr(args []string, stdout, stderr io.Writer, code, message string, exitCode int) int {
	return writeCLIError(args, stdout, stderr, strings.ToUpper(code), message, exitCode)
}

func positionalOr(words []string, index int) string {
	if index < len(words) {
		return words[index]
	}
	return ""
}

func sortedProviderNames() []string {
	names := make([]string, 0, len(providerInfos))
	for name := range providerInfos {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func validateDomain(domain string) error {
	domain = strings.TrimSpace(domain)
	if domain == "" || strings.ContainsAny(domain, "/\\ ") || !strings.Contains(domain, ".") {
		return fmt.Errorf("域名非法: %q", domain)
	}
	return nil
}

func copyDir(source, dest string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("不允许安装符号链接: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func runUpdates(args []string, stdout, stderr io.Writer) int {
	product, _ := flagValue(args, "--product")
	if product == "" {
		product = "Ranking"
	}
	limit, _ := intFlag(args, "--limit", 10)
	updates := reports.RankingUpdates(product, limit)
	status := contracts.StatusComplete
	warnings := []string{}
	if len(updates) == 0 {
		status = contracts.StatusEmpty
		warnings = append(warnings, "没有匹配的官方更新事件")
	}
	return managedResult(args, stdout, stderr, status, map[string]any{
		"source": "Google Search Status Dashboard", "product": product, "updates": updates,
	}, warnings)
}

func analyticsReport(storeCfg *localcfg.Store, provider string, args []string, stdout, stderr io.Writer) int {
	connections, _ := storeCfg.Connections()
	conn := connections["analytics:"+provider]
	if !conn.Connected || conn.CredentialRef == "" {
		return managedMissing(args, stdout, stderr, provider+" 统计连接")
	}
	secret, err := resolveCredential(conn.CredentialRef)
	if err != nil {
		return managedErr(args, stdout, stderr, "credential_missing", err.Error(), 3)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	limit, _ := intFlag(args, "--limit", 1000)
	var dataset providers.Dataset
	switch provider {
	case "clicky":
		siteID := conn.Property
		if value, ok := flagValue(args, "--property"); ok && value != "" {
			siteID = value
		}
		if siteID == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "Clicky 需要站点 ID（connect --property 或 --property）", 2)
		}
		types, _ := flagValue(args, "--type")
		if types == "" {
			types = "pages"
		}
		date, _ := flagValue(args, "--date")
		if date == "" {
			date = "last-30-days"
		}
		input, _ := json.Marshal(map[string]any{"type": types, "date": date, "limit": limit})
		var fetchErr error
		dataset, fetchErr = clicky.New(clicky.Config{SiteID: siteID, Sitekey: secret}).Fetch(context.Background(), scope, input)
		if fetchErr != nil {
			return managedErr(args, stdout, stderr, "provider_failed", fetchErr.Error(), 3)
		}
	case "simple-analytics":
		hostname := conn.Property
		if value, ok := flagValue(args, "--hostname"); ok && value != "" {
			hostname = value
		}
		if hostname == "" {
			return managedErr(args, stdout, stderr, "missing_argument", "Simple Analytics 需要 hostname（connect --property 或 --hostname）", 2)
		}
		input := map[string]any{"hostname": hostname, "limit": limit}
		if value, ok := flagValue(args, "--start-date"); ok {
			input["startDate"] = value
		}
		if value, ok := flagValue(args, "--end-date"); ok {
			input["endDate"] = value
		}
		raw, _ := json.Marshal(input)
		var fetchErr error
		dataset, fetchErr = simpleanalytics.New(simpleanalytics.Config{APIKey: secret}).Fetch(context.Background(), scope, raw)
		if fetchErr != nil {
			return managedErr(args, stdout, stderr, "provider_failed", fetchErr.Error(), 3)
		}
	default:
		return managedErr(args, stdout, stderr, "unknown_provider", "未知统计提供方", 2)
	}
	return managedResult(args, stdout, stderr, dataset.Status, dataset, dataset.Warnings)
}

func resolveCredential(ref string) (string, error) {
	switch {
	case strings.HasPrefix(ref, "env:"):
		value := strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:")))
		if value == "" {
			return "", fmt.Errorf("凭据引用 %s 对应的环境变量为空", ref)
		}
		return value, nil
	case strings.HasPrefix(ref, "file:"):
		data, err := os.ReadFile(strings.TrimPrefix(ref, "file:"))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	default:
		return "", fmt.Errorf("凭据引用必须是 env:NAME 或 file:/path，不保存明文密钥")
	}
}

func openResearchService() (*research.Service, *store.Store, []research.Adapter, error) {
	dsn := os.Getenv("MYGO_SEO_DSN")
	if dsn == "" {
		return nil, nil, nil, fmt.Errorf("MYGO_SEO_DSN 未设置")
	}
	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		return nil, nil, nil, err
	}
	var adapters []research.Adapter
	configPath := os.Getenv("MYGO_SEO_CONFIG")
	if configPath == "" {
		configPath = "config.local.json"
	}
	if opts, err := dataforseo.LoadLocalConfig(configPath); err == nil {
		adapters = append(adapters, dataforseo.NewAdapter(dataforseo.NewClient(opts)))
	}
	if key := os.Getenv("SEO_AHREFS_API_KEY"); key != "" {
		adapters = append(adapters, ahrefs.NewAdapter(ahrefs.NewClient(ahrefs.Options{APIKey: key})))
	}
	return research.NewService(st, adapters...), st, adapters, nil
}

func runResearch(words []string, provider, action string, args []string, stdout, stderr io.Writer) int {
	if action == "" {
		if provider == "" {
			if len(words) < 2 {
				return groupHelp(args, stdout, stderr, "research", []string{"<action> --target ... --confirm"})
			}
			action = words[1]
		}
	}
	if action == "" {
		return managedErr(args, stdout, stderr, "missing_argument", "缺少 research 动作", 2)
	}
	if !hasFlag(args, "--confirm") {
		return managedErr(args, stdout, stderr, "approval_required", "研究动作可能产生费用，需要 --confirm；预算由数据库预留/结算", 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	service, st, adapters, err := openResearchService()
	if err != nil {
		return managedMissing(args, stdout, stderr, "研究服务数据库/凭据: "+err.Error())
	}
	defer st.Close()
	if len(adapters) == 0 {
		return managedMissing(args, stdout, stderr, "DataForSEO/Ahrefs 凭据")
	}
	request := research.Request{Scope: scope, Action: action}
	if provider != "" {
		request.Provider = provider
	} else if value, ok := flagValue(args, "--provider"); ok {
		request.Provider = value
	}
	request.Target, _ = flagValue(args, "--target")
	if request.Target == "" {
		request.Target, _ = flagValue(args, "--site")
	}
	request.ScopeMode, _ = flagValue(args, "--scope")
	request.Country, _ = flagValue(args, "--country")
	request.Language, _ = flagValue(args, "--language")
	request.Device, _ = flagValue(args, "--device")
	request.Currency, _ = flagValue(args, "--currency")
	request.Refresh = hasFlag(args, "--refresh")
	request.Depth, _ = intFlag(args, "--depth", 0)
	request.Limit, _ = intFlag(args, "--limit", 0)
	if values := commaFlag(args, "--keywords"); len(values) > 0 {
		request.Keywords = values
	}
	if values := commaFlag(args, "--competitors"); len(values) > 0 {
		request.Competitors = values
	}
	if values := commaFlag(args, "--brand"); len(values) > 0 {
		request.Brand = values
	}
	result, runErr := service.Execute(context.Background(), request)
	if runErr != nil {
		return managedErr(args, stdout, stderr, "research_failed", runErr.Error(), 3)
	}
	status := contracts.StatusComplete
	if result.Partial {
		status = contracts.StatusPartial
	}
	warnings := append([]string{}, result.Notes...)
	if result.Pending {
		status = contracts.StatusPartial
		warnings = append(warnings, "提供方任务已付费但未就绪；taskId="+result.TaskID+" 可免费续取")
	}
	return managedResult(args, stdout, stderr, status, result, warnings)
}

func runSubmit(words []string, args []string, stdout, stderr io.Writer) int {
	if len(words) < 2 {
		return groupHelp(args, stdout, stderr, "submit", []string{
			"indexnow_key", "indexnow", "indexmysite", "indexmysite_status", "indexmysite_approve", "indexmysite_connect",
		})
	}
	action := words[1]
	if !hasFlag(args, "--confirm") {
		return managedErr(args, stdout, stderr, "approval_required", "提交动作需要 --confirm；发送不等于已收录", 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return managedErr(args, stdout, stderr, "scope_required", err.Error(), 2)
	}
	dsn := os.Getenv("MYGO_SEO_DSN")
	if dsn == "" {
		return managedMissing(args, stdout, stderr, "提交所需的 PostgreSQL 数据库")
	}
	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		return managedMissing(args, stdout, stderr, "PostgreSQL: "+err.Error())
	}
	defer st.Close()
	submitter := indexing.NewSubmitter(st)
	if token := os.Getenv("SEO_INDEX_MY_SITE_TOKEN"); token != "" {
		submitter.IMSToken = token
	}
	params := map[string]any{}
	for _, name := range []string{"site", "key", "name", "job-id", "url-id", "client-id", "redirect-uri", "state", "challenge"} {
		if value, ok := flagValue(args, "--"+name); ok {
			params[strings.ReplaceAll(name, "-", "_")] = value
		}
	}
	if values := commaFlag(args, "--urls"); len(values) > 0 {
		params["urls"] = values
	}
	if values := commaFlag(args, "--url-ids"); len(values) > 0 {
		params["url_ids"] = values
	}
	params["confirm"] = true
	if hasFlag(args, "--fast") {
		params["fast"] = true
	}
	if hasFlag(args, "--bing") {
		params["bing"] = true
	}
	if hasFlag(args, "--all") {
		params["all"] = true
	}
	raw, _ := json.Marshal(params)
	result, submitErr := submitter.Submit(context.Background(), indexing.Request{
		Scope: scope, Action: action, Params: raw,
	})
	if submitErr != nil {
		return managedErr(args, stdout, stderr, "submit_failed", submitErr.Error(), 3)
	}
	return writeResult(args, stdout, stderr, contracts.Result{
		Data: result.Data, Text: result.Text, Status: result.Status,
		Evidence: result.Evidence, Warnings: result.Warnings,
	})
}

func commaFlag(args []string, name string) []string {
	value, ok := flagValue(args, name)
	if !ok {
		return nil
	}
	var out []string
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func oauthClientConfig(storeCfg *localcfg.Store, settings localcfg.Settings, args []string) (oauth.Config, error) {
	clientID := settings.Auth.ClientID
	if value, ok := flagValue(args, "--client-id"); ok && value != "" {
		clientID = value
	}
	if clientID == "" {
		return oauth.Config{}, fmt.Errorf("缺少 OAuth client id，请先运行 auth setup-client")
	}
	secretRef := settings.Auth.CredentialRef
	if value, ok := flagValue(args, "--credential-ref"); ok && value != "" {
		secretRef = value
	}
	secret, err := oauth.ResolveSecret(secretRef)
	if err != nil {
		return oauth.Config{}, err
	}
	cfg := oauth.DefaultConfig(clientID, secret)
	if value := os.Getenv("SEO_OAUTH_AUTH_URL"); value != "" {
		cfg.AuthURL = value
	}
	if value := os.Getenv("SEO_OAUTH_TOKEN_URL"); value != "" {
		cfg.TokenURL = value
	}
	return cfg, nil
}

func oauthLogin(storeCfg *localcfg.Store, settings localcfg.Settings, args []string, stdout, stderr io.Writer) int {
	if callback, ok := flagValue(args, "--callback"); ok && callback != "" {
		return oauthComplete(storeCfg, settings, callback, args, stdout, stderr)
	}
	if hasFlag(args, "--start") {
		return oauthStart(storeCfg, settings, args, stdout, stderr)
	}
	cfg, err := oauthClientConfig(storeCfg, settings, args)
	if err != nil {
		return managedMissing(args, stdout, stderr, "OAuth 客户端配置: "+err.Error())
	}
	verifier, err := oauth.GenerateVerifier()
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	stateBytes := make([]byte, 16)
	_, _ = rand.Read(stateBytes)
	state := hex.EncodeToString(stateBytes)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	redirectURI := "http://" + listener.Addr().String() + "/oauth/callback"
	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "state 不匹配", http.StatusBadRequest)
			select {
			case errCh <- fmt.Errorf("OAuth state 不匹配"):
			default:
			}
			return
		}
		if message := r.URL.Query().Get("error"); message != "" {
			http.Error(w, "授权失败", http.StatusBadRequest)
			select {
			case errCh <- fmt.Errorf("OAuth 授权失败: %s", message):
			default:
			}
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "缺少授权码", http.StatusBadRequest)
			select {
			case errCh <- fmt.Errorf("OAuth 回调缺少授权码"):
			default:
			}
			return
		}
		_, _ = w.Write([]byte("授权完成，可以关闭此窗口并回到终端。"))
		codeCh <- code
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	authURL := cfg.AuthCodeURL(redirectURI, state, verifier)
	fmt.Fprintf(stdout, "在浏览器打开以下地址完成授权：\n%s\n", authURL)
	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	case <-time.After(10 * time.Minute):
		return managedErr(args, stdout, stderr, "oauth_timeout", "等待 OAuth 回调超时", 3)
	}
	token, err := cfg.Exchange(context.Background(), &http.Client{Timeout: 30 * time.Second}, code, redirectURI, verifier)
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	email, _ := flagValue(args, "--email")
	tokens := localcfg.Tokens{
		AccessToken: token.AccessToken, RefreshToken: token.RefreshToken,
		TokenType: token.TokenType, Scope: token.Scope,
		Email: email, ClientID: cfg.ClientID, TokenURL: cfg.TokenURL,
	}
	if !token.Expiry.IsZero() {
		tokens.Expiry = token.Expiry.UTC().Format(time.RFC3339)
	}
	if err := storeCfg.SaveTokens(tokens); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	if email != "" {
		accounts, _ := storeCfg.Accounts()
		accounts = append(accounts, localcfg.Account{Email: email, AddedAt: time.Now().UTC().Format(time.RFC3339), Default: true})
		_ = storeCfg.SaveAccounts(accounts)
		settings.DefaultAccount = email
		_ = saveSettings(storeCfg, settings)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"authorized": true, "email": email, "scope": token.Scope,
		"expiry": tokens.Expiry, "tokenStorage": "local-config-0600",
	}, nil)
}

func oauthRefresh(storeCfg *localcfg.Store, settings localcfg.Settings, args []string, stdout, stderr io.Writer) int {
	tokens, err := storeCfg.LoadTokens()
	if err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	if tokens.RefreshToken == "" {
		return managedMissing(args, stdout, stderr, "OAuth refresh token（先运行 auth login）")
	}
	cfg, err := oauthClientConfig(storeCfg, settings, args)
	if err != nil {
		return managedMissing(args, stdout, stderr, "OAuth 客户端配置: "+err.Error())
	}
	refreshed, err := cfg.Refresh(context.Background(), &http.Client{Timeout: 30 * time.Second}, tokens.RefreshToken)
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	tokens.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		tokens.RefreshToken = refreshed.RefreshToken
	}
	tokens.Scope = refreshed.Scope
	if !refreshed.Expiry.IsZero() {
		tokens.Expiry = refreshed.Expiry.UTC().Format(time.RFC3339)
	}
	if err := storeCfg.SaveTokens(tokens); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"refreshed": true, "expiry": tokens.Expiry,
	}, nil)
}

func runGA4Properties(args []string, stdout, stderr io.Writer) int {
	workspaceID := intFlagEnv(args, "--workspace-id", "MYGO_SEO_WORKSPACE_ID")
	scope := contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: workspaceID}
	if err := scope.Validate(); err != nil {
		return managedErr(args, stdout, stderr, "scope_required", "需要 --workspace-id 或 MYGO_SEO_WORKSPACE_ID", 2)
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		return managedErr(args, stdout, stderr, "local_config_error", err.Error(), 3)
	}
	tokenStore, err := oauth.StoreFromLocal(storeCfg)
	if err != nil {
		return managedMissing(args, stdout, stderr, "GA4 OAuth 令牌/客户端: "+err.Error())
	}
	adminURL := os.Getenv("SEO_GA4_ADMIN_URL")
	client := google.NewGA4(google.GA4Config{TokenStore: tokenStore, AdminURL: adminURL})
	properties, err := client.ListProperties(context.Background(), scope)
	if err != nil {
		return managedErr(args, stdout, stderr, "provider_failed", err.Error(), 3)
	}
	status := contracts.StatusComplete
	if len(properties) == 0 {
		status = contracts.StatusEmpty
	}
	return managedResult(args, stdout, stderr, status, map[string]any{"properties": properties}, nil)
}

func oauthStart(storeCfg *localcfg.Store, settings localcfg.Settings, args []string, stdout, stderr io.Writer) int {
	cfg, err := oauthClientConfig(storeCfg, settings, args)
	if err != nil {
		return managedMissing(args, stdout, stderr, "OAuth 客户端配置: "+err.Error())
	}
	verifier, err := oauth.GenerateVerifier()
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	stateBytes := make([]byte, 16)
	_, _ = rand.Read(stateBytes)
	state := hex.EncodeToString(stateBytes)
	redirectURI := "http://127.0.0.1:46123/oauth/callback"
	if value, ok := flagValue(args, "--redirect"); ok && value != "" {
		redirectURI = value
	}
	email, _ := flagValue(args, "--email")
	authURL := cfg.AuthCodeURL(redirectURI, state, verifier)
	pending := localcfg.PendingOAuth{
		State: state, Verifier: verifier, RedirectURI: redirectURI,
		Email: email, AuthURL: authURL, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := storeCfg.SavePendingOAuth(pending); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	if hasFlag(args, "--json") {
		return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
			"authUrl": authURL,
			"next":    "授权后浏览器会显示无法连接；复制地址栏完整 URL，运行 auth login --callback '<URL>'",
		}, nil)
	}
	fmt.Fprintf(stdout, "在浏览器打开以下地址完成授权：\n%s\n\n", authURL)
	fmt.Fprintf(stdout, "授权后浏览器会显示无法连接（本机未常驻监听）；复制地址栏完整 URL，运行：\n")
	fmt.Fprintf(stdout, "  seoapp auth login --callback '<回调整 URL>'\n")
	return 0
}

func oauthComplete(storeCfg *localcfg.Store, settings localcfg.Settings, callback string, args []string, stdout, stderr io.Writer) int {
	parsed, err := neturl.Parse(strings.TrimSpace(callback))
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", "回调 URL 非法: "+err.Error(), 2)
	}
	code := parsed.Query().Get("code")
	state := parsed.Query().Get("state")
	if code == "" {
		if message := parsed.Query().Get("error"); message != "" {
			return managedErr(args, stdout, stderr, "oauth_failed", "Google 返回错误: "+message, 3)
		}
		return managedErr(args, stdout, stderr, "oauth_failed", "回调 URL 缺少 code", 2)
	}
	pending, err := storeCfg.LoadPendingOAuth()
	if err != nil || pending.State == "" {
		return managedErr(args, stdout, stderr, "oauth_failed", "没有待完成的登录状态，请先运行 auth login --start", 2)
	}
	if state != "" && state != pending.State {
		return managedErr(args, stdout, stderr, "oauth_failed", "OAuth state 不匹配", 2)
	}
	cfg, err := oauthClientConfig(storeCfg, settings, args)
	if err != nil {
		return managedMissing(args, stdout, stderr, "OAuth 客户端配置: "+err.Error())
	}
	token, err := cfg.Exchange(context.Background(), &http.Client{Timeout: 30 * time.Second}, code, pending.RedirectURI, pending.Verifier)
	if err != nil {
		return managedErr(args, stdout, stderr, "oauth_failed", err.Error(), 3)
	}
	email := pending.Email
	if value, ok := flagValue(args, "--email"); ok && value != "" {
		email = value
	}
	tokens := localcfg.Tokens{
		AccessToken: token.AccessToken, RefreshToken: token.RefreshToken,
		TokenType: token.TokenType, Scope: token.Scope,
		Email: email, ClientID: cfg.ClientID, TokenURL: cfg.TokenURL,
	}
	if !token.Expiry.IsZero() {
		tokens.Expiry = token.Expiry.UTC().Format(time.RFC3339)
	}
	if err := storeCfg.SaveTokens(tokens); err != nil {
		return managedErr(args, stdout, stderr, "io_error", err.Error(), 3)
	}
	_ = storeCfg.ClearPendingOAuth()
	if email != "" {
		accounts, _ := storeCfg.Accounts()
		accounts = append(accounts, localcfg.Account{Email: email, AddedAt: time.Now().UTC().Format(time.RFC3339), Default: true})
		_ = storeCfg.SaveAccounts(accounts)
		settings.DefaultAccount = email
		_ = saveSettings(storeCfg, settings)
	}
	return managedResult(args, stdout, stderr, contracts.StatusComplete, map[string]any{
		"authorized": true, "email": email, "scope": token.Scope,
		"expiry": tokens.Expiry, "tokenStorage": "local-config-0600",
	}, nil)
}
