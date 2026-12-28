package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func TestIncomingForeignKeyNavigation(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	incoming := a.incomingForeignKeys(conn, "main", "users")
	if len(incoming) != 1 || incoming[0].table.Name != "orders" || strings.Join(incoming[0].fk.Columns, ",") != "user_id" {
		t.Fatalf("incoming foreign keys = %+v", incoming)
	}
	users := a.openTableTab(a.selectedConn, "main", "users")
	users.Table.subview = 1
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if !tt.HasText("Referenced by") || !tt.HasText("orders") {
		t.Fatalf("structure view missing incoming reference: %v", tt.Texts())
	}
	a.openReferencingRows(conn, incoming[0], "user_id", database.Value{Text: "1"})
	tt.Frame()
	orders := a.activeTableTab()
	if orders == nil || orders.Table.tableName != "orders" || orders.Table.rows == nil || len(orders.Table.rows.Rows) != 2 {
		t.Fatalf("filtered referencing table = %+v", orders)
	}
	for _, row := range orders.Table.rows.Rows {
		if row[1].Text != "1" {
			t.Fatalf("unexpected referencing row: %+v", row)
		}
	}
	if len(orders.Table.visual.Conditions) != 1 || orders.Table.visual.Conditions[0].Column != "user_id" {
		t.Fatalf("filter not applied: %+v", orders.Table.visual)
	}
}
