package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/memory"
)

type knowledgeTestSites struct{}

func (knowledgeTestSites) ListSites(context.Context) ([]Site, LoadStatus, error) {
	return []Site{{ID: 1, Key: "demo-a", Label: "演示站点甲"}, {ID: 2, Key: "demo-b", Label: "演示站点乙"}}, StatusReady, nil
}

type knowledgeJourney struct {
	*testing.T
	*ui.Tester
	s    *Shell
	docs *LiveDocuments
}

// newKnowledgeJourney 只挂真实 MyGo 页面，业务库在临时目录；不构造网络客户端。
func newKnowledgeJourney(t *testing.T, width, height int) *knowledgeJourney {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	db, err := localdb.Open(filepath.Join(home, "demo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := docbase.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memory.OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	docs := &LiveDocuments{store: store}
	s := NewShell(Deps{Documents: docs, Memory: &LiveMemory{store: mem}, Sites: knowledgeTestSites{}})
	if err := s.SelectSite(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelKnowledge)
	s.cacheLoaded, s.siteCacheAt = true, time.Now()
	tt := ui.NewTesterWith(s.Render, width, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	j := &knowledgeJourney{T: t, Tester: tt, s: s, docs: docs}
	// 首屏数据走后台快照：先等它落地，后续步骤才能直接断言内容。
	j.settle()
	return j
}

func (j *knowledgeJourney) click(label string) {
	j.Helper()
	if err := j.Click(label); err != nil {
		j.Fatalf("点击 %q：%v；界面 %v", label, err, j.Texts())
	}
	j.Frame()
	j.settle()
}

func (j *knowledgeJourney) typeIn(label, value string) {
	j.Helper()
	j.click(label)
	j.Key(ui.Ctrl, ui.KeyA)
	j.Type(value)
	j.Frame()
}

func (j *knowledgeJourney) absent(labels ...string) {
	j.Helper()
	for _, label := range labels {
		if _, found := j.Access(label); found {
			j.Fatalf("不应挂载 %q", label)
		}
	}
}

// snapshotSettled 报告快照是否已经落地过一次加载（成功或失败）。
//
// 与 peek 的区别：peek 把"从未加载"也报成 StatusLoading，这里能把它和
// "正在加载"区分开，避免等待一个还没被任何一帧触发的快照。
func snapshotSettled[T any](st *snapshotState[T]) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.loading && (st.loaded || st.errText != "")
}

// settle 等当前知识库页签依赖的后台加载落地。
//
// 知识库数据改为异步快照后，首帧只画加载态，数据在后台取。这里把等待收敛到
// 一个 helper 里，用例本身仍按"数据已就位"的同步语义断言。
func (j *knowledgeJourney) settle() {
	j.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j.Frame()
		if j.settled() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	j.Fatalf("知识库快照未就绪，界面：%v", j.Texts())
}

// settled 只等当前页签真正用到的那一份快照，避免等一个永远不会加载的快照。
func (j *knowledgeJourney) settled() bool {
	if j.s.knowledgeTab == 3 {
		return snapshotSettled(&j.s.memSnap)
	}
	return snapshotSettled(&j.s.kbSnap)
}

func (j *knowledgeJourney) waitFor(check func() bool) {
	j.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j.Frame()
		if check() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	j.Fatalf("异步操作未达到预期，界面：%v", j.Texts())
}

func (j *knowledgeJourney) list(site, kb string) []docbase.Document {
	j.Helper()
	docs, err := j.docs.List(context.Background(), site, kb, "")
	if err != nil {
		j.Fatal(err)
	}
	return docs
}

// TestKnowledgeDocumentJourney 从空态建库、验证、取消再保存，最后具名删除。
func TestKnowledgeDocumentJourney(t *testing.T) {
	j := newKnowledgeJourney(t, 1100, 820)
	j.absent("知识库名称", "文档标题", "文档内容", "知识库目录", "删除空库")
	if !j.HasText("文档知识库为空") || j.HasText("全部 0") {
		t.Fatalf("空库未直接展示添加/导入入口：%v", j.Texts())
	}
	j.click("新建知识库")
	j.click("创建知识库")
	if !j.HasText("知识库名称不能为空") {
		t.Fatal("未提示必填名称")
	}
	j.typeIn("知识库名称", docbase.DefaultKnowledgeBaseName)
	j.click("创建知识库")
	if field, _ := j.Access("知识库名称"); field.Value != docbase.DefaultKnowledgeBaseName || !strings.Contains(strings.Join(j.Texts(), "\n"), "创建失败") {
		t.Fatal("重名被服务拒绝时应保留名称并提供重试")
	}
	j.typeIn("知识库名称", "演示资料")
	j.click("创建知识库")
	kb := j.s.docKB
	if kb == "" || kb == docbase.DefaultKnowledgeBaseID("demo-a") || !j.HasText("已创建知识库：演示资料") {
		t.Fatal("没有切到刚创建的库")
	}
	j.click("添加第一篇文档")
	j.absent("知识库目录", "知识库名称")
	j.typeIn("文档标题", "不应写入")
	j.Key(0, ui.KeyEscape)
	j.click("放弃修改")
	if len(j.list("demo-a", kb)) != 0 || !j.Focused("添加第一篇文档") {
		t.Fatal("放弃不应写入，且焦点应返回空态入口")
	}
	j.click("添加文档")
	if title, _ := j.Access("文档标题"); title.Value != "" {
		t.Fatalf("重开继承了上次草稿 %q", title.Value)
	}
	j.typeIn("文档标题", "品牌演示文档")
	j.click("保存文档")
	if !j.HasText("文档内容不能为空") || !j.s.actionOpen(actionAddDoc) {
		t.Fatal("验证失败未保留表单")
	}
	j.click("文档分类")
	j.click("品牌与规范")
	j.typeIn("文档标签", "甲,乙")
	j.typeIn("文档内容", strings.Repeat("演示品牌约定。", 180))
	j.click("保存文档")
	j.waitFor(func() bool { return !j.s.actionOpen(actionAddDoc) && j.HasText("品牌演示文档") })
	docs := j.list("demo-a", kb)
	if len(docs) != 1 || docs[0].Category != "brand" || len(docs[0].Tags) != 2 || docs[0].VersionNo != 1 || docs[0].Chunks < 2 {
		t.Fatalf("文档未按表单或未单次写入：%+v", docs)
	}
	if button, found := j.Access("删除空库"); !found || !button.Disabled {
		t.Fatal("非空库应保护删除入口")
	}
	j.typeIn("搜索文档", "品牌约定")
	j.waitFor(func() bool { return j.HasText("检索结果") && j.HasText("字符 0-") })
	j.click("导入目录")
	if j.s.docImportCategory != defaultCategory {
		t.Fatal("导入沿用了手写文档分类")
	}
	j.Key(0, ui.KeyEscape)
	j.Frame()
	if j.s.docQuery != "品牌约定" || !j.HasText("检索结果") {
		t.Fatal("关闭表单改变了列表检索")
	}
	j.click("搜索文档")
	j.Key(ui.Ctrl, ui.KeyA)
	j.Key(0, ui.KeyBackspace)
	j.Frame()
	j.click("删除文档：品牌演示文档")
	if _, found := j.AccessByRole(ui.RoleDialog, "删除文档 · 品牌演示文档"); !found {
		t.Fatal("文档确认未具名")
	}
	j.click("取消")
	if len(j.list("demo-a", kb)) != 1 {
		t.Fatal("取消删除丢失文档")
	}
	j.click("删除文档：品牌演示文档")
	j.click("确认删除文档")
	j.click("删除空库")
	if _, found := j.AccessByRole(ui.RoleDialog, "删除知识库 · 演示资料"); !found {
		t.Fatal("空库确认未具名")
	}
	j.click("确认删除知识库")
	if bases, err := j.docs.ListKnowledgeBases(context.Background(), "demo-a"); err != nil || len(bases) != 1 || j.s.docKB != bases[0].ID {
		t.Fatalf("删除后应回到默认库：%+v %v", bases, err)
	}
}

// TestKnowledgeDrawerAcrossSites 通过窄窗的实际滚动、可见坐标及切站验证未提交草稿。
func TestKnowledgeDrawerAcrossSites(t *testing.T) {
	j := newKnowledgeJourney(t, 420, 568)
	j.click("添加文档")
	panel, ok := j.AccessByRole(ui.RoleDialog, "添加文档 · "+docbase.DefaultKnowledgeBaseName)
	if !ok || panel.Bounds.X+panel.Bounds.W != 420 {
		t.Fatalf("窄窗抽屉应贴右：%+v", panel)
	}
	j.typeIn("文档标题", "不跨站的草稿")
	button, ok := j.AccessByRole(ui.RoleButton, "保存文档")
	footer := button.Bounds
	if !ok || footer.H < 24 || footer.Y+footer.H > 568 {
		t.Fatalf("滚动前底栏不可达：%+v", footer)
	}
	before, _ := j.Find("文档内容")
	j.Scroll(60, 220, 0, 420)
	after, ok := j.Find("文档内容")
	if !ok || after.Y >= before.Y || after.Y+after.H/2 >= footer.Y {
		t.Fatalf("正文未滚入可操作区域：滚前 %+v，滚后 %+v，底栏 %+v", before, after, footer)
	}
	j.typeIn("文档内容", strings.Repeat("甲站保密草稿。\n", 100))
	if last, _ := j.AccessByRole(ui.RoleButton, "保存文档"); last.Bounds != footer {
		t.Fatalf("编辑长正文后底栏移动：%+v -> %+v", footer, last.Bounds)
	}
	if err := j.s.SelectSite(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	j.Frame()
	j.absent("文档标题", "文档内容")
	j.click("添加文档")
	if title, _ := j.Access("文档标题"); title.Value != "" || len(j.list("demo-a", "")) != 0 || len(j.list("demo-b", "")) != 0 {
		t.Fatalf("未提交输入不应跨站或落库：%q", title.Value)
	}
}

// TestKnowledgeImportJourney 使用本机测试文件，确认部分失败可读、保留输入并能重试。
func TestKnowledgeImportJourney(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 760)
	dir := filepath.Join(t.TempDir(), strings.Repeat("folder-", 20))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"导入甲.md": "第一版资料", "损坏一.docx": "不是文档", "损坏二.pptx": "不是演示文稿", "跳过.bin": "忽略"}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	j.click("从目录导入")
	j.click("取消")
	d := &countedKnowledgeSearch{DocumentSource: j.docs}
	j.s.dep.Documents = d
	j.typeIn("搜索文档", "资料")
	j.waitFor(func() bool { return j.HasText("没有匹配的文档分块") })
	j.click("导入目录")
	j.absent("文档标题", "文档内容", "文档分类")
	j.typeIn("知识库目录", dir)
	j.click("导入分类")
	j.click("产品与业务")
	j.click("开始导入")
	j.waitFor(func() bool { return strings.Contains(j.s.knowledgeError, "损坏二.pptx") && d.calls.Load() == 2 })
	text := strings.Join(j.Texts(), "\n")
	if !strings.Contains(text, "损坏一.docx") || !strings.Contains(text, "已导入 1，更新 0，跳过 1") || j.s.docDir != dir {
		t.Fatalf("未保留输入或丢失部分导入明细：%s", text)
	}
	kb := j.s.docKB
	docs := j.list("demo-a", kb)
	if len(docs) != 1 || docs[0].Category != "product" {
		t.Fatalf("部分成功的文档应可见：%+v", docs)
	}
	for _, name := range []string{"损坏一.docx", "损坏二.pptx"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "导入甲.md"), []byte("修改过的第二版资料"), 0o600); err != nil {
		t.Fatal(err)
	}
	j.click("开始导入")
	j.waitFor(func() bool {
		return !j.s.actionOpen(actionImportDoc) && j.HasText("已导入 0，更新 1，跳过 1") && j.HasText("v2 · 分块") && d.calls.Load() == 3
	})
	updated := j.list("demo-a", kb)
	if len(updated) != 1 || updated[0].ID != docs[0].ID || updated[0].VersionNo != 2 {
		t.Fatalf("相同路径应更新版本而非新增：%+v", updated)
	}
}

