package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
)

const desktopW, desktopH = 1180, 760

// preview 在同一扇原生测试窗口中执行一段旅程。首个失败会阻止所有后续点击和出图。
type preview struct {
	t   *ui.Tester
	dir string
	err error
}

func newPreview(dir string, view func(*ui.Context)) *preview {
	return &preview{t: ui.NewTester(view, desktopW, desktopH), dir: dir}
}

func previewDirectory(dir string) (string, error) {
	if dir == "" {
		return os.MkdirTemp("", "mygo-seo-preview-")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Abs(dir)
}

func (p *preview) click(label string) {
	if p.err == nil {
		if err := p.t.Click(label); err != nil {
			p.err = fmt.Errorf("点击 %q：%w", label, err)
		}
	}
}

func (p *preview) clickAccess(role ui.Role, label string) {
	if p.err != nil {
		return
	}
	item, ok := p.t.AccessByRole(role, label)
	if !ok {
		p.err = fmt.Errorf("找不到 %v %q", role, label)
		return
	}
	p.t.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	p.t.Frame()
}

func (p *preview) close(label string) {
	p.click(label)
	if p.err == nil {
		p.t.Frame()
		if dialog, open := p.t.AccessByRole(ui.RoleDialog, ""); open {
			p.err = fmt.Errorf("点击 %q 后操作层 %q 仍打开", label, dialog.Name)
		}
	}
}

// nav 区分“自动化”等同名分组标题与可选择的导航项；按语义位置点击并核验选中状态。
func (p *preview) nav(label string) {
	if p.err != nil {
		return
	}
	// 较矮桌面上的最后几项会被侧栏底部状态条裁切；在导航树内滚动到目标。
	if tree, ok := p.t.Find("工作台分区"); ok {
		if target, found := p.t.Find(label); found {
			y := target.Y + target.H/2
			mid := tree.Y + tree.H/2
			if y < tree.Y+8 || y >= tree.Y+tree.H-8 {
				p.t.Scroll(tree.X+tree.W/2, mid, 0, y-mid)
				p.t.Frame()
			}
		}
	}
	for _, item := range p.t.AccessAll() {
		if item.Role != ui.RoleTreeItem || item.Name != label || item.Level < 2 || item.Offscreen {
			continue
		}
		r := item.Bounds
		p.t.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		p.t.Frame()
		for _, after := range p.t.AccessAll() {
			if after.Role == item.Role && after.Name == label && after.Level == item.Level && after.Selected {
				return
			}
		}
		p.err = fmt.Errorf("点击后导航项 %q 未选中", label)
		return
	}
	p.err = fmt.Errorf("没有可见导航项 %q", label)
}

func (p *preview) fillAccess(role ui.Role, label, text string) {
	if p.err != nil {
		return
	}
	p.clickAccess(role, label)
	if p.err != nil {
		return
	}
	p.t.Type(text)
	p.t.Frame()
}

func (p *preview) fill(label, text string) {
	p.click(label)
	if p.err != nil {
		return
	}
	p.t.Type(text)
	if field, ok := p.t.AccessByRole(ui.RoleTextField, label); !ok || field.Value != text {
		p.err = fmt.Errorf("输入框 %q 未收到预期内容", label)
	}
}

// 等待页面出现真实标识而非盲等固定时间；后台任务超时则不输出该图。
func (p *preview) wait(label string) {
	if p.err != nil {
		return
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.t.Frame()
		if _, ok := p.t.Find(label); ok {
			return
		}
		if time.Now().After(deadline) {
			p.err = fmt.Errorf("页面未出现 %q", label)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// reveal 用鼠标滚轮在内容列内露出屏外的按钮，不通过直接改变页面状态跳转。
func (p *preview) reveal(label string) {
	p.wait(label)
	if p.err != nil {
		return
	}
	r, _ := p.t.Find(label)
	h := float32(p.t.Image().Bounds().Dy())
	y := r.Y + r.H/2
	if r.H == 0 || y >= h || y < 0 {
		p.t.Scroll(r.X+r.W/2, h*0.7, 0, y-h/2)
		p.t.Frame()
	}
}

func (p *preview) size(w, h int) {
	if p.err == nil {
		p.t.SetSize(w, h)
		p.t.Frame()
	}
}

// shotSize 真实调整窗口，保留用户的选择、滚动及操作层，不重新挂载页面冒充响应式结果。
func (p *preview) shotSize(name, marker string, w, h int) {
	p.size(w, h)
	p.shot(name, marker)
	p.size(desktopW, desktopH)
}

// layer 只保存真正的模态窗口；侧抽屉必须贴右，提交按钮必须处在当前视口内。
func (p *preview) layer(name, title, footer string, drawer bool) {
	p.wait(footer)
	if p.err != nil {
		return
	}
	panel, ok := p.t.AccessByRole(ui.RoleDialog, title)
	button, hasButton := p.t.AccessByRole(ui.RoleButton, footer)
	bounds := p.t.Image().Bounds()
	w, h := float32(bounds.Dx()), float32(bounds.Dy())
	r, b := panel.Bounds, button.Bounds
	if !ok || !hasButton || b.W <= 0 || b.H <= 0 || b.Y < 0 || b.Y+b.H > h+1 || b.X < 0 || b.X+b.W > w+1 {
		p.err = fmt.Errorf("操作层 %q 或底部 %q 未完整显示：%v，%v", title, footer, r, b)
		return
	}
	if drawer && (r.X+r.W < w-1 || r.Y > 1 || r.H < h-1) {
		p.err = fmt.Errorf("%q 并非贴右全高抽屉：%v，窗口 %.0f×%.0f", title, r, w, h)
		return
	}
	p.shot(name, footer)
}

func (p *preview) shot(name, marker string) {
	p.wait(marker)
	if p.err != nil {
		return
	}
	img := p.t.Image()
	r, _ := p.t.Find(marker)
	x, y := r.X+r.W/2, r.Y+r.H/2
	if r.W <= 0 || r.H <= 0 || x < 0 || y < 0 || x >= float32(img.Bounds().Dx()) || y >= float32(img.Bounds().Dy()) {
		p.err = fmt.Errorf("%s 的页面标识 %q 不在窗口内：%v", name, marker, r)
		return
	}
	path := filepath.Join(p.dir, "preview-"+name+".png")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		p.err = err
		return
	}
	err = png.Encode(file, img)
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path) // 只清理本次独占新建的残缺文件。
		p.err = fmt.Errorf("写入 %s：%w", path, err)
		return
	}
	fmt.Println(path)
}
