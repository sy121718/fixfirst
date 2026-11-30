package version

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"1.0.1", "1.0.0", true},
		{"1.1.0", "1.0.9", true},
		{"2.0.0", "1.9.9", true},
		{"1.0.0", "1.0.0", false},
		{"0.9.9", "1.0.0", false},
		{"1.0", "1.0.0", false},
	} {
		got, err := newer(tc.latest, tc.current)
		if err != nil || got != tc.want {
			t.Errorf("newer(%q,%q) = %v,%v，期望 %v", tc.latest, tc.current, got, err, tc.want)
		}
	}
	if _, err := newer("1.x", "1.0.0"); err == nil {
		t.Error("无效版本号应返回错误")
	}
}

func TestCheckRelease(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		status int
		want   Result
		err    bool
	}{
		{"新版本", `{"tag_name":"v1.2.0","html_url":"https://example.test/release"}`, 200,
			Result{Available: true, Latest: "1.2.0", URL: "https://example.test/release"}, false},
		{"当前版本", `{"tag_name":"v1.0.0","html_url":"https://example.test/release"}`, 200,
			Result{Available: false, Latest: "1.0.0", URL: "https://example.test/release"}, false},
		{"预发布", `{"tag_name":"v2.0.0","prerelease":true,"html_url":"https://example.test"}`, 200, Result{}, true},
		{"服务错误", `{}`, 500, Result{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			got, err := (Checker{Client: srv.Client(), BaseURL: srv.URL}).Check(context.Background())
			if tc.err {
				if err == nil {
					t.Fatal("期望错误")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Check() = %+v,%v，期望 %+v", got, err, tc.want)
			}
		})
	}
}
