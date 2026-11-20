package researchdata

import (
	"strings"
	"testing"
)

func TestProjectCreateReopenAndIsolation(t *testing.T) {
	store, _ := newTestStore(t)
	first, err := store.CreateProject(t.Context(), 1, "Example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Domain != "example.com" || first.SiteKey != "research:example.com" || first.Label != "example.com" {
		t.Fatalf("项目字段错误：%+v", first)
	}
	second, err := store.CreateProject(t.Context(), 1, "https://example.com/path", "示例站")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Label != first.Label {
		t.Fatalf("重复创建没有复用项目：%+v vs %+v", first, second)
	}
	if other, err := store.CreateProject(t.Context(), 2, "example.com", ""); err != nil || other.ID == first.ID {
		t.Fatalf("工作区之间没有隔离：%+v %v", other, err)
	}
	projects, err := store.Projects(t.Context(), 1, 10)
	if err != nil || len(projects) != 1 || projects[0].SiteKey != "research:example.com" {
		t.Fatalf("项目列表错误：%v %+v", err, projects)
	}
	if _, err := store.ProjectBySiteKey(t.Context(), 1, "research:example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectBySiteKey(t.Context(), 1, "sc-domain:example.com"); err == nil {
		t.Fatal("普通站点被当成研究项目")
	}
}

func TestProjectRejectsUnsafeDomains(t *testing.T) {
	store, _ := newTestStore(t)
	for _, domain := range []string{"127.0.0.1", "localhost", "http://localhost:8080", "user:pass@example.com"} {
		if _, err := store.CreateProject(t.Context(), 1, domain, ""); err == nil {
			t.Fatalf("不安全的项目域名被接受：%s", domain)
		}
	}
}

func TestProjectSiteKeyRoundTrip(t *testing.T) {
	key := ResearchSiteKey("https://www.Example.com/path")
	if key != "research:www.example.com" {
		t.Fatalf("site key = %s", key)
	}
	if domain := ResearchDomain(key); domain != "www.example.com" {
		t.Fatalf("domain = %s", domain)
	}
	if !strings.HasPrefix(ResearchSiteKey("example.com"), ResearchSitePrefix) {
		t.Fatal("缺少研究前缀")
	}
	if IsResearchSiteKey("sc-domain:example.com") {
		t.Fatal("GSC 站点被识别为研究项目")
	}
}
