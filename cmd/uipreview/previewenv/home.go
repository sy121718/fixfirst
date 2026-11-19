// Package previewenv 在桌面主题初始化前设置临时配置和字体目录，仅供预览命令使用。
package previewenv

import (
	"fmt"
	"os"
	"path/filepath"
)

// Home 是进程自己新建的临时目录；调用方已有的任何目录都不属于预览。
var Home = prepare()

func prepare() string {
	root, err := os.MkdirTemp("", "mygo-seo-preview-home-")
	if err != nil {
		panic(fmt.Sprintf("创建预览临时目录：%v", err))
	}
	// internal/ui 初始化主题时就会枚举字体。此包在其之前初始化，防止读取用户字体、缓存或业务配置。
	for _, key := range []string{"FONTCONFIG_FILE", "FONTCONFIG_PATH", "FONTCONFIG_SYSROOT"} {
		os.Unsetenv(key) // 让字体库自行定位系统配置，不采用调用者指定的私有字体文件。
	}
	for k, v := range map[string]string{
		"HOME": root, "MYGO_SEO_HOME": root, "MYGO_SEO_CONFIG": filepath.Join(root, "config.local.json"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_CACHE_HOME": filepath.Join(root, "cache"),
		"XDG_DATA_HOME": filepath.Join(root, "share"),
	} {
		if err := os.Setenv(k, v); err != nil {
			os.RemoveAll(root)
			panic(fmt.Sprintf("隔离 %s：%v", k, err))
		}
	}
	return root
}
