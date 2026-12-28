package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type UsersDialog struct {
	connID  string
	users   []database.UserAccount
	loading bool
	busy    bool
	errMsg  string

	creating bool
	newName  string
	newHost  string
	newPass  string

	grant         *grantForm
	grantsUser    *database.UserAccount
	grants        []string
	grantsLoading bool
	passwordUser  *database.UserAccount
}

type grantForm struct {
	user      database.UserAccount
	privilege string
	objType   string
	ns        string
	table     string
}

func (a *App) openUsersDialog(conn *Conn) {
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &UsersDialog{connID: conn.cfg.ID, creating: false}
	a.usersDlg = d
	a.loadUsers(d)
}

func (a *App) loadUsers(d *UsersDialog) {
	if d == nil || d.loading || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.sess
	d.loading, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		users, err := sess.ListUsers(ctx)
		a.post(func() {
			if a.usersDlg != d {
				return
			}
			d.loading = false
			if err != nil {
				d.errMsg = err.Error()
			} else {
				d.users = users
			}
			a.invalidate()
		})
	})
}

func (a *App) executeUserAdmin(d *UsersDialog, sql, successKey string, after func()) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.sess
	d.busy, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res := sess.Execute(ctx, sql, 0)
		a.post(func() {
			if a.usersDlg != d {
				return
			}
			d.busy = false
			if res.Err != nil {
				d.errMsg = res.Err.Error()
				a.invalidate()
				return
			}
			a.notify(a.T(successKey))
			if after != nil {
				after()
			}
			d.loading = false
			a.loadUsers(d)
			a.invalidate()
		})
	})
}

func (a *App) usersDialogView(c *ui.Context) {
	d := a.usersDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(820).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icUsers).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("users_title")).FontSize(17).FontWeight(650)
				ui.Text(c, a.Tf("activity_count", len(d.users))).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				if ui.Button(c, a.T("refresh")).Disabled(d.loading || d.busy).Height(28).Padding(3, 10).Clicked() {
					a.loadUsers(d)
				}
				if ui.Button(c, a.T("close")).Height(28).Padding(3, 10).Clicked() {
					a.usersDlg = nil
				}
			})
			conn := a.conns[d.connID]
			if conn == nil {
				return
			}
			kind := databaseKindOf(conn.cfg)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.statusDot(c, conn, 7)
				ui.Text(c, conn.cfg.Name).FontSize(12).FontWeight(550)
				ui.Text(c, kind.Label()).FontSize(11.5).TextColor(t.TextMuted)
				a.safetyBadges(c, conn)
			})
			if d.passwordUser != nil {
				a.userPasswordView(c, d, conn, kind)
				return
			}
			if d.grantsUser != nil {
				a.userGrantsView(c, d)
				return
			}
			if d.grant != nil {
				a.grantFormView(c, d, conn, kind)
				return
			}
			if d.creating {
				a.createUserFormView(c, d, conn, kind)
				return
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			canEdit := !conn.cfg.ReadOnly && conn.sess != nil && kind != database.SQLite
			if ui.Button(c, a.T("users_new")).Disabled(!canEdit || d.busy).Height(28).Padding(3, 10).Clicked() {
				d.creating = true
				d.newName, d.newHost, d.newPass = "", "%", ""
				d.errMsg = ""
			}
			if d.loading && len(d.users) == 0 {
				ui.Row(c).Gap(8).Children(func() {
					ui.Spinner(c).Size(14, 14)
					ui.Text(c, a.T("table_loading")).FontSize(12)
				})
			}
			ui.Scroll(c).Height(400).Gap(5).Children(func() {
				for i := range d.users {
					u := d.users[i]
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 9).Radius(7).Background(t.Surface).Children(func() {
						ui.Icon(c, icUser).Size(14, 14).TextColor(t.TextMuted)
						ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
							name := u.Name
							if u.Host != "" {
								name += "@" + u.Host
							}
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, name).FontSize(12.5).FontWeight(550).SingleLine()
								if u.Superuser {
									ui.Text(c, "SUPER").FontSize(8.5).FontWeight(700).TextColor(t.Warning).Background(t.Warning.Alpha(0.14)).Padding(1, 4).Radius(4)
								}
								if u.Type != "" {
									ui.Text(c, u.Type).FontSize(10).TextColor(t.TextMuted)
								}
							})
							meta := u.Status
							if u.Login != "" && u.Login != u.Name {
								meta += " · login " + u.Login
							}
							if meta != "" {
								ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine()
							}
						})
						user := u
						if ui.Button(c, a.T("users_grants")).Disabled(d.busy).Padding(2, 8).Height(26).FontSize(11.5).Clicked() {
							a.openUserGrants(d, user)
						}
						if kind != database.Oracle {
							if ui.Button(c, a.T("users_permissions")).Disabled(!canEdit || d.busy).Padding(2, 8).Height(26).FontSize(11.5).Clicked() {
								objType := "table"
								if kind == database.Postgres || kind == database.CockroachDB || kind == database.Redshift || kind == database.YugabyteDB || kind == database.TimescaleDB || kind == database.Greenplum || kind == database.SQLServer || kind == database.MySQL || kind == database.MariaDB || kind == database.TiDB || kind == database.OceanBase || kind == database.SingleStore || kind == database.ClickHouse {
									objType = "table"
								}
								d.grant = &grantForm{user: user, privilege: "SELECT", objType: objType, ns: defaultDumpNamespace(conn)}
								d.errMsg = ""
							}
						}
						if kind != database.SQLServer && ui.Button(c, a.T("users_password")).Disabled(!canEdit || d.busy).Padding(2, 8).Height(26).FontSize(11.5).Clicked() {
							d.passwordUser = &user
							d.newPass = ""
							d.errMsg = ""
						}
						if ui.Button(c, a.T("delete")).Disabled(!canEdit || d.busy).Padding(2, 8).Height(26).FontSize(11.5).Clicked() {
							id, name, host := d.connID, user.Name, user.Host
							sql, err := database.DropUserSQL(kind, name, host)
							if err != nil {
								d.errMsg = err.Error()
								return
							}
							a.confirm = &Confirm{Title: a.Tf("users_drop_title", name), Body: a.T("users_drop_body"), Buttons: []string{a.T("cancel"), a.T("delete")}, Destructive: true,
								OnConfirm: func() {
									if a.usersDlg != d || a.conns[id] == nil {
										return
									}
									a.executeUserAdmin(d, sql, "users_dropped", nil)
								}}
						}
					})
				}
			})
			if len(d.users) == 0 && !d.loading && d.errMsg == "" {
				ui.Text(c, a.T("users_empty")).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
	if !open {
		a.usersDlg = nil
	}
}

