package ui

import (
	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/localcfg"
)

// Preferences 是桌面用户的工作区偏好。
type Preferences struct {
	Theme          string `json:"theme,omitempty"`   // system / light / dark
	ThemeID        string `json:"themeId,omitempty"` // ink-gold / celadon / deep-sea / vermilion
	DefaultSiteKey string `json:"defaultSiteKey,omitempty"`
	OverviewDays   int    `json:"overviewDays,omitempty"`
}

// PreferencesSource 读写本地偏好。
type PreferencesSource interface {
	Load() (Preferences, error)
	Save(Preferences) error
}

// LivePreferences 把偏好保存在本机配置目录。
type LivePreferences struct{}

// Load 读取偏好；不存在时返回默认值。
func (LivePreferences) Load() (Preferences, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return Preferences{}, err
	}
	var prefs Preferences
	if err := storeCfg.Load("workspace-prefs.json", &prefs); err != nil {
		return Preferences{}, err
	}
	if prefs.Theme != "light" && prefs.Theme != "dark" {
		prefs.Theme = "system"
	}
	if _, ok := themePackByID[prefs.ThemeID]; !ok {
		prefs.ThemeID = "ink-gold"
	}
	if prefs.OverviewDays != 7 && prefs.OverviewDays != 28 && prefs.OverviewDays != 90 {
		prefs.OverviewDays = 28
	}
	return prefs, nil
}

// Save 写入偏好。
func (LivePreferences) Save(prefs Preferences) error {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return err
	}
	return storeCfg.Save("workspace-prefs.json", prefs)
}

// ensurePreferences 在首帧读取本地偏好；失败时保持默认值。
func (s *Shell) ensurePreferences() {
	if s.prefsLoaded {
		return
	}
	s.prefsLoaded = true
	if s.dep.Preferences == nil {
		return
	}
	prefs, err := s.dep.Preferences.Load()
	if err != nil {
		return
	}
	switch prefs.Theme {
	case "light", "dark":
		s.themeMode = prefs.Theme
	default:
		s.themeMode = "system"
	}
	if _, ok := themePackByID[prefs.ThemeID]; ok {
		s.themeID = prefs.ThemeID
	}
	s.defaultSiteKey = prefs.DefaultSiteKey
	if prefs.OverviewDays == 7 || prefs.OverviewDays == 28 || prefs.OverviewDays == 90 {
		s.overviewDays = prefs.OverviewDays
	}
}

// currentPreferences 返回当前偏好的快照。
func (s *Shell) currentPreferences() Preferences {
	theme := s.themeMode
	if theme == "" {
		theme = "system"
	}
	return Preferences{
		Theme: theme, ThemeID: s.themeID,
		DefaultSiteKey: s.defaultSiteKey, OverviewDays: s.overviewDays,
	}
}

// savePreferences 持久化偏好；失败时不打断界面。
func (s *Shell) savePreferences() {
	if s.dep.Preferences == nil {
		return
	}
	_ = s.dep.Preferences.Save(s.currentPreferences())
}

// setThemeMode 切换主题并持久化。
func (s *Shell) setThemeMode(mode string) {
	if mode != "light" && mode != "dark" {
		mode = "system"
	}
	s.themeMode = mode
	s.savePreferences()
}

// setThemeID 切换主题包并持久化。
func (s *Shell) setThemeID(id string) {
	if _, ok := themePackByID[id]; !ok {
		return
	}
	s.themeID = id
	s.savePreferences()
}

// setDefaultSite 设置默认站点并持久化。
func (s *Shell) setDefaultSite(key string) {
	s.defaultSiteKey = key
	s.savePreferences()
}

// setDefaultOverviewDays 设置默认日期范围并应用到当前首页。
func (s *Shell) setDefaultOverviewDays(c *ui.Context, days int) {
	if days != 7 && days != 28 && days != 90 {
		return
	}
	s.overviewDays = days
	s.savePreferences()
	s.invalidateOverview()
	c.Invalidate()
}
