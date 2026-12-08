package seoteam

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	refName   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	hostName  = regexp.MustCompile(`(?i)^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	modelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,127}$`)
	quantity  = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,8})?%?$`)
	sensitive = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{6,}|gh[pousr]_|github_pat_|AIza[0-9a-z_-]{12,}|AKIA[0-9A-Z]{12,}|eyJ[a-z0-9_-]+\.|-----BEGIN|bearer\s|authorization\s*[:=]|api[_ -]?key|access[_ -]?token|refresh[_ -]?token|client[_ -]?secret|secret\s*[:=]|token\s*[:=]|password|cookie\s*[:=]|密码|密钥|令牌|<think|chain.of.thought|私有思维)`)
	// 角色提示词允许用户写“不要输出密码/密钥”之类的分析要求，因此只拦截明显的凭据模式与链接。
	roleSensitive = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{6,}|gh[pousr]_|github_pat_|AIza[0-9a-z_-]{12,}|AKIA[0-9A-Z]{12,}|eyJ[a-z0-9_-]+\.|-----BEGIN|bearer\s|authorization\s*[:=]|api[_ -]?key\s*[:=]|access[_ -]?token\s*[:=]|refresh[_ -]?token\s*[:=]|client[_ -]?secret\s*[:=])`)
)

func plain(s string, max int) bool {
	return utf8.ValidString(s) && len(s) <= max && strings.TrimSpace(s) == s &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) < 0 && !sensitive.MatchString(s)
}

func checkScope(s Scope) error {
	invalid := errors.New("必须选择工作区及完整的域属性或 URL 前缀属性")
	if s.WorkspaceID <= 0 || !plain(s.SiteKey, 2048) {
		return invalid
	}
	if h, ok := strings.CutPrefix(s.SiteKey, "sc-domain:"); ok {
		if !hostName.MatchString(h) {
			return invalid
		}
		return nil
	}
	u, err := url.Parse(s.SiteKey)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !hostName.MatchString(u.Hostname()) || u.User != nil || strings.ContainsAny(s.SiteKey, "?#\\ ") {
		return invalid
	}
	return nil
}

// 摘要只接收预先投影的总量，不接受任意文本、维度、地址、查询词或原始数据行。
var metrics = map[string]string{
	"gsc":   "clicks impressions ctr position",
	"ga4":   "sessions users engaged engaged_sessions key_events",
	"audit": "checked pages issues errors warnings passed failed score critical",
	"task":  "total running completed failed pending",
	"rank":  "tracked checked found missing avg_position",
}

func checkAggregate(e Evidence) bool {
	allowed, ok := metrics[e.Kind]
	if !ok || !plain(e.Summary, 512) || e.Summary == "" {
		return false
	}
	seen := make(map[string]bool)
	hasMetric := false
	for _, item := range strings.Split(e.Summary, ";") {
		key, value, ok := strings.Cut(strings.TrimSpace(item), "=")
		if !ok || seen[key] {
			return false
		}
		seen[key] = true
		switch key {
		case "start", "end":
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return false
			}
		case "partial":
			// 只有搜索与体检投影提供覆盖标志；覆盖元数据不能代替观察指标。
			if (e.Kind != "gsc" && e.Kind != "audit") || (value != "0" && value != "1") {
				return false
			}
		case "omitted":
			if e.Kind != "audit" || len(value) == 0 || len(value) > 15 || strings.Trim(value, "0123456789") != "" {
				return false
			}
		case "days":
			if !quantity.MatchString(value) {
				return false
			}
		default:
			if !slices.Contains(strings.Fields(allowed), strings.TrimPrefix(key, "prev_")) || !quantity.MatchString(value) {
				return false
			}
			hasMetric = true
		}
	}
	return hasMetric
}

// ValidateQuestion 供配置预览和提交共同校验业务问题。允许空串使用模板，最多 512 个 UTF-8 字节；不修改、保存或发送输入。
func ValidateQuestion(question string) error {
	return validatePromptText(question, 512)
}

func validatePromptText(text string, max int) error {
	if !plain(text, max) || strings.ContainsAny(text, "{}[]<>`@=\\") || strings.Contains(text, "://") {
		return errors.New("模板或问题必须是已确认的简短文本，不能含凭据、链接或原始行")
	}
	return nil
}

// ValidateRolePrompts 校验角色附加提示词；custom 是本轮额外允许的自定义角色名。
func ValidateRolePrompts(prompts map[string]string, custom ...string) error {
	allowed := map[string]bool{"search": true, "technical": true, "review": true, "single": true}
	for _, name := range custom {
		allowed[name] = true
	}
	total := 0
	for role, text := range prompts {
		if !allowed[role] || !plain(role, 64) {
			return errors.New("角色提示词包含未知角色")
		}
		if !validRolePrompt(text) {
			return errors.New("角色提示词必须是纯文本，不能含链接、凭据或控制字符")
		}
		total += len(text)
	}
	if total > 24<<10 {
		return errors.New("角色提示词总长度超限")
	}
	return nil
}

