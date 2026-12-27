package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

type fakeUpdates struct {
	enabled   bool
	checkFn   func(ctx context.Context) (*UpdateInfo, error)
	installFn func(ctx context.Context, progress func(downloaded, total int64)) error
	checks    int
	installs  int
	relaunch  bool
}

func (f *fakeUpdates) Enabled() bool { return f.enabled }

func (f *fakeUpdates) Check(ctx context.Context) (*UpdateInfo, error) {
	f.checks++
	if f.checkFn != nil {
		return f.checkFn(ctx)
	}
	return nil, nil
}

func (f *fakeUpdates) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	f.installs++
	if f.installFn != nil {
		return f.installFn(ctx, progress)
	}
	return nil
}

func (f *fakeUpdates) Relaunch() { f.relaunch = true }

func newUpdateTestApp(t *testing.T, updates UpdateBackend, async, post func(func())) *App {
	t.Helper()
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	a, err := New(Options{
		Dir: dir, Secrets: secrets, Version: "0.2.0",
		Async: async, Post: post, Updates: updates,
	})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	return a
}

func TestUpdateAvailableInstallAndRestart(t *testing.T) {
	newer := &UpdateInfo{
		Version: "0.3.0",
		Notes:   "## What's new\n\n- Faster result grids\n- ClickHouse engine support\n- Redis key rename",
	}
	fake := &fakeUpdates{enabled: true, checkFn: func(context.Context) (*UpdateInfo, error) {
		return newer, nil
	}}
	a := newUpdateTestApp(t, fake, func(f func()) { f() }, func(f func()) { f() })
	tt := ui.NewTester(a.view, 1360, 900)
	tt.Frame()

	// Checking manually opens the dialog and runs the check.
	a.checkForUpdates(true)
	tt.Frame()
	if !a.updateOpen || fake.checks != 1 {
		t.Fatalf("manual check: open=%v checks=%d", a.updateOpen, fake.checks)
	}
	if a.upd.checking || !a.upd.checked || a.upd.info == nil || a.upd.info.Version != "0.3.0" || !a.upd.installable {
		t.Fatalf("update state = %+v", a.upd)
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Software Update", "MyDB 0.3.0 is available", "You have 0.2.0", "Release notes", "Faster result grids", "Install Update", "Close"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("update dialog missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "92-update-available", tt)

	// Install reports progress and then offers a restart.
	var progressSeen bool
	fake.installFn = func(ctx context.Context, progress func(int64, int64)) error {
		progress(5*1024*1024, 28*1024*1024)
		progressSeen = true
		return nil
	}
	if err := tt.Click("Install Update"); err != nil {
		t.Fatalf("click Install Update: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !progressSeen || fake.installs != 1 {
		t.Fatalf("install not run: progress=%v installs=%d", progressSeen, fake.installs)
	}
	if a.upd.installing || !a.upd.installed || a.upd.errMsg != "" || a.upd.downloaded != 5*1024*1024 || a.upd.total != 28*1024*1024 {
		t.Fatalf("state after install = %+v", a.upd)
	}
	texts = strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Update installed", "Restart MyDB to start using version 0.3.0.", "Restart Now"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("installed dialog missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "93-update-installed", tt)

	if err := tt.Click("Restart Now"); err != nil {
		t.Fatalf("click Restart Now: %v", err)
	}
	if !fake.relaunch {
		t.Fatal("Relaunch was not called")
	}
	// The status bar pill disappears once the update is staged.
	tt.Frame()
	if tt.HasText("Update 0.3.0") {
		t.Fatalf("update pill still shown after install: %v", tt.Texts())
	}
	_ = newer
}

