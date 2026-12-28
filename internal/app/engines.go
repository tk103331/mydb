package app

import (
	"embed"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

//go:embed engines/*.svg engines/LICENSE-devicon
var engineAssets embed.FS

// Parse once so every view shares the same SVG and MyGo's raster cache.
var engineIcons = func() map[database.Kind]*ui.SVG {
	icons := make(map[database.Kind]*ui.SVG, len(database.AllKinds))
	for _, kind := range database.AllKinds {
		data, err := engineAssets.ReadFile("engines/" + string(kind) + ".svg")
		if err != nil {
			panic(err)
		}
		icons[kind] = ui.MustParseSVG(data)
	}
	return icons
}()

func engineIcon(c *ui.Context, kind database.Kind, size float32) ui.Element {
	return ui.Image(c, engineIcons[kind]).Size(size, size).Shrink(0)
}

func (a *App) toolbarConnection(c *ui.Context, conn *Conn) {
	if conn == nil {
		return
	}
	t := c.Theme()
	kind := databaseKindOf(conn.cfg)
	ui.Box(c).Width(1).Height(18).Background(t.Border).Shrink(0)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		a.statusDot(c, conn, 7)
		ui.Text(c, conn.cfg.Name).MaxWidth(min(180, a.paneWidth(c)/5)).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(conn.cfg.Name)
		engineIcon(c, kind, 16)
		ui.Text(c, kind.Label()).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func (a *App) engineSelect(c *ui.Context, label *string) ui.Element {
	t := c.Theme()
	sel := ui.SelectBase(c, label)
	trigger := sel.Trigger.Label(a.T("conn_type")).Height(32).Padding(0, 10).Gap(9).
		AlignItems(ui.Center).Radius(t.Radius).Border(1, t.Border).Background(t.Surface)
	if sel.Open() {
		trigger.BorderColor(t.Accent)
	} else if trigger.Hovered() {
		trigger.Background(t.SurfaceHover)
	}
	trigger.Children(func() {
		engineIcon(c, kindFromLabel(*label), 18)
		ui.Text(c, *label).SingleLine().Grow(1)
		ui.Icon(c, icChevron).Size(14, 14).Rotate(90).TextColor(t.TextMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Radius(t.Radius+2).Background(t.Background).
			Border(1, t.Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
		ui.Scroll(c).Children(func() {
			for _, kind := range database.AllKinds {
				name := kind.Label()
				item := sel.Item(name).Height(32).Shrink(0).Padding(0, 8).Gap(10).Radius(t.Radius).AlignItems(ui.Center)
				if item.Highlighted() {
					item.Background(t.Accent.Alpha(0.14))
				}
				item.Children(func() {
					engineIcon(c, kind, 18)
					ui.Text(c, name).SingleLine().Grow(1)
					if name == *label {
						ui.Icon(c, icCheck).Size(16, 16).TextColor(t.Accent)
					}
				})
			}
		})
	})
	return trigger
}

func (a *App) welcomeEngines(c *ui.Context, width float32) {
	t := c.Theme()
	// Balance wrapped rows so the final engine never sits alone.
	n := len(database.AllKinds)
	capacity := max(1, int(width/88))
	rows := (n + capacity - 1) / capacity
	columns := (n + rows - 1) / rows
	btnHeight, iconSize, btnGap, fontSize := float32(78), float32(32), float32(9), float32(11.5)
	if width < 700 {
		btnHeight, iconSize, btnGap, fontSize = 56, 24, 5, 10.5
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, a.T("welcome_engines")).FontSize(13).FontWeight(600)
		ui.Grid(c).Columns(columns).Gap(4).Children(func() {
			for _, kind := range database.AllKinds {
				btn := ui.Button(c, "").Label(kind.Label()).Column().Height(btnHeight).Padding(4, 0).Gap(btnGap).
					Center().Radius(9).Border(0, ui.Transparent).Background(ui.Transparent)
				if btn.Pressed() {
					btn.Background(t.SurfacePressed)
				} else if btn.Hovered() {
					btn.Background(t.SurfaceHover)
				}
				btn.Children(func() {
					engineIcon(c, kind, iconSize)
					ui.Text(c, kind.Label()).SingleLine().FontSize(fontSize).FontWeight(500)
				})
				if btn.Clicked() {
					a.connDlg = a.seedConnDialog(store.Connection{Kind: string(kind)}, "", "")
				}
			}
		})
	})
}
