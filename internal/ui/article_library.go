package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/articlelib"
)

type articleLibState struct {
	scopeCurrentSite bool
	statusFilter     string
	searchQuery      string
	selectedID       string
	notice           string
	errText          string

	// 编辑器表单
	editLoadedID string
	editTitle    string
	editSlug     string
	editFormat   string
	editBody     string
	editUpdated  int64

	// IMAGE_SLOT 替换输入
	slotURLs map[string]string

	// 渠道创建表单（内置固定选项 + 自定义兜底）
	channelKind     string
	channelName     string
	channelEndpoint string
	channelSecret   string
}

func (s *Shell) articleWorkspaceID() int64 {
	if s.currentSite != nil && s.currentSite.WorkspaceID > 0 {
		return s.currentSite.WorkspaceID
	}
	return 1
}

func (s *Shell) openPreviewInBrowser(path string) error {
	if s.dep.OpenPreview != nil {
		return s.dep.OpenPreview(path)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

func renderArticleLibrary(c *ui.Context, s *Shell) {
	t := c.Theme()
	st := &s.articles
	store := s.dep.Articles
	if store == nil {
		emptyState(c, t, StatusDependencyMissing, "本地文章库未接入", "请检查本地 SQLite 数据库状态。", nil)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	workspaceID := s.articleWorkspaceID()
	siteFilter := ""
	if st.scopeCurrentSite && s.currentSite != nil {
		siteFilter = s.currentSite.Key
	}

	// 顶部工具条：全部/当前站点切换、状态筛选、搜索与新建
	uiCard(c, t, func() {
		sectionHeading(c, t, "工作区文章库", "文章独立于站点与 Google 授权，按发布目标多对多分发")
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if !st.scopeCurrentSite {
				primaryButton(c, "全部站点")
			} else if ui.Button(c, "全部站点").Clicked() {
				st.scopeCurrentSite = false
			}
			if s.currentSite != nil {
				if st.scopeCurrentSite {
					primaryButton(c, "仅当前站点")
				} else if ui.Button(c, "仅当前站点").Clicked() {
					st.scopeCurrentSite = true
				}
			}
			for _, f := range []struct{ key, label string }{
				{"", "全部状态"},
				{"draft", "草稿"},
				{"reviewing", "审核中"},
				{"approved", "已通过"},
				{"archived", "已归档"},
			} {
				if st.statusFilter == f.key {
					primaryButton(c, f.label)
				} else if ui.Button(c, f.label).Clicked() {
					st.statusFilter = f.key
				}
			}
			if primaryButton(c, "新建文章").Clicked() {
				a, err := store.CreateArticle(ctx, articlelib.Article{
					WorkspaceID: workspaceID,
					Title:       "未命名文章",
					Slug:        fmt.Sprintf("draft-%d", time.Now().Unix()),
					Format:      "technical_explainer",
					BodyHTML:    "<p>在此撰写正文或插入 {{product-card:SKU:horizontal}} 占位符。</p>",
				})
				if err != nil {
					st.errText = err.Error()
				} else {
					st.errText = ""
					st.notice = "已创建新文章：" + a.ID
					st.selectedID = a.ID
					st.editLoadedID = ""
				}
			}
		})
		ui.TextInput(c, &st.searchQuery).FillWidth().Label("搜索文章").Placeholder("按标题或正文关键词检索…")
		if st.errText != "" {
			settingsNote(c, "错误："+st.errText, t.Danger)
		}
		if st.notice != "" {
			settingsNote(c, st.notice, t.Success)
		}
	})

	articles, err := store.ListArticles(ctx, workspaceID, siteFilter, strings.TrimSpace(st.searchQuery), st.statusFilter)
	if err != nil {
		emptyState(c, t, StatusError, "读取文章库失败", err.Error(), nil)
		return
	}

	// 文章列表
	uiCard(c, t, func() {
		sectionHeading(c, t, "文章列表", fmt.Sprintf("%d 篇", len(articles)))
		if len(articles) == 0 {
			settingsNote(c, "当前筛选条件下暂无文章，可点击上方“新建文章”。", t.TextMuted)
			return
		}
		for _, item := range articles {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				label := fmt.Sprintf("[%s] %s (%s)", item.Status, item.Title, item.Format)
				if st.selectedID == item.ID {
					primaryButton(c, label)
				} else if ui.Button(c, label).Clicked() {
					st.selectedID = item.ID
					st.editLoadedID = ""
				}
			})
		}
	})

	// 选中文章的编辑器、待补图槽位、审核/变体与发布目标
	if st.selectedID != "" {
		selected, err := store.GetArticle(ctx, workspaceID, st.selectedID)
		if err != nil {
			settingsNote(c, "读取文章详情失败："+err.Error(), t.Danger)
		} else {
			if st.editLoadedID != selected.ID || st.editUpdated != selected.UpdatedAt {
				st.editLoadedID = selected.ID
				st.editTitle = selected.Title
				st.editSlug = selected.Slug
				st.editFormat = selected.Format
				st.editBody = selected.BodyHTML
				st.editUpdated = selected.UpdatedAt
			}
			renderArticleEditor(c, t, s, ctx, store, selected)
			renderArticleSlotsPanel(c, t, s, ctx, store, selected)
			renderArticleReviewsAndVariants(c, t, ctx, store, selected)
			renderArticleTargetsPanel(c, t, s, ctx, store, selected)
		}
	}

	// 当前站点的发布渠道配置（内置固定选项 + 自定义兜底）
	if s.currentSite != nil {
		renderSiteChannelsPanel(c, t, s, ctx, store, s.currentSite.Key)
	}
}

