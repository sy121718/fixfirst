package reports

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/localcfg"
)

const (
	indexSnapshotsFileName   = "index-snapshots.json"
	defaultLocalIndexSource  = "google.gsc.page-indexing.local"
	defaultExportIndexSource = "google.gsc.page-indexing.export"
	maxIndexSnapshotZipBytes = 16 << 20
	maxIndexSnapshotCSVBytes = 8 << 20
)

var indexSnapshotMu sync.Mutex

// indexSnapshotsFile 是本地保存的站点 GSC Page Indexing 快照表。
type indexSnapshotsFile map[string]IndexSnapshot

// normalizeIndexSiteKey 把 sc-domain: 与站点根 URL 归一化为统一等价键，便于跨属性格式复用。
func normalizeIndexSiteKey(site string) string {
	trimmed := strings.TrimSpace(site)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "sc-domain:") {
		host := strings.TrimSpace(trimmed[len("sc-domain:"):])
		host = strings.Trim(strings.ToLower(host), "/")
		return host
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

func findIndexSnapshot(snapshots indexSnapshotsFile, site string) (IndexSnapshot, bool) {
	if len(snapshots) == 0 {
		return IndexSnapshot{}, false
	}
	exact := strings.TrimSpace(site)
	if exact == "" {
		return IndexSnapshot{}, false
	}
	if snap, ok := snapshots[exact]; ok && snap.Available {
		return snap, true
	}
	targetNorm := normalizeIndexSiteKey(exact)
	if targetNorm == "" {
		return IndexSnapshot{}, false
	}
	for key, snap := range snapshots {
		if !snap.Available {
			continue
		}
		if normalizeIndexSiteKey(key) == targetNorm {
			return snap, true
		}
	}
	return IndexSnapshot{}, false
}

// LoadIndexSnapshot 从本地配置目录读取站点最近导入的 GSC Page Indexing 快照。
// 文件或记录不存在时返回 Available=false 且不报错。
func LoadIndexSnapshot(storeCfg *localcfg.Store, site string) (IndexSnapshot, error) {
	if storeCfg == nil {
		return IndexSnapshot{Available: false}, nil
	}
	indexSnapshotMu.Lock()
	defer indexSnapshotMu.Unlock()

	snapshots := indexSnapshotsFile{}
	if err := storeCfg.Load(indexSnapshotsFileName, &snapshots); err != nil {
		return IndexSnapshot{}, err
	}
	snap, ok := findIndexSnapshot(snapshots, site)
	if !ok {
		return IndexSnapshot{Available: false}, nil
	}
	if snap.Reasons != nil {
		snap.Reasons = maps.Clone(snap.Reasons)
	}
	EvaluateIndexConservation(&snap)
	freshness := ComputeIndexFreshness(snap, time.Now().UTC())
	snap.Freshness = &freshness
	return snap, nil
}

// IndexSnapshotTTLDays 是周频收录快照的默认保鲜天数（与 seo-daily-monitoring 12-11 规则对齐）。
const IndexSnapshotTTLDays = 7

// IndexReasonTolerance 返回未收录原因明细行合计的允许守恒容差：max(5, ceil(1% of notIndexed))。
// GSC 自身明细行在大站上偶发与 not_indexed 总数差 1–2 条，严格相等会误伤大站快照。
func IndexReasonTolerance(notIndexed int) int {
	if notIndexed <= 0 {
		return 5
	}
	pct := (notIndexed + 99) / 100
	if pct < 5 {
		return 5
	}
	return pct
}

// EvaluateIndexConservation 校验 indexed + not_indexed = total 及未收录原因合计是否在容差内。
func EvaluateIndexConservation(snap *IndexSnapshot) bool {
	if snap == nil {
		return false
	}
	if snap.Total == 0 && (snap.Indexed > 0 || snap.NotIndexed > 0) {
		snap.Total = snap.Indexed + snap.NotIndexed
	}
	reasonsTotal := 0
	for _, count := range snap.Reasons {
		reasonsTotal += count
	}
	snap.ReasonsTotal = reasonsTotal
	snap.DeltaTolerance = IndexReasonTolerance(snap.NotIndexed)
	delta := reasonsTotal - snap.NotIndexed
	if delta < 0 {
		delta = -delta
	}
	snap.UnexplainedDelta = delta
	totalOK := snap.Indexed+snap.NotIndexed == snap.Total
	reasonsOK := len(snap.Reasons) == 0 || delta <= snap.DeltaTolerance
	snap.ConservationOK = totalOK && reasonsOK
	return snap.ConservationOK
}

// ComputeIndexFreshness 计算周频收录快照的保鲜期元数据（7 天 TTL）。
func ComputeIndexFreshness(snap IndexSnapshot, now time.Time) IndexFreshness {
	asOf := strings.TrimSpace(snap.ReportDate)
	ref := snap.ObservedAt
	if asOf != "" {
		if parsed, err := time.Parse("2006-01-02", asOf); err == nil {
			ref = parsed
		}
	} else if !snap.ObservedAt.IsZero() {
		asOf = snap.ObservedAt.UTC().Format("2006-01-02")
	}
	ageDays := 0
	if !ref.IsZero() {
		ageDays = int(now.UTC().Sub(ref.UTC()).Hours() / 24)
		if ageDays < 0 {
			ageDays = 0
		}
	}
	return IndexFreshness{
		AsOfDate: asOf,
		AgeDays:  ageDays,
		Reused:   ageDays > 0,
		Stale:    ageDays > IndexSnapshotTTLDays,
	}
}

// SaveIndexSnapshot 将 GSC Page Indexing 快照保存到本地配置目录。
func SaveIndexSnapshot(storeCfg *localcfg.Store, site string, snap IndexSnapshot) error {
	if storeCfg == nil {
		return errors.New("本地配置存储未初始化")
	}
	key := strings.TrimSpace(site)
	if key == "" {
		return errors.New("站点标识不能为空")
	}

	snap.Available = true
	if snap.ObservedAt.IsZero() {
		snap.ObservedAt = time.Now().UTC()
	}
	if snap.Total == 0 && (snap.Indexed > 0 || snap.NotIndexed > 0) {
		snap.Total = snap.Indexed + snap.NotIndexed
	}
	if strings.TrimSpace(snap.Source) == "" {
		snap.Source = defaultLocalIndexSource
	}
	if strings.TrimSpace(snap.Scope) == "" {
		snap.Scope = key
	}
	if snap.Reasons != nil {
		snap.Reasons = maps.Clone(snap.Reasons)
	}
	EvaluateIndexConservation(&snap)

	indexSnapshotMu.Lock()
	defer indexSnapshotMu.Unlock()

	snapshots := indexSnapshotsFile{}
	if err := storeCfg.Load(indexSnapshotsFileName, &snapshots); err != nil {
		return err
	}
	if snapshots == nil {
		snapshots = indexSnapshotsFile{}
	}
	snapshots[key] = snap
	return storeCfg.Save(indexSnapshotsFileName, snapshots)
}

type indexSnapshotJSONPayload struct {
	Available  *bool          `json:"available,omitempty"`
	Indexed    int            `json:"indexed"`
	NotIndexed int            `json:"notIndexed"`
	Total      int            `json:"total"`
	Reasons    map[string]int `json:"reasons,omitempty"`
	ReportDate string         `json:"reportDate,omitempty"`
	ObservedAt string         `json:"observedAt,omitempty"`
	Source     string         `json:"source,omitempty"`
	Scope      string         `json:"scope,omitempty"`
	Evidence   string         `json:"evidence,omitempty"`
}

// ParseIndexSnapshotFile 解析用户从 GSC Pages 导出的 ZIP/CSV 或本地 JSON 快照。
func ParseIndexSnapshotFile(path string) (IndexSnapshot, error) {
	trimmed := strings.TrimSpace(strings.Trim(path, `"'`))
	if trimmed == "" {
		return IndexSnapshot{}, errors.New("请提供快照文件路径")
	}
	if strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			trimmed = filepath.Join(home, trimmed[2:])
		}
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	var (
		snap IndexSnapshot
		err  error
	)
	switch ext {
	case ".zip":
		snap, err = parseIndexSnapshotZip(trimmed)
	case ".csv":
		data, readErr := readLimitedFile(trimmed, maxIndexSnapshotCSVBytes)
		if readErr != nil {
			return IndexSnapshot{}, readErr
		}
		snap, err = parseIndexSnapshotCSV(data, filepath.Base(trimmed))
	case ".json":
		data, readErr := readLimitedFile(trimmed, maxIndexSnapshotCSVBytes)
		if readErr != nil {
			return IndexSnapshot{}, readErr
		}
		snap, err = parseIndexSnapshotJSON(data)
	default:
		return IndexSnapshot{}, fmt.Errorf("不支持的快照文件格式 %q（支持 .zip / .csv / .json）", ext)
	}
	if err != nil {
		return IndexSnapshot{}, err
	}
	snap.Available = true
	if snap.ObservedAt.IsZero() {
		snap.ObservedAt = time.Now().UTC()
	}
	if strings.TrimSpace(snap.Source) == "" {
		snap.Source = defaultExportIndexSource
	}
	if strings.TrimSpace(snap.Evidence) == "" {
		snap.Evidence = filepath.Base(trimmed)
	}
	if snap.Total == 0 && (snap.Indexed > 0 || snap.NotIndexed > 0) {
		snap.Total = snap.Indexed + snap.NotIndexed
	}
	return snap, nil
}

func readLimitedFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("读取快照文件失败: %w", err)
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("快照文件过大（上限 %d MB）", maxBytes>>20)
	}
	return os.ReadFile(path)
}

func parseIndexSnapshotJSON(data []byte) (IndexSnapshot, error) {
	var payload indexSnapshotJSONPayload
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), &payload); err != nil {
		return IndexSnapshot{}, fmt.Errorf("解析 JSON 快照失败: %w", err)
	}
	hasSummary := payload.Indexed > 0 || payload.NotIndexed > 0 || payload.Total > 0
	if !hasSummary && len(payload.Reasons) == 0 && (payload.Available == nil || !*payload.Available) {
		return IndexSnapshot{}, errors.New("JSON 快照缺少收录总数或原因明细")
	}
	snap := IndexSnapshot{
		Available:  true,
		Indexed:    payload.Indexed,
		NotIndexed: payload.NotIndexed,
		Total:      payload.Total,
		Reasons:    maps.Clone(payload.Reasons),
		ReportDate: strings.TrimSpace(payload.ReportDate),
		Source:     strings.TrimSpace(payload.Source),
		Scope:      strings.TrimSpace(payload.Scope),
		Evidence:   strings.TrimSpace(payload.Evidence),
	}
	if payload.ObservedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.ObservedAt); err == nil {
			snap.ObservedAt = parsed
		}
	}
	return snap, nil
}

