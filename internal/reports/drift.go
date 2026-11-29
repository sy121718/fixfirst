package reports

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"mygo-seo/internal/crawl"
	"mygo-seo/internal/localdb"
)

// DriftInput 是一次页面快照所需的原始证据；HTML 由 DOM 解析，不用正则。
type DriftInput struct {
	HTML       string
	FinalURL   string
	Canonical  crawl.CanonicalEvidence
	RobotsText string
	Sitemaps   []string
}

// DriftSnapshot 是规范化后的字段快照；Hash 是对全部字段的稳定哈希。
type DriftSnapshot struct {
	Hash        string   `json:"hash"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Canonical   string   `json:"canonical"`
	Robots      string   `json:"robots"`
	Sitemaps    []string `json:"sitemaps"`
	H1          []string `json:"h1"`
	CapturedAt  int64    `json:"capturedAt"`
}

// DriftChange 是一条字段级变更。
type DriftChange struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// normalizeDriftText 去掉全部空白并统一大小写，使哈希对排版变化稳定。
func normalizeDriftText(value string) string {
	var builder strings.Builder
	for _, field := range strings.Fields(strings.ToLower(value)) {
		builder.WriteString(field)
	}
	return builder.String()
}

// DriftSnapshotOf 把抓取证据转为规范化的可复算快照。
func DriftSnapshotOf(in DriftInput) DriftSnapshot {
	// 快照用 DOM 解析；FinalURL 为空时仍可解析，链接绝对化可能不完整但不影响文本字段。
	parsed := crawl.ParseHTMLForAudit(in.HTML, in.FinalURL)
	canonical := strings.TrimSpace(in.Canonical.URL)
	if in.Canonical.Status != "single" && in.Canonical.Status != "duplicate" {
		canonical = ""
	}
	sitemaps := append([]string(nil), in.Sitemaps...)
	for i := range sitemaps {
		sitemaps[i] = strings.TrimSpace(sitemaps[i])
	}
	sort.Strings(sitemaps)
	h1 := append([]string(nil), parsed.H1...)
	for i := range h1 {
		h1[i] = normalizeDriftText(h1[i])
	}
	snapshot := DriftSnapshot{
		Title:       normalizeDriftText(parsed.Title),
		Description: normalizeDriftText(parsed.Description),
		Canonical:   canonical,
		Robots:      normalizeDriftText(in.RobotsText),
		Sitemaps:    sitemaps,
		H1:          h1,
	}

	// 哈希覆盖所有字段，规范化忽略空白与列表顺序。
	payload, _ := json.Marshal([]any{
		snapshot.Title, snapshot.Description, snapshot.Canonical,
		snapshot.Robots, snapshot.Sitemaps, snapshot.H1,
	})
	sum := sha256.Sum256(payload)
	snapshot.Hash = hex.EncodeToString(sum[:])
	return snapshot
}

// DiffDrift 对比基线与当前快照，输出六类高价值变更及三级严重度。
// 只报告实际发生变化的字段；基线为空时由调用方走静默路径。
func DiffDrift(base, current DriftSnapshot) []DriftChange {
	var out []DriftChange
	add := func(kind, severity, before, after string) {
		if before != after {
			out = append(out, DriftChange{Kind: kind, Severity: severity, Before: before, After: after})
		}
	}
	// canonical 变更与 noindex 相关的 robots 变更是最高风险。
	canonicalSeverity := "high"
	if base.Canonical == "" || current.Canonical == "" {
		canonicalSeverity = "critical"
	}
	add("title", "high", base.Title, current.Title)
	add("meta", "medium", base.Description, current.Description)
	add("canonical", canonicalSeverity, base.Canonical, current.Canonical)
	robotsSeverity := "medium"
	if strings.Contains(current.Robots, "noindex") || strings.Contains(base.Robots, "noindex") {
		robotsSeverity = "critical"
	}
	add("robots", robotsSeverity, base.Robots, current.Robots)
	add("sitemap", "medium", strings.Join(base.Sitemaps, "\n"), strings.Join(current.Sitemaps, "\n"))
	add("h1", "high", strings.Join(base.H1, "\n"), strings.Join(current.H1, "\n"))
	return out
}

// RecordDrift 记录一次快照：首轮只写基线不报异动；后续对比并写入 change_log。
func RecordDrift(db *sql.DB, siteKey, pageURL string, current DriftSnapshot, base *DriftSnapshot) ([]DriftChange, error) {
	now := time.Now().Unix()
	if base == nil {
		detail, err := json.Marshal(current)
		if err != nil {
			return nil, err
		}
		return nil, localdb.AppendChange(db, siteKey, "drift:baseline", pageURL, now, string(detail))
	}
	changes := DiffDrift(*base, current)
	for _, change := range changes {
		detail, err := json.Marshal(change)
		if err != nil {
			return nil, err
		}
		if err := localdb.AppendChange(db, siteKey, "drift:"+change.Kind, pageURL, now, string(detail)); err != nil {
			return nil, err
		}
	}
	detail, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	if err := localdb.AppendChange(db, siteKey, "drift:baseline", pageURL, now, string(detail)); err != nil {
		return nil, err
	}
	return changes, nil
}

// LoadDriftBaseline 读取最近一次基线快照；未采集时返回 nil。
func LoadDriftBaseline(db *sql.DB, siteKey, pageURL string) (*DriftSnapshot, error) {
	items, err := localdb.ListChanges(db, siteKey, "drift:baseline", 100)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.RefID != pageURL {
			continue
		}
		var snapshot DriftSnapshot
		if err := json.Unmarshal([]byte(item.Detail), &snapshot); err != nil {
			return nil, err
		}
		return &snapshot, nil
	}
	return nil, nil
}
