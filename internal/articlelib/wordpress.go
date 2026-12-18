package articlelib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// WordPressConfig 保存 WordPress 的非敏感连接设置。
type WordPressConfig struct {
	BaseURL       string `json:"base_url"`
	YoastWritable bool   `json:"yoast_writable"`
}

// WordPress 实现基于应用密码的草稿写入与只读回查。
type WordPress struct {
	Config                WordPressConfig
	Username, AppPassword string
	HTTP                  *http.Client
}

type wpFields struct {
	Title         string            `json:"title"`
	Slug          string            `json:"slug"`
	Excerpt       string            `json:"excerpt"`
	Content       string            `json:"content"`
	FeaturedMedia int64             `json:"featured_media"`
	Meta          map[string]string `json:"meta,omitempty"`
}

type wpText struct{ Raw, Rendered string }

type wpPost struct {
	ID                      int64
	Link, Status, Slug      string
	Title, Excerpt, Content wpText
	FeaturedMedia           int64 `json:"featured_media"`
	Meta                    map[string]json.RawMessage
}

func (w WordPress) posts(actionID string) (*url.URL, error) {
	u, err := siteURL(w.Config.BaseURL)
	if err != nil {
		return nil, err
	}
	u = u.JoinPath("wp-json", "wp", "v2", "posts")
	if actionID != "" {
		id, err := strconv.ParseInt(actionID, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("WordPress 文章 ID 无效")
		}
		u = u.JoinPath(actionID)
	}
	return u, nil
}

func (w WordPress) fetch(ctx context.Context, method string, u *url.URL, payload []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("WordPress 请求无效")
	}
	if w.Username != "" && w.AppPassword != "" {
		req.SetBasicAuth(w.Username, w.AppPassword)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	return productJSON(w.HTTP, req, out)
}

func (w WordPress) fields(claim ApprovalClaim) (wpFields, error) {
	var cfg WordPressConfig
	if digest(string(claim.Snapshot.ChannelConfig)) != claim.Snapshot.ChannelConfigSHA256 ||
		json.Unmarshal(claim.Snapshot.ChannelConfig, &cfg) != nil || cfg != w.Config {
		return wpFields{}, errors.New("WordPress 配置与审批快照不一致")
	}
	var body wpFields
	if json.Unmarshal(claim.Snapshot.Request, &body) != nil || strings.TrimSpace(body.Title) == "" ||
		strings.TrimSpace(body.Content) == "" || strings.Contains(body.Content, "go-seo-idempotency:") {
		return wpFields{}, errors.New("WordPress 快照字段无效")
	}
	if !w.Config.YoastWritable && len(body.Meta) > 0 {
		return wpFields{}, errors.New("Yoast REST 字段未开放，请去除不可写字段后重新审批")
	}
	return body, nil
}

// Probe 用只读 GET 确认 WP 编辑接口可访问，不提交文章。
func (w WordPress) Probe(ctx context.Context) error {
	u, err := w.posts("")
	if err != nil {
		return err
	}
	u.RawQuery = "context=edit&per_page=1"
	var records []wpPost
	return w.fetch(ctx, http.MethodGet, u, nil, &records)
}

// Send 消费冻结字段，首次建稿时写入已经持久化的客户端标记。
func (w WordPress) Send(ctx context.Context, claim ApprovalClaim) error {
	fields, err := w.fields(claim)
	if err != nil {
		return err
	}
	u, err := w.posts(claim.Snapshot.RemoteID)
	if err != nil {
		return err
	}
	if claim.Snapshot.RemoteID == "" {
		fields.Content = wpMarker(claim.IdempotencyKey) + "\n" + fields.Content
	}
	body, err := json.Marshal(struct {
		wpFields
		Status string `json:"status"`
	}{wpFields: fields, Status: claim.Snapshot.Action})
	if err != nil {
		return err
	}
	var post wpPost
	return w.fetch(ctx, http.MethodPost, u, body, &post)
}

func wpMarker(key string) string {
	return "<!-- go-seo-idempotency: " + key + " -->"
}

// Readback 按已知 ID 回读，首次建稿则按近期候选与持久化标记唯一认领。
func (w WordPress) Readback(ctx context.Context, claim ApprovalClaim) (RemoteResult, error) {
	fields, err := w.fields(claim)
	if err != nil {
		return RemoteResult{}, err
	}
	u, err := w.posts(claim.Snapshot.RemoteID)
	if err != nil {
		return RemoteResult{}, err
	}
	u.RawQuery = "context=edit"
	var post wpPost
	if claim.Snapshot.RemoteID != "" {
		if err := w.fetch(ctx, http.MethodGet, u, nil, &post); err != nil {
			return RemoteResult{}, err
		}
	} else {
		if claim.IdempotencyKey == "" {
			return RemoteResult{}, errors.New(noConfirmation)
		}
		u.RawQuery = "context=edit&status=draft&per_page=100&orderby=date&order=desc"
		var candidates []wpPost
		if err := w.fetch(ctx, http.MethodGet, u, nil, &candidates); err != nil {
			return RemoteResult{}, err
		}
		for _, candidate := range candidates {
			if !strings.Contains(candidate.Content.Raw, wpMarker(claim.IdempotencyKey)) {
				continue
			}
			if post.ID != 0 {
				return RemoteResult{}, errors.New(noConfirmation)
			}
			post = candidate
		}
	}
	expectedSlug := fields.Slug
	isGeneratedSlug := false
	if claim.Snapshot.RemoteID == "" && expectedSlug != "" {
		suffix, has := strings.CutPrefix(post.Slug, expectedSlug+"-")
		n, parseErr := strconv.Atoi(suffix)
		isGeneratedSlug = has && parseErr == nil && n >= 2
	}
	if post.ID <= 0 || post.Status != claim.Snapshot.Action ||
		(post.Title.Raw != fields.Title && html.UnescapeString(post.Title.Rendered) != fields.Title) ||
		(expectedSlug != "" && post.Slug != expectedSlug && !isGeneratedSlug) || post.FeaturedMedia != fields.FeaturedMedia {
		return RemoteResult{}, errors.New(noConfirmation)
	}
	for key, expected := range fields.Meta {
		var found string
		if json.Unmarshal(post.Meta[key], &found) != nil || found != expected {
			return RemoteResult{}, errors.New(noConfirmation)
		}
	}
	site, _ := siteURL(w.Config.BaseURL)
	link := post.Link
	if link != "" && !sameProductSite(site, link) {
		return RemoteResult{}, errors.New(noConfirmation)
	}
	if post.Status == "publish" {
		if link == "" {
			return RemoteResult{}, errors.New(noConfirmation)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return RemoteResult{}, errors.New(noConfirmation)
		}
		response, err := productRequest(w.HTTP, req)
		if err != nil {
			return RemoteResult{}, fmt.Errorf("公开页面无法回读: %w", err)
		}
		response.Body.Close()
	}
	return RemoteResult{ID: strconv.FormatInt(post.ID, 10), URL: link, Status: post.Status}, nil
}
