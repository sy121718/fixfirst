package reports

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const (
	// wilsonZ95 是 95% 双侧置信区间对应的标准正态分位数。
	wilsonZ95 = 1.959963984540054
	// citationMinRuns 是同一 prompt×引擎至少需要 5 次独立会话。
	citationMinRuns = 5
	// citationMostLower 与 citationRarelyUpper 是三项判定的阈值。
	citationMostLower   = 0.5
	citationRarelyUpper = 0.3
)

// WilsonInterval 返回成功率的 95% Wilson 置信区间；n<=0 时返回 0..0。
// 这是唯一允许的引用率统计口径，不从行业数字估算。
func WilsonInterval(successes, runs int) (float64, float64) {
	if runs <= 0 {
		return 0, 0
	}
	if successes < 0 {
		successes = 0
	}
	if successes > runs {
		successes = runs
	}
	p := float64(successes) / float64(runs)
	z2 := wilsonZ95 * wilsonZ95
	n := float64(runs)
	denominator := 1 + z2/n
	centre := (p + z2/(2*n)) / denominator
	half := wilsonZ95 * math.Sqrt(p*(1-p)/n+z2/(4*n*n)) / denominator
	return math.Max(0, centre-half), math.Min(1, centre+half)
}

// CitationVerdict 按 Wilson 区间给出三项判定：most runs cited、rarely/never cited、
// inconsistent；不足 5 次独立会话时输出 too few runs。
func CitationVerdict(cited, runs int) string {
	if runs < citationMinRuns {
		return "too few runs"
	}
	low, high := WilsonInterval(cited, runs)
	switch {
	case low > citationMostLower:
		return "cited in most runs"
	case high < citationRarelyUpper:
		return "rarely or never cited"
	default:
		return "inconsistent"
	}
}

// CitationSummary 是一次 prompt×引擎采样的统计摘要。
type CitationSummary struct {
	Runs      int     `json:"runs"`
	CitedRuns int     `json:"citedRuns"`
	Rate      float64 `json:"rate"`
	Lower     float64 `json:"lower"`
	Upper     float64 `json:"upper"`
	Verdict   string  `json:"verdict"`
	Estimated bool    `json:"estimated"`
}

// SummarizeCitation 汇总真实记录；Estimated 永远为 false，避免估计值混入报告。
func SummarizeCitation(cited, runs int) CitationSummary {
	low, high := WilsonInterval(cited, runs)
	rate := 0.0
	if runs > 0 {
		rate = float64(cited) / float64(runs)
	}
	return CitationSummary{
		Runs: runs, CitedRuns: cited, Rate: rate,
		Lower: low, Upper: high,
		Verdict:   CitationVerdict(cited, runs),
		Estimated: false,
	}
}

// IntervalsOverlap 判断两个区间是否重叠；重叠即“无已证明差异”。
func IntervalsOverlap(a, b [2]float64) bool {
	return a[0] <= b[1] && b[0] <= a[1]
}

// CitationRow 是 CSV 中一条独立采样记录。
type CitationRow struct {
	Date         string
	Engine       string
	Prompt       string
	Run          string
	Cited        bool
	Mentioned    bool
	CitedDomains []string
	Answer       string
}

// ParseCitationCSV 解析手工记录的 date/engine/prompt/run/cited/mentioned/cited_domains/answer。
func ParseCitationCSV(r io.Reader) ([]CitationRow, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	index := map[string]int{}
	for i, name := range records[0] {
		index[strings.TrimSpace(strings.ToLower(name))] = i
	}
	for _, required := range []string{"engine", "prompt", "run", "cited"} {
		if _, ok := index[required]; !ok {
			return nil, fmt.Errorf("CSV 缺少列 %s", required)
		}
	}
	var rows []CitationRow
	for _, record := range records[1:] {
		get := func(name string) string {
			if i, ok := index[name]; ok && i < len(record) {
				return strings.TrimSpace(record[i])
			}
			return ""
		}
		cited, err := parseCitationFlag(get("cited"))
		if err != nil {
			return nil, err
		}
		mentioned, _ := parseCitationFlag(get("mentioned"))
		domains := []string{}
		for _, domain := range strings.Split(get("cited_domains"), ";") {
			if trimmed := strings.TrimSpace(domain); trimmed != "" {
				domains = append(domains, trimmed)
			}
		}
		rows = append(rows, CitationRow{
			Date: get("date"), Engine: get("engine"), Prompt: get("prompt"), Run: get("run"),
			Cited: cited, Mentioned: mentioned, CitedDomains: domains, Answer: get("answer"),
		})
	}
	return rows, nil
}

func parseCitationFlag(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "yes", "true", "1", "y":
		return true, nil
	case "no", "false", "0", "n", "":
		return false, nil
	default:
		return false, fmt.Errorf("未知的是否值 %q；请用 yes/no", raw)
	}
}

// SummarizeCitationRows 按 prompt×引擎分组汇总，返回可解释的统计结果。
func SummarizeCitationRows(rows []CitationRow) map[string]CitationSummary {
	grouped := map[string][2]int{}
	for _, row := range rows {
		key := row.Engine + "\x00" + row.Prompt
		count := grouped[key]
		count[1]++
		if row.Cited {
			count[0]++
		}
		grouped[key] = count
	}
	out := make(map[string]CitationSummary, len(grouped))
	for key, count := range grouped {
		out[key] = SummarizeCitation(count[0], count[1])
	}
	return out
}

// FormatRate 输出百分比文案，不添加小数位以伪装精度。
func FormatRate(value float64) string {
	return strconv.Itoa(int(math.Round(value*100))) + "%"
}