// TestKnowledgeMemoryJourney 覆盖只读页签与笔记抽屉，使用原生输入及窄窗点击。
func TestKnowledgeMemoryJourney(t *testing.T) {
	j := newKnowledgeJourney(t, 375, 568)
	for _, tab := range []string{"知识问答", "知识 Wiki"} {
		j.click(tab)
		j.absent("新建知识库", "知识库名称", "添加文档", "删除空库")
		if _, found := j.Access("当前知识库"); !found {
			t.Fatalf("%s 不可切换知识库", tab)
		}
	}
	j.click("记忆笔记")
	j.absent("笔记内容")
	j.click("写笔记")
	j.click("保存笔记")
	if !j.HasText("笔记内容不能为空") {
		t.Fatal("笔记缺失正文应可纠正")
	}
	j.typeIn("笔记标题", "演示笔记")
	j.typeIn("笔记内容", strings.Repeat("长正文。\n", 100))
	footer, ok := j.Find("保存笔记")
	if !ok || footer.H == 0 || footer.Y+footer.H > 568 {
		t.Fatalf("窄窗的实际底栏不可达：%+v", footer)
	}
	j.click("保存笔记")
	if !j.HasText("演示笔记") || !j.HasText("来源：本机笔记") || len(j.s.dep.Memory.Search("", 10)) != 1 {
		t.Fatalf("笔记未按原来源保存：%v", j.Texts())
	}
}

