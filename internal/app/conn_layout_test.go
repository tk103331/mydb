package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

func TestConnectionDialogHostPortShareRow(t *testing.T) {
	a, _ := newTestApp(t, false)
	dlg := a.seedConnDialog(store.Connection{Name: "TiDB", Kind: "tidb", Host: "127.0.0.1", Port: 4000}, "", "")
	dlg.portStr = "4000"
	a.connDlg = dlg
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	hostLabel, okHost := tt.Find(a.T("conn_host"))
	portLabel, okPort := tt.Find(a.T("conn_port"))
	if !okHost || !okPort {
		t.Fatalf("host/port labels missing: host=%v port=%v texts=%v", okHost, okPort, tt.Texts())
	}
	if hostLabel.Y != portLabel.Y {
		t.Fatalf("host and port labels not aligned: host=%+v port=%+v", hostLabel, portLabel)
	}
	if portLabel.X <= hostLabel.X {
		t.Fatalf("port should be to the right of host: host=%+v port=%+v", hostLabel, portLabel)
	}
	saveTesterShot(t, "conn-dialog-host-port-row", tt)
}