func parseIndexSnapshotZip(path string) (IndexSnapshot, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return IndexSnapshot{}, fmt.Errorf("打开 ZIP 快照失败: %w", err)
	}
	defer zr.Close()

	var (
		snap      IndexSnapshot
		hasChart  bool
		reasons   = map[string]int{}
		totalRead int64
	)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Name))
		if !strings.HasSuffix(base, ".csv") {
			continue
		}
		rc, openErr := f.Open()
		if openErr != nil {
			return IndexSnapshot{}, fmt.Errorf("读取 ZIP 内文件 %s 失败: %w", f.Name, openErr)
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxIndexSnapshotCSVBytes+1))
		rc.Close()
		if readErr != nil {
			return IndexSnapshot{}, fmt.Errorf("读取 ZIP 内文件 %s 失败: %w", f.Name, readErr)
		}
		if int64(len(data)) > maxIndexSnapshotCSVBytes {
			return IndexSnapshot{}, fmt.Errorf("ZIP 内文件 %s 超过大小上限", f.Name)
		}
		totalRead += int64(len(data))
		if totalRead > maxIndexSnapshotZipBytes {
			return IndexSnapshot{}, errors.New("ZIP 解压内容超过大小上限")
		}

		switch {
		case base == "chart.csv" || strings.Contains(base, "chart"):
			date, notIndexed, indexed, ok, parseErr := parseIndexChartCSV(data)
			if parseErr != nil {
				return IndexSnapshot{}, fmt.Errorf("解析 %s 失败: %w", f.Name, parseErr)
			}
			if ok {
				snap.ReportDate = date
				snap.NotIndexed = notIndexed
				snap.Indexed = indexed
				snap.Total = indexed + notIndexed
				hasChart = true
			}
		case base == "critical issues.csv" || base == "non-critical issues.csv" ||
			base == "table.csv" || strings.Contains(base, "issue"):
			parsedReasons, parseErr := parseIndexReasonsCSV(data)
			if parseErr != nil {
				return IndexSnapshot{}, fmt.Errorf("解析 %s 失败: %w", f.Name, parseErr)
			}
			for reason, count := range parsedReasons {
				reasons[reason] += count
			}
		}
	}

	if len(reasons) > 0 {
		snap.Reasons = reasons
		if !hasChart {
			for _, count := range reasons {
				snap.NotIndexed += count
			}
			snap.Total = snap.Indexed + snap.NotIndexed
		}
	}
	if !hasChart && len(reasons) == 0 {
		return IndexSnapshot{}, errors.New("ZIP 中未识别到有效的 GSC Page Indexing Chart.csv 或 Issues CSV")
	}
	return snap, nil
}