// countedKnowledgeSearch 对本机假资料的实际检索计数；重绘和操作草稿不应重复请求。
type countedKnowledgeSearch struct {
	DocumentSource
	calls   atomic.Int32
	fail    atomic.Bool
	started chan context.Context
	release chan struct{}
}

func (d *countedKnowledgeSearch) Search(ctx context.Context, site, kb, query, category string, limit int) ([]docbase.Hit, error) {
	d.calls.Add(1)
	if query == "过期查询" && d.started != nil {
		d.started <- ctx
		// 模拟上游没有及时理会取消信号，最后仍返回了旧命中。
		select {
		case <-d.release:
			return []docbase.Hit{{Title: "不应显示的迟到结果"}}, nil
		case <-time.After(3 * time.Second):
			return nil, errors.New("演示服务等待超时")
		}
	}
	if d.fail.Load() {
		return nil, errors.New("演示检索错误")
	}
	return d.DocumentSource.Search(ctx, site, kb, query, category, limit)
}

func TestKnowledgeSearchCallsFollowDataNotFrames(t *testing.T) {
	j := newKnowledgeJourney(t, 1100, 820)
	ctx := context.Background()
	if _, err := j.docs.Add(ctx, "demo-a", docbase.DocumentInput{Title: "已有检索样本", Content: "演示检索"}); err != nil {
		t.Fatal(err)
	}
	d := &countedKnowledgeSearch{DocumentSource: j.docs}
	j.s.dep.Documents = d
	assertCalls := func(want int32) {
		t.Helper()
		if got := d.calls.Load(); got != want {
			t.Fatalf("实际 Search 调用 %d 次，期望 %d", got, want)
		}
	}
	j.typeIn("搜索文档", "演示检索")
	j.waitFor(func() bool { _, ok := j.Access("已有检索样本"); return ok })
	j.click("添加文档")
	j.typeIn("文档标题", "未提交的草稿变化")
	j.click("取消")
	j.click("放弃修改")
	j.Frame()
	assertCalls(1)

	j.click("添加文档")
	j.typeIn("文档标题", "新增检索样本")
	j.typeIn("文档内容", "演示检索资料")
	j.click("保存文档")
	j.waitFor(func() bool { _, ok := j.Access("新增检索样本"); return ok })
	assertCalls(2)
	j.click("筛选文档分类")
	j.click("外部资料 (1)")
	j.waitFor(func() bool { _, ok := j.Access("新增检索样本"); return ok && !j.HasText("已有检索样本") })
	assertCalls(3)
	if err := j.s.SelectSite(ctx, 2); err != nil {
		t.Fatal(err)
	}
	j.Frame()
	j.typeIn("搜索文档", "演示检索")
	j.waitFor(func() bool { return j.HasText("没有匹配的文档分块") })
	assertCalls(4)

	d.fail.Store(true)
	j.typeIn("搜索文档", "错误示例")
	j.waitFor(func() bool { return j.HasText("演示检索错误") })
	j.Frame()
	assertCalls(5)
	d.fail.Store(false)
	j.click("重试检索")
	j.waitFor(func() bool { return j.HasText("没有匹配的文档分块") })
	assertCalls(6)
}

