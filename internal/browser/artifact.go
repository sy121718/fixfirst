package browser

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"mygo-seo/internal/contracts"
)

// artifactDir 返回浏览器证据目录；优先 MYGO_SEO_HOME，回退用户配置目录。
func artifactDir() (string, error) {
	root := os.Getenv("MYGO_SEO_HOME")
	if root == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(base, "mygo-seo")
	}
	dir := filepath.Join(root, "artifacts", "browser")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// saveScreenshot 把 base64 PNG 写入本地 artifact，返回证据引用。
// 截图仅作人工证据，不作为任何数值来源。
func saveScreenshot(data string, observedAt time.Time) (contracts.EvidenceRef, error) {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return contracts.EvidenceRef{}, fmt.Errorf("截图数据非法: %w", err)
	}
	if len(raw) == 0 {
		return contracts.EvidenceRef{}, errors.New("截图数据为空")
	}
	dir, err := artifactDir()
	if err != nil {
		return contracts.EvidenceRef{}, err
	}
	sum := fingerprintBytes(raw)
	path := filepath.Join(dir, sum+".png")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		tmp, err := os.CreateTemp(dir, ".shot-*")
		if err != nil {
			return contracts.EvidenceRef{}, err
		}
		if err := tmp.Chmod(0o600); err != nil {
			tmp.Close()
			return contracts.EvidenceRef{}, err
		}
		_, err = tmp.Write(raw)
		closeErr := tmp.Close()
		if err != nil || closeErr != nil {
			return contracts.EvidenceRef{}, errors.New("写入截图失败")
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			return contracts.EvidenceRef{}, err
		}
	}
	return contracts.EvidenceRef{
		ArtifactID: 0, Source: "browser.screenshot", ObservedAt: observedAt, Location: path,
	}, nil
}