func (a *App) createUserFormView(c *ui.Context, d *UsersDialog, conn *Conn, kind database.Kind) {
	t := c.Theme()
	ui.Column(c).Gap(10).Children(func() {
		ui.Text(c, a.T("users_new")).FontSize(14).FontWeight(650)
		ui.Row(c).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.T("users_name")).FontSize(12).TextColor(t.TextMuted)
				ui.TextInput(c, &d.newName).Label(a.T("users_name")).AutoFocus()
			})
			if kind == database.MySQL || kind == database.MariaDB || kind == database.TiDB || kind == database.OceanBase || kind == database.SingleStore {
				ui.Column(c).Width(150).Gap(4).Children(func() {
					ui.Text(c, a.T("users_host")).FontSize(12).TextColor(t.TextMuted)
					ui.TextInput(c, &d.newHost).Label(a.T("users_host")).Placeholder("%")
				})
			}
			if kind != database.SQLServer {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("users_password")).FontSize(12).TextColor(t.TextMuted)
					ui.TextInput(c, &d.newPass).Label(a.T("users_password")).Password()
				})
			}
		})
		if kind == database.SQLServer {
			ui.Text(c, a.T("users_sqlserver_hint")).FontSize(11.5).TextColor(t.TextMuted)
		}
		sql, err := database.CreateUserSQL(kind, d.newName, d.newHost, d.newPass)
		if err == nil {
			a.ddlPreview(c, sql)
		} else if strings.TrimSpace(d.newName) != "" {
			ui.Text(c, err.Error()).FontSize(12).TextColor(t.Warning)
		}
		if d.errMsg != "" {
			ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
				d.creating = false
				d.errMsg = ""
			}
			if ui.PrimaryButton(c, a.T("users_create")).Disabled(d.busy || err != nil).Clicked() {
				a.executeUserAdmin(d, sql, "users_created", func() {
					d.creating = false
					d.newName, d.newPass = "", ""
				})
			}
		})
	})
}