func TestKnowledgeSearchDiscardsSupersededReply(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 760)
	d := &countedKnowledgeSearch{DocumentSource: j.docs, started: make(chan context.Context, 1), release: make(chan struct{})}
	j.s.dep.Documents = d
	j.typeIn("搜索文档", "过期查询")
	var old context.Context
	select {
	case old = <-d.started:
	case <-time.After(time.Second):
		t.Fatal("未启动首次检索")
	}
	j.typeIn("搜索文档", "新查询")
	j.waitFor(func() bool { return j.HasText("没有匹配的文档分块") })
	if !errors.Is(old.Err(), context.Canceled) {
		t.Fatalf("旧查询未取消：%v", old.Err())
	}
	j.Frame()
	close(d.release)
	j.waitNotification()
	if j.HasText("不应显示的迟到结果") || !j.HasText("没有匹配的文档分块") || d.calls.Load() != 2 {
		t.Fatalf("旧回复改写了新查询或引发重复请求：%v", j.Texts())
	}
}

// delayedKnowledge 由测试决定返回时间；从不访问外部模型或真实资料。
type delayedKnowledge struct {
	DocumentSource
	calls             chan string
	ask, rebuild, add chan struct{}
}

func (d *delayedKnowledge) Ask(ctx context.Context, site, kb, question string, limit int) (docbase.Answer, error) {
	d.calls <- "ask:" + site + ":" + kb
	select {
	case <-d.ask:
		return docbase.Answer{Text: "演示回答：" + question, Hits: []docbase.Hit{{Title: "演示依据", Source: "demo.md",
			Snippet: "支持回答的段落", Citation: docbase.Citation{VersionNo: 3, ChunkNo: 2, Start: 40, End: 62}}}}, nil
	case <-ctx.Done():
		return docbase.Answer{}, ctx.Err()
	}
}

