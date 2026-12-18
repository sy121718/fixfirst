package articlelib

// ChannelKindSpec 描述注册表中的一个发布渠道类型。
// 内置固定平台随版本递增，custom_http 始终作为兜底选项提供给未内置平台。
type ChannelKindSpec struct {
	Kind        string
	Label       string
	Builtin     bool
	Description string
}

var channelRegistry = []ChannelKindSpec{
	{
		Kind:        "wordpress",
		Label:       "WordPress（内置固定渠道）",
		Builtin:     true,
		Description: "原生 WP REST API + 应用密码，支持草稿优先、Yoast 字段与幂等对账。",
	},
	{
		Kind:        "custom_http",
		Label:       "自定义 HTTP 渠道（兜底）",
		Builtin:     false,
		Description: "对接尚未内置的私有 CMS 或第三方平台，采用结构化 JSON 映射与严格 SSRF 防护。",
	},
}

// RegisteredChannelKinds 返回所有已注册的渠道类型（固定选项在前，自定义兜底在后）。
func RegisteredChannelKinds() []ChannelKindSpec {
	return append([]ChannelKindSpec(nil), channelRegistry...)
}

// IsValidChannelKind 校验渠道类型是否在注册表中。
func IsValidChannelKind(kind string) bool {
	for _, spec := range channelRegistry {
		if spec.Kind == kind {
			return true
		}
	}
	return false
}
