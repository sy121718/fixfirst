package ui

import "github.com/egoist/mygo/ui"

// icon 用统一线条参数解析 SF Symbols 风格的图标。
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" ` +
		`fill="none" stroke="currentColor" stroke-width="1.5" ` +
		`stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	iconHome = icon(`<path d="M3.2 9.4 10 3.2l6.8 6.2"/>` +
		`<path d="M4.8 8.2v8.6h10.4V8.2"/>` +
		`<path d="M8.2 16.8v-4.6h3.6v4.6"/>`)
	iconGlobe = icon(`<circle cx="10" cy="10" r="7.2"/>` +
		`<path d="M2.8 10h14.4"/>` +
		`<path d="M10 2.8c2 2 3 4.4 3 7.2s-1 5.2-3 7.2c-2-2-3-4.4-3-7.2s1-5.2 3-7.2z"/>`)
	iconTasks = icon(`<rect x="3.4" y="3.4" width="13.2" height="13.2" rx="3.2"/>` +
		`<path d="m6.8 8.2 1.4 1.4 2.4-2.6"/>` +
		`<path d="M11.6 8.2h3.2M6.8 13.4h7.6"/>`)
	iconRank = icon(`<path d="M3.2 16.5 8 10.8l3.2 2.6L16.8 6"/>` +
		`<path d="M13 6h4.2v4.2"/>`)
	iconReports = icon(`<path d="M3.2 16.8h13.6"/>` +
		`<path d="M5.6 16.8V10M10 16.8V4.4M14.4 16.8v-4.6"/>`)
	iconContent = icon(`<path d="M5.2 2.8h6.2l3.4 3.4v11H5.2z"/>` +
		`<path d="M11.4 2.8v3.4h3.4"/>` +
		`<path d="M7.6 10.2h4.8M7.6 13.2h3.6"/>`)
	iconSkills = icon(`<path d="M10 2.6l1.6 4.1 4.1 1.6-4.1 1.6L10 14l-1.6-4.1-4.1-1.6 4.1-1.6z"/>` +
		`<path d="M15.4 13.2l.7 1.8 1.8.7-1.8.7-.7 1.8-.7-1.8-1.8-.7 1.8-.7z"/>`)
	iconKnowledge = icon(`<path d="M3.2 4.2a1.6 1.6 0 0 1 1.6-1.6h5v14.8h-5a1.6 1.6 0 0 1-1.6-1.6z"/>` +
		`<path d="M9.8 2.6h5a1.6 1.6 0 0 1 1.6 1.6v11.6a1.6 1.6 0 0 1-1.6 1.6h-5"/>`)
	iconApprovals = icon(`<path d="M10 2.6l6 2.4v4.4c0 3.9-2.5 6.5-6 7.8-3.5-1.3-6-3.9-6-7.8V5z"/>` +
		`<path d="m7.2 9.8 1.9 1.9 3.7-3.9"/>`)
	iconTools = icon(`<path d="M12.4 4.1a3.6 3.6 0 0 0-4.8 4.5L3.2 13a1.7 1.7 0 0 0 2.4 2.4l4.4-4.4a3.6 3.6 0 0 0 4.5-4.8l-2.2 2.2-2.1-2.1z"/>` +
		`<path d="m12.8 12.8 4 4"/>`)
	iconSettings = icon(`<circle cx="10" cy="10" r="2.7"/>` +
		`<path d="M16.2 12.4a1.5 1.5 0 0 0 .3 1.6l.1.1a1.8 1.8 0 1 1-2.5 2.5l-.1-.1a1.5 1.5 0 0 0-1.6-.3 1.5 1.5 0 0 0-.9 1.4v.2a1.8 1.8 0 1 1-3.6 0v-.1a1.5 1.5 0 0 0-1-1.4 1.5 1.5 0 0 0-1.6.3l-.1.1a1.8 1.8 0 1 1-2.5-2.5l.1-.1a1.5 1.5 0 0 0 .3-1.6 1.5 1.5 0 0 0-1.4-.9h-.2a1.8 1.8 0 1 1 0-3.6h.1a1.5 1.5 0 0 0 1.4-1 1.5 1.5 0 0 0-.3-1.6l-.1-.1a1.8 1.8 0 1 1 2.5-2.5l.1.1a1.5 1.5 0 0 0 1.6.3H8a1.5 1.5 0 0 0 .9-1.4v-.2a1.8 1.8 0 1 1 3.6 0v.1a1.5 1.5 0 0 0 .9 1.4 1.5 1.5 0 0 0 1.6-.3l.1-.1a1.8 1.8 0 1 1 2.5 2.5l-.1.1a1.5 1.5 0 0 0-.3 1.6v.1a1.5 1.5 0 0 0 1.4.9h.2a1.8 1.8 0 1 1 0 3.6h-.1a1.5 1.5 0 0 0-1.4.9z"/>`)
	iconRefresh = icon(`<path d="M16.6 10a6.6 6.6 0 1 1-1.9-4.7"/>` +
		`<path d="M16.6 3.2v4.4h-4.4"/>`)
	iconAlert = icon(`<path d="M10 2.8 18 16.8H2z"/>` +
		`<path d="M10 7.4v4M10 14h.01"/>`)
	iconSearch = icon(`<circle cx="8.8" cy="8.8" r="5.6"/>` +
		`<path d="m13 13 4 4"/>`)
	iconBot = icon(`<rect x="4" y="6" width="12" height="9.5" rx="2.5"/>` +
		`<path d="M10 3v3M7.5 10.5h.01M12.5 10.5h.01M7.5 13h5"/>` +
		`<path d="M2.5 10.5H4M16 10.5h1.5"/>`)
)

// panelIcon 返回侧栏分区对应的图标。
func panelIcon(panel string) *ui.SVG {
	switch panel {
	case PanelOverview:
		return iconHome
	case PanelSites:
		return iconGlobe
	case PanelAlerts:
		return iconAlert
	case PanelRankings:
		return iconRank
	case PanelTasks:
		return iconTasks
	case PanelReports:
		return iconReports
	case PanelContent:
		return iconContent
	case PanelSkills, PanelAI:
		return iconSkills
	case PanelKnowledge:
		return iconKnowledge
	case PanelApprovals:
		return iconApprovals
	case PanelTools:
		return iconTools
	case PanelCapabilities:
		return iconReports
	case PanelSettings:
		return iconSettings
	default:
		return iconGlobe
	}
}
