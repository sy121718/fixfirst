package contract_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/localcfg"
)

func TestGA4Properties(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	t.Setenv("TEST_OAUTH_SECRET", "secret")
	t.Setenv("MYGO_SEO_DSN", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"accountSummaries":[{"account":"accounts/1","displayName":"Example","propertySummaries":[{"property":"properties/123","displayName":"Example GA4","propertyType":"PROPERTY_TYPE_ORDINARY"}]}]}`)
	}))
	defer server.Close()
	t.Setenv("SEO_GA4_ADMIN_URL", server.URL)

	storeCfg, err := localcfg.Open()
	if err != nil {
		t.Fatalf("打开本地配置失败: %v", err)
	}
	settings, _ := storeCfg.Settings()
	settings.Auth.ClientID = "client"
	settings.Auth.CredentialRef = "env:TEST_OAUTH_SECRET"
	_ = storeCfg.SaveSettings(settings)
	if err := storeCfg.SaveTokens(localcfg.Tokens{
		AccessToken: "access", RefreshToken: "refresh",
		Expiry: time.Now().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("保存令牌失败: %v", err)
	}

	code, stdout, stderr := runCLI("analytics", "google", "properties", "--workspace-id", "1", "--json")
	if code != 0 {
		t.Fatalf("analytics google properties 失败: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"property": "properties/123"`) || !strings.Contains(stdout, `"displayName": "Example GA4"`) {
		t.Fatalf("属性列表不符: %s", stdout)
	}
}
