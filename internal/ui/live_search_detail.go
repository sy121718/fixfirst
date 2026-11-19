package ui

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // 桌面打包没有系统时区库时，也按洛杉矶当地日期计算窗口。

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/oauth"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
	"mygo-seo/internal/sitefile"
)

type liveDetailSearch struct {
	now    func() time.Time
	openDB func() (*sql.DB, error)
	http   *http.Client
}

// NewLiveDetailSearch 创建单站 GSC 明细源；构造及 Cached 都不会登录、刷新令牌或发网。
func NewLiveDetailSearch() DetailSearchSource {
	return &liveDetailSearch{now: time.Now, openDB: localdb.OpenDefault}
}

// searchGrantID 按当前授权隔离缓存，不信任默认账号、OAuth 客户端编号或列表序号。
// 仅持久化有域分隔的不可逆摘要；没有长期授权时宁可随访问令牌换代而错过旧缓存。
func searchGrantID(tokens localcfg.Tokens) string {
	kind, grant := "refresh", tokens.RefreshToken
	if grant == "" {
		kind, grant = "access", tokens.AccessToken
	}
	if grant == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("mygo/gsc-detail/v1\x00" + kind + "\x00" + strings.ToLower(strings.TrimSpace(tokens.Email)) + "\x00" + grant))
	return fmt.Sprintf("grant-v1:%x", sum)
}

type detailReadScope struct {
	key    sitefile.SearchKey
	cfg    *localcfg.Store
	at     time.Time
	tokens localcfg.Tokens
}

func (s *liveDetailSearch) scope(site Site, days int, dimension, filterDimension, filter string) (detailReadScope, error) {
	if err := site.Scope().Validate(); err != nil {
		return detailReadScope{}, err
	}
	if days != 7 && days != 28 && days != 90 {
		return detailReadScope{}, fmt.Errorf("搜索明细仅支持 7、28、90 天窗口")
	}
	at := s.now().UTC()
	rng, err := providers.FinalDateRange(days, at, providers.GoogleLocation())
	if err != nil {
		return detailReadScope{}, err
	}
	q := google.SearchDetailRequest{Property: site.Key, Range: rng, Dimension: dimension, FilterDimension: filterDimension, Filter: filter}
	if err := q.Validate(); err != nil {
		return detailReadScope{}, err
	}
	cfg, err := localcfg.Open()
	if err != nil {
		return detailReadScope{}, err
	}
	tokens, err := cfg.LoadTokens()
	if err != nil {
		return detailReadScope{}, err
	}
	key := sitefile.SearchKey{WorkspaceID: site.WorkspaceID, Account: searchGrantID(tokens), Site: site.Key, Start: rng.StartDate, End: rng.EndDate,
		Dimension: dimension, FilterDimension: filterDimension, Filter: filter}
	return detailReadScope{key: key, cfg: cfg, at: at, tokens: tokens}, nil
}

func (r detailReadScope) verifyGrant() error {
	current, err := r.cfg.LoadTokens()
	if err != nil {
		return err
	}
	if r.key.Account != searchGrantID(current) {
		return fmt.Errorf("Google 授权已变更，已放弃旧账号的明细结果")
	}
	return nil
}

// cached 只在同一授权仍然有效时向界面交付快照，哪怕数据库读取期间用户换了账号。
func (r detailReadScope) cached(ctx context.Context, db *sql.DB) (sitefile.SearchSnapshot, bool, error) {
	snap, ok, err := sitefile.CachedSearch(ctx, db, r.key)
	if err != nil || !ok {
		return sitefile.SearchSnapshot{}, false, err
	}
	if err := r.verifyGrant(); err != nil {
		return sitefile.SearchSnapshot{}, false, err
	}
	if snap.End != r.key.End {
		snap.Note += "当前请求窗口尚无可用的完整快照，显示上次采集的实际日期。"
	}
	return snap, true, nil
}

// Cached 按实际授权、窗口、完整属性和精确条件回读，不创建明细内容。
func (s *liveDetailSearch) Cached(ctx context.Context, site Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, bool, error) {
	r, err := s.scope(site, days, dimension, filterDimension, filter)
	if err != nil || r.key.Account == "" {
		return sitefile.SearchSnapshot{}, false, err
	}
	db, err := s.openDB()
	if err != nil {
		return sitefile.SearchSnapshot{}, false, err
	}
	return r.cached(ctx, db)
}

