package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func (tt *TableTab) orderBy(sess *database.Session, meta *database.Table) string {
	if tt.sortCol == "" {
		return sess.OrderByPrimaryKey(meta.PrimaryKey)
	}
	dir := " ASC"
	if tt.sortDesc {
		dir = " DESC"
	}
	order := sess.Kind().QuoteIdent(tt.sortCol) + dir
	for _, pk := range meta.PrimaryKey {
		if pk != tt.sortCol {
			order += ", " + sess.Kind().QuoteIdent(pk) + " ASC"
		}
	}
	return order
}

type filterDialog struct {
	tabID   string
	columns []string
	filter  database.Filter
	err     string
}

func (a *App) openVisualFilter(tab *Tab, initial *database.Condition) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil || len(meta.Columns) == 0 {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &filterDialog{tabID: tab.ID, filter: tab.Table.visual}
	for _, col := range meta.Columns {
		d.columns = append(d.columns, col.Name)
	}
	d.filter.Conditions = slices.Clone(d.filter.Conditions)
	if initial != nil {
		d.filter.Conditions = append(d.filter.Conditions, *initial)
	} else if len(d.filter.Conditions) == 0 {
		d.add()
	}
	a.filterDialog = d
}

func (d *filterDialog) add() {
	d.filter.Conditions = append(d.filter.Conditions, database.Condition{Column: d.columns[0], Operator: "="})
}

func (a *App) applyVisualFilter(d *filterDialog) {
	tab := a.findTab(d.tabID)
	if tab == nil || tab.Table == nil {
		a.filterDialog = nil
		return
	}
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil {
		d.err = a.T("connection_not_ready")
		return
	}
	if _, _, err := d.filter.Predicate(conn.sess.Kind(), meta, tab.Table.appliedFilter); err != nil {
		d.err = err.Error()
		return
	}
	a.filterDialog = nil
	tab.Table.visual = d.filter
	tab.Table.subview = 0
	a.reloadTable(tab, true)
}

func (a *App) visualFilterDialog(c *ui.Context) {
	d, t, open := a.filterDialog, c.Theme(), true
	tab := a.findTab(d.tabID)
	if tab == nil {
		a.filterDialog = nil
		return
	}
	w, _ := c.Size()
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(min(650, w-90)).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icFilter).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("visual_filter")+" · "+tab.Title).FontSize(16).FontWeight(650).SingleLine()
				ui.Spacer(c)
				idx := 0
				if d.filter.Any {
					idx = 1
				}
				ui.Segmented(c, &idx, a.T("match_all"), a.T("match_any"))
				d.filter.Any = idx == 1
			})
			if raw := tab.Table.appliedFilter; raw != "" {
				ui.Text(c, "WHERE ("+raw+") AND …").Font("monospace").TextColor(t.TextMuted).SingleLine().Tooltip(raw)
			}
			remove := -1
			for i := range d.filter.Conditions {
				r := &d.filter.Conditions[i]
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Select(c, &r.Column, d.columns).Width(180).Label(a.T("filter_column"))
					ui.Select(c, &r.Operator, []string{"=", "<>", "<", "<=", ">", ">=", "LIKE", "NOT LIKE", "IS NULL", "IS NOT NULL"}).Width(138).Label(a.T("filter_operator"))
					ui.TextInput(c, &r.Value).Placeholder(a.T("filter_value")).Label(a.T("filter_value")).Grow(1).Basis(0).Disabled(r.Operator == "IS NULL" || r.Operator == "IS NOT NULL")
					a.iconButton(c, icX, a.T("remove_rule"), func() { remove = i })
				})
			}
			if remove >= 0 {
				d.filter.Conditions = slices.Delete(d.filter.Conditions, remove, remove+1)
			}
			ui.Text(c, a.T("filter_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if d.err != "" {
				ui.Text(c, d.err).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.toolbarButton(c, icPlus, a.T("add_rule"), false, d.add)
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Clicked() {
					a.filterDialog = nil
				}
				if ui.PrimaryButton(c, a.T("apply_rules")).Clicked() {
					a.applyVisualFilter(d)
				}
			})
		})
	})
	if !open {
		a.filterDialog = nil
	}
}