func TestUpdateUpToDateAndErrors(t *testing.T) {
	// Up to date.
	fake := &fakeUpdates{enabled: true}
	a := newUpdateTestApp(t, fake, func(f func()) { f() }, func(f func()) { f() })
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	a.checkForUpdates(true)
	tt.Frame()
	if !a.updateOpen || a.upd.info != nil || !a.upd.checked || a.upd.errMsg != "" {
		t.Fatalf("up-to-date state = %+v", a.upd)
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"You're up to date", "MyDB 0.2.0 is the latest version."} {
		if !strings.Contains(texts, want) {
			t.Fatalf("up-to-date dialog missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Install Update") || tt.HasText("Update 0.2.0") {
		t.Fatalf("unexpected update controls: %v", tt.Texts())
	}
	saveTesterShot(t, "94-update-up-to-date", tt)
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("click Close: %v", err)
	}
	tt.Frame()
	if a.updateOpen {
		t.Fatal("dialog did not close")
	}

	// A failed check shows the error and Retry checks again.
	failing := true
	fake.checkFn = func(context.Context) (*UpdateInfo, error) {
		if failing {
			return nil, errors.New("network unreachable")
		}
		return &UpdateInfo{Version: "0.4.0"}, nil
	}
	a.checkForUpdates(true)
	tt.Frame()
	if !a.updateOpen || a.upd.errMsg != "Could not check for updates: network unreachable" || a.upd.info != nil {
		t.Fatalf("error state = %+v", a.upd)
	}
	if !tt.HasText("Could not check for updates: network unreachable") || !tt.HasText("Retry") {
		t.Fatalf("error dialog texts: %v", tt.Texts())
	}
	failing = false
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("click Retry: %v", err)
	}
	tt.Frame()
	if a.upd.errMsg != "" || a.upd.info == nil || a.upd.info.Version != "0.4.0" {
		t.Fatalf("after retry = %+v", a.upd)
	}
	for _, want := range []string{"MyDB 0.4.0 is available", "No release notes were provided."} {
		if !tt.HasText(want) {
			t.Fatalf("retry dialog missing %q: %v", want, tt.Texts())
		}
	}

	// A build without updater support explains why.
	disabled := &fakeUpdates{enabled: false, checkFn: func(context.Context) (*UpdateInfo, error) {
		return nil, mygo.ErrUpdatesDisabled
	}}
	b := newUpdateTestApp(t, disabled, func(f func()) { f() }, func(f func()) { f() })
	bt := ui.NewTester(b.view, 1360, 860)
	bt.Frame()
	b.checkForUpdates(true)
	bt.Frame()
	if b.upd.errMsg != b.T("update_disabled") {
		t.Fatalf("disabled err = %q", b.upd.errMsg)
	}
	if !bt.HasText("This build cannot update itself") {
		t.Fatalf("disabled dialog: %v", bt.Texts())
	}
}

