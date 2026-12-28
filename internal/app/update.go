package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// UpdateInfo describes a newer release found by an UpdateBackend.
type UpdateInfo struct {
	Version string
	Notes   string
	URL     string // release page, when known
}

// UpdateBackend checks for, downloads and installs app updates. The default
// implementation wraps mygo.Updater, which installs signed updates published
// with `go tool mygo build -upload`; tests substitute a fake backend.
type UpdateBackend interface {
	// Enabled reports whether this build can install updates in place.
	Enabled() bool
	// Check returns the newer release, or nil when the app is up to date.
	Check(ctx context.Context) (*UpdateInfo, error)
	// Install downloads and stages the update found by Check. progress is
	// called with the bytes downloaded and the total size when known.
	Install(ctx context.Context, progress func(downloaded, total int64)) error
	// Relaunch restarts the app, which finishes installing a staged update.
	Relaunch()
}

// mygoUpdates adapts mygo.Updater to UpdateBackend. When the signed updater
// is not available (development builds, read-only installs), it falls back
// to a read-only GitHub releases check so the dialog can still report the
// latest version and release notes.
type mygoUpdates struct {
	current     string
	repo        string
	prereleases bool
	pending     *mygo.Update
}

func (m *mygoUpdates) Enabled() bool { return mygo.Updater.Enabled() }

func (m *mygoUpdates) Check(ctx context.Context) (*UpdateInfo, error) {
	if !mygo.Updater.Enabled() {
		if m.repo != "" {
			m.pending = nil
			return fetchLatestRelease(ctx, m.repo, m.current, m.prereleases)
		}
		return nil, mygo.ErrUpdatesDisabled
	}
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	m.pending = up
	if up == nil {
		return nil, nil
	}
	return &UpdateInfo{Version: up.Version, Notes: up.Notes}, nil
}

func (m *mygoUpdates) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	if m.pending == nil {
		return errors.New("no update available")
	}
	return m.pending.Install(ctx, progress)
}

func (m *mygoUpdates) Relaunch() { mygo.App.Relaunch() }

// UpdateState tracks the last update check and install attempt for the
// dialog and the status bar.
type UpdateState struct {
	checking    bool
	checked     bool
	info        *UpdateInfo
	installable bool
	installing  bool
	downloaded  int64
	total       int64
	installed   bool
	errMsg      string
	seq         int
	manual      bool
}

// checkForUpdates asks the update feed for a newer release in the background.
// A manual check opens the update dialog; an automatic check only shows a
// status-bar pill and a toast when a newer version is available.
func (a *App) checkForUpdates(manual bool) {
	if manual {
		a.updateOpen = true
	}
	if a.upd.checking || a.upd.installing {
		return
	}
	if a.updates == nil {
		a.updates = &mygoUpdates{}
	}
	backend := a.updates
	a.upd.seq++
	seq := a.upd.seq
	a.upd.checking = true
	a.upd.manual = manual
	a.upd.errMsg = ""
	a.upd.installed = false
	a.upd.downloaded, a.upd.total = 0, 0
	if manual {
		a.upd.checked = false
		a.upd.info = nil
	}
	a.invalidate()
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := backend.Check(ctx)
		a.post(func() {
			if a.upd.seq != seq {
				return
			}
			a.upd.checking = false
			a.upd.checked = true
			a.lastUpdateCheck = time.Now().Unix()
			a.persistSettings()
			if err != nil {
				if errors.Is(err, mygo.ErrUpdatesDisabled) {
					a.upd.errMsg = a.T("update_disabled")
				} else {
					a.upd.errMsg = a.Tf("update_check_failed", err.Error())
				}
				a.upd.info = nil
				a.invalidate()
				return
			}
			a.upd.info = info
			a.upd.installable = info != nil && backend.Enabled()
			if info != nil && !manual {
				if info.Version == a.skippedUpdate {
					// The user asked to skip this version: no pill or toast.
					a.upd.info = nil
				} else {
					a.notify(a.Tf("update_available_toast", info.Version))
				}
			}
			a.invalidate()
		})
	})
}

// maybeAutoCheckUpdates starts a background check at launch unless automatic
// checks are off or the last check happened less than a day ago.
func (a *App) maybeAutoCheckUpdates() {
	if a.noUpdateCheck {
		return
	}
	if a.lastUpdateCheck != 0 && time.Since(time.Unix(a.lastUpdateCheck, 0)) <= 24*time.Hour {
		return
	}
	a.checkForUpdates(false)
}

