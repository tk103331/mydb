package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// loadESIndices refreshes the index list of an Elasticsearch connection.
func (a *App) loadESIndices(conn *Conn) {
	if conn == nil || conn.es == nil {
		return
	}
	conn.esSeq++
	seq := conn.esSeq
	sess := conn.es
	id := conn.cfg.ID
	conn.esLoading = true
	conn.esErr = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		indices, err := sess.ListIndices(ctx)
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.es != sess || c.esSeq != seq {
				return
			}
			c.esLoading = false
			c.esLoaded = true
			if err != nil {
				c.esErr = err.Error()
				a.invalidate()
				return
			}
			c.esIndices = indices
			c.esSel = -1
			c.esList = ui.ListState{}
			a.invalidate()
		})
	})
}

// esPane is the sidebar browser of an Elasticsearch connection: an index
// filter and the list of indices with document counts and sizes.
func (a *App) esPane(c *ui.Context, conn *Conn) {
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(0, 10, 0, 6).Children(func() {
		if ui.SearchField(c, &conn.search).Placeholder(a.T("es_filter_indices")).Label(a.T("es_filter_indices")).Changed() {
			conn.esSel = -1
			conn.esList = ui.ListState{}
		}
	})
	if conn.esErr != "" {
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(8).Children(func() {
			r := ui.Row(c).Gap(7).AlignItems(ui.Start)
			r.Children(func() {
				ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
				ui.Text(c, conn.esErr).FontSize(11.5).TextColor(t.Danger).Selectable()
			})
			if ui.Button(c, a.T("retry")).Clicked() {
				a.loadESIndices(conn)
			}
		})
	}
	if !conn.esLoaded || (conn.esLoading && len(conn.esIndices) == 0) {
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, a.T("es_loading")).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Box(c).Grow(1)
		return
	}
	filter := strings.ToLower(strings.TrimSpace(conn.search))
	visible := make([]database.ESIndex, 0, len(conn.esIndices))
	for _, idx := range conn.esIndices {
		if filter == "" || strings.Contains(strings.ToLower(idx.Name), filter) {
			visible = append(visible, idx)
		}
	}
	ui.Row(c).Shrink(0).Padding(0, 12, 0, 6).Gap(6).AlignItems(ui.Center).Children(func() {
		if conn.esLoading {
			ui.Spinner(c).Size(12, 12)
		}
		ui.Text(c, a.Tf("es_indices_count", len(visible))).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
	})
	if len(visible) == 0 {
		msg := a.T("es_no_indices")
		if filter != "" && len(conn.esIndices) > 0 {
			msg = a.T("no_filter_matches")
		}
		ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
		})
		return
	}
	if conn.esSel >= len(visible) {
		conn.esSel = -1
	}
	conn.esList.Key = func(i int) any { return visible[i].Name }
	conn.esList.Selected = &conn.esSel
	conn.esList.Label = func(i int) string { return visible[i].Name }
	conn.esList.SelectionColor = t.Accent.Alpha(0.14)
	conn.esList.SelectionTextColor = t.Text
	list := ui.List(c, &conn.esList, len(visible), func(i int) {
		a.esIndexRow(c, conn, visible[i])
	}).Grow(1).Padding(0, 6, 4, 6).Gap(1)
	if (list.Changed() || list.Submitted()) && conn.esSel >= 0 && conn.esSel < len(visible) {
		a.openESTab(conn.cfg.ID, visible[conn.esSel].Name)
	}
}

func (a *App) esIndexRow(c *ui.Context, conn *Conn, idx database.ESIndex) {
	t := c.Theme()
	row := ui.Row(c).Gap(7).AlignItems(ui.Center).Padding(5, 8)
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.T("open")).Chosen() {
			a.openESTab(conn.cfg.ID, idx.Name)
		}
		if m.Item(a.T("copy_name")).Chosen() {
			c.WriteClipboard(idx.Name)
		}
		if m.Item(a.T("es_drop_index") + "…").Disabled(conn.es == nil || conn.cfg.ReadOnly).Chosen() {
			a.askDeleteESIndex(conn, idx.Name)
		}
		if m.Item(a.T("refresh")).Chosen() {
			a.loadESIndices(conn)
		}
	})
	row.Children(func() {
		color := t.TextMuted
		switch strings.ToLower(idx.Health) {
		case "green":
			color = t.Success
		case "yellow":
			color = t.Warning
		case "red":
			color = t.Danger
		}
		ui.Box(c).Size(7, 7).Radius(4).Background(color).Shrink(0)
		ui.Column(c).Grow(1).Basis(0).Gap(1).Children(func() {
			ui.Text(c, idx.Name).FontSize(12.5).SingleLine().Tooltip(idx.Name)
			meta := make([]string, 0, 2)
			if idx.DocsCount > 0 || idx.Status != "" {
				meta = append(meta, a.Tf("es_index_docs_short", idx.DocsCount))
			}
			if idx.StoreSize != "" {
				meta = append(meta, idx.StoreSize)
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
}
