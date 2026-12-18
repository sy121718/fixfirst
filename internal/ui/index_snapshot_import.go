package ui

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/reports"
)

const indexSnapshotAction = "index-snapshot-import"

type indexSnapshotImportState struct {
	site       Site
	mode       int // 0=导入文件，1=手动录入
	filePath   string
	indexed    string
	notIndexed string
	reportDate string
	err        string
	notice     string

	mu          sync.Mutex
	picking     bool
	pickedPath  string
	pickedReady bool
	pickedErr   string
}

func (d *indexSnapshotImportState) dirty() bool {
	return strings.TrimSpace(d.filePath) != "" ||
		strings.TrimSpace(d.indexed) != "" ||
		strings.TrimSpace(d.notIndexed) != ""
}

func (d *indexSnapshotImportState) drainPicked() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pickedReady {
		d.pickedReady = false
		if d.pickedErr != "" {
			d.err = d.pickedErr
		} else if d.pickedPath != "" {
			d.filePath = d.pickedPath
			d.err = ""
		}
		d.pickedErr = ""
		d.pickedPath = ""
	}
}

func (s *Shell) openIndexSnapshotImport(site Site, mode int) {
	s.indexSnap = indexSnapshotImportState{
		site:       site,
		mode:       mode,
		reportDate: time.Now().Format("2006-01-02"),
	}
	if storeCfg, err := localcfg.Open(); err == nil {
		if existing, loadErr := reports.LoadIndexSnapshot(storeCfg, site.Key); loadErr == nil && existing.Available {
			s.indexSnap.indexed = strconv.Itoa(existing.Indexed)
			s.indexSnap.notIndexed = strconv.Itoa(existing.NotIndexed)
			if existing.ReportDate != "" {
				s.indexSnap.reportDate = existing.ReportDate
			}
		}
	}
	s.openAction(indexSnapshotAction)
}

func pickIndexSnapshotFileNative() (string, error) {
	if _, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command("kdialog", "--getopenfilename", os.Getenv("HOME"),
			"*.zip *.csv *.json|GSC 索引快照 (ZIP / CSV / JSON)").Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command("zenity", "--file-selection", "--title=选择 GSC Page Indexing 快照").Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("未检测到系统文件选择框（kdialog/zenity），请直接填写或粘贴快照文件路径")
}

func (s *Shell) renderIndexSnapshotImport(c *ui.Context, t *ui.Theme) {
	if !s.actionOpen(indexSnapshotAction) {
		return
	}
	d := &s.indexSnap
	d.drainPicked()
	if s.currentSite == nil || s.currentSite.Key != d.site.Key {
		s.closeAction()
		return
	}
	d.mu.Lock()
	picking := d.picking
	d.mu.Unlock()

	s.renderAction(c, actionSpec{
		ID:     indexSnapshotAction,
		Title:  "导入 GSC 索引覆盖快照",
		Drawer: true,
		Dirty:  d.dirty(),
	}, func() {
		ui.Text(c, "目标站点："+d.site.Label+" · "+d.site.Key).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, "Google 官方 API 不提供全站 Page Indexing 汇总，可从 GSC「索引 -> 网页」右上角导出 ZIP/CSV，或手动录入最新数据保存到本机。").
			FontSize(12).TextColor(t.TextMuted)
		segmented(c, &d.mode, "导入导出文件 (ZIP/CSV/JSON)", "手动录入收录数").Label("录入方式")
		if d.err != "" {
			ui.Text(c, d.err).FontSize(12).TextColor(t.Danger)
		}
		if d.mode == 0 {
			formField(c, t, "GSC 导出文件路径", func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &d.filePath).Grow(1).MinWidth(0).
						Label("快照文件路径").Placeholder("/home/.../page-indexing.zip 或 .csv / .json")
					if ui.Button(c, "选择文件").Disabled(picking).Clicked() {
						d.mu.Lock()
						d.picking = true
						d.mu.Unlock()
						go func() {
							path, err := pickIndexSnapshotFileNative()
							d.mu.Lock()
							d.picking = false
							d.pickedReady = true
							if err != nil {
								d.pickedErr = err.Error()
							} else {
								d.pickedPath = path
								d.pickedErr = ""
							}
							d.mu.Unlock()
							c.Invalidate()
						}()
					}
				})
			})
			return
		}

		formField(c, t, "已编入索引页数 (Indexed)", func() {
			ui.TextInput(c, &d.indexed).FillWidth().Label("已收录页数").Placeholder("例如 128")
		})
		formField(c, t, "未编入索引页数 (Not indexed)", func() {
			ui.TextInput(c, &d.notIndexed).FillWidth().Label("未收录页数").Placeholder("例如 42")
		})
		formField(c, t, "报告日期 (YYYY-MM-DD)", func() {
			ui.TextInput(c, &d.reportDate).FillWidth().Label("报告日期").Placeholder("2026-12-10")
		})
	}, func() {
		submitLabel := "导入并重新运行"
		if d.mode == 1 {
			submitLabel = "保存并重新运行"
		}
		if primaryButton(c, submitLabel).Clicked() {
			var (
				snap reports.IndexSnapshot
				err  error
			)
			if d.mode == 0 {
				snap, err = reports.ParseIndexSnapshotFile(d.filePath)
			} else {
				snap, err = buildManualIndexSnapshot(d.indexed, d.notIndexed, d.reportDate, d.site.Key)
			}
			if err != nil {
				d.err = err.Error()
				return
			}
			storeCfg, err := localcfg.Open()
			if err != nil {
				d.err = "打开本地配置失败: " + err.Error()
				return
			}
			if err := reports.SaveIndexSnapshot(storeCfg, d.site.Key, snap); err != nil {
				d.err = "保存快照失败: " + err.Error()
				return
			}
			d.err = ""
			d.filePath = ""
			s.closeAction()
			s.startReport(c, "index-coverage")
		}
	})
}

func buildManualIndexSnapshot(indexedRaw, notIndexedRaw, reportDate, siteKey string) (reports.IndexSnapshot, error) {
	indexed, err := strconv.Atoi(strings.TrimSpace(indexedRaw))
	if err != nil || indexed < 0 {
		return reports.IndexSnapshot{}, errors.New("请填写有效的非负「已编入索引页数」")
	}
	notIndexed, err := strconv.Atoi(strings.TrimSpace(notIndexedRaw))
	if err != nil || notIndexed < 0 {
		return reports.IndexSnapshot{}, errors.New("请填写有效的非负「未编入索引页数」")
	}
	date := strings.TrimSpace(reportDate)
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return reports.IndexSnapshot{}, errors.New("报告日期格式须为 YYYY-MM-DD")
		}
	}
	return reports.IndexSnapshot{
		Available:  true,
		Indexed:    indexed,
		NotIndexed: notIndexed,
		Total:      indexed + notIndexed,
		ReportDate: date,
		ObservedAt: time.Now().UTC(),
		Source:     "google.gsc.page-indexing.manual",
		Scope:      siteKey,
		Evidence:   "桌面手动录入",
	}, nil
}
