package app

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// Compare the displayed text across drivers, keeping SQL NULL and binary
// data separate. Large binary cells only have a byte count in Value.Text.
type comparisonValue struct {
	text         string
	null, binary bool
}

func comparableCell(v database.Value) comparisonValue {
	if v.Null {
		return comparisonValue{null: true}
	}
	if b, ok := v.Raw.([]byte); ok && v.Binary {
		return comparisonValue{text: string(b), binary: true}
	}
	return comparisonValue{text: v.Text, binary: v.Binary}
}

func fullCell(v database.Value) string {
	if b, ok := v.Raw.([]byte); ok && v.Binary {
		return "0x" + hex.EncodeToString(b)
	}
	return v.Display()
}

type comparisonSource struct {
	label    string
	data     database.StatementResult
	filtered bool
}

type rowChange struct{ left, right int } // -1 for absent rows

type comparison struct {
	left                           comparisonSource
	targets                        []comparisonSource
	target, key                    int   // -1 key compares row positions
	columns                        []int // left to right
	changes                        []rowChange
	visible                        []rowChange
	category                       int
	added, removed, changed, equal int
	problem                        string
	selected                       int
	list                           ui.ListState
}

func (a *App) openComparison(tab *Tab) {
	if tab == nil || tab.Query == nil || tab.Query.running || tab.Query.resultIdx < 0 {
		return
	}
	d := &comparison{}
	for _, other := range a.tabs {
		q := other.Query
		if q == nil || q.running || q.exec == nil {
			continue
		}
		for i, idx := range q.exec.Rowsets() {
			s := comparisonSource{
				label:    a.tabDescription(other) + " · " + a.Tf("result_set", i+1),
				data:     q.exportSnapshot(idx),
				filtered: q.gridFor == &q.exec.Results[idx] && strings.TrimSpace(q.resultFilter) != "",
			}
			if other == tab && idx == q.resultIdx {
				d.left = s
			} else {
				d.targets = append(d.targets, s)
			}
		}
	}
	if len(d.left.data.Columns) == 0 {
		return
	}
	if len(d.targets) == 0 {
		a.notify(a.T("compare_need_two"))
		return
	}
	d.refresh()
	a.comparison = d
}

func (d *comparison) refresh() {
	d.added, d.removed, d.changed, d.equal, d.selected = 0, 0, 0, 0, 0
	d.changes = nil
	d.problem = d.compare()
	d.showCategory(0)
}

func (d *comparison) showCategory(category int) {
	d.selected, d.category, d.list = 0, category, ui.ListState{}
	d.visible = d.changes
	if category == 0 {
		return
	}
	d.visible = nil
	for _, ch := range d.changes {
		if ch.status() == changeLabels[category] {
			d.visible = append(d.visible, ch)
		}
	}
}

var changeLabels = []string{"history_all", "compare_added", "compare_removed", "compare_changed"}

func (d *comparison) compare() string {
	l, r := d.left.data, d.targets[d.target].data
	if len(l.Columns) != len(r.Columns) {
		return "compare_schema"
	}
	rightCols := make(map[string]int, len(r.Columns))
	for i, col := range r.Columns {
		rightCols[col] = i
	}
	d.columns = make([]int, len(l.Columns))
	for i, col := range l.Columns {
		j, ok := rightCols[col]
		if !ok {
			return "compare_schema"
		}
		delete(rightCols, col)
		d.columns[i] = j
	}
	var index map[comparisonValue]int
	var seen map[comparisonValue]bool
	if d.key >= 0 {
		index = make(map[comparisonValue]int, len(r.Rows))
		seen = make(map[comparisonValue]bool, len(l.Rows))
		for i, row := range r.Rows {
			k := comparableCell(row[d.columns[d.key]])
			if _, found := index[k]; found || k.null {
				return "compare_bad_key"
			}
			index[k] = i
		}
	}
	matched := make([]bool, len(r.Rows))
	for i, row := range l.Rows {
		j := i
		if d.key >= 0 {
			k := comparableCell(row[d.key])
			if k.null || seen[k] {
				return "compare_bad_key"
			}
			seen[k] = true
			var found bool
			if j, found = index[k]; !found {
				j = -1
			}
		}
		if j < 0 || j >= len(r.Rows) {
			d.removed++
			d.changes = append(d.changes, rowChange{i, -1})
			continue
		}
		matched[j] = true
		same := true
		for col, other := range d.columns {
			if comparableCell(row[col]) != comparableCell(r.Rows[j][other]) {
				same = false
				break
			}
		}
		if same {
			d.equal++
		} else {
			d.changed++
			d.changes = append(d.changes, rowChange{i, j})
		}
	}
	for j, ok := range matched {
		if !ok {
			d.added++
			d.changes = append(d.changes, rowChange{-1, j})
		}
	}
	return ""
}

func (d *comparison) keyLabel(ch rowChange) string {
	if d.key < 0 {
		return "#" + strconv.Itoa(max(ch.left, ch.right)+1)
	}
	if ch.left >= 0 {
		return fullCell(d.left.data.Rows[ch.left][d.key])
	}
	return fullCell(d.targets[d.target].data.Rows[ch.right][d.columns[d.key]])
}

func (ch rowChange) status() string {
	if ch.left < 0 {
		return "compare_added"
	}
	if ch.right < 0 {
		return "compare_removed"
	}
	return "compare_changed"
}

