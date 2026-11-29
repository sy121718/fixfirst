package crawl

// AuditView 是 DOM 解析结果中供跨包审计使用的字段子集。
type AuditView struct {
	Title       string
	Description string
	H1          []string
}

// ParseHTMLForAudit 解析 HTML 并返回审计字段，复用唯一的 DOM 解析路线。
func ParseHTMLForAudit(document, baseURL string) AuditView {
	parsed := parseHTML(document, baseURL)
	return AuditView{Title: parsed.title, Description: parsed.description, H1: append([]string(nil), parsed.h1s...)}
}