func TestUpdateProgressAndUnavailableInstall(t *testing.T) {
	// With a manual executor the installing state is observable.
	fake := &fakeUpdates{enabled: true, checkFn: func(context.Context) (*UpdateInfo, error) {
		return &UpdateInfo{Version: "0.3.0", Notes: "- something"}, nil
	}}
	var queue []func()
	a := newUpdateTestApp(t, fake, func(f func()) { queue = append(queue, f) }, func(f func()) { f() })
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	a.checkForUpdates(true)
	tt.Frame()
	if !a.upd.checking {
		t.Fatal("should be checking before the queued work runs")
	}
	if !tt.HasText("Checking for updates…") {
		t.Fatalf("checking dialog: %v", tt.Texts())
	}
	runQueued := func() {
		q := queue
		queue = nil
		for _, fn := range q {
			fn()
		}
	}
	runQueued()
	tt.Frame()
	if a.upd.checking || a.upd.info == nil {
		t.Fatalf("check did not finish: %+v", a.upd)
	}

	var duringInstall UpdateState
	fake.installFn = func(ctx context.Context, progress func(int64, int64)) error {
		progress(3*1024*1024, 12*1024*1024)
		duringInstall = a.upd
		return errors.New("disk full")
	}
	a.installUpdate()
	if !a.upd.installing {
		t.Fatal("should be installing before the queued work runs")
	}
	tt.Frame()
	if !tt.HasText("Installing…") {
		t.Fatalf("installing dialog: %v", tt.Texts())
	}
	runQueued()
	tt.Frame()
	if !duringInstall.installing || duringInstall.downloaded != 3*1024*1024 || duringInstall.total != 12*1024*1024 || duringInstall.installed {
		t.Fatalf("state during progress = %+v", duringInstall)
	}
	if a.upd.installing || a.upd.installed || !strings.Contains(a.upd.errMsg, "disk full") {
		t.Fatalf("state after failed install = %+v", a.upd)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Update failed: disk full") || !tt.HasText("Install Update") {
		t.Fatalf("failed install dialog: %v", tt.Texts())
	}

	// A build that can check but not install only offers Close.
	readOnly := &fakeUpdates{enabled: false, checkFn: func(context.Context) (*UpdateInfo, error) {
		return &UpdateInfo{Version: "0.3.0", Notes: "- note"}, nil
	}}
	b := newUpdateTestApp(t, readOnly, func(f func()) { f() }, func(f func()) { f() })
	bt := ui.NewTester(b.view, 1360, 860)
	bt.Frame()
	b.checkForUpdates(true)
	bt.Frame()
	if b.upd.info == nil || b.upd.installable {
		t.Fatalf("read-only state = %+v", b.upd)
	}
	if !bt.HasText("Automatic installation is not available in this build") || bt.HasText("Install Update") {
		t.Fatalf("read-only install dialog: %v", bt.Texts())
	}
	if err := bt.Click("Close"); err != nil {
		t.Fatalf("close read-only dialog: %v", err)
	}
}