func parseIndexSnapshotCSV(data []byte, fileName string) (IndexSnapshot, error) {
	rows, err := readCSVRows(data)
	if err != nil {
		return IndexSnapshot{}, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	if len(rows) < 2 {
		return IndexSnapshot{}, errors.New("CSV 内容为空或缺少数据行")
	}
	// 先按 Chart CSV 判断（第一列为日期 YYYY-MM-DD 或表头含 date/not indexed/indexed）
	if isChartCSV(rows) {
		date, notIndexed, indexed, ok, parseErr := parseIndexChartRows(rows)
		if parseErr != nil {
			return IndexSnapshot{}, parseErr
		}
		if !ok {
			return IndexSnapshot{}, errors.New("Chart CSV 中未找到有效日期统计行")
		}
		return IndexSnapshot{
			Indexed:    indexed,
			NotIndexed: notIndexed,
			Total:      indexed + notIndexed,
			ReportDate: date,
			Evidence:   fileName,
		}, nil
	}

	reasons, err := parseIndexReasonsRows(rows)
	if err != nil {
		return IndexSnapshot{}, err
	}
	if len(reasons) == 0 {
		return IndexSnapshot{}, errors.New("CSV 中未识别到收录数或未收录原因明细")
	}
	notIndexed := 0
	for _, count := range reasons {
		notIndexed += count
	}
	return IndexSnapshot{
		Indexed:    0,
		NotIndexed: notIndexed,
		Total:      notIndexed,
		Reasons:    reasons,
		Evidence:   fileName,
	}, nil
}

func readCSVRows(data []byte) ([][]string, error) {
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(trimmed))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.ReadAll()
}

func isChartCSV(rows [][]string) bool {
	if len(rows) < 2 {
		return false
	}
	header := strings.ToLower(strings.Join(rows[0], " "))
	if strings.Contains(header, "not indexed") || strings.Contains(header, "未编入") ||
		strings.Contains(header, "未收录") || strings.Contains(header, "date") || strings.Contains(header, "日期") {
		if len(rows[1]) >= 3 && isISODate(rows[1][0]) {
			return true
		}
	}
	for _, row := range rows[1:] {
		if len(row) >= 3 && isISODate(row[0]) {
			return true
		}
	}
	return false
}

func isISODate(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", trimmed)
	return err == nil
}

func parseIndexChartCSV(data []byte) (string, int, int, bool, error) {
	rows, err := readCSVRows(data)
	if err != nil {
		return "", 0, 0, false, err
	}
	return parseIndexChartRows(rows)
}

func parseIndexChartRows(rows [][]string) (date string, notIndexed, indexed int, ok bool, err error) {
	if len(rows) < 2 {
		return "", 0, 0, false, nil
	}
	header := rows[0]
	notIndexedCol, indexedCol := -1, -1
	for idx, col := range header {
		lower := strings.ToLower(strings.TrimSpace(col))
		switch {
		case strings.Contains(lower, "not indexed") || strings.Contains(lower, "not_indexed") ||
			strings.Contains(lower, "未编入") || strings.Contains(lower, "未收录"):
			if notIndexedCol == -1 {
				notIndexedCol = idx
			}
		case strings.Contains(lower, "indexed") || strings.Contains(lower, "已编入") || strings.Contains(lower, "已收录"):
			if indexedCol == -1 {
				indexedCol = idx
			}
		}
	}
	// 无法从表头识别时，按 GSC 默认列序：Date, Not indexed, Indexed
	if notIndexedCol == -1 || indexedCol == -1 {
		notIndexedCol, indexedCol = 1, 2
	}

	latestDate := ""
	for _, row := range rows[1:] {
		if len(row) <= notIndexedCol || len(row) <= indexedCol {
			continue
		}
		d := strings.TrimSpace(row[0])
		if !isISODate(d) {
			continue
		}
		ni, okNI := parseCountInt(row[notIndexedCol])
		ix, okIX := parseCountInt(row[indexedCol])
		if !okNI || !okIX {
			continue
		}
		if latestDate == "" || d >= latestDate {
			latestDate = d
			notIndexed = ni
			indexed = ix
			ok = true
		}
	}
	return latestDate, notIndexed, indexed, ok, nil
}

func parseIndexReasonsCSV(data []byte) (map[string]int, error) {
	rows, err := readCSVRows(data)
	if err != nil {
		return nil, err
	}
	return parseIndexReasonsRows(rows)
}

func parseIndexReasonsRows(rows [][]string) (map[string]int, error) {
	if len(rows) < 2 {
		return nil, nil
	}
	reasons := map[string]int{}
	for _, row := range rows[1:] {
		if len(row) < 2 {
			continue
		}
		reason := strings.TrimSpace(row[0])
		if reason == "" {
			continue
		}
		count := 0
		found := false
		for i := len(row) - 1; i >= 1; i-- {
			if n, ok := parseCountInt(row[i]); ok {
				count = n
				found = true
				break
			}
		}
		if found && count > 0 {
			reasons[reason] += count
		}
	}
	return reasons, nil
}

func parseCountInt(raw string) (int, bool) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" || cleaned == "-" || cleaned == "—" {
		return 0, false
	}
	cleaned = strings.ReplaceAll(cleaned, ",", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	v, err := strconv.Atoi(cleaned)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}
