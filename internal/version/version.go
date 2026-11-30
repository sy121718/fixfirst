// Package version 保存发行版本与 GitHub 更新检查。
// 检查只读公开 Releases API，不下载、不替换本地文件。
package version

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Current 是与 v1.0.0 标签对应的发行版本。
const Current = "1.0.0"

// Repo 是公开仓库的 owner/name。
const Repo = "sy121718/fixfirst"

// Release 是 GitHub Releases API 中与更新检查有关的字段。
type Release struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Result 是一次更新检查的结论；Available 为 false 时 URL 为空。
type Result struct {
	Available bool
	Latest    string
	URL       string
}

// Checker 读取最新正式版并比较版本。HTTP 客户端与 API 地址可注入，便于离线测试。
type Checker struct {
	Client  *http.Client
	BaseURL string
}

// releasesURL 返回 releases/latest 的完整地址。
func (c Checker) releasesURL() string {
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	return strings.TrimSuffix(base, "/") + "/repos/" + Repo + "/releases/latest"
}

// Check 查询最新非草稿、非预发布版本，返回是否比当前版本新。
func (c Checker) Check(ctx context.Context) (Result, error) {
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	url := c.releasesURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "FixFirst/"+Current)
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("GitHub 返回 %s", resp.Status)
	}
	var release Release
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return Result{}, err
	}
	if release.Draft || release.Prerelease {
		return Result{}, fmt.Errorf("最新版本是预发布，不提示更新")
	}
	latest := strings.TrimPrefix(release.TagName, "v")
	if latest == "" {
		return Result{}, fmt.Errorf("发行版缺少版本号")
	}
	available, err := newer(latest, Current)
	if err != nil {
		return Result{}, err
	}
	return Result{Available: available, Latest: latest, URL: release.HTMLURL}, nil
}

// newer 按点分数字版本比较，前导 v 由调用方去掉。
func newer(latest, current string) (bool, error) {
	parse := func(s string) ([]int, error) {
		parts := strings.Split(s, ".")
		out := make([]int, len(parts))
		for i, part := range parts {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("版本号 %q 无效", s)
			}
			out[i] = n
		}
		return out, nil
	}
	l, err := parse(latest)
	if err != nil {
		return false, err
	}
	c, err := parse(current)
	if err != nil {
		return false, err
	}
	for i := 0; i < max(len(l), len(c)); i++ {
		lv, cv := 0, 0
		if i < len(l) {
			lv = l[i]
		}
		if i < len(c) {
			cv = c[i]
		}
		if lv != cv {
			return lv > cv, nil
		}
	}
	return false, nil
}