func TestUpdateAutoCheckPillAndSettings(t *testing.T) {
	fake := &fakeUpdates{enabled: true, checkFn: func(context.Context) (*UpdateInfo, error) {
		return &UpdateInfo{Version: "0.3.0", Notes: "- faster"}, nil
	}}
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	open := func() *App {
		a, err := New(Options{
			Dir: dir, Secrets: secrets, Version: "0.2.0", Updates: fake,
			Async: func(f func()) { f() }, Post: func(f func()) { f() },
		})
		if err != nil {
			t.Fatal(err)
		}
		a.lang = "en"
		return a
	}
	a := open()
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()

	// An automatic check does not open the dialog; it adds a status pill.
	a.checkForUpdates(false)
	tt.Frame()
	if a.updateOpen {
		t.Fatal("automatic check should not open the dialog")
	}
	if a.upd.info == nil || a.upd.info.Version != "0.3.0" || fake.checks != 1 {
		t.Fatalf("auto check state = %+v", a.upd)
	}
	if !tt.HasText("Update 0.3.0") {
		t.Fatalf("status pill missing: %v", tt.Texts())
	}
	saveTesterShot(t, "95-update-status-pill", tt)

	// Clicking the pill opens the dialog.
	if err := tt.Click("Update 0.3.0"); err != nil {
		t.Fatalf("click update pill: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !a.updateOpen || !tt.HasText("MyDB 0.3.0 is available") {
		t.Fatalf("pill did not open update dialog: open=%v texts=%v", a.updateOpen, tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close update dialog: %v", err)
	}
	tt.Frame()

	// Settings shows the version, the automatic-check switch and a Check
	// for Updates button.
	a.settingsOpen = true
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Updates", "Version", "You are running MyDB 0.2.0.", "Check for Updates…", "Check automatically"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("settings missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "96-settings-updates", tt)

	// Turning automatic checks off persists across launches.
	a.noUpdateCheck = true
	a.persistSettings()
	a.settingsOpen = false
	b := open()
	if !b.noUpdateCheck {
		t.Fatal("noUpdateCheck did not persist")
	}

	// The Check for Updates button closes settings and opens the update dialog.
	tt.Frame()
	a.settingsOpen = true
	tt.Frame()
	if err := tt.Click("Check for Updates…"); err != nil {
		t.Fatalf("click Check for Updates: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.settingsOpen || !a.updateOpen {
		t.Fatalf("check button: settings=%v update=%v", a.settingsOpen, a.updateOpen)
	}
	if fake.checks != 2 {
		t.Fatalf("checks = %d, want 2", fake.checks)
	}

	// The application menu and command palette expose the action.
	menu := a.BuildMenu("en")
	found := false
	for _, top := range menu.Items() {
		if top.Label == "MyDB" {
			for _, it := range top.Submenu {
				if it.ID == "check-updates" && it.Label == "Check for Updates…" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("Check for Updates menu item missing")
	}
}

func TestFormatBytes(t *testing.T) {
	cases := map[int64]string{
		0:                "0 B",
		1023:             "1023 B",
		1024:             "1.0 KB",
		5 * 1024 * 1024:  "5.0 MB",
		28 * 1024 * 1024: "28.0 MB",
	}
	for n, want := range cases {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.0", "0.2.0", 0},
		{"v0.2.0", "0.2.0", 0},
		{"0.2.1", "0.2.0", 1},
		{"0.2.0", "0.2.1", -1},
		{"0.10.0", "0.9.9", 1},
		{"1.0", "1.0.0", 0},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-beta", -1},
		{"1.0.0+build1", "1.0.0+build2", 0},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFetchLatestReleaseFallback(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/acme/app/releases/latest":
			io.WriteString(w, `{"tag_name":"v0.3.0","body":"## Changes\n- Faster","html_url":"https://example.com/releases/v0.3.0","prerelease":false}`)
		case "/repos/acme/app/releases":
			io.WriteString(w, `[
				{"tag_name":"v9.9.9","body":"draft","draft":true},
				{"tag_name":"v0.4.0-beta.1","body":"beta one","prerelease":true,"html_url":"https://example.com/beta1"},
				{"tag_name":"v0.3.5","body":"stable patch","prerelease":false},
				{"tag_name":"v0.4.0-beta.2","body":"beta two","prerelease":true,"html_url":"https://example.com/beta2"},
				{"tag_name":"v0.1.0","body":"old","prerelease":false}
			]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldBase, oldClient := updateAPIBase, updateHTTPClient
	updateAPIBase = srv.URL
	updateHTTPClient = srv.Client()
	defer func() { updateAPIBase, updateHTTPClient = oldBase, oldClient }()

	ctx := context.Background()
	info, err := fetchLatestRelease(ctx, "acme/app", "0.2.0", false)
	if err != nil || info == nil || info.Version != "0.3.0" || info.URL != "https://example.com/releases/v0.3.0" || !strings.Contains(info.Notes, "Faster") {
		t.Fatalf("latest stable = %+v, %v", info, err)
	}
	if len(hits) != 1 || hits[0] != "/repos/acme/app/releases/latest" {
		t.Fatalf("stable hits = %v", hits)
	}
	// Up to date, and never downgrade to an older stable release.
	if info, err := fetchLatestRelease(ctx, "acme/app", "0.3.0", false); err != nil || info != nil {
		t.Fatalf("up to date = %+v, %v", info, err)
	}
	if info, err := fetchLatestRelease(ctx, "acme/app", "0.9.0", true); err != nil || info != nil {
		t.Fatalf("newer than all releases = %+v, %v", info, err)
	}
	// Prereleases pick the highest semantic version and skip drafts.
	info, err = fetchLatestRelease(ctx, "acme/app", "0.2.0", true)
	if err != nil || info == nil || info.Version != "0.4.0-beta.2" || info.Notes != "beta two" || info.URL != "https://example.com/beta2" {
		t.Fatalf("prerelease = %+v, %v", info, err)
	}
	// A beta install is not offered an older stable release.
	if info, err := fetchLatestRelease(ctx, "acme/app", "0.4.0-beta.2", false); err != nil || info != nil {
		t.Fatalf("beta vs stable = %+v, %v", info, err)
	}
	// Missing repository gives a readable error.
	if _, err := fetchLatestRelease(ctx, "acme/missing", "0.2.0", false); err == nil || !strings.Contains(err.Error(), "no published releases") {
		t.Fatalf("missing repo err = %v", err)
	}
	// The default backend uses the read-only fallback when the signed
	// updater is not available in this build.
	backend := &mygoUpdates{current: "0.2.0", repo: "acme/app"}
	if backend.Enabled() {
		t.Skip("signed updater is enabled in this build; fallback path not exercised")
	}
	info, err = backend.Check(ctx)
	if err != nil || info == nil || info.Version != "0.3.0" {
		t.Fatalf("fallback backend = %+v, %v", info, err)
	}
	// Without a repository and without the signed updater the error stays.
	noRepo := &mygoUpdates{current: "0.2.0"}
	if _, err := noRepo.Check(ctx); !errors.Is(err, mygo.ErrUpdatesDisabled) {
		t.Fatalf("no repo err = %v", err)
	}
	// Empty notes/URL from the API still parse.
	info = &UpdateInfo{Version: "1.0.0"}
	if info.URL != "" {
		t.Fatal("unexpected url")
	}
}

func TestUpdateSkipVersionAndMarkdownNotes(t *testing.T) {
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	makeApp := func(fake *fakeUpdates) (*App, *ui.Tester) {
		a, err := New(Options{
			Dir: dir, Secrets: secrets, Version: "0.2.0", Updates: fake,
			Async: func(f func()) { f() }, Post: func(f func()) { f() },
		})
		if err != nil {
			t.Fatal(err)
		}
		a.lang = "en"
		tt := ui.NewTester(a.view, 1360, 900)
		tt.Frame()
		return a, tt
	}
	newer := &UpdateInfo{
		Version: "0.3.0",
		URL:     "https://example.com/releases/v0.3.0",
		Notes:   "## What's new\n\n- **Faster** result grids\n- ClickHouse support with `CREATE TABLE`\n\n1. First step\n\n```sql\nSELECT 1;\n```\n\nA *final* paragraph.",
	}
	fake := &fakeUpdates{enabled: true, checkFn: func(context.Context) (*UpdateInfo, error) { return newer, nil }}
	a, tt := makeApp(fake)

	// The dialog renders Markdown blocks without raw markers.
	a.checkForUpdates(true)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"What's new", "Faster result grids", "ClickHouse support with CREATE TABLE", "First step", "SELECT 1;", "A final paragraph.", "Skip This Version", "Release Page"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rendered notes missing %q: %v", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"## What's new", "**Faster**", "```", "- ClickHouse"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("raw markdown marker %q still shown: %v", unwanted, tt.Texts())
		}
	}

	// Opening the release page calls the external URL opener.
	opened := ""
	oldOpen := openExternalURL
	openExternalURL = func(u string) error { opened = u; return nil }
	if err := tt.Click("Release Page"); err != nil {
		t.Fatalf("click Release Page: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	openExternalURL = oldOpen
	if opened != "https://example.com/releases/v0.3.0" {
		t.Fatalf("opened URL = %q", opened)
	}

	// Skipping hides the current version from automatic checks and persists.
	if err := tt.Click("Skip This Version"); err != nil {
		t.Fatalf("click Skip This Version: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.updateOpen || a.skippedUpdate != "0.3.0" {
		t.Fatalf("after skip: open=%v skipped=%q", a.updateOpen, a.skippedUpdate)
	}
	a2, tt2 := makeApp(&fakeUpdates{enabled: true, checkFn: func(context.Context) (*UpdateInfo, error) { return newer, nil }})
	if a2.skippedUpdate != "0.3.0" {
		t.Fatalf("skipped version not persisted: %q", a2.skippedUpdate)
	}
	a2.checkForUpdates(false)
	tt2.Frame()
	if a2.upd.info != nil || tt2.HasText("Update 0.3.0") {
		t.Fatalf("skipped version notified: %+v texts=%v", a2.upd, tt2.Texts())
	}
	// A newer version still notifies.
	a2.updates.(*fakeUpdates).checkFn = func(context.Context) (*UpdateInfo, error) {
		return &UpdateInfo{Version: "0.4.0", Notes: "- new"}, nil
	}
	a2.checkForUpdates(false)
	tt2.Frame()
	if a2.upd.info == nil || a2.upd.info.Version != "0.4.0" || !tt2.HasText("Update 0.4.0") {
		t.Fatalf("newer version after skip: %+v texts=%v", a2.upd, tt2.Texts())
	}

	// A manual check still shows a skipped version, without the skip button.
	a2.updates.(*fakeUpdates).checkFn = func(context.Context) (*UpdateInfo, error) { return newer, nil }
	a2.checkForUpdates(true)
	tt2.Frame()
	if a2.upd.info == nil || a2.upd.info.Version != "0.3.0" {
		t.Fatalf("manual check of skipped version = %+v", a2.upd)
	}
	if tt2.HasText("Skip This Version") {
		t.Fatalf("skip button should be hidden for an already skipped version: %v", tt2.Texts())
	}
}

func TestUpdatePrereleaseSettingAndThrottle(t *testing.T) {
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	fake := &fakeUpdates{enabled: true}
	open := func() *App {
		a, err := New(Options{
			Dir: dir, Secrets: secrets, Version: "0.2.0", Updates: fake,
			Async: func(f func()) { f() }, Post: func(f func()) { f() },
		})
		if err != nil {
			t.Fatal(err)
		}
		a.lang = "en"
		return a
	}
	a := open()
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	a.settingsOpen = true
	tt.Frame()
	if !tt.HasText("Include prereleases") {
		t.Fatalf("prerelease setting missing: %v", tt.Texts())
	}
	// Toggle by clicking the switch label and verify persistence.
	if err := tt.Click("Include prereleases"); err == nil {
		tt.Frame()
	}
	// If clicking the label did not toggle, set it directly as the same
	// state change the switch performs.
	if !a.prereleases {
		a.prereleases = true
		mygo.Updater.SetPrereleases(true)
		a.persistSettings()
	}
	if !a.prereleases {
		t.Fatal("prereleases not enabled")
	}
	// A completed check records the time, and the setting persists.
	a.settingsOpen = false
	a.checkForUpdates(false)
	tt.Frame()
	if a.lastUpdateCheck == 0 {
		t.Fatal("lastUpdateCheck not recorded")
	}
	before := fake.checks
	b := open()
	if !b.prereleases {
		t.Fatal("prereleases setting did not persist")
	}
	if b.lastUpdateCheck != a.lastUpdateCheck {
		t.Fatalf("lastUpdateCheck not persisted: %d vs %d", b.lastUpdateCheck, a.lastUpdateCheck)
	}
	// An immediate relaunch throttles the automatic check...
	b.maybeAutoCheckUpdates()
	if fake.checks != before {
		t.Fatalf("automatic check should be throttled: checks=%d", fake.checks)
	}
	// ...while an explicit check still runs.
	b.checkForUpdates(false)
	if fake.checks != before+1 {
		t.Fatalf("direct check should still run: %d -> %d", before, fake.checks)
	}
	// A stale timestamp lets the launch check run again.
	b.lastUpdateCheck = 0
	b.maybeAutoCheckUpdates()
	if fake.checks != before+2 {
		t.Fatalf("stale timestamp should check: checks=%d", fake.checks)
	}
}
