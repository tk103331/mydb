package app

import "github.com/egoist/mygo/ui"

// icon builds an outline icon from Lucide-style shapes drawn on a 24x24
// canvas in the current text color.
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	icTransfer  = icon(`<path d="M4 7h14M14 3l4 4-4 4M20 17H6M10 13l-4 4 4 4"/>`)
	icUsers     = icon(`<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>`)
	icUser      = icon(`<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>`)
	icBraces    = icon(`<path d="M8 3H7a2 2 0 0 0-2 2v4a2 2 0 0 1-2 2 2 2 0 0 1 2 2v4a2 2 0 0 0 2 2h1M16 3h1a2 2 0 0 1 2 2v4a2 2 0 0 0 2 2 2 2 0 0 0-2 2v4a2 2 0 0 1-2 2h-1"/>`)
	icActivity  = icon(`<path d="M3 12h4l2.5-6 4 12L16 12h5"/>`)
	icPin       = icon(`<path d="m14 3 7 7-3 1-4 4-1 5-9-9 5-1 4-4 1-3ZM3 21l5-5"/>`)
	icBookmark  = icon(`<path d="M6 3h12a1 1 0 0 1 1 1v17l-7-5-7 5V4a1 1 0 0 1 1-1Z"/>`)
	icCompare   = icon(`<path d="M3 7h17m-5-5 5 5-5 5M21 17H4m5-5-5 5 5 5"/>`)
	icDatabase  = icon(`<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14a9 3 0 0 0 18 0V5"/><path d="M3 12a9 3 0 0 0 18 0"/>`)
	icTable     = icon(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18M3 15h18M9 3v18"/>`)
	icView      = icon(`<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>`)
	icPlus      = icon(`<path d="M12 5v14M5 12h14"/>`)
	icPlay      = icon(`<path d="M6 4l14 8-14 8V4Z" fill="currentColor" stroke="none"/>`)
	icStop      = icon(`<rect x="6" y="6" width="12" height="12" rx="1.5" fill="currentColor" stroke="none"/>`)
	icRefresh   = icon(`<path d="M21 12a9 9 0 1 1-2.6-6.4"/><path d="M21 3v6h-6"/>`)
	icTrash     = icon(`<path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/>`)
	icEdit      = icon(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>`)
	icX         = icon(`<path d="M18 6 6 18M6 6l12 12"/>`)
	icClock     = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`)
	icDownload  = icon(`<path d="M12 3v12M7 11l5 5 5-5"/><path d="M4 19h16"/>`)
	icCopy      = icon(`<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
	icTerminal  = icon(`<path d="M4 17l6-5-6-5M12 19h8"/>`)
	icKey       = icon(`<circle cx="7.5" cy="15.5" r="4.5"/><path d="M10.7 12.3 21 2M16 7l3 3M14 9l2 2"/>`)
	icInfo      = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>`)
	icColumns   = icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16M15 4v16"/>`)
	icFilter    = icon(`<path d="M3 5h18l-7 8v6l-4 1v-7L3 5Z"/>`)
	icCheck     = icon(`<path d="M20 6 9 17l-5-5"/>`)
	icAlert     = icon(`<path d="M12 3 2 20h20L12 3Z"/><path d="M12 10v4M12 17h.01"/>`)
	icFolder    = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>`)
	icBolt      = icon(`<path d="M13 2 4 14h7l-1 8 9-12h-7l1-8Z"/>`)
	icProcedure = icon(`<path d="M7 3h10a1 1 0 0 1 1 1v16a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1Z"/><path d="M9 8h6M9 12h6M9 16h4"/>`)
	icList      = icon(`<path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01"/>`)
	icChevron   = icon(`<path d="m9 6 6 6-6 6"/>`)
	icEllipsis  = icon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	icRows      = icon(`<rect x="3" y="4" width="18" height="6" rx="1.5"/><rect x="3" y="14" width="18" height="6" rx="1.5"/>`)
	icSparkles  = icon(`<path d="M12 3l1.8 4.7L18.5 9.5l-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.8L12 3Z"/><path d="M19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8L19 15Z"/>`)
	icSave      = icon(`<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2Z"/><path d="M17 21v-8H7v8M7 3v5h8"/>`)
	icUpload    = icon(`<path d="M12 15V3M7 7l5-5 5 5"/><path d="M4 21h16"/>`)
	icFileText  = icon(`<path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9l-6-6Z"/><path d="M14 3v6h6M8 13h8M8 17h5"/>`)
	icFormat    = icon(`<path d="M4 6h16M4 12h10M4 18h7"/>`)
	icPlan      = icon(`<circle cx="6" cy="5" r="2.3"/><circle cx="6" cy="19" r="2.3"/><circle cx="18" cy="10" r="2.3"/><path d="M6 7.3v9.4M6 13c0-2.6 3.5-3 7.5-3H18"/>`)
	icSettings  = icon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1.03 1.56V21a2 2 0 1 1-4 0v-.09a1.7 1.7 0 0 0-1.11-1.56 1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.7 1.7 0 0 0 .34-1.87 1.7 1.7 0 0 0-1.56-1.03H3a2 2 0 1 1 0-4h.09a1.7 1.7 0 0 0 1.56-1.11 1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.87.34h.08A1.7 1.7 0 0 0 10.12 3.09V3a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1.03 1.56 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87v.08a1.7 1.7 0 0 0 1.56 1.03H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.51 1.03Z"/>`)
)
