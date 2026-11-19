package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/skills/native"
)

// nativeSkillRunner 把原生 Skills Registry 适配为自动化执行器。
type nativeSkillRunner struct {
	registry *native.Registry
}

// NewLiveSkillRunner 构造只依赖报告服务的原生 Skill 执行器。
// 研究类 Skill 仍会返回 dependency_missing，不会回退到旧脚本。
func NewLiveSkillRunner(reportService *reports.Service) automation.SkillRunner {
	workDir := ""
	if storeCfg, err := localcfg.Open(); err == nil {
		workDir = storeCfg.Path("skill-runs")
		_ = os.MkdirAll(workDir, 0o700)
	} else {
		workDir = filepath.Join(os.TempDir(), "mygo-seo-skill-runs")
		_ = os.MkdirAll(workDir, 0o700)
	}
	registry := native.NewRegistry(native.Deps{Reports: reportService, WorkDir: workDir})
	return nativeSkillRunner{registry: registry}
}

// RunSkill 执行原生工作流。
func (r nativeSkillRunner) RunSkill(ctx context.Context, skill string, scope contracts.Scope, params json.RawMessage) (contracts.Result, error) {
	return r.registry.Run(ctx, skill, native.Input{Scope: scope, Params: params})
}