func renderArticleEditor(c *ui.Context, t *ui.Theme, s *Shell, ctx context.Context, store *articlelib.Store, selected articlelib.Article) {
	st := &s.articles
	uiCard(c, t, func() {
		sectionHeading(c, t, "文章编辑器", selected.ID+" · "+selected.Status)
		ui.TextInput(c, &st.editTitle).FillWidth().Label("文章标题").Placeholder("文章标题")
		ui.TextInput(c, &st.editSlug).FillWidth().Label("URL Slug").Placeholder("URL Slug")
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, f := range articlelib.Formats() {
				if st.editFormat == f {
					primaryButton(c, f)
				} else if ui.Button(c, f).Clicked() {
					st.editFormat = f
				}
			}
		})
		ui.TextInput(c, &st.editBody).FillWidth().Label("正文 HTML").Placeholder("正文 HTML（支持商品卡占位符与 IMAGE_SLOT）")
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if primaryButton(c, "保存文章").Clicked() {
				updated := selected
				updated.Title = st.editTitle
				updated.Slug = st.editSlug
				updated.Format = st.editFormat
				updated.BodyHTML = st.editBody
				if err := store.EditArticle(ctx, updated); err != nil {
					st.errText = err.Error()
				} else {
					st.errText = ""
					st.notice = "已保存文章；关联变体已自动标为待同步（stale）。"
					st.editLoadedID = ""
				}
			}
			if ui.Button(c, "沙盒 HTML 预览").Clicked() {
				dir := s.dep.ArticlePreviewDir
				if dir == "" {
					st.errText = "未配置预览缓存目录"
				} else if path, err := articlelib.PreviewFile(dir, st.editBody); err != nil {
					st.errText = err.Error()
				} else if err := s.openPreviewInBrowser(path); err != nil {
					st.errText = "预览文件已生成但打开浏览器失败：" + err.Error()
				} else {
					st.errText = ""
					st.notice = "已在沙盒浏览器打开预览：" + path
				}
			}
		})
	})
}

func renderArticleSlotsPanel(c *ui.Context, t *ui.Theme, s *Shell, ctx context.Context, store *articlelib.Store, selected articlelib.Article) {
	st := &s.articles
	slots := articlelib.ExtractImageSlots(st.editBody)
	if len(slots) == 0 {
		return
	}
	if st.slotURLs == nil {
		st.slotURLs = map[string]string{}
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "待补图槽位（IMAGE_SLOT）", fmt.Sprintf("%d 处", len(slots)))
		settingsNote(c, "以下图片槽位在补齐站点媒体 URL 前会阻断发布；绝不使用 AI 伪造实拍商品图。", t.Warning)
		for i, slot := range slots {
			key := slot.ID
			if key == "" {
				key = fmt.Sprintf("slot-%d", i+1)
			}
			val := st.slotURLs[key]
			ui.Text(c, fmt.Sprintf("槽位 %s · 主题：%s", key, slot.Subject)).FontSize(13).FontWeight(600)
			ui.TextInput(c, &val).FillWidth().Label("槽位媒体 URL").Placeholder("填入目标站 HTTPS 媒体图片 URL")
			st.slotURLs[key] = val
			if ui.Button(c, "替换槽位 "+key).Clicked() {
				imgURL := strings.TrimSpace(val)
				if !strings.HasPrefix(imgURL, "https://") {
					st.errText = "槽位图片必须使用 HTTPS 站点媒体地址"
					continue
				}
				alt := slot.Caption
				if alt == "" {
					alt = slot.Subject
				}
				fig := fmt.Sprintf(`<figure class="seo-inline-figure"><img src="%s" alt="%s" width="1200" height="800" loading="lazy"><figcaption>%s</figcaption></figure>`,
					html.EscapeString(imgURL), html.EscapeString(alt), html.EscapeString(alt))
				st.editBody = strings.Replace(st.editBody, slot.Raw, fig, 1)
				updated := selected
				updated.BodyHTML = st.editBody
				if err := store.EditArticle(ctx, updated); err != nil {
					st.errText = err.Error()
				} else {
					st.errText = ""
					st.notice = "已替换图片槽位 " + key
					st.editLoadedID = ""
				}
			}
		}
	})
}

