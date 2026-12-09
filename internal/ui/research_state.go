package ui

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/researchdata"
)

// researchState 保存研究页的界面状态；跨 goroutine 的字段由 mu 保护。
type researchState struct {
	mu           sync.Mutex
	running      map[string]bool
	notices      map[string]string
	latest       map[string]researchdata.Run
	latestSite   string
	latestAt     time.Time
	latestDirty  bool
	historyDirty bool
	reloadRunID  string

	// 以下字段只在界面线程读写。
	tab           int
	action        string
	keywords      string
	target        string
	scopeMode     string
	competitors   string
	country       string
	device        string
	depth         string
	limit         string
	confirm       bool
	semantic      bool
	resultRun     researchdata.Run
	rows          []researchdata.Row
	tasks         []researchdata.Task
	loadedRunID   string
	rowPage       int
	rowPageSize   int
	historyAction string
	runs          []researchdata.Run
	since         int
	compareA      string
	compareB      string
	diff          *researchdata.Diff
	historyKey    string

	// 研究动作台与批次只在界面线程读写；进度字段由 batchMu 保护。
	hubPreset        string
	batchTarget      string
	batchKeywords    string
	batchCompetitors string
	batchCountry     string
	batchDevice      string
	batchDepth       string
	batchLimit       string
	batchActions     []string
	batchExtra       []researchdata.BatchAction
	batchChecks      map[string]*ui.CheckState
	batchSemantic    bool
	batchConfirm     bool
	batchPlanJSON    string
	batchPlanNote    string
	batchRunning     bool
	batchID          string
	batchErr         string
	batchResult      researchdata.Batch
	batches          []researchdata.Batch
	batchView        researchdata.Batch
	batchViewRuns    []researchdata.Run
	batchViewLoaded  string
	projects         []researchdata.Project
	projectDomain    string
	projectNotice    string
	projectActive    researchdata.Project
	planGoal         string
	planErr          string
	planRunning      bool
	planResults      chan researchPlanResult
	archives         []docbase.Document
	archivesSite     string
	batchMu          sync.Mutex
	batchRuns        []researchdata.Run
	batchResults     chan researchBatchOutcome
}

func newResearchState() researchState {
	return researchState{
		running: make(map[string]bool), notices: make(map[string]string),
		latest: make(map[string]researchdata.Run), country: "us", device: "desktop",
		planResults:  make(chan researchPlanResult, 4),
		batchResults: make(chan researchBatchOutcome, 4),
	}
}

func researchRunKey(site Site, action string) string {
	return site.Key + "|" + action
}

func (r *researchState) isRunning(site Site, action string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running[researchRunKey(site, action)]
}

func (r *researchState) setRunning(site Site, action string, running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := researchRunKey(site, action)
	if running {
		r.running[key] = true
	} else {
		delete(r.running, key)
	}
}

func (r *researchState) notice(siteKey string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.notices[siteKey]
}

func (r *researchState) setNotice(siteKey, notice string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.TrimSpace(notice) == "" {
		delete(r.notices, siteKey)
		return
	}
	r.notices[siteKey] = notice
}

func (r *researchState) invalidateLatest() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latestDirty = true
	r.historyDirty = true
}

func (r *researchState) cachedLatest(site Site) (map[string]researchdata.Run, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latestDirty || r.latestSite != site.Key || r.latestAt.IsZero() || time.Since(r.latestAt) > 2*time.Second {
		return nil, false
	}
	return r.latest, true
}

func (r *researchState) storeLatest(site Site, latest map[string]researchdata.Run) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest, r.latestSite, r.latestAt = latest, site.Key, time.Now()
	r.latestDirty = false
}

func (r *researchState) markHistoryDirty() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.historyDirty = true
}

func (r *researchState) takeHistoryDirty() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	dirty := r.historyDirty
	r.historyDirty = false
	return dirty
}

func (r *researchState) requestReload(runID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadRunID = runID
}

func (r *researchState) takeReload() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.reloadRunID
	r.reloadRunID = ""
	return id
}

// resetResearchForms 清除站点级草稿与选中运行；后台任务仍归原站点。
func (s *Shell) resetResearchForms() {
	s.research.action = ""
	s.research.keywords = ""
	s.research.target = ""
	s.research.scopeMode = ""
	s.research.competitors = ""
	s.research.country = "us"
	s.research.device = "desktop"
	s.research.depth = ""
	s.research.limit = ""
	s.research.confirm = false
	s.research.semantic = false
	s.research.resultRun = researchdata.Run{}
	s.research.rows = nil
	s.research.tasks = nil
	s.research.loadedRunID = ""
	s.research.rowPage = 0
	s.research.historyAction = ""
	s.research.runs = nil
	s.research.compareA = ""
	s.research.compareB = ""
	s.research.diff = nil
	s.research.historyKey = ""
	s.research.hubPreset = ""
	s.research.batchTarget = ""
	s.research.batchKeywords = ""
	s.research.batchCompetitors = ""
	s.research.batchCountry = "us"
	s.research.batchDevice = "desktop"
	s.research.batchDepth = ""
	s.research.batchLimit = ""
	s.research.batchActions = nil
	s.research.batchExtra = nil
	s.research.batchChecks = nil
	s.research.batchSemantic = false
	s.research.batchConfirm = false
	s.research.batchPlanJSON = ""
	s.research.batchPlanNote = ""
	s.research.batchRunning = false
	s.research.batchID = ""
	s.research.batchErr = ""
	s.research.batchResult = researchdata.Batch{}
	s.research.batches = nil
	s.research.batchView = researchdata.Batch{}
	s.research.batchViewRuns = nil
	s.research.batchViewLoaded = ""
	s.research.projectActive = researchdata.Project{}
	s.research.planGoal = ""
	s.research.planErr = ""
	s.research.planRunning = false
	s.research.projectDomain = ""
	s.research.projectNotice = ""
	s.research.archives = nil
	s.research.archivesSite = ""
}

func (s *Shell) researchDraft() ResearchDraft {
	depth, _ := strconv.Atoi(strings.TrimSpace(s.research.depth))
	limit, _ := strconv.Atoi(strings.TrimSpace(s.research.limit))
	return ResearchDraft{
		Action: s.research.action, Keywords: s.research.keywords, Target: s.research.target,
		ScopeMode: s.research.scopeMode, Country: s.research.country, Device: s.research.device,
		Depth: depth, Limit: limit, Competitors: s.research.competitors, Semantic: s.research.semantic,
	}
}

func (s *Shell) researchInputsValid() bool {
	for _, text := range []string{s.research.depth, s.research.limit} {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		value, err := strconv.Atoi(text)
		if err != nil || value < 0 {
			return false
		}
	}
	return true
}
