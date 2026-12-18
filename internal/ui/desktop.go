package ui

import (
	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/articlelib"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

// DesktopOptions 组装真实桌面操作面所需的依赖。
// 只有非空字段才会接入；其余面板显示 dependency_missing。
type DesktopOptions struct {
	// Dispatcher 是统一执行入口；报告通过它执行，不复制算法。
	Dispatcher contracts.Dispatcher
	// Sites、Tasks 等其余来源由上层按站点工作区装配。
	Deps Deps
}

// NewDesktopShell 把真实的 T02 存储与 Dispatcher 接入操作面。
// 事件源使用按游标读取的 ReadEvents；报告通过 Dispatcher 执行。
// 这保证桌面与 CLI/MCP 共用同一执行通路，且不把模型文本当完成状态。
func NewDesktopShell(opts DesktopOptions) *Shell {
	dep := opts.Deps
	if dep.Reports == nil && opts.Dispatcher != nil {
		dep.Reports = DispatcherRunner{Dispatcher: opts.Dispatcher}
	}
	if dep.AuthLogin == nil {
		dep.AuthLogin = LocalOAuthLogin{}
	}
	if dep.Notifications == nil {
		dep.Notifications = NewLiveNotifications()
	}
	if dep.IMBot == nil {
		dep.IMBot = NewLiveIMBot(nil)
	}
	if dep.Automation == nil && dep.Reports != nil {
		dep.Automation = NewLiveAutomation(dep.Reports, dep.SkillRunner, func(task automation.Task) {
			dep.Notifications.NotifyTask(task)
			dep.IMBot.NotifyTask(task)
		})
	}
	if dep.Automation != nil {
		// 桌面单机模式：任务、事件与审计全部来自本机 SQLite 自动化任务。
		local := LocalTaskCenter{Automation: dep.Automation}
		if dep.Tasks == nil {
			dep.Tasks = local
		}
		if dep.Events == nil {
			dep.Events = local
		}
		if dep.Audit == nil {
			dep.Audit = LocalAuditSource{Automation: dep.Automation}
		}
	}
	if dep.Approvals == nil {
		dep.Approvals = LocalApprovals{}
	}
	if dep.Preferences == nil {
		dep.Preferences = LivePreferences{}
	}
	if dep.Memory == nil {
		dep.Memory = NewLiveMemory()
	}
	if dep.Rankings == nil {
		dep.Rankings = NewLiveRankings()
	}
	if dep.Research == nil {
		dep.Research = NewLiveResearch()
	}
	if dep.Documents == nil {
		dep.Documents = NewLiveDocuments()
	}
	if dep.Cache == nil {
		dep.Cache = NewLocalDataCache()
	}
	if dep.Sitemap == nil {
		dep.Sitemap = LiveSitemapSource{}
	}
	if dep.Articles == nil {
		if db, err := localdb.OpenDefault(); err == nil {
			dep.Articles = articlelib.NewStore(db)
		}
	}
	if cfg, err := localcfg.Open(); err == nil {
		if dep.ArticleSecrets == nil {
			dep.ArticleSecrets = articlelib.NewFileSecretStore(cfg)
		}
		if dep.ArticlePreviewDir == "" {
			dep.ArticlePreviewDir = cfg.Path("cache")
		}
	}
	// 读入口先定：显式注入 OpenWorkspaceDB 的调用方（测试 fixture、preview）必须沿用同一库，
	// 否则读路径会退到默认库；未注入时才用只读池。
	if dep.OpenWorkspaceReadDB == nil {
		if dep.OpenWorkspaceDB != nil {
			dep.OpenWorkspaceReadDB = dep.OpenWorkspaceDB
		} else {
			dep.OpenWorkspaceReadDB = localdb.OpenReadOnlyDefault
		}
	}
	if dep.OpenWorkspaceDB == nil {
		dep.OpenWorkspaceDB = localdb.OpenDefault
	}
	if dep.DetailSearch == nil {
		dep.DetailSearch = NewLiveDetailSearch()
	}
	if dep.TeamModel == nil {
		dep.TeamModel = localTeamModels{}
	}
	if dep.TeamProfiles == nil {
		dep.TeamProfiles = localTeamProfiles
	}
	return NewShell(dep)
}

// Content 把操作面注册为 MyGo 窗口内容。
// 调用方在 mygo.App.WhenReady 中把它交给 mygo.NewWindow；测试可直接传 Render。
func (s *Shell) Content() *ui.Content {
	return ui.View(s.Render)
}
