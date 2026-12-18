package browser

import "mygo-seo/internal/localcfg"

// Config 是浏览器桥的本地开关；默认开启，用户可通过 browser.json 中 {"enabled": false} 显式关闭。
type Config struct {
	Enabled bool `json:"enabled"`
}

// LoadConfig 从本地配置根目录读取 browser.json；文件不存在时默认开启，
// 若显式写入 {"enabled": false} 则关闭。
func LoadConfig(store *localcfg.Store) Config {
	config := Config{Enabled: true}
	if store == nil {
		return config
	}
	if err := store.Load("browser.json", &config); err != nil {
		return Config{Enabled: true}
	}
	return config
}