// skipUpdateVersion remembers a version the user does not want to be
// notified about again; a manual check still shows it, and newer versions
// notify normally.
func (a *App) skipUpdateVersion(v string) {
	if v == "" {
		return
	}
	a.skippedUpdate = v
	a.persistSettings()
	a.updateOpen = false
	a.notify(a.Tf("update_skipped_toast", v))
}

// installUpdate downloads and stages the available update in the background.
func (a *App) installUpdate() {
	if a.updates == nil || a.upd.info == nil || a.upd.installing || !a.upd.installable {
		return
	}
	backend := a.updates
	a.upd.seq++
	seq := a.upd.seq
	a.upd.installing = true
	a.upd.installed = false
	a.upd.errMsg = ""
	a.upd.downloaded, a.upd.total = 0, 0
	a.invalidate()
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		err := backend.Install(ctx, func(downloaded, total int64) {
			a.post(func() {
				if a.upd.seq != seq {
					return
				}
				a.upd.downloaded, a.upd.total = downloaded, total
				a.invalidate()
			})
		})
		a.post(func() {
			if a.upd.seq != seq {
				return
			}
			a.upd.installing = false
			if err != nil {
				a.upd.errMsg = a.Tf("update_install_failed", err.Error())
				a.invalidate()
				return
			}
			a.upd.installed = true
			a.invalidate()
		})
	})
}

// updateDialog draws the Software Update modal.
func (a *App) updateDialog(c *ui.Context) {
	t := c.Theme()
	st := &a.upd
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDownload).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("update_title")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				ui.Text(c, "MyDB "+a.version).Font("monospace").FontSize(11.5).TextColor(t.TextMuted)
			})

			switch {
			case st.checking:
				ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(8, 0).Children(func() {
					ui.Spinner(c).Size(16, 16)
					ui.Text(c, a.T("update_checking")).FontSize(13).TextColor(t.TextMuted)
				})

			case st.installed && st.info != nil:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icCheck).Size(16, 16).TextColor(t.Success)
					ui.Text(c, a.T("update_installed_title")).FontSize(14).FontWeight(600)
				})
				ui.Text(c, a.Tf("update_installed_body", st.info.Version)).FontSize(12.5).TextColor(t.TextMuted)
				ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
					if ui.Button(c, a.T("close")).Clicked() {
						a.updateOpen = false
					}
					if ui.PrimaryButton(c, a.T("update_restart")).Clicked() && a.updates != nil {
						a.updates.Relaunch()
					}
				})

			case st.errMsg != "" && st.info == nil:
				ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(10, 12).Radius(8).
					Background(t.Danger.Alpha(0.10)).Children(func() {
					ui.Icon(c, icAlert).Size(15, 15).TextColor(t.Danger).Shrink(0)
					ui.Text(c, st.errMsg).FontSize(12.5).TextColor(t.Danger).Selectable()
				})
				ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
					if ui.Button(c, a.T("close")).Clicked() {
						a.updateOpen = false
					}
					if ui.PrimaryButton(c, a.T("retry")).Clicked() {
						a.checkForUpdates(true)
					}
				})

			case st.info != nil:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icSparkles).Size(16, 16).TextColor(t.Accent)
					ui.Text(c, a.Tf("update_available_title", st.info.Version)).FontSize(14).FontWeight(600).TextColor(t.Accent)
				})
				ui.Text(c, a.Tf("update_current", a.version)).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, a.T("update_notes")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				notes := st.info.Notes
				if notes == "" {
					notes = a.T("update_no_notes")
				}
				ui.Scroll(c).Height(200).Padding(10, 12).Radius(8).Background(t.Surface).Border(1, t.Border).Gap(5).Children(func() {
					renderUpdateNotes(c, notes, t)
				})
				if st.installing {
					frac := -1.0
					if st.total > 0 {
						frac = float64(st.downloaded) / float64(st.total)
					}
					ui.Progress(c, frac).Height(6)
					label := a.T("update_installing_status")
					if st.total > 0 {
						label = a.Tf("update_downloading", formatBytes(st.downloaded), formatBytes(st.total))
					}
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
				} else if st.errMsg != "" {
					ui.Text(c, st.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
				} else if !st.installable {
					ui.Text(c, a.T("update_install_unavailable")).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
					if !st.installing && st.info.Version != a.skippedUpdate {
						if ui.Button(c, a.T("update_skip")).Clicked() {
							a.skipUpdateVersion(st.info.Version)
						}
					}
					if !st.installing && st.info.URL != "" {
						if ui.Button(c, a.T("update_release_page")).Clicked() {
							if err := openExternalURL(st.info.URL); err != nil {
								a.notify(a.Tf("update_open_failed", err.Error()))
							}
						}
					}
					ui.Spacer(c)
					if ui.Button(c, a.T("close")).Disabled(st.installing).Clicked() {
						a.updateOpen = false
					}
					if st.installable {
						label := a.T("update_install")
						if st.installing {
							label = a.T("update_installing")
						}
						if ui.PrimaryButton(c, label).Disabled(st.installing).Clicked() {
							a.installUpdate()
						}
					}
				})

			case st.checked:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icCheck).Size(16, 16).TextColor(t.Success)
					ui.Text(c, a.T("update_up_to_date_title")).FontSize(14).FontWeight(600)
				})
				ui.Text(c, a.Tf("update_up_to_date_body", a.version)).FontSize(12.5).TextColor(t.TextMuted)
				ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
					if ui.PrimaryButton(c, a.T("close")).Clicked() {
						a.updateOpen = false
					}
				})

			default:
				ui.Text(c, a.T("update_checking")).FontSize(13).TextColor(t.TextMuted)
			}
		})
	})
	if !open {
		a.updateOpen = false
	}
}