func (d *delayedKnowledge) RebuildVectors(ctx context.Context, site, kb string) (docbase.RebuildResult, error) {
	d.calls <- "rebuild:" + site + ":" + kb
	select {
	case <-d.rebuild:
		return docbase.RebuildResult{}, errors.New("已过期的重建错误")
	case <-ctx.Done():
		return docbase.RebuildResult{}, ctx.Err()
	}
}

func (d *delayedKnowledge) Add(ctx context.Context, site string, in docbase.DocumentInput) (docbase.Document, error) {
	d.calls <- "add:" + site + ":" + in.KBID
	select {
	case <-d.add:
		return d.DocumentSource.Add(ctx, site, in)
	case <-ctx.Done():
		return docbase.Document{}, ctx.Err()
	}
}

func (d *delayedKnowledge) expectCall(t *testing.T, expected string) {
	t.Helper()
	select {
	case got := <-d.calls:
		if got != expected {
			t.Fatalf("目标错误：%q，希望 %q", got, expected)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("未执行操作 %s", expected)
	}
}

// TestKnowledgeLateWorkIsolation 在实际挂起的服务调用期间切库/切站，再释放旧结果。
func TestKnowledgeLateWorkIsolation(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 760)
	if err := aicfg.Save(aicfg.Config{Backend: "ollama", ChatModel: "fake-chat", EmbeddingModel: "fake-embed"}); err != nil {
		t.Fatal(err)
	}
	other, err := j.docs.CreateKnowledgeBase(context.Background(), "demo-a", "另一演示库", "")
	if err != nil {
		t.Fatal(err)
	}
	d := &delayedKnowledge{DocumentSource: j.docs, calls: make(chan string, 4), ask: make(chan struct{}), rebuild: make(chan struct{}), add: make(chan struct{})}
	t.Cleanup(func() {
		for _, gate := range []chan struct{}{d.ask, d.rebuild, d.add} {
			select {
			case <-gate:
			default:
				close(gate)
			}
		}
	})
	j.s.dep.Documents = d
	j.click("知识问答")
	j.typeIn("问题", "演示提问")
	j.click("提问")
	defaultKB := j.s.docKB
	d.expectCall(t, "ask:demo-a:"+defaultKB)
	j.click("重建语义向量")
	d.expectCall(t, "rebuild:demo-a:"+defaultKB)
	j.click("当前知识库")
	j.click(other.Name)
	if j.s.docKB != other.ID || j.s.docQuestion != "" {
		t.Fatalf("切库后未重置提问：%s %q", j.s.docKB, j.s.docQuestion)
	}
	// 分别等待各自的失效通知，确保断言发生在旧协程写回之后。
	j.Frame()
	close(d.ask)
	j.waitNotification()
	close(d.rebuild)
	j.waitNotification()
	ans, msg, asking := j.s.docAnswerSnapshot()
	rebuilding, note := j.s.docRebuildSnapshot()
	if ans != nil || msg != "" || asking || rebuilding || note != "" {
		t.Fatalf("迟到问答或重建串库：%v %q %t %t %q", ans, msg, asking, rebuilding, note)
	}
	j.typeIn("问题", "新库问题")
	j.click("提问")
	d.expectCall(t, "ask:demo-a:"+other.ID)
	j.waitFor(func() bool {
		return j.HasText("演示回答：新库问题") && j.HasText("v3 · 分块 2") && j.HasText("引用：demo.md · 字符 40-62")
	})
	j.click("知识 Wiki")
	j.click("知识问答")
	if !j.HasText("演示回答：新库问题") {
		t.Fatal("同一库的已完成回答应可返回核对")
	}
	j.click("文档资料")
	j.click("添加文档")
	j.typeIn("文档内容", "只写原站点")
	j.click("保存文档")
	d.expectCall(t, "add:demo-a:"+other.ID)
	if err := j.s.SelectSite(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	j.Frame()
	j.absent("文档内容")
	close(d.add)
	j.waitFor(func() bool { return len(j.list("demo-a", other.ID)) == 1 })
	if len(j.list("demo-b", j.s.docKB)) != 0 || j.s.docNotice != "" {
		t.Fatalf("新站点不应收到旧表单或回报：%q", j.s.docNotice)
	}
}

// TestKnowledgeSearchRefreshesAfterReturning 验证回到原库后，先缓存的空结果不会盖住迟到的写入。
func TestKnowledgeSearchRefreshesAfterReturning(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 760)
	d := &delayedKnowledge{DocumentSource: j.docs, calls: make(chan string, 1), add: make(chan struct{})}
	j.s.dep.Documents = d
	t.Cleanup(func() {
		select {
		case <-d.add:
		default:
			close(d.add)
		}
	})
	j.click("添加文档")
	j.typeIn("文档标题", "返回原库可见")
	j.typeIn("文档内容", "延迟写入新资料")
	j.click("保存文档")
	d.expectCall(t, "add:demo-a:"+j.s.docKB)
	for _, site := range []int64{2, 1} {
		if err := j.s.SelectSite(context.Background(), site); err != nil {
			t.Fatal(err)
		}
		j.Frame()
	}
	j.typeIn("搜索文档", "延迟写入")
	j.waitFor(func() bool { return j.HasText("没有匹配的文档分块") })
	close(d.add)
	j.waitFor(func() bool { _, ok := j.Access("返回原库可见"); return ok })
	if j.s.docNotice != "" {
		t.Fatalf("应刷新原库数据，而非重新弹出失效操作的回报：%q", j.s.docNotice)
	}
}

