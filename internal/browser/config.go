package browser

import "mygo-seo/internal/localcfg"

// Config 是浏览器桥的本地开关；默认关闭，需用户在设置中显式启用。
type Config struct {
	Enabled bool `json:"enabled"`
}

// LoadConfig 从本地配置根目录读取 browser.json；文件不存在或解析失败时返回默认关闭配置。
func LoadConfig(store *localcfg.Store) Config {
	if store == nil {
		return Config{}
	}
	var config Config
	if err := store.Load("browser.json", &config); err != nil {
		return Config{}
	}
	return config
}
