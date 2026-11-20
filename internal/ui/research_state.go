package ui

import (
	"strconv"
	"strings"
	"sync"
	"time"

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
	resultRun     researchdata.Run
	rows          []researchdata.Row
	tasks         []researchdata.Task
	loadedRunID   string
	rowPage       int
	historyAction string
	runs          []researchdata.Run
	since         int
	compareA      string
	compareB      string
	diff          *researchdata.Diff
	historyKey    string
}

func newResearchState() researchState {
	return researchState{
		running: make(map[string]bool), notices: make(map[string]string),
		latest: make(map[string]researchdata.Run), country: "us", device: "desktop",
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
}

func (s *Shell) researchDraft() ResearchDraft {
	depth, _ := strconv.Atoi(strings.TrimSpace(s.research.depth))
	limit, _ := strconv.Atoi(strings.TrimSpace(s.research.limit))
	return ResearchDraft{
		Action: s.research.action, Keywords: s.research.keywords, Target: s.research.target,
		ScopeMode: s.research.scopeMode, Country: s.research.country, Device: s.research.device,
		Depth: depth, Limit: limit, Competitors: s.research.competitors,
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