// countedMemory 统计真实召回次数，用于验证输入防抖。
type countedMemory struct {
	MemorySource
	calls atomic.Int32
}

func (m *countedMemory) Search(query string, limit int) []memory.Hit {
	m.calls.Add(1)
	return m.MemorySource.Search(query, limit)
}

// TestMemorySearchDebouncesTyping 验证连续输入只召回一次。
//
// 每次改查询都会渲染一帧，但防抖窗口把连续击键合并成最后一次召回：既不会
// 把每个字符都变成一次本地检索，也没有任何一帧被后台加载阻塞。
func TestMemorySearchDebouncesTyping(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 760)
	m := &countedMemory{MemorySource: j.s.dep.Memory}
	j.s.dep.Memory = m
	j.click("记忆笔记")
	base := m.calls.Load()
	for _, query := range []string{"演", "演示", "演示笔", "演示笔记"} {
		j.s.memoryQuery = query
		j.Frame()
	}
	j.settle()
	if got := m.calls.Load() - base; got != 1 {
		t.Fatalf("连续输入应只召回一次，实际 %d 次", got)
	}
}

func (j *knowledgeJourney) waitNotification() {
	j.Helper()
	deadline := time.Now().Add(time.Second)
	for !j.FramePending() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !j.FramePending() {
		j.Fatal("未收到后台操作结束的重绘通知")
	}
	j.Frame()
	// 后台操作收尾会作废知识库快照，重绘后还要等新数据落地。
	j.settle()
}