func (a *App) grantFormView(c *ui.Context, d *UsersDialog, conn *Conn, kind database.Kind) {
	g := d.grant
	t := c.Theme()
	ui.Column(c).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icUsers).Size(16, 16).TextColor(t.Accent)
			ui.Text(c, a.Tf("users_permissions_for", g.user.Name)).FontSize(14).FontWeight(650)
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.T("users_privilege")).FontSize(12).TextColor(t.TextMuted)
				ui.Select(c, &g.privilege, []string{"SELECT", "INSERT", "UPDATE", "DELETE", "ALL PRIVILEGES", "CREATE", "DROP", "ALTER", "USAGE", "CONNECT"}).Label(a.T("users_privilege"))
			})
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.T("users_object_type")).FontSize(12).TextColor(t.TextMuted)
				types := []string{"table", "schema"}
				switch kind {
				case database.Postgres, database.CockroachDB, database.YugabyteDB, database.TimescaleDB, database.Greenplum:
					types = []string{"table", "schema", "all_tables", "database"}
				case database.Redshift:
					types = []string{"table", "schema", "all_tables"}
				case database.MySQL, database.MariaDB, database.TiDB, database.OceanBase, database.SingleStore, database.ClickHouse, database.SQLServer:
					types = []string{"table", "schema", "database"}
				case database.Oracle:
					types = []string{"table"}
				}
				if !containsString(types, g.objType) {
					g.objType = types[0]
				}
				ui.Select(c, &g.objType, types).Label(a.T("users_object_type"))
			})
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.T("dump_namespace")).FontSize(12).TextColor(t.TextMuted)
				ui.TextInput(c, &g.ns).Label(a.T("dump_namespace"))
			})
			if g.objType == "table" || g.objType == "sequence" {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("users_object_table")).FontSize(12).TextColor(t.TextMuted)
					ui.TextInput(c, &g.table).Label(a.T("users_object_table"))
				})
			} else if kind == database.MySQL || kind == database.MariaDB || kind == database.TiDB || kind == database.OceanBase || kind == database.SingleStore {
				ui.Text(c, "%").FontSize(12).TextColor(t.TextMuted).Padding(8, 4)
			}
		})
		grantSQL, grantErr := database.PrivilegeSQL(kind, "grant", g.privilege, g.objType, g.ns, g.table, g.user.Name, g.user.Host)
		revokeSQL, revokeErr := database.PrivilegeSQL(kind, "revoke", g.privilege, g.objType, g.ns, g.table, g.user.Name, g.user.Host)
		if grantErr == nil {
			a.ddlPreview(c, grantSQL)
		}
		if d.errMsg != "" {
			ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
				d.grant = nil
				d.errMsg = ""
			}
			if ui.Button(c, a.T("users_revoke")).Disabled(d.busy || revokeErr != nil).Clicked() {
				a.confirm = &Confirm{Title: a.T("users_revoke_title"), Body: revokeSQL, Buttons: []string{a.T("cancel"), a.T("users_revoke")}, Destructive: true,
					OnConfirm: func() { a.executeUserAdmin(d, revokeSQL, "users_privilege_updated", nil) }}
			}
			if ui.PrimaryButton(c, a.T("users_grant")).Disabled(d.busy || grantErr != nil).Clicked() {
				a.executeUserAdmin(d, grantSQL, "users_privilege_updated", nil)
			}
		})
		_ = conn
	})
}

func (a *App) openUserGrants(d *UsersDialog, user database.UserAccount) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil {
		return
	}
	d.grantsUser = &user
	d.grants = nil
	d.grantsLoading = true
	d.errMsg = ""
	sess := conn.sess
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		lines, err := sess.UserGrants(ctx, user.Name, user.Host)
		a.post(func() {
			if a.usersDlg != d || d.grantsUser == nil || d.grantsUser.Name != user.Name || d.grantsUser.Host != user.Host {
				return
			}
			d.grantsLoading = false
			if err != nil {
				d.errMsg = err.Error()
			} else {
				d.grants = lines
			}
			a.invalidate()
		})
	})
}

func (a *App) userGrantsView(c *ui.Context, d *UsersDialog) {
	t := c.Theme()
	u := d.grantsUser
	ui.Column(c).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icKey).Size(16, 16).TextColor(t.Accent)
			name := u.Name
			if u.Host != "" {
				name += "@" + u.Host
			}
			ui.Text(c, a.Tf("users_grants_for", name)).FontSize(14).FontWeight(650)
			ui.Spacer(c)
			if ui.Button(c, a.T("back")).Height(28).Padding(3, 10).Clicked() {
				d.grantsUser = nil
				d.grants = nil
				d.errMsg = ""
			}
		})
		if d.grantsLoading {
			ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
		}
		if d.errMsg != "" {
			ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
		}
		ui.Scroll(c).Height(330).Gap(5).Children(func() {
			for _, line := range d.grants {
				ui.Text(c, line).Font("monospace").FontSize(11.5).Selectable().Background(t.Surface).Padding(7, 9).Radius(6)
			}
		})
		if len(d.grants) == 0 && !d.grantsLoading && d.errMsg == "" {
			ui.Text(c, a.T("users_grants_empty")).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *App) userPasswordView(c *ui.Context, d *UsersDialog, conn *Conn, kind database.Kind) {
	t := c.Theme()
	u := d.passwordUser
	ui.Column(c).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icKey).Size(16, 16).TextColor(t.Accent)
			name := u.Name
			if u.Host != "" {
				name += "@" + u.Host
			}
			ui.Text(c, a.Tf("users_password_for", name)).FontSize(14).FontWeight(650)
		})
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, a.T("users_new_password")).FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c, &d.newPass).Label(a.T("users_new_password")).Password().AutoFocus()
		})
		sql, err := database.SetUserPasswordSQL(kind, u.Name, u.Host, d.newPass)
		if err == nil {
			a.ddlPreview(c, sql)
		} else if d.newPass != "" {
			ui.Text(c, err.Error()).FontSize(12).TextColor(t.Warning)
		}
		if d.errMsg != "" {
			ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
				d.passwordUser = nil
				d.newPass = ""
				d.errMsg = ""
			}
			if ui.PrimaryButton(c, a.T("users_password_submit")).Disabled(d.busy || err != nil || d.newPass == "").Clicked() {
				a.executeUserAdmin(d, sql, "users_password_changed", func() {
					d.passwordUser = nil
					d.newPass = ""
				})
			}
		})
	})
	_ = conn
}