func renderArticleReviewsAndVariants(c *ui.Context, t *ui.Theme, ctx context.Context, store *articlelib.Store, selected articlelib.Article) {
	reviews, _ := store.ListReviews(ctx, selected.ID)
	variants, _ := store.ListVariants(ctx, selected.ID, "")
	uiCard(c, t, func() {
		sectionHeading(c, t, "审核记录与站点变体", fmt.Sprintf("审核 %d 条 · 变体 %d 个", len(reviews), len(variants)))
		if len(reviews) == 0 {
			settingsNote(c, "暂无独立审核记录。", t.TextMuted)
		}
		for _, r := range reviews {
			scope := "基文"
			if r.VariantID != "" {
				scope = "变体 " + r.VariantID
			}
			settingsNote(c, fmt.Sprintf("[%s] %s · 审核员：%s", r.Verdict, scope, r.Reviewer), t.TextMuted)
		}
		for _, v := range variants {
			settingsNote(c, fmt.Sprintf("变体 v%d (%s) · 状态：%s · 来源：%s", v.Version, v.SiteKey, v.Status, v.Source), t.TextMuted)
		}
	})
}

func renderArticleTargetsPanel(c *ui.Context, t *ui.Theme, s *Shell, ctx context.Context, store *articlelib.Store, selected articlelib.Article) {
	st := &s.articles
	targets, _ := store.ListTargets(ctx, selected.ID)
	uiCard(c, t, func() {
		sectionHeading(c, t, "发布目标与审批快照", fmt.Sprintf("%d 个目标", len(targets)))
		if len(targets) == 0 {
			settingsNote(c, "尚未关联发布目标；请先在下方为站点启用发布渠道。", t.TextMuted)
		}
		for _, tg := range targets {
			line := fmt.Sprintf("%s · 状态：%s", tg.SiteKey, tg.Status)
			if tg.RemoteURL != "" {
				line += " · 链接：" + tg.RemoteURL
			}
			if tg.LastError != "" {
				line += " · 错误：" + tg.LastError
			}
			ui.Text(c, line).FontSize(13)
			if tg.Status == "approved" && tg.ApprovalID != "" {
				if ui.Button(c, "撤销审批 "+tg.ID).Clicked() {
					if err := store.RevokeApproval(ctx, tg.ID, tg.ApprovalID); err != nil {
						st.errText = err.Error()
					} else {
						st.errText = ""
						st.notice = "已撤销目标审批：" + tg.ID
					}
				}
			}
		}
	})
}

func renderSiteChannelsPanel(c *ui.Context, t *ui.Theme, s *Shell, ctx context.Context, store *articlelib.Store, siteKey string) {
	st := &s.articles
	if st.channelKind == "" {
		st.channelKind = "wordpress"
	}
	channels, _ := store.ListChannels(ctx, siteKey, false)
	uiCard(c, t, func() {
		sectionHeading(c, t, "站点发布渠道（固定选项 + 自定义兜底）", siteKey)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, spec := range articlelib.RegisteredChannelKinds() {
				if st.channelKind == spec.Kind {
					primaryButton(c, spec.Label)
				} else if ui.Button(c, spec.Label).Clicked() {
					st.channelKind = spec.Kind
				}
			}
		})
		ui.TextInput(c, &st.channelName).FillWidth().Label("渠道名称").Placeholder("渠道名称（如 主站 WordPress）")
		ui.TextInput(c, &st.channelEndpoint).FillWidth().Label("站点或接口地址").Placeholder("HTTPS 站点或接口地址")
		ui.TextInput(c, &st.channelSecret).FillWidth().Label("凭据（只写不读）").Placeholder("凭据（只写不读，留空则不修改）")
		if primaryButton(c, "保存渠道").Clicked() {
			var cfgBytes []byte
			if st.channelKind == "wordpress" {
				cfgBytes, _ = json.Marshal(articlelib.WordPressConfig{BaseURL: strings.TrimSpace(st.channelEndpoint)})
			} else {
				cfgBytes, _ = json.Marshal(articlelib.CustomHTTPConfig{
					Endpoint: strings.TrimSpace(st.channelEndpoint),
					Method:   "POST",
					FieldMap: map[string]string{"title": "title", "content": "content", "slug": "slug", "status": "status", "idempotency_key": "idempotency_key"},
				})
			}
			secretRef := "ch-secret-" + st.channelKind + "-" + siteKey
			if strings.TrimSpace(st.channelSecret) != "" && s.dep.ArticleSecrets != nil {
				if err := s.dep.ArticleSecrets.Put(secretRef, st.channelSecret); err != nil {
					st.errText = err.Error()
					return
				}
				st.channelSecret = ""
			}
			_, err := store.SaveChannel(ctx, articlelib.Channel{
				SiteKey:       siteKey,
				Kind:          st.channelKind,
				Name:          strings.TrimSpace(st.channelName),
				ConfigJSON:    string(cfgBytes),
				CredentialRef: secretRef,
				Enabled:       true,
			})
			if err != nil {
				st.errText = err.Error()
			} else {
				st.errText = ""
				st.notice = "已保存发布渠道"
			}
		}
		for _, ch := range channels {
			credState := "未配置凭据"
			if s.dep.ArticleSecrets != nil {
				if ok, _ := s.dep.ArticleSecrets.Configured(ch.CredentialRef); ok {
					credState = "已配置凭据"
				}
			}
			settingsNote(c, fmt.Sprintf("%s [%s] · %s · 启用=%v", ch.Name, ch.Kind, credState, ch.Enabled), t.TextMuted)
		}
	})
}
