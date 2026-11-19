package rank

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers/dataforseo"
	"mygo-seo/internal/research"
)

// DataForSEORunner 用 DataForSEO SERP 检查目标域名的自然排名。
type DataForSEORunner struct {
	mu      sync.Mutex
	adapter *dataforseo.Adapter
	err     error
}

// NewDataForSEORunner 创建 DataForSEO 排名检查器。
func NewDataForSEORunner() *DataForSEORunner { return &DataForSEORunner{} }

func (r *DataForSEORunner) adapterOrError() (*dataforseo.Adapter, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.adapter != nil {
		return r.adapter, nil
	}
	if r.err != nil {
		return nil, r.err
	}
	path := os.Getenv("MYGO_SEO_CONFIG")
	if path == "" {
		var candidates []string
		if storeCfg, err := localcfg.Open(); err == nil {
			candidates = append(candidates, storeCfg.Path("config.local.json"))
		}
		if executable, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(executable), "config.local.json"))
		}
		candidates = append(candidates, "config.local.json")
		for _, candidate := range candidates {
			if _, statErr := os.Stat(candidate); statErr == nil {
				path = candidate
				break
			}
		}
	}
	if path == "" {
		path = "config.local.json"
	}
	options, err := dataforseo.LoadLocalConfig(path)
	if err != nil {
		r.err = fmt.Errorf("DataForSEO 凭据未配置：%w", err)
		return nil, r.err
	}
	r.adapter = dataforseo.NewAdapter(dataforseo.NewClient(options))
	return r.adapter, nil
}

// Check 实现 SerpRunner。
func (r *DataForSEORunner) Check(ctx context.Context, domain string, phrases []string,
	country, device string) ([]SerpResult, string, error) {
	adapter, err := r.adapterOrError()
	if err != nil {
		return nil, "", err
	}
	outcome, err := adapter.Run(ctx, research.Request{
		Provider: research.ProviderDataForSEO, Action: research.ActionSerp,
		Keywords: phrases, Country: country, Device: device, Depth: 30,
	})
	if err != nil {
		return nil, "", err
	}
	target := bareDomain(domain)
	best := map[string]SerpResult{}
	for _, row := range outcome.Rows {
		phrase, _ := row["keyword"].(string)
		if phrase == "" {
			continue
		}
		position := intFromAny(row["position"])
		if position <= 0 {
			continue
		}
		rowDomain, _ := row["domain"].(string)
		rowURL, _ := row["url"].(string)
		if !domainMatches(target, rowDomain, rowURL) {
			continue
		}
		current, exists := best[phrase]
		if !exists || position < current.Position {
			best[phrase] = SerpResult{Phrase: phrase, Position: position, URL: rowURL, Found: true}
		}
	}
	results := make([]SerpResult, 0, len(phrases))
	for _, phrase := range phrases {
		if result, ok := best[phrase]; ok {
			results = append(results, result)
		} else {
			results = append(results, SerpResult{Phrase: phrase, Found: false})
		}
	}
	return results, outcome.Cost, nil
}

func bareDomain(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "sc-domain:")
	if strings.Contains(value, "://") {
		if parsed, err := url.Parse(value); err == nil {
			value = parsed.Hostname()
		}
	}
	value = strings.TrimSuffix(value, "/")
	return strings.TrimPrefix(value, "www.")
}

func domainMatches(target, domain, rawURL string) bool {
	if target == "" {
		return false
	}
	if candidate := bareDomain(domain); candidate == target {
		return true
	}
	if rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			return bareDomain(parsed.Hostname()) == target
		}
	}
	return false
}

func intFromAny(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		number, _ := strconv.Atoi(typed)
		return number
	default:
		return 0
	}
}
