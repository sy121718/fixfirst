package articlelib

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestT8SSRFBlockedIPs(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.10",
		"169.254.169.254", // 云元数据
		"100.64.0.1",      // CGNAT
		"fc00::1",         // IPv6 ULA
		"fe80::1",         // IPv6 link-local
		"0.0.0.0",
	}
	for _, raw := range blocked {
		addr := netip.MustParseAddr(raw)
		if !isBlockedIP(addr) {
			t.Errorf("应当拦截受限地址 %s", raw)
		}
	}
	for _, allowed := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		addr := netip.MustParseAddr(allowed)
		if isBlockedIP(addr) {
			t.Errorf("误拦截公网地址 %s", allowed)
		}
	}
}

func TestT8CustomHTTPRejectsHTTPPrivateAndRedirect(t *testing.T) {
	ctx := t.Context()

	// 1. 拒绝 HTTP 明文
	plain := CustomHTTP{Config: CustomHTTPConfig{Endpoint: "http://example.com/hook", Method: "POST", FieldMap: map[string]string{"t": "title"}}}
	if err := plain.Probe(ctx); err == nil {
		t.Fatal("应拒绝非 HTTPS 地址")
	}

	// 2. 默认禁止回环地址（SSRF 防护）
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	blockedLocal := CustomHTTP{
		Config: CustomHTTPConfig{Endpoint: srv.URL + "/publish", Method: "POST", FieldMap: map[string]string{"t": "title"}},
		Secret: "top-secret-token-999",
		HTTP:   srv.Client(),
	}
	if err := blockedLocal.Probe(ctx); err == nil || !strings.Contains(err.Error(), "受限私网") {
		t.Fatalf("默认应拦截回环地址，实际 err=%v", err)
	}

	// 3. 禁止重定向
	redirSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
	}))
	defer redirSrv.Close()
	redirClient := CustomHTTP{
		Config:               CustomHTTPConfig{Endpoint: redirSrv.URL + "/publish", Method: "POST", FieldMap: map[string]string{"t": "title"}},
		Secret:               "top-secret-token-999",
		HTTP:                 redirSrv.Client(),
		allowLoopbackForTest: true,
	}
	if err := redirClient.Probe(ctx); err == nil || !strings.Contains(err.Error(), "禁止重定向") {
		t.Fatalf("应拒绝重定向，实际 err=%v", err)
	}
}

func TestT8CustomHTTPSafeJSONMappingAndPublishReadback(t *testing.T) {
	ctx := t.Context()
	var received map[string]any
	var srvURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer custom-secret-xyz" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"data":{"id":88}}`))
			return
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":     "88",
					"url":    srvURL + "/articles/quoted-title",
					"status": "draft",
				},
			})
			return
		}
	}))
	srvURL = srv.URL
	defer srv.Close()

	s, _, a := testStore(t)
	cfg := CustomHTTPConfig{
		Endpoint:           srv.URL + "/api/posts",
		Method:             "POST",
		FieldMap:           map[string]string{"post_title": "title", "body": "content", "idem": "idempotency_key", "state": "status"},
		ResponseIDPath:     "data.id",
		ResponseURLPath:    "data.url",
		ResponseStatusPath: "data.status",
		SuccessCodes:       []int{201},
	}
	cfgBytes, _ := json.Marshal(cfg)
	policy := testPolicy(t, srv.URL+"/", "AU", "hardware")
	ch, err := s.SaveChannel(ctx, Channel{SiteKey: policy.SiteKey, Kind: "custom_http", Name: "私有 CMS", ConfigJSON: string(cfgBytes), CredentialRef: "custom-ref", Enabled: true})
	must(t, err)
	target, err := s.CreateTarget(ctx, a.ID, ch.SiteKey, ch.ID, "")
	must(t, err)

	// 标题和正文包含双引号、换行与注入字符，必须经 encoding/json 安全转义
	rev := passReview("auditor-custom")
	prep, err := s.PrepareTarget(ctx, a.WorkspaceID, target, "draft", "writer-1", TargetDraft{
		Title:    `Quote "Injection" \n Test`,
		Slug:     "quoted-title",
		BodyHTML: `<p>Line "1"</p><p>Line 2</p>`,
	}, policy, nil, &rev)
	must(t, err)
	ap, err := s.ApproveTarget(ctx, target, "", prep.Snapshot)
	must(t, err)

	adapter := CustomHTTP{Config: cfg, Secret: "custom-secret-xyz", HTTP: srv.Client(), allowLoopbackForTest: true}
	must(t, adapter.Probe(ctx))
	pub := Publisher{Store: s, Adapter: adapter}
	must(t, pub.Execute(ctx, target, ap, "worker-custom"))

	if received["post_title"] != `Quote "Injection" \n Test` {
		t.Fatalf("结构化 JSON 映射损坏: %#v", received["post_title"])
	}
	var st, remID string
	must(t, s.db.QueryRow(`SELECT status,remote_id FROM publish_targets WHERE id=?`, target).Scan(&st, &remID))
	if st != "draft_confirmed" || remID != "88" {
		t.Fatalf("自定义渠道发布后状态=%s remote_id=%q", st, remID)
	}
	if !IsValidChannelKind("wordpress") || !IsValidChannelKind("custom_http") || IsValidChannelKind("unknown_cms") {
		t.Fatal("渠道注册表校验异常")
	}
}