// validRolePrompt 允许换行与变量占位符，但仍然拒绝链接、凭据模式和控制字符。
func validRolePrompt(text string) bool {
	if !utf8.ValidString(text) || len(text) > 8<<10 || strings.Contains(text, "://") || roleSensitive.MatchString(text) {
		return false
	}
	return strings.IndexFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp))
	}) < 0
}

// validProfileRef 同时接受旧 profile ID 与新的“供应商|模型”编码。
func validProfileRef(s string) bool {
	if refName.MatchString(s) && plain(s, 64) {
		return true
	}
	provider, model, ok := strings.Cut(s, "|")
	return ok && refName.MatchString(provider) && model != "" && len(model) <= 128 &&
		plain(model, 128) && !strings.Contains(model, "|")
}

func checkRequest(r Request) (single bool, budget int, err error) {
	if !r.Confirmed {
		return false, 0, errors.New("必须由用户确认本次摘要、配置及外发后才能启动")
	}
	if err := checkScope(r.Scope); err != nil {
		return false, 0, err
	}
	if err := validatePromptText(r.Template, 96); err != nil {
		return false, 0, err
	}
	if err := ValidateQuestion(r.Question); err != nil {
		return false, 0, err
	}
	if r.Template == "" && r.Question == "" {
		return false, 0, errors.New("缺少本次分析模板或问题")
	}
	if len(r.Evidence) > 24 {
		return false, 0, errors.New("单次最多允许 24 条聚合证据")
	}
	seen := make(map[string]bool)
	for _, e := range r.Evidence {
		if e.Scope != r.Scope || !refName.MatchString(e.ID) || !plain(e.ID, 64) || seen[e.ID] {
			return false, 0, errors.New("证据必须来自同一工作区及完整属性，且本次引用编号必须唯一有效")
		}
		if e.Target != "" && e.Target != r.Scope.SiteKey && (!refName.MatchString(e.Target) || !plain(e.Target, 64)) {
			return false, 0, errors.New("证据目标只能是本站属性或本地引用，不能是跨站目标、页面或原始行")
		}
		if !checkAggregate(e) {
			return false, 0, errors.New("证据只能包含已获准的 SEO 合计指标，不接受自由文本或原始行")
		}
		seen[e.ID] = true
	}
	for _, p := range []string{r.Analyst, r.Technical, r.Reviewer} {
		if p != "" && !validProfileRef(p) {
			return false, 0, errors.New("模型配置必须是已授权的本地配置标识")
		}
	}
	if r.Analyst == "" {
		return false, 0, errors.New("尚未选择搜索分析模型配置")
	}
	single = (r.Technical == "" || r.Technical == r.Analyst) && (r.Reviewer == "" || r.Reviewer == r.Analyst)
	switch r.Engine {
	case "", EngineNative:
	case EngineSingle:
		if !single {
			return false, 0, errors.New("单模型模式不能忽略已选的其他模型配置")
		}
	case EngineTeam:
		if single {
			return false, 0, errors.New("团队模式需要不同的授权配置；单配置请选择原生单模型")
		}
	default:
		return false, 0, errors.New("此引擎只运行原生分析，不代跑外部协议")
	}
	if len(r.Custom) > 0 {
		if r.Engine != EngineTeam {
			return false, 0, errors.New("自定义分析员只用于团队模式")
		}
		names := make(map[string]bool, len(r.Custom))
		for _, custom := range r.Custom {
			name := strings.TrimSpace(custom.Name)
			if name == "" || name != custom.Name || !plain(name, 64) || names[strings.ToLower(name)] {
				return false, 0, errors.New("自定义分析员名称必须唯一且为纯文本")
			}
			if roleLabel[name] != "" || name == "single" || name == "search" || name == "technical" || name == "review" {
				return false, 0, errors.New("自定义分析员名称不能与内置角色相同")
			}
			if custom.Profile == "" || !validProfileRef(custom.Profile) {
				return false, 0, errors.New("自定义分析员缺少已授权的模型配置")
			}
			names[strings.ToLower(name)] = true
		}
	}
	customNames := make([]string, 0, len(r.Custom))
	for _, custom := range r.Custom {
		customNames = append(customNames, custom.Name)
	}
	if err := ValidateRolePrompts(r.RolePrompts, customNames...); err != nil {
		return false, 0, err
	}
	budget = 1
	if !single {
		if r.Technical == "" || r.Reviewer == "" {
			return false, 0, errors.New("多配置分析必须明确选择两位分析员及复核员配置")
		}
		budget = 3 + len(r.Custom)
	}
	if r.MaxCalls < 0 || r.MaxCalls > 0 && r.MaxCalls < budget {
		return false, 0, errors.New("本次调用预算不足，未启动或外发")
	}
	// 流程固定，不会因调用方提供更大的预算而扩展或重试。
	return single, budget, nil
}
