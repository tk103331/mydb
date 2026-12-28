package app

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/sqlutil"
)

type queryVariable struct {
	name  string
	kind  string
	value string
}

type variablesDialog struct {
	tabID  string
	action string
	script string
	vars   []queryVariable
	errMsg string
}

func (a *App) prepareVariables(tab *Tab, action, script string) {
	if tab == nil || tab.Query == nil {
		return
	}
	d := sqlutil.Postgres
	if conn := a.conns[tab.Query.connID]; conn != nil {
		d = dialectOf(conn.cfg)
	}
	names := sqlutil.FindPlaceholders(script, d)
	if len(names) == 0 {
		if action == "explain" {
			a.explainScript(tab, script)
		} else {
			a.runScript(tab, script)
		}
		return
	}
	fields := make([]queryVariable, len(names))
	for i, name := range names {
		fields[i] = queryVariable{name: name, kind: "text"}
	}
	a.varsDlg = &variablesDialog{tabID: tab.ID, action: action, script: script, vars: fields}
}

func (a *App) variableKindLabels() ([]string, map[string]string) {
	labels := []string{a.T("var_text"), a.T("var_number"), a.T("var_raw"), a.T("var_null")}
	m := map[string]string{
		labels[0]: "text",
		labels[1]: "number",
		labels[2]: "raw",
		labels[3]: "null",
	}
	return labels, m
}

func quoteVarString(d sqlutil.Dialect, s string) string {
	if d == sqlutil.MySQL {
		s = strings.ReplaceAll(s, `\`, `\\`)
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func (a *App) resolveVariables(conn *Conn, dlg *variablesDialog) (string, error) {
	d := sqlutil.SQLite
	if conn != nil {
		d = dialectOf(conn.cfg)
	}
	vals := make(map[string]string, len(dlg.vars))
	for _, v := range dlg.vars {
		switch v.kind {
		case "text":
			vals[v.name] = quoteVarString(d, v.value)
		case "number":
			s := strings.TrimSpace(v.value)
			f, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || s == "" {
				return "", fmt.Errorf("%s: %s", v.name, a.T("var_bad_number"))
			}
			vals[v.name] = s
		case "raw":
			if strings.TrimSpace(v.value) == "" {
				return "", fmt.Errorf("%s: %s", v.name, a.T("var_empty_raw"))
			}
			vals[v.name] = v.value
		case "null":
			vals[v.name] = "NULL"
		default:
			return "", errors.New("unknown variable type")
		}
	}
	return sqlutil.ReplacePlaceholders(dlg.script, d, func(name string) (string, bool) {
		v, ok := vals[name]
		return v, ok
	}), nil
}

func (a *App) variablesDialogView(c *ui.Context) {
	dlg := a.varsDlg
	if dlg == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(640).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icBraces).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("vars_title")).FontSize(17).FontWeight(650)
				ui.Text(c, a.Tf("vars_count", len(dlg.vars))).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Text(c, a.T("vars_hint")).FontSize(11.5).TextColor(t.TextMuted)
			options, kindMap := a.variableKindLabels()
			ui.Scroll(c).MaxHeight(300).Gap(8).Children(func() {
				for i := range dlg.vars {
					v := &dlg.vars[i]
					ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
						ui.Column(c).Width(160).Shrink(0).Gap(4).Children(func() {
							ui.Text(c, strings.ToUpper(v.name)).Font("monospace").FontSize(11.5).FontWeight(600).TextColor(t.Accent)
							label := options[0]
							for k, kind := range kindMap {
								if kind == v.kind {
									label = k
								}
							}
							sel := ui.Select(c, &label, options).Label(v.name)
							if sel.Changed() {
								if kind, ok := kindMap[label]; ok {
									v.kind = kind
								}
							}
						})
						ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
							ui.Text(c, "{{"+v.name+"}}").Font("monospace").FontSize(11.5).TextColor(t.TextMuted)
							in := ui.TextInput(c, &v.value).Label(v.name)
							if i == 0 {
								in.AutoFocus()
							}
							in.Disabled(v.kind == "null")
						})
					})
				}
			})
			conn := a.conns[a.activeConnForDialog(dlg)]
			if resolved, err := a.resolveVariables(conn, dlg); err == nil {
				a.ddlPreview(c, resolved)
			}
			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Clicked() {
					a.varsDlg = nil
					open = false
				}
				label := a.T("run")
				if dlg.action == "explain" {
					label = a.T("explain")
				}
				if ui.PrimaryButton(c, label).Clicked() {
					a.executeVariables(dlg)
				}
			})
		})
	})
	if !open && a.varsDlg == dlg {
		a.varsDlg = nil
	}
}

func (a *App) activeConnForDialog(d *variablesDialog) string {
	if tab := a.findTab(d.tabID); tab != nil && tab.Query != nil {
		return tab.Query.connID
	}
	return a.selectedConn
}

func (a *App) executeVariables(dlg *variablesDialog) {
	if dlg == nil {
		return
	}
	tab := a.findTab(dlg.tabID)
	if tab == nil || tab.Query == nil {
		a.varsDlg = nil
		return
	}
	conn := a.conns[tab.Query.connID]
	resolved, err := a.resolveVariables(conn, dlg)
	if err != nil {
		dlg.errMsg = err.Error()
		return
	}
	a.varsDlg = nil
	if dlg.action == "explain" {
		a.explainScript(tab, resolved)
	} else {
		a.runScript(tab, resolved)
	}
}
