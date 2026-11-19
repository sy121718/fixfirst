package indexing

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// IndexNow key 的持久化复用 artifacts：kind = indexnow_key，location = hostname，
// uri = 线上 key 文件地址（https://<host>/<key>.txt），sha256 = SHA-256(key)。
// key 本身由 key 文件公开提供，因而不属于额外秘密；明文不入日志。
// 追加新行即为最新绑定，不覆盖历史。

// indexNowKeyKind 是 key 绑定的 artifacts.kind。
const indexNowKeyKind = "indexnow_key"

// loadIndexNowKey 读取 hostname 当前绑定的 key；不存在返回空串。
func (s *Submitter) loadIndexNowKey(ctx context.Context, scope contracts.Scope, host string) (string, error) {
	uri := ""
	err := s.Store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT uri FROM artifacts
			WHERE kind = $1 AND location = $2
			ORDER BY observed_at DESC, id DESC
			LIMIT 1
		`, indexNowKeyKind, host).Scan(&uri)
	})
	if err == pgx.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return keyFromKeyFileURL(uri), nil
}

// keyBoundElsewhere 判断 key 是否已绑定到 host 之外的另一个 host。
// 同一 key 不得跨 host 复用。
func (s *Submitter) keyBoundElsewhere(ctx context.Context, scope contracts.Scope, host, key string) (bool, error) {
	hash := sha256Hex([]byte(key))
	var boundHost string
	err := s.Store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT location FROM artifacts
			WHERE kind = $1 AND sha256 = $2 AND location <> $3
			ORDER BY observed_at DESC, id DESC
			LIMIT 1
		`, indexNowKeyKind, hash, host).Scan(&boundHost)
	})
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return boundHost != "", nil
}

// keyFromKeyFileURL 从 https://<host>/<key>.txt 还原 key。
func keyFromKeyFileURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	base := strings.TrimSuffix(pathBase(parsed.Path), ".txt")
	if ValidIndexNowKey(base) {
		return base
	}
	return ""
}

// pathBase 取路径最后一段。
func pathBase(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		return trimmed[idx+1:]
	}
	return trimmed
}

// saveIndexNowKey 记录 host 当前 key 的绑定。
func (s *Submitter) saveIndexNowKey(ctx context.Context, scope contracts.Scope, host, key string) error {
	_, err := s.Store.CreateArtifact(ctx, scope, indexNowKeyKind, sha256Hex([]byte(key)), KeyFileURL(host, key), host, time.Now().UTC())
	return err
}

// recordKeyEvidence 为 key 文件检查追加证据；正文不含明文。返回证据引用与提示。
func (s *Submitter) recordKeyEvidence(ctx context.Context, scope contracts.Scope, host, key string, check keyFileCheck) (*contracts.EvidenceRef, string) {
	observed := time.Now().UTC()
	id, err := s.Store.CreateArtifact(ctx, scope, "indexnow_key_check", sha256Hex([]byte(key)), check.URL, host, observed)
	if err != nil {
		return nil, "key 文件检查证据写入失败: " + err.Error()
	}
	return &contracts.EvidenceRef{
		ArtifactID: id,
		Source:     "indexnow_key_check",
		ObservedAt: observed,
		Location:   host,
	}, ""
}
