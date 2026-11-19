// Package dshteam 为桌面 SEO 团队提供只读发行包检测与内存 SDK 契约预检，不包含执行后端。
package dshteam

import (
	"encoding/json/v2"
	"io"
	"regexp"
)

const release = "0.2.2-rc.4"
const limitation = "仅以假 stdio 验证 DSH " + release + " 标准 SDK 契约；未验证真实 Agent Team、成员 modelSelection 授权及 SEO 专用隔离，不可启动或发送本站数据。"

// Status 表示本机检测结果；Version 仅指标准 CLI 安装清单中的发行版本，未知为空。
type Status struct {
	Available   bool
	Description string
	Version     string
}

// LocalStatus 只读本机已识别安装布局的公开清单，不探查 PATH、用户配置或源码，不启动进程。
func LocalStatus() Status {
	s := Status{Description: "未识别本机标准 CLI 发行清单。" + limitation}
	f := localManifest()
	if f == nil {
		return s
	}
	defer f.Close()
	// 限定可读内容、返回字段及版本格式；不把文件内容或解析错误带进 UI。
	const limit = 64 << 10
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return s
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	var pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Bin     struct {
			DSH string `json:"dsh"`
		} `json:"bin"`
	}
	if err != nil || len(b) > limit || json.Unmarshal(b, &pkg) != nil || pkg.Name != "@deepseek-ai/dsh" || pkg.Bin.DSH != "lib/bin.js" || !releaseNumber.MatchString(pkg.Version) {
		return s
	}
	s.Version = pkg.Version
	if pkg.Version != release {
		s.Description = "本机标准 CLI 发行包 " + pkg.Version + " 不在适配范围。" + limitation
	} else {
		s.Description = "本机标准 CLI 清单版本匹配，不代表团队可运行。" + limitation
	}
	return s
}

var releaseNumber = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-rc\.[0-9]{1,4})?$`)
