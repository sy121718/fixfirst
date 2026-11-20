package dataforseo

import (
	"os"
	"path/filepath"

	"mygo-seo/internal/localcfg"
)

// DiscoverLocalConfig 按本机约定查找并读取 DataForSEO 凭据。
// 返回的文件路径只用于状态提示；Options 中的凭据不得写入日志、界面或数据库。
func DiscoverLocalConfig() (Options, string, error) {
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
			if _, err := os.Stat(candidate); err == nil {
				path = candidate
				break
			}
		}
	}
	if path == "" {
		path = "config.local.json"
	}
	options, err := LoadLocalConfig(path)
	if err != nil {
		return Options{}, path, err
	}
	return options, path, nil
}