// boundDetailTokens 只使用开始时捕获的授权。换取的短期令牌仅供本次使用，不把
// 晚回的 OAuth 响应写回共享 tokens.json，以免覆盖用户刚完成的新登录。
type boundDetailTokens struct {
	detailReadScope
	http *http.Client
}

// AccessToken 使用固定授权获取本次采集的凭证，不存入业务缓存。
func (s boundDetailTokens) AccessToken(ctx context.Context, _ int64) (string, error) {
	t := s.tokens
	expires, _ := time.Parse(time.RFC3339, t.Expiry)
	if t.AccessToken != "" && (t.Expiry == "" || expires.After(s.at.Add(time.Minute))) {
		return t.AccessToken, nil
	}
	if t.RefreshToken == "" {
		return "", fmt.Errorf("Google 访问令牌已过期，请重新授权")
	}
	settings, err := s.cfg.Settings()
	if err != nil {
		return "", err
	}
	secret, err := oauth.ResolveSecret(settings.Auth.CredentialRef)
	if err != nil {
		return "", err
	}
	clientID := t.ClientID
	if clientID == "" {
		clientID = settings.Auth.ClientID
	}
	config := oauth.DefaultConfig(clientID, secret)
	if t.TokenURL != "" {
		config.TokenURL = t.TokenURL
	}
	if override := os.Getenv("SEO_OAUTH_TOKEN_URL"); override != "" {
		config.TokenURL = override
	}
	grant, err := config.Refresh(ctx, s.http, t.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := s.verifyGrant(); err != nil {
		return "", err
	}
	return grant.AccessToken, nil
}

// Refresh 明确拒绝采集中途更换授权，认证失败交给调用方重试。
func (boundDetailTokens) Refresh(context.Context, int64) error {
	return fmt.Errorf("搜索明细不强制刷新共享授权")
}

func (s *liveDetailSearch) collect(ctx context.Context, site Site, r detailReadScope) (sitefile.SearchSnapshot, error) {
	client := google.NewGSC(google.GSCConfig{Property: site.Key, TokenStore: boundDetailTokens{r, s.http}, HTTP: s.http})
	return sitefile.CollectSearch(ctx, client, site.Scope(), r.key, r.at)
}

// Refresh 原子发布一次有界采集。刷新失败时仍可返回旧快照及错误；不可用时 FetchedAt 为零。
func (s *liveDetailSearch) Refresh(ctx context.Context, site Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, error) {
	r, err := s.scope(site, days, dimension, filterDimension, filter)
	if err != nil {
		return sitefile.SearchSnapshot{}, err
	}
	if r.key.Account == "" {
		return sitefile.SearchSnapshot{}, fmt.Errorf("搜索明细需要本机 Google 授权")
	}
	db, err := s.openDB()
	if err != nil {
		return sitefile.SearchSnapshot{}, err
	}
	// 网络超时只取消本轮采集，不妨碍仍在浏览本站的调用方回读 SQLite。
	fetchCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	snap, err := s.collect(fetchCtx, site, r)
	cancel()
	if ctx.Err() != nil {
		return sitefile.SearchSnapshot{}, ctx.Err()
	}
	if grantErr := r.verifyGrant(); grantErr != nil {
		return sitefile.SearchSnapshot{}, grantErr
	}
	if err == nil {
		var best sitefile.SearchSnapshot
		best, err = sitefile.PublishSearch(ctx, db, r.key, snap)
		if err == nil {
			if grantErr := r.verifyGrant(); grantErr != nil {
				return sitefile.SearchSnapshot{}, grantErr
			}
			if snap.Partial && !best.Partial {
				best.Note += fmt.Sprintf("本次采集超过 %d 行上限，已保留上次完整快照。", google.SearchDetailLimit)
			}
			return best, nil
		}
	}
	old, _, cacheErr := r.cached(ctx, db)
	return old, errors.Join(err, cacheErr)
}
