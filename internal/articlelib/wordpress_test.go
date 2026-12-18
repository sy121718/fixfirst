package articlelib

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type fakeWPServer struct {
	mu              sync.Mutex
	nextID          int64
	posts           map[int64]wpPost
	failNextSend    bool
	renameSlugTo2   bool
	stripMarker     bool
	duplicateMarker bool
	failPublicPage  bool
	createCount     int
	baseURL         string
}

func newFakeWP(t *testing.T) (*httptest.Server, *fakeWPServer) {
	t.Helper()
	fake := &fakeWPServer{nextID: 10, posts: map[int64]wpPost{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/wp-json/wp/v2/posts") {
			user, pass, ok := r.BasicAuth()
			if !ok || user != "editor" || pass != "super-secret-app-pass" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			tail := strings.TrimPrefix(r.URL.Path, "/wp-json/wp/v2/posts")
			tail = strings.TrimPrefix(tail, "/")
			if r.Method == http.MethodGet && tail == "" {
				var list []wpPost
				for _, p := range fake.posts {
					if st := r.URL.Query().Get("status"); st != "" && p.Status != st {
						continue
					}
					list = append(list, p)
				}
				_ = json.NewEncoder(w).Encode(list)
				return
			}
			if r.Method == http.MethodGet && tail != "" {
				id, _ := strconv.ParseInt(tail, 10, 64)
				p, exists := fake.posts[id]
				if !exists {
					http.Error(w, "not found", http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(p)
				return
			}
			if r.Method == http.MethodPost {
				var req struct {
					Title         string            `json:"title"`
					Slug          string            `json:"slug"`
					Excerpt       string            `json:"excerpt"`
					Content       string            `json:"content"`
					Status        string            `json:"status"`
					FeaturedMedia int64             `json:"featured_media"`
					Meta          map[string]string `json:"meta"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, "bad json", http.StatusBadRequest)
					return
				}
				rawContent := req.Content
				if fake.stripMarker {
					if idx := strings.Index(rawContent, "-->"); idx >= 0 {
						rawContent = strings.TrimSpace(rawContent[idx+3:])
					}
				}
				metaRaw := map[string]json.RawMessage{}
				for k, v := range req.Meta {
					b, _ := json.Marshal(v)
					metaRaw[k] = b
				}
				var id int64
				if tail == "" {
					fake.createCount++
					id = fake.nextID
					fake.nextID++
					slug := req.Slug
					if fake.renameSlugTo2 && slug != "" {
						slug = slug + "-2"
					}
					p := wpPost{
						ID:            id,
						Link:          fake.baseURL + "/" + slug + "/",
						Status:        req.Status,
						Slug:          slug,
						Title:         wpText{Raw: req.Title, Rendered: req.Title},
						Excerpt:       wpText{Raw: req.Excerpt, Rendered: req.Excerpt},
						Content:       wpText{Raw: rawContent, Rendered: rawContent},
						FeaturedMedia: req.FeaturedMedia,
						Meta:          metaRaw,
					}
					fake.posts[id] = p
					if fake.duplicateMarker {
						dupID := fake.nextID
						fake.nextID++
						dup := p
						dup.ID = dupID
						fake.posts[dupID] = dup
					}
				} else {
					id, _ = strconv.ParseInt(tail, 10, 64)
					p := fake.posts[id]
					p.Status = req.Status
					p.Title = wpText{Raw: req.Title, Rendered: req.Title}
					p.Content = wpText{Raw: rawContent, Rendered: rawContent}
					if req.Slug != "" {
						p.Slug = req.Slug
						p.Link = fake.baseURL + "/" + req.Slug + "/"
					}
					p.Meta = metaRaw
					fake.posts[id] = p
				}
				if fake.failNextSend {
					fake.failNextSend = false
					// 模拟远端已建稿但响应丢失/超时
					http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
					return
				}
				_ = json.NewEncoder(w).Encode(fake.posts[id])
				return
			}
		}
		// 公开页面回读
		if fake.failPublicPage {
			http.Error(w, "public page down", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	}))
	fake.baseURL = srv.URL
	t.Cleanup(srv.Close)
	return srv, fake
}

func TestT7WordPressDraftPublishAndCrashReconcile(t *testing.T) {
	ctx := t.Context()
	srv, fake := newFakeWP(t)
	s, _, a := testStore(t)

	wpCfg := WordPressConfig{BaseURL: srv.URL, YoastWritable: true}
	cfgBytes, err := json.Marshal(wpCfg)
	must(t, err)
	policy := testPolicy(t, srv.URL+"/", "AU", "hardware")
	ch, err := s.SaveChannel(ctx, Channel{SiteKey: policy.SiteKey, Kind: "wordpress", Name: "WP-Local", ConfigJSON: string(cfgBytes), CredentialRef: "wp-ref", Enabled: true})
	must(t, err)
	target, err := s.CreateTarget(ctx, a.ID, ch.SiteKey, ch.ID, "")
	must(t, err)

	wp := WordPress{Config: wpCfg, Username: "editor", AppPassword: "super-secret-app-pass", HTTP: srv.Client()}
	must(t, wp.Probe(ctx))
	pub := Publisher{Store: s, Adapter: wp}

	// 1. 模拟首次建稿：远端已创建且自动改名为 -2 slug，但本地响应超时 -> 进入 unknown
	fake.failNextSend = true
	fake.renameSlugTo2 = true
	rev := passReview("auditor-wp")
	prep, err := s.PrepareTarget(ctx, a.WorkspaceID, target, "draft", "writer-1", TargetDraft{
		Slug:  "test-post",
		Yoast: map[string]string{"_yoast_wpseo_title": "SEO Title"},
	}, policy, nil, &rev)
	must(t, err)
	apDraft, err := s.ApproveTarget(ctx, target, "", prep.Snapshot)
	must(t, err)
	if err := pub.Execute(ctx, target, apDraft, "worker-1"); err == nil {
		t.Fatal("远端超时应返回错误并转入 unknown")
	}
	var st, remID string
	must(t, s.db.QueryRow(`SELECT status,remote_id FROM publish_targets WHERE id=?`, target).Scan(&st, &remID))
	if st != "unknown" || remID != "" {
		t.Fatalf("超时后状态=%s remote_id=%q", st, remID)
	}
	// unknown 不允许重领，防止重复建稿
	if _, err := s.ClaimApproval(ctx, target, apDraft, "worker-2"); err == nil {
		t.Fatal("unknown 状态不应允许重领")
	}

	// 2. Reconcile 通过幂等标记找回 -2 slug 草稿，绝不重复创建
	beforeCreates := fake.createCount
	must(t, pub.Reconcile(ctx, target, apDraft))
	if fake.createCount != beforeCreates {
		t.Fatal("对账不应重新创建草稿")
	}
	must(t, s.db.QueryRow(`SELECT status,remote_id FROM publish_targets WHERE id=?`, target).Scan(&st, &remID))
	if st != "draft_confirmed" || remID == "" {
		t.Fatalf("对账后状态=%s remote_id=%q", st, remID)
	}

	// 3. 草稿确认后，经新审批正式发布并校验公开页面回读
	prepPub, err := s.PrepareTarget(ctx, a.WorkspaceID, target, "publish", "writer-1", TargetDraft{
		Slug:  "test-post-2",
		Yoast: map[string]string{"_yoast_wpseo_title": "SEO Title"},
	}, policy, nil, &rev)
	must(t, err)
	apPub, err := s.ApproveTarget(ctx, target, "", prepPub.Snapshot)
	must(t, err)
	must(t, pub.Execute(ctx, target, apPub, "worker-3"))
	var remURL string
	must(t, s.db.QueryRow(`SELECT status,remote_url FROM publish_targets WHERE id=?`, target).Scan(&st, &remURL))
	if st != "published" || !strings.HasPrefix(remURL, srv.URL) {
		t.Fatalf("发布后状态=%s url=%q", st, remURL)
	}

	// 4. 凭据脱敏：错误绝不泄露 AppPassword
	badWP := WordPress{Config: wpCfg, Username: "editor", AppPassword: "wrong-secret-password-xyz", HTTP: srv.Client()}
	if err := badWP.Probe(ctx); err == nil || strings.Contains(err.Error(), "wrong-secret-password-xyz") {
		t.Fatalf("认证失败应脱敏，实际 err=%v", err)
	}
}

func TestT7WordPressAmbiguousOrStrippedMarkerStaysUnknown(t *testing.T) {
	ctx := t.Context()
	srv, fake := newFakeWP(t)
	s, _, a := testStore(t)

	wpCfg := WordPressConfig{BaseURL: srv.URL, YoastWritable: false}
	cfgBytes, _ := json.Marshal(wpCfg)
	policy := testPolicy(t, srv.URL+"/", "AU", "hardware")
	ch, err := s.SaveChannel(ctx, Channel{SiteKey: policy.SiteKey, Kind: "wordpress", Name: "WP-Dup", ConfigJSON: string(cfgBytes), Enabled: true})
	must(t, err)
	target, err := s.CreateTarget(ctx, a.ID, ch.SiteKey, ch.ID, "")
	must(t, err)

	fake.duplicateMarker = true
	rev := passReview("auditor-dup")
	prep, err := s.PrepareTarget(ctx, a.WorkspaceID, target, "draft", "writer-1", TargetDraft{Slug: "dup-post"}, policy, nil, &rev)
	must(t, err)
	ap, err := s.ApproveTarget(ctx, target, "", prep.Snapshot)
	must(t, err)
	pub := Publisher{Store: s, Adapter: WordPress{Config: wpCfg, Username: "editor", AppPassword: "super-secret-app-pass", HTTP: srv.Client()}}
	if err := pub.Execute(ctx, target, ap, "worker-dup"); err == nil {
		t.Fatal("多条候选匹配同一标记应无法确认")
	}
	var st string
	must(t, s.db.QueryRow(`SELECT status FROM publish_targets WHERE id=?`, target).Scan(&st))
	if st != "unknown" {
		t.Fatalf("多条候选应保持 unknown，实际 %s", st)
	}
	// 人工确认未生效后才可转为 failed 重新送审
	must(t, s.ResolveUnknown(ctx, target, ap, RemoteResult{}, true))
	must(t, s.db.QueryRow(`SELECT status FROM publish_targets WHERE id=?`, target).Scan(&st))
	if st != "failed" {
		t.Fatalf("人工确认未生效后应为 failed，实际 %s", st)
	}
}

func TestT7SameSiteSerialPublishingLock(t *testing.T) {
	ctx := t.Context()
	s, _, a := testStore(t)
	a2, err := s.CreateArticle(ctx, Article{WorkspaceID: 1, Title: "第二篇", Slug: "second-post", Format: "technical_explainer", BodyHTML: "<p>正文2</p>"})
	must(t, err)
	policy := testPolicy(t, "https://serial.example/", "AU", "hardware")
	must(t, s.ReviewBase(ctx, a2, policy, nil, "writer-1", passReview("auditor-1")))
	a2, err = s.GetArticle(ctx, a2.WorkspaceID, a2.ID)
	must(t, err)

	t1, snap1 := testTarget(t, s, a, "https://serial.example/")
	t2, snap2 := testTarget(t, s, a2, "https://serial.example/")
	ap1, err := s.ApproveTarget(ctx, t1, "", snap1)
	must(t, err)
	ap2, err := s.ApproveTarget(ctx, t2, "", snap2)
	must(t, err)

	_, err = s.ClaimApproval(ctx, t1, ap1, "w1")
	must(t, err)
	// 同站点已有 publishing 目标时，第二个目标必须被拒绝
	_, err = s.ClaimApproval(ctx, t2, ap2, "w2")
	wantConflict(t, err)
}
