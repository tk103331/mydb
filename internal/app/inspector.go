package app

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type rowInspector struct {
	data       database.ResultSet
	first, row int
	search     string
}

func (a *App) inspectRow(g *gridState, row int) {
	if g == nil || g.res == nil || row < 0 || row >= len(g.res.Rows) {
		return
	}
	d := &rowInspector{data: *g.res, first: g.first, row: row}
	d.data.Rows = slices.Clone(g.res.Rows)
	a.inspector = d
}

func (a *App) activeGrid() *gridState {
	if q := a.activeQuery(); q != nil && !q.running && q.resultIdx >= 0 {
		return &q.grid
	}
	if tab := a.activeTableTab(); tab != nil && tab.Table.subview == 0 && !tab.Table.loading {
		return &tab.Table.grid
	}
	return nil
}

func (a *App) copyRowJSON(c *ui.Context, res *database.ResultSet, row int) {
	obj := make(map[string]any, len(res.Columns))
	for i, name := range res.Columns {
		if _, exists := obj[name]; exists {
			a.notify(a.T("duplicate_json_key"))
			return
		}
		obj[name] = jsonValue(res.Rows[row][i])
	}
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		a.notify(err.Error())
		return
	}
	c.WriteClipboard(string(data))
	a.notify(a.T("result_copied"))
}

func (a *App) inspectDialog(c *ui.Context) {
	d, t, open := a.inspector, c.Theme(), true
	w, h := c.Size()
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(min(720, w-90)).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icRows).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.Tf("grid_row", d.first+d.row)).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				if ui.Button(c, a.T("prev_page")).Disabled(d.row == 0).Clicked() {
					d.row--
				}
				if ui.Button(c, a.T("next_page")).Disabled(d.row+1 >= len(d.data.Rows)).Clicked() {
					d.row++
				}
			})
			ui.SearchField(c, &d.search).Placeholder(a.T("inspect_search")).Label(a.T("inspect_search"))
			key := strings.ToLower(strings.TrimSpace(d.search))
			ui.Scroll(c).Height(min(380, h/2)).Gap(4).Children(func() {
				found := false
				for i, v := range d.data.Rows[d.row] {
					name := d.data.Columns[i]
					if key != "" && !strings.Contains(strings.ToLower(name), key) && !strings.Contains(strings.ToLower(v.Display()), key) {
						continue
					}
					found = true
					ui.Row(c).Padding(9, 10).Gap(8).Background(t.Surface).Radius(6).Children(func() {
						ui.Column(c).Width(158).Gap(3).Children(func() {
							ui.Text(c, name).FontSize(12.5).FontWeight(600).Selectable()
							if i < len(d.data.ColumnTypes) {
								ui.Text(c, d.data.ColumnTypes[i]).FontSize(11).TextColor(t.TextMuted)
							}
						})
						text := v.Display()
						if v.Binary {
							if b, ok := v.Raw.([]byte); ok && len(b) <= 1024 {
								text = fullCell(v)
							}
						} else if text == "" {
							text = "\"\""
						}
						value := ui.Text(c, text).Font("monospace").FontSize(12.5).Selectable().Grow(1).Basis(0)
						if v.Null {
							value.Italic().TextColor(t.TextMuted)
						} else if v.Binary {
							value.TextColor(t.Warning)
						}
						a.iconButton(c, icCopy, a.T("copy_cell"), func() { c.WriteClipboard(fullCell(v)) }).Tooltip(a.T("copy_cell"))
					})
				}
				if !found {
					ui.Text(c, a.T("no_filter_matches")).TextColor(t.TextMuted)
				}
			})
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, a.T("copy_row_json")).Clicked() {
					a.copyRowJSON(c, &d.data, d.row)
				}
				if ui.Button(c, a.T("copy_row")).Clicked() {
					values := []string{}
					for _, v := range d.data.Rows[d.row] {
						values = append(values, sanitizeTSVCell(fullCell(v)))
					}
					c.WriteClipboard(strings.Join(values, "\t"))
				}
				if ui.PrimaryButton(c, a.T("done")).Clicked() {
					a.inspector = nil
				}
			})
		})
	})
	if !open {
		a.inspector = nil
	}
}
