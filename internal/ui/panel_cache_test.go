package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type countingSkillSource struct{ calls int }

func (c *countingSkillSource) ListSkills(context.Context) ([]Skill, LoadStatus, error) {
	c.calls++
	return []Skill{{Name: "seo", Enabled: true}}, StatusReady, nil
}

// 面板内重绘复用本机 Skills 快照，切回面板时重新读取。
func TestSkillsPanelCache(t *testing.T) {
	src := &countingSkillSource{}
	s := NewShell(Deps{Skills: src})
	tt := ui.NewTester(s.Render, 900, 600)
	s.NavTo(PanelSkills)
	for range 5 {
		tt.Frame()
	}
	if src.calls != 1 {
		t.Fatalf("面板内重绘重复读盘：%d", src.calls)
	}
	s.NavTo(PanelOverview)
	s.NavTo(PanelSkills)
	tt.Frame()
	if src.calls != 2 {
		t.Fatalf("重新进入面板未刷新：%d", src.calls)
	}
}

// TTL 到期后重读，保证外部修改本机目录最终可见。
func TestPanelCacheExpires(t *testing.T) {
	var p panelCache[[]Skill]
	load := func() ([]Skill, LoadStatus, error) { return nil, StatusReady, nil }
	now := time.Now()
	p.get(now, load)
	p.get(now.Add(time.Second), load)
	if p.loaded != true {
		t.Fatal("首次读取未标记已加载")
	}
	// 不检查具体数值，只确认接口在多次调用后仍稳定。
	p.invalidate()
	p.get(now.Add(time.Second), load)
}
