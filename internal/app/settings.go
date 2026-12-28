package app

import (
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingsDialog shows appearance, editor, behavior, update and data
// preferences in a compact two-column card layout.
func (a *App) settingsDialog(c *ui.Context) {
	t := c.Theme()
	open := true
	pageOptions := []string{"50", "100", "200", "500", "1000"}
	pageStr := strconv.Itoa(a.defaultPageSize)
	themeIdx := 0
	switch a.themePref {
	case "light":
		themeIdx = 1
	case "dark":
		themeIdx = 2
	}
	langLabel := a.T("menu_language_system")
	switch a.localePref {
	case "en":
		langLabel = "English"
	case "zh-Hans":
		langLabel = "简体中文"
	}

	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(800).Gap(12).Children(func() {
			// Header.
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				box := ui.Box(c).Size(34, 34).Radius(9).Background(t.Accent.Alpha(0.12)).Center().Shrink(0)
				box.Children(func() {
					ui.Icon(c, icSettings).Size(18, 18).TextColor(t.Accent)
				})
				ui.Column(c).Gap(1).Grow(1).Basis(0).Children(func() {
					ui.Text(c, a.T("settings_title")).FontSize(17).FontWeight(650)
					ui.Text(c, a.T("settings_subtitle")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				})
			})

			section := func(label, desc string, control func()) {
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
						ui.Text(c, label).FontSize(12.5).FontWeight(550)
						if desc != "" {
							ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
						}
					})
					control()
				})
			}
			card := func(title string, content func()) {
				ui.Column(c).FillWidth().Gap(10).Padding(12, 14).Radius(10).
					Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, title).FontSize(11.5).FontWeight(700).TextColor(t.Accent)
					content()
				})
			}

			ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
				// Left column: appearance, SQL editor and behavior.
				ui.Column(c).Width(430).Gap(10).Children(func() {
					card(a.T("settings_appearance"), func() {
						section(a.T("settings_theme"), a.T("settings_theme_desc"), func() {
							idx := themeIdx
							ui.Segmented(c, &idx, a.T("settings_theme_system"), a.T("settings_theme_light"), a.T("settings_theme_dark"))
							if idx != themeIdx {
								switch idx {
								case 1:
									a.themePref = "light"
								case 2:
									a.themePref = "dark"
								default:
									a.themePref = ""
								}
								if a.win != nil {
									mygo.Theme.SetSource(mygo.ThemeSource(a.themePref))
								}
								a.persistSettings()
							}
						})
						section(a.T("menu_language"), a.T("settings_language_desc"), func() {
							label := langLabel
							sel := ui.Select(c, &label, []string{a.T("menu_language_system"), "English", "简体中文"}).
								Label(a.T("menu_language")).Width(170)
							if sel.Changed() && label != langLabel {
								tag := ""
								switch label {
								case "English":
									tag = "en"
								case "简体中文":
									tag = "zh-Hans"
								}
								a.changeLanguage(tag)
							}
						})
					})

					card(a.T("settings_sql"), func() {
						number := func(label, desc string, target *int, lo, hi int) {
							section(label, desc, func() {
								v := float64(*target)
								if ui.NumberInput(c, &v, float64(lo), float64(hi), 1).Width(128).Label(label).Changed() {
									*target = max(lo, min(hi, int(v)))
									a.persistSettings()
								}
							})
						}
						number(a.T("editor_size"), "10 – 32", &a.editorSize, 10, 32)
						section(a.T("soft_wrap"), "", func() {
							if ui.Switch(c, &a.softWrap).Label(a.T("soft_wrap")).Changed() {
								a.persistSettings()
							}
						})
						number(a.T("query_limit"), "1 – 100,000", &a.queryLimit, 1, 100000)
						number(a.T("timeout_seconds"), a.T("timeout_hint"), &a.queryTimeout, 0, 86400)
						section(a.T("record_history"), a.T("record_hint"), func() {
							on := !a.skipHistory
							if ui.Switch(c, &on).Label(a.T("record_history")).Changed() {
								a.skipHistory = !on
								a.persistSettings()
							}
						})
					})

					card(a.T("settings_behavior"), func() {
						section(a.T("settings_recent"), a.T("settings_recent_desc"), func() {
							if ui.Switch(c, &a.showRecent).Label(a.T("settings_recent")).Changed() {
								a.persistSettings()
							}
						})
						section(a.T("settings_page_size"), a.T("settings_page_size_desc"), func() {
							sel := ui.Select(c, &pageStr, pageOptions).Label(a.T("settings_page_size")).Width(120)
							if sel.Changed() {
								if n, err := strconv.Atoi(pageStr); err == nil && n > 0 {
									a.defaultPageSize = n
									a.persistSettings()
								}
							}
						})
						section(a.T("settings_confirm"), a.T("settings_confirm_desc"), func() {
							on := !a.skipDestructive
							ui.Switch(c, &on).Label(a.T("settings_confirm"))
							if on != !a.skipDestructive {
								a.skipDestructive = !on
								a.persistSettings()
							}
						})
					})
				})

				// Right column: updates, data directory and configuration.
				ui.Column(c).Width(350).Gap(10).Children(func() {
					card(a.T("settings_updates"), func() {
						section(a.T("settings_version"), a.Tf("settings_version_desc", a.version), func() {
							if ui.Button(c, a.T("settings_check_updates")).Height(28).Padding(3, 12).Clicked() {
								a.settingsOpen = false
								a.checkForUpdates(true)
							}
						})
						section(a.T("settings_auto_update"), a.T("settings_auto_update_desc"), func() {
							on := !a.noUpdateCheck
							ui.Switch(c, &on).Label(a.T("settings_auto_update"))
							if on != !a.noUpdateCheck {
								a.noUpdateCheck = !on
								a.persistSettings()
							}
						})
						section(a.T("settings_prereleases"), a.T("settings_prereleases_desc"), func() {
							on := a.prereleases
							ui.Switch(c, &on).Label(a.T("settings_prereleases"))
							if on != a.prereleases {
								a.prereleases = on
								mygo.Updater.SetPrereleases(on)
								if u, ok := a.updates.(*mygoUpdates); ok {
									u.prereleases = on
								}
								a.persistSettings()
							}
						})
					})

					card(a.T("settings_data_dir"), func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
								ui.Text(c, a.dir).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(a.dir)
								ui.Text(c, a.T("settings_data_dir_desc")).FontSize(11).TextColor(t.TextMuted)
							})
							a.iconButton(c, icCopy, a.T("settings_copy_dir"), func() {
								c.WriteClipboard(a.dir)
								a.notify(a.T("result_copied"))
							}).Tooltip(a.T("settings_copy_dir"))
						})
					})

					card(a.T("settings_config"), func() {
						ui.Text(c, a.T("settings_config_io_desc")).FontSize(11.5).TextColor(t.TextMuted)
						modalButtons := ui.Column(c).Gap(6)
						modalButtons.Children(func() {
							imp := ui.Button(c, a.T("settings_import_config")).Height(30).Padding(3, 12).Tooltip(a.T("settings_import_config_desc"))
							if imp.Clicked() {
								a.settingsOpen = false
								a.promptImportConfig()
							}
							exp := ui.Button(c, a.T("settings_export_config")).Height(30).Padding(3, 12).Tooltip(a.T("settings_export_config_desc"))
							if exp.Clicked() {
								a.settingsOpen = false
								a.promptExportConfig()
							}
						})
					})
				})
			})

			ui.Row(c).FillWidth().AlignItems(ui.Center).PaddingTop(2).Children(func() {
				ui.Spacer(c)
				if ui.PrimaryButton(c, a.T("done")).Clicked() {
					a.settingsOpen = false
					open = false
				}
			})
		})
	})
	if !open {
		a.settingsOpen = false
	}
}
