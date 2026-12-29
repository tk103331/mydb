// MyDB is a native database client for SQLite, MySQL, MariaDB, PostgreSQL,
// ClickHouse, Redshift, YugabyteDB, OceanBase, SingleStore, MongoDB and Redis,
// built with MyGo's ui package. It runs as a single Go binary with no cgo.
package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	"mydb/internal/app"
	"mydb/internal/cli"
	"mydb/internal/store"
)

// version is the app version, matching mygo.json. Release builds may
// override it with -ldflags "-X main.version=...".
var version = "0.7.1"

//go:embed mygo.json
var configJSON []byte

//go:embed resources/icon.png
var appIcon []byte

// updateRepo returns updates.github from mygo.json so read-only update checks
// in builds without the signed updater know which releases to query.
func updateRepo() string {
	var cfg struct {
		Updates struct {
			Github string `json:"github"`
		} `json:"updates"`
	}
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return ""
	}
	return cfg.Updates.Github
}

func main() {
	dir := store.DefaultDir()
	secrets := store.KeychainSecrets{
		Fallback: store.NewFileSecrets(filepath.Join(dir, "secrets.json")),
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-psn_") {
		os.Exit(cli.Run(os.Args[1:], cli.Options{Dir: dir, Secrets: secrets, Version: version}))
	}
	a, err := app.New(app.Options{Dir: dir, Secrets: secrets, Version: version, UpdateRepo: updateRepo(), Icon: appIcon, RuntimeOS: runtime.GOOS})
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.SetName("MyDB")
	mygo.App.SetVersion(version)
	mygo.App.SetMenu(a.InitialMenu())
	mygo.App.WhenReady(func() {
		if pref := a.LocalePref(); pref != "" {
			mygo.App.SetLocale(pref)
		}
		a.OpenWindow()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
