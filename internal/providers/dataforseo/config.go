package dataforseo

import (
	"encoding/json"
	"fmt"
	"os"
)

// LocalConfig 是 config.local.json 中与 DataForSEO 相关的字段。
// 凭据只在内存中使用，结构体不实现可打印的字符串形式。
type LocalConfig struct {
	Providers struct {
		DataForSEO struct {
			APILogin    string `json:"api_login"`
			APIPassword string `json:"api_password"`
		} `json:"dataforseo"`
	} `json:"providers"`
}

// LoadLocalConfig 从本地配置文件读取 DataForSEO 凭据。
// 错误信息不含凭据内容；调用方不得记录返回的 Login/Password。
func LoadLocalConfig(path string) (Options, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Options{}, fmt.Errorf("读取本地提供方配置失败: %w", err)
	}
	var config LocalConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return Options{}, fmt.Errorf("解析本地提供方配置失败: %w", err)
	}
	login := config.Providers.DataForSEO.APILogin
	password := config.Providers.DataForSEO.APIPassword
	if login == "" || password == "" {
		return Options{}, fmt.Errorf("本地配置缺少 providers.dataforseo 凭据")
	}
	return Options{Login: login, Password: password}, nil
}