// Escape text in the report so empty strings, line breaks, NULL and missing
// cells remain distinguishable after copying into a spreadsheet.
func diffText(v database.Value) string {
	if v.Null || v.Binary {
		return fullCell(v)
	}
	return strconv.Quote(v.Text)
}

func (d *comparison) fields(ch rowChange, emit func(string, string, string)) {
	for i, j := range d.columns {
		var left, right database.Value
		if ch.left >= 0 {
			left = d.left.data.Rows[ch.left][i]
		}
		if ch.right >= 0 {
			right = d.targets[d.target].data.Rows[ch.right][j]
		}
		if ch.left >= 0 && ch.right >= 0 && comparableCell(left) == comparableCell(right) {
			continue
		}
		before, after := "—", "—"
		if ch.left >= 0 {
			before = diffText(left)
		}
		if ch.right >= 0 {
			after = diffText(right)
		}
		emit(d.left.data.Columns[i], before, after)
	}
}

func (d *comparison) report() string {
	var out strings.Builder
	out.WriteString("change\tkey\tcolumn\tleft\tright")
	for _, ch := range d.visible {
		prefix := strings.TrimPrefix(ch.status(), "compare_") + "\t" + strconv.Quote(d.keyLabel(ch))
		d.fields(ch, func(col, l, r string) { fmt.Fprintf(&out, "\n%s\t%s\t%s\t%s", prefix, sanitizeTSVCell(col), l, r) })
	}
	return out.String()
}

func (a *App) compareDialog(c *ui.Context) {
	d, t, open := a.comparison, c.Theme(), true
	w, h := c.Size()
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(min(850, w-90)).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icCompare).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("compare_results")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				ui.Text(c, a.T("compare_key")).FontSize(12).TextColor(t.TextMuted)
				keys := []string{a.T("compare_position")}
				for i, name := range d.left.data.Columns {
					keys = append(keys, fmt.Sprintf("%d · %s", i+1, name))
				}
				key := keys[d.key+1]
				if ui.Select(c, &key, keys).Label(a.T("compare_key")).Width(190).Changed() {
					d.key = slices.Index(keys, key) - 1
					d.refresh()
				}
			})
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, d.left.label).Grow(1).Basis(0).FontSize(13).FontWeight(550).SingleLine().Tooltip(d.left.label)
				ui.Text(c, "→").TextColor(t.TextMuted)
				ui.MenuButton(c, d.targets[d.target].label, func(m *ui.Menu) {
					for i, s := range d.targets {
						if m.Item(s.label).Checked(i == d.target).Chosen() {
							d.target = i
							d.refresh()
						}
					}
				}).Grow(1).Basis(0).Label(a.T("compare_target"))
			})
			r := d.targets[d.target]
			note := ui.Text(c, a.Tf("compare_scope", len(d.left.data.Rows), len(r.data.Rows))).FontSize(12).TextColor(t.TextMuted)
			if d.left.filtered || r.filtered || d.left.data.Truncated || r.data.Truncated {
				note.TextColor(t.Warning)
				ui.Text(c, a.T("compare_partial")).TextColor(t.Warning).FontSize(12)
			}
			if d.problem != "" {
				ui.Text(c, a.T(d.problem)).TextColor(t.Danger)
			} else {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					category := d.category
					labels := make([]string, len(changeLabels))
					for i, k := range changeLabels {
						labels[i] = a.T(k)
					}
					ui.Segmented(c, &category, labels...)
					if category != d.category {
						d.showCategory(category)
					}
					ui.Spacer(c)
					ui.Text(c, a.Tf("compare_counts", d.added, d.removed, d.changed, d.equal)).FontWeight(550).FontSize(12)
				})
				if len(d.visible) > 0 {
					height := min(310, h/2, max(168, float32(len(d.visible))*29))
					ui.Row(c).Height(height).AlignItems(ui.Start).Gap(10).Children(func() {
						d.list.Selected = &d.selected
						d.list.RowHeight = 32
						ui.List(c, &d.list, len(d.visible), func(i int) {
							ch := d.visible[i]
							color := t.Accent
							if ch.left < 0 {
								color = t.Success
							} else if ch.right < 0 {
								color = t.Danger
							}
							ui.Row(c).Padding(5, 8).Gap(8).Children(func() {
								status := ui.Text(c, a.T(ch.status())).FontSize(12).Width(72)
								if i != d.selected {
									status.TextColor(color)
								}
								ui.Text(c, d.keyLabel(ch)).FontSize(12).SingleLine()
							})
						}).Width(205).Height(height).Border(1, t.Border).Radius(6)
						ui.Scroll(c).Grow(1).Basis(0).Height(height).Gap(8).Children(func() {
							if d.selected < 0 || d.selected >= len(d.visible) {
								return
							}
							d.fields(d.visible[d.selected], func(col, l, r string) {
								ui.Column(c).Padding(10).Gap(5).Background(t.Surface).Radius(6).Children(func() {
									ui.Text(c, col).FontSize(12).FontWeight(600)
									ui.Text(c, "− "+l).Font("monospace").TextColor(t.Danger).Selectable()
									ui.Text(c, "+ "+r).Font("monospace").TextColor(t.Success).Selectable()
								})
							})
						})
					})
				}
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("compare_copy")).Disabled(d.problem != "" || len(d.visible) == 0).Clicked() {
					c.WriteClipboard(d.report())
					a.notify(a.T("result_copied"))
				}
				if ui.PrimaryButton(c, a.T("done")).Clicked() {
					a.comparison = nil
				}
			})
		})
	})
	if !open {
		a.comparison = nil
	}
}