// renderUpdateNotes draws release notes with simple Markdown block styling:
// headings, bullet and numbered lists, fenced code blocks and inline bold,
// italic and code spans.
func renderUpdateNotes(c *ui.Context, notes string, t *ui.Theme) {
	lines := strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "```"):
			var code []string
			i++
			for ; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			body := strings.Join(code, "\n")
			if body == "" {
				body = " "
			}
			ui.Text(c, body).Font("monospace").FontSize(11.5).TextColor(t.Text).Selectable().
				Padding(7, 9).Radius(6).Background(t.SurfacePressed)
		case line == "":
			// Blank lines separate paragraphs; element gaps do that already.
		case strings.HasPrefix(line, "#"):
			depth := 0
			for depth < len(line) && line[depth] == '#' {
				depth++
			}
			text := strings.TrimSpace(line[depth:])
			size, weight := float32(13.5), 650
			if depth >= 3 {
				size = 12.5
			}
			ui.RichText(c, inlineNoteSpans(text, t, size, weight)...)
		case hasNoteBullet(line):
			text := strings.TrimSpace(line[1:])
			spans := []ui.Span{{Text: "•  ", Color: t.TextMuted}}
			spans = append(spans, inlineNoteSpans(text, t, 12.5, 400)...)
			ui.RichText(c, spans...).PaddingStart(3)
		case isNumberedNoteLine(line):
			spans := inlineNoteSpans(line, t, 12.5, 400)
			ui.RichText(c, spans...).PaddingStart(3)
		default:
			ui.RichText(c, inlineNoteSpans(line, t, 12.5, 400)...)
		}
	}
}

func hasNoteBullet(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ")
}

func isNumberedNoteLine(line string) bool {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && i+1 < len(line) && line[i] == '.' && line[i+1] == ' '
}

// inlineNoteSpans parses **bold**, *italic* / _italic_ and `code` markers
// into styled spans. Unclosed markers are shown literally.
func inlineNoteSpans(text string, t *ui.Theme, size float32, weight int) []ui.Span {
	base := ui.Span{Size: size, Weight: weight, Color: t.Text}
	var out []ui.Span
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			sp := base
			sp.Text = buf.String()
			out = append(out, sp)
			buf.Reset()
		}
	}
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "**"):
			if end := strings.Index(text[i+2:], "**"); end >= 0 {
				flush()
				sp := base
				sp.Text = text[i+2 : i+2+end]
				sp.Weight = 650
				out = append(out, sp)
				i += 2 + end + 2
				continue
			}
		case text[i] == '`':
			if end := strings.IndexByte(text[i+1:], '`'); end >= 0 {
				flush()
				sp := base
				sp.Text = text[i+1 : i+1+end]
				sp.Font = "monospace"
				sp.Color = t.Accent
				sp.Background = t.Accent.Alpha(0.10)
				sp.Radius = 4
				out = append(out, sp)
				i += 1 + end + 1
				continue
			}
		case text[i] == '*' || text[i] == '_':
			marker := text[i]
			if end := strings.IndexByte(text[i+1:], marker); end > 0 && (end < len(text)-1 || true) {
				flush()
				sp := base
				sp.Text = text[i+1 : i+1+end]
				sp.Italic = true
				out = append(out, sp)
				i += 1 + end + 1
				continue
			}
		}
		buf.WriteByte(text[i])
		i++
	}
	flush()
	if len(out) == 0 {
		out = append(out, base)
	}
	return out
}

// formatBytes renders a byte count with binary units, such as "28.4 MB".
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
