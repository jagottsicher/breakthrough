package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/consigliere"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/github"
)

// TestMain isolates every test in this package from whatever the real
// machine's own state might actually be:
//
//   - $HISTFILE/~/.bash_history: Root loads real bash history at
//     construction (see historyFilePath/loadBashHistory), and no test
//     here should depend on, or be thrown off by, this developer's or CI
//     runner's own command history. Pointed at a path that doesn't exist
//     rather than a real (even if temporary) file: loadBashHistory
//     already treats "doesn't exist" as "start empty", the same as a
//     first run would. Tests that specifically exercise
//     runShellCommand — the only thing that ever writes to this path
//     (see appendBashHistory) — additionally isolate themselves with
//     their own t.TempDir()-scoped HISTFILE (see isolateHistoryFile), so
//     they can't contaminate each other either, regardless of run order.
//   - /etc/breakthrough and ~/.config/breakthrough: Root now also loads
//     on-disk settings and color schemes at construction (see
//     loadInitialSettings in theme.go) — the same class of problem, and
//     the same fix: loadInitialSettings is a package-level var, reset
//     here to a fixed DefaultSettings()/DefaultTheme() (via
//     LoadColorSchemes("", ""), which still always includes "default" —
//     see its own doc comment) rather than anything actually read from
//     disk. Tests that exercise applyColorScheme's own persistence (the
//     one thing that writes anywhere here) isolate themselves further via
//     isolateUserConfigFile.
//   - $XDG_RUNTIME_DIR/$XDG_DATA_HOME: Root now also prunes the trash by
//     age/quota at construction (see pruneTrashAtStartup, wired in
//     NewRoot) — TrashPersistent defaults to true, so without this every
//     one of this package's hundreds of NewRoot calls, not just the
//     trash-specific ones, would create and prune
//     ~/.local/share/breakthrough/trash on whatever real machine runs
//     `go test`. Pointed at a shared (not per-test) fixed path: safe
//     because nothing here ever asserts on this directory's own content
//     — tests that actually do (see newTestRootWithFile) isolate further
//     with their own t.TempDir() for both variables, taking precedence
//     for their own duration the same way isolateHistoryFile does above.
//   - The persisted notification history: Root now also loads (and, on
//     any real trigger, saves back to) it at construction (see
//     internal/notify's own NewWithPersistence, wired in NewRoot via
//     notifyPersistPath) — the same class of problem XDG_DATA_HOME's
//     own entry above describes, but fixed via that swappable var
//     itself rather than $XDG_STATE_HOME (session.StateDir's own
//     variable, shared with the saved tab layout/crash log/activity
//     log — overloading it here too would make an unrelated var's
//     isolation this package's own problem to reason about). Defaults
//     to "" here — no persistence at all, the same "point it somewhere
//     that doesn't exist" shape HISTFILE/userConfigFilePath already
//     use above — so no test here so much as touches a real file
//     unless it specifically opts back in with its own t.TempDir().
//   - The persisted color-label store (internal/filelabels, wired in
//     NewRoot via labelsPersistPath): the exact same class of problem,
//     fixed the exact same way, for the exact same reason
//     notifyPersistPath's own entry just above gives for not reusing
//     $XDG_STATE_HOME directly.
//   - $XDG_STATE_HOME: the saved tab layout, crash log and activity log
//     (see session.StateDir). Every test that quits a Root saves its tabs
//     there, so without this a plain `go test` replaced the developer's
//     own saved tabs with a test's temporary directory. A fresh directory
//     per run, not a fixed path, so no run sees another one's state.
//   - The mail badge's own auto-detected system mailbox
//     (mailDefaultMboxPath, mail.go): defaults to "" here too, the
//     same reasoning as notifyPersistPath just above — a real,
//     populated /var/mail/$USER on the machine running `go test`
//     would otherwise make the badge show up in tests that never
//     asked for it.
func TestMain(m *testing.M) {
	os.Setenv("HISTFILE", filepath.Join(os.TempDir(), "breakthrough-test-history-does-not-exist")) //nolint:errcheck
	os.Setenv("XDG_RUNTIME_DIR", filepath.Join(os.TempDir(), "breakthrough-test-xdg-runtime"))     //nolint:errcheck
	os.Setenv("XDG_DATA_HOME", filepath.Join(os.TempDir(), "breakthrough-test-xdg-data"))          //nolint:errcheck
	stateHome, err := os.MkdirTemp("", "breakthrough-test-xdg-state-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot isolate $XDG_STATE_HOME:", err)
		os.Exit(1)
	}
	os.Setenv("XDG_STATE_HOME", stateHome) //nolint:errcheck
	// $HOME and $XDG_CONFIG_HOME as well: connection history, settings and
	// SSH keys live below them, and a t.Setenv in a single test no longer
	// protects them once a goroutine outlives that test.
	os.MkdirAll(filepath.Join(stateHome, "home"), 0o700)             //nolint:errcheck // "go home" needs a home to go to
	os.Setenv("HOME", filepath.Join(stateHome, "home"))              //nolint:errcheck
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(stateHome, "config")) //nolint:errcheck
	os.Setenv("XDG_CACHE_HOME", filepath.Join(stateHome, "cache"))   //nolint:errcheck

	// AI Consigliere's own env-var key tier (internal/apikey.Resolve,
	// consigliereEnvVarForProvider): blanked out regardless of whatever
	// the machine running `go test` actually has exported for real use
	// of these same CLI tools/API keys — without this, a developer's
	// own ANTHROPIC_API_KEY would make submitConsigliereMessage's
	// background goroutine (TestSubmitConsigliereMessageShowsTheQuestion
	// Immediately et al.) fire a real, billed network request with a
	// real credential, the exact "a test that depends on the outside
	// environment" problem HISTFILE/XDG_RUNTIME_DIR/XDG_DATA_HOME above
	// already guard against for their own, differently-shaped version
	// of it.
	os.Setenv("ANTHROPIC_API_KEY", "") //nolint:errcheck
	os.Setenv("OPENAI_API_KEY", "")    //nolint:errcheck
	os.Setenv("DEEPSEEK_API_KEY", "")  //nolint:errcheck

	notifyPersistPath = func() string { return "" }
	labelsPersistPath = func() string { return "" }
	operationsPersistPath = func() string { return "" }
	// gitBreachPullRequestsAvailable/gitBreachFetchPullRequests: see
	// their own doc comment in gitbreach.go — a real `gh` on $PATH
	// (true of this project's own dev machines and of CI runners)
	// would otherwise dispatch a real `gh pr list` subprocess from
	// every single openGitBreach call in this package's test suite.
	gitBreachPullRequestsAvailable = func() bool { return false }
	gitBreachFetchPullRequests = func(ctx context.Context, root string) (map[string]github.PullRequest, error) {
		return nil, errors.New("gitBreachFetchPullRequests: no fake installed for this test")
	}
	gitBreachOpenPullRequestFunc = func(ctx context.Context, root, branch string) error {
		return errors.New("gitBreachOpenPullRequestFunc: no fake installed for this test")
	}
	// Same reasoning, for the AI Consigliere's own encrypted API-key
	// store: without this, a test run on a machine that already has a
	// real ~/.config/breakthrough/apikeys.json (any developer who has
	// actually used the feature) reads and unlocks against that real
	// file instead of a fresh, empty one — a real, reported gap this
	// override closes the same way the three above it already do.
	apiKeyStorePath = func() string { return "" }

	// Belt-and-suspenders alongside the blanked env vars above: even
	// if a key somehow resolved in a test, this still stops
	// refreshConsigliereModelCache from making a real "list models"
	// call against a real provider — the same dialFunc-style seam
	// connectdialog.go already establishes for its own real network
	// call.
	listConsigliereModelsFunc = func(ctx context.Context, providerName, key, ollamaBaseURLOverride string) ([]consigliere.ModelInfo, error) {
		return nil, errors.New("listConsigliereModelsFunc: no fake installed for this test")
	}
	// Same reasoning as apiKeyStorePath above, for the AI Consigliere's
	// own editable system prompt file: never read or write a real
	// ~/.config/breakthrough/consigliere-system-prompt.txt during
	// tests.
	consigliereSystemPromptPath = func() string { return "" }

	// mailDefaultMboxPath: the status bar's own mail badge (see
	// mailBadgeCount in mail.go) auto-detects the current user's real
	// system mailbox by default — without this override, every one of
	// this package's hundreds of NewRoot/buildStatusBar calls would
	// read whatever real file happens to sit at /var/mail/$USER on the
	// machine running `go test` (verified live: this exact scenario
	// broke a real test on a machine with a real, populated mailbox).
	// Tests that specifically exercise the mail badge isolate this
	// further with their own fake, per the same pattern mailDetect/
	// mailInstalled's own isolateMailDetection already establishes.
	mailDefaultMboxPath = func() string { return "" }

	loadInitialSettings = func() (config.Settings, map[string]config.Origin, []config.NamedTheme, []string) {
		return config.DefaultSettings(), map[string]config.Origin{}, config.LoadColorSchemes("", ""), nil
	}
	userConfigFilePath = func() string {
		return filepath.Join(os.TempDir(), "breakthrough-test-config-does-not-exist")
	}

	code := m.Run()
	_ = os.RemoveAll(stateHome)
	os.Exit(code)
}

// isolateUserConfigFile points userConfigFilePath (see applyColorScheme
// in settings.go) at a fresh path within t's own TempDir for the
// duration of t — TestMain's own override already points it somewhere
// that doesn't exist, safe for tests that only read it, but a test that
// actually writes through it needs its own isolated path, the same
// reason isolateHistoryFile exists alongside TestMain's own HISTFILE
// override. Returns the path, for a test that wants to inspect the
// written file afterward.
func isolateUserConfigFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	original := userConfigFilePath
	userConfigFilePath = func() string { return path }
	t.Cleanup(func() { userConfigFilePath = original })
	return path
}

// t.Setenv (not os.Setenv/os.Unsetenv) throughout: it restores the
// original value automatically once the test ends, and "" is
// indistinguishable from unset as far as editorCommand/userShell's own
// `!= ""` checks are concerned, so it doubles as this test's way of
// clearing a variable mid-test too.
func TestEditorCommandPrecedence(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate from a real ~/.selected_editor on the machine running this test — see TestSelectedEditorParsesRealFileFormat
	t.Setenv("VISUAL", "visual-editor")
	t.Setenv("EDITOR", "editor-editor")
	if got := editorCommand(); got != "visual-editor" {
		t.Errorf("editorCommand() = %q, want VISUAL to win (%q)", got, "visual-editor")
	}

	t.Setenv("VISUAL", "")
	if got := editorCommand(); got != "editor-editor" {
		t.Errorf("editorCommand() = %q, want EDITOR as fallback (%q)", got, "editor-editor")
	}

	t.Setenv("EDITOR", "")
	if got := editorCommand(); got != "vi" {
		t.Errorf("editorCommand() = %q, want the last-resort fallback %q (no ~/.selected_editor in this isolated HOME)", got, "vi")
	}
}

// TestEditorCommandPrefersSelectedEditorOverFallback pins select-editor(1)'s
// own documented precedence (see editorCommand's own doc comment):
// SELECTED_EDITOR wins over the hardcoded "vi" fallback, but VISUAL/
// EDITOR still win over it.
func TestEditorCommandPrefersSelectedEditorOverFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	writeSelectedEditor(t, home, "/usr/bin/nano")

	if got := editorCommand(); got != "/usr/bin/nano" {
		t.Errorf("editorCommand() = %q, want the SELECTED_EDITOR value %q", got, "/usr/bin/nano")
	}

	t.Setenv("EDITOR", "editor-editor")
	if got := editorCommand(); got != "editor-editor" {
		t.Errorf("editorCommand() = %q, want EDITOR to still win over SELECTED_EDITOR (%q)", got, "editor-editor")
	}
}

// TestSelectedEditorParsesRealFileFormat pins selectedEditor's parser
// against select-editor(1)'s own real, observed output format (see its
// own doc comment) — a leading comment line, then the quoted assignment.
func TestSelectedEditorParsesRealFileFormat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeSelectedEditor(t, home, "/usr/bin/vim.basic")

	if got := selectedEditor(); got != "/usr/bin/vim.basic" {
		t.Errorf("selectedEditor() = %q, want %q", got, "/usr/bin/vim.basic")
	}
}

func TestSelectedEditorMissingFileIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if got := selectedEditor(); got != "" {
		t.Errorf("selectedEditor() = %q, want \"\" with no ~/.selected_editor present", got)
	}
}

// writeSelectedEditor writes home/.selected_editor in select-editor(1)'s
// own real format (see selectedEditor's own doc comment) — verified
// against its actual source and a live example file, not guessed.
func writeSelectedEditor(t *testing.T, home, editor string) {
	t.Helper()
	content := "# Generated by /usr/bin/select-editor\nSELECTED_EDITOR=\"" + editor + "\"\n"
	if err := os.WriteFile(filepath.Join(home, ".selected_editor"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUserShellFallback(t *testing.T) {
	t.Setenv("SHELL", "/usr/bin/fish")
	if got := userShell(); got != "/usr/bin/fish" {
		t.Errorf("userShell() = %q, want %q", got, "/usr/bin/fish")
	}

	t.Setenv("SHELL", "")
	if got := userShell(); got != "/bin/sh" {
		t.Errorf("userShell() = %q, want the fallback %q", got, "/bin/sh")
	}
}

func TestCurrentUsername(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Skipf("user.Current unavailable in this environment: %v", err)
	}
	if got := currentUsername(); got != u.Username {
		t.Errorf("currentUsername() = %q, want %q", got, u.Username)
	}
}

// TestClockTextFormat pins the rendered shape (date, time, zone
// abbreviation) — not an exact value, which would make this test flaky.
func TestClockTextFormat(t *testing.T) {
	re := regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \S+$`)
	if got := clockText(); !re.MatchString(got) {
		t.Errorf("clockText() = %q, does not match the expected YYYY-MM-DD HH:MM:SS ZONE shape", got)
	}
}

// FetchDiskUsage/parseDfDataLine themselves now live in internal/fsops
// (see diskusage.go/diskusage_test.go there) — moved once PruneTrash
// needed the same "how big is this filesystem" logic the status bar
// already had, rather than duplicating it. What's left here is purely
// the UI-side formatting (diskUsageText/inodeUsageText/
// percentStatusColor below) built on top of fsops.DiskUsage.

func TestPercentStatusColor(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	tests := []struct {
		percent int
		want    tcell.Color
	}{
		{0, theme.EntryExecutable},
		{79, theme.EntryExecutable},
		{80, theme.WarningText},
		{89, theme.WarningText},
		{90, theme.CriticalText},
		{100, theme.CriticalText},
	}
	for _, tt := range tests {
		if got := percentStatusColor(tt.percent, theme); got != tt.want {
			t.Errorf("percentStatusColor(%d) = %v, want %v", tt.percent, got, tt.want)
		}
	}
}

func TestColoredPercentInSwitchesBackToBaseNotTheWidgetDefault(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	got := coloredPercentIn(95, theme.CriticalText, statusDiskColor)
	want := fmt.Sprintf("[%s]95%%[%s]", colorTag(theme.CriticalText), colorTag(statusDiskColor))
	if got != want {
		t.Errorf("coloredPercentIn(95, critical, diskColor) = %q, want %q", got, want)
	}
	if strings.Contains(got, "[-]") {
		t.Errorf("coloredPercentIn(%q) should never reset to the widget default, only back to base", got)
	}
}

func TestUsernameTextColorsGreenNormallyRedAsRoot(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	original := isRoot
	defer func() { isRoot = original }()

	isRoot = func() bool { return false }
	if got, want := usernameText("jens", theme), wrapColor(theme.EntryExecutable, "jens"); got != want {
		t.Errorf("usernameText (non-root) = %q, want %q", got, want)
	}

	isRoot = func() bool { return true }
	if got, want := usernameText("root", theme), wrapColor(theme.EntryError, "root"); got != want {
		t.Errorf("usernameText (root) = %q, want %q", got, want)
	}
}

func TestLoadNumberColorScalesByCoreCount(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	tests := []struct {
		load  float64
		cores int
		want  tcell.Color
	}{
		{1.0, 4, theme.EntryExecutable}, // 0.25/core: healthy
		{3.0, 4, theme.WarningText},     // 0.75/core: elevated
		{4.5, 4, theme.CriticalText},    // 1.125/core: overloaded
		{2.0, 2, theme.CriticalText},    // exactly one core's worth each
	}
	for _, tt := range tests {
		if got := loadNumberColor(tt.load, tt.cores, theme); got != tt.want {
			t.Errorf("loadNumberColor(%v, %d cores) = %v, want %v", tt.load, tt.cores, got, tt.want)
		}
	}
}

func TestHumanCount(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{512, "512"},
		{1024, "1.0K"},
		{1536, "1.5K"},
		{1316665, "1.3M"},
	}
	for _, tt := range tests {
		if got := humanCount(tt.n); got != tt.want {
			t.Errorf("humanCount(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

// TestDiskUsageTextIsFreeOverTotalInodeUsageTextIsUsedOverTotal pins the
// user's own explicit examples: Disk asks "how much room is left"
// (free/total), Inodes asks "how many have I used up" (used/total) —
// deliberately opposite directions from each other, not a copy-paste
// slip to "fix" into matching.
func TestDiskUsageTextIsFreeOverTotalInodeUsageTextIsUsedOverTotal(t *testing.T) {
	u := fsops.DiskUsage{UsedBytes: 1024, AvailBytes: 2048, UsedInodes: 10, AvailInodes: 20, UsePercent: 50, InodePercent: 50}
	theme := config.DefaultTheme().Resolve()

	disk := diskUsageText(u, theme)
	if !strings.HasPrefix(disk, fmt.Sprintf("[%s]Disk free ", colorTag(statusDiskColor))) {
		t.Errorf("diskUsageText(%+v) = %q, want it to start \"Disk free \" in statusDiskColor", u, disk)
	}
	if !strings.Contains(disk, humanSize(u.AvailBytes)+"/"+humanSize(u.UsedBytes+u.AvailBytes)) {
		t.Errorf("diskUsageText(%+v) = %q, want free/total (%s/%s)", u, disk, humanSize(u.AvailBytes), humanSize(u.UsedBytes+u.AvailBytes))
	}

	inodes := inodeUsageText(u, theme)
	if !strings.HasPrefix(inodes, fmt.Sprintf("[%s]Inodes used ", colorTag(statusInodeColor))) {
		t.Errorf("inodeUsageText(%+v) = %q, want it to start \"Inodes used \" in statusInodeColor", u, inodes)
	}
	if !strings.Contains(inodes, humanCount(u.UsedInodes)+"/"+humanCount(u.UsedInodes+u.AvailInodes)) {
		t.Errorf("inodeUsageText(%+v) = %q, want used/total (%s/%s)", u, inodes, humanCount(u.UsedInodes), humanCount(u.UsedInodes+u.AvailInodes))
	}
}

// TestDiskUsageTextUsesFstypeAsLabel pins the user's own explicit
// request: the status bar's disk segment names the actual filesystem
// ("CIFS free", "EXT4 free", "ECRYPTFS free", ...) instead of a plain,
// protocol-less "Disk free" once DiskUsage.Fstype is known — the exact
// same field the Mounts screen already shows per mount, here for
// whichever one the current panel's own path lives on.
func TestDiskUsageTextUsesFstypeAsLabel(t *testing.T) {
	theme := config.DefaultTheme().Resolve()

	withFstype := diskUsageText(fsops.DiskUsage{AvailBytes: 900, UsedBytes: 100, Fstype: "cifs"}, theme)
	if !strings.HasPrefix(withFstype, fmt.Sprintf("[%s]CIFS free ", colorTag(statusDiskColor))) {
		t.Errorf(`diskUsageText with Fstype "cifs" = %q, want it to start "CIFS free "`, withFstype)
	}

	withoutFstype := diskUsageText(fsops.DiskUsage{AvailBytes: 900, UsedBytes: 100}, theme)
	if !strings.HasPrefix(withoutFstype, fmt.Sprintf("[%s]Disk free ", colorTag(statusDiskColor))) {
		t.Errorf(`diskUsageText with no Fstype = %q, want the plain "Disk free " fallback`, withoutFstype)
	}
}

// TestBuildStatusBarOmitsInodesWhenNotAvailable pins the user's own
// explicit request: a filesystem df -i genuinely can't report a count
// for (real, observed on some CIFS/SMB mounts) leaves the Inodes segment
// off the status bar entirely rather than showing a misleading 0/0 —
// using a remote panel's fake client (see diskUsageFor) to control
// HasInodes directly, the same way
// TestDiskUsageForOnARemotePanelUsesTheClientNotLocalDf does.
// TestBuildStatusBarOmitsInodesWhenNotAvailable applies each result
// directly via applyPanelDiskUsage rather than just setting
// client.diskUsage and calling buildStatusBar — diskUsageFor no longer
// reads the remote Client synchronously (see refreshPanelDiskUsage's
// own doc comment in bottombar.go), so buildStatusBar only ever shows
// whatever the cache already has.
func TestBuildStatusBarOmitsInodesWhenNotAvailable(t *testing.T) {
	r := newTestRemoteRoot(t)
	r.settings.StatusBarShowInodes = true
	client := r.panel.remote.(*fakeRemoteClient)

	r.applyPanelDiskUsage(r.panel, client, r.panel.path, fsops.DiskUsage{AvailBytes: 900, UsedBytes: 100, HasInodes: false}, nil)
	if got := r.buildStatusBar(); strings.Contains(got, "Inodes used") {
		t.Errorf("status bar = %q, want no Inodes segment when HasInodes is false", got)
	}

	r.applyPanelDiskUsage(r.panel, client, r.panel.path, fsops.DiskUsage{AvailBytes: 900, UsedBytes: 100, HasInodes: true, UsedInodes: 1, AvailInodes: 9}, nil)
	if got := r.buildStatusBar(); !strings.Contains(got, "Inodes used") {
		t.Errorf("status bar = %q, want the Inodes segment once HasInodes is true", got)
	}
}

func TestKernelVersionTextMatchesUnameR(t *testing.T) {
	requireCommand(t, "uname")
	want, err := exec.Command("uname", "-r").Output()
	if err != nil {
		t.Fatalf("uname -r: %v", err)
	}
	if got := kernelVersionText(); got != strings.TrimSpace(string(want)) {
		t.Errorf("kernelVersionText() = %q, want %q", got, strings.TrimSpace(string(want)))
	}
}

// TestUptimeAndLoadAverageTextOnLinux only runs where /proc/uptime
// actually exists (Linux) — see uptimeText/loadAverageText's own doc
// comment on why this is Linux-only rather than parsing `uptime`'s
// cross-platform-inconsistent output.
func TestUptimeAndLoadAverageTextOnLinux(t *testing.T) {
	if _, err := os.Stat("/proc/uptime"); err != nil {
		t.Skip("no /proc/uptime on this platform")
	}
	theme := config.DefaultTheme().Resolve()
	if up, ok := uptimeText(); !ok || !strings.HasPrefix(up, "up ") {
		t.Errorf("uptimeText() = %q, %v, want a \"up ...\" string, true", up, ok)
	}
	load, ok := loadAverageText(theme)
	if !ok || !strings.HasPrefix(load, wrapColor(statusLoadColor, "load")+" ") {
		t.Errorf("loadAverageText() = %q, %v, want it to start with the colored \"load\" label", load, ok)
	}
	if strings.Count(load, "[") < 4 { // "load" itself, plus each of the three numbers, each its own color tag
		t.Errorf("loadAverageText() = %q, want each of the three numbers individually colored too", load)
	}
}

func TestFormatUptime(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{90 * time.Minute, "01:30"},
		{25 * time.Hour, "1d 01:00"},
		{50*24*time.Hour + 4*time.Hour + 25*time.Minute, "50d 04:25"},
	}
	for _, c := range cases {
		if got := formatUptime(c.d); got != c.want {
			t.Errorf("formatUptime(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// requireCommand skips t unless name is on $PATH.
func requireCommand(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("%s not available in this environment: %v", name, err)
	}
}

// renderedTextAt draws r's own button bar to a real (simulated) screen
// and reads back the plain runes actually shown in [startCol, endCol) —
// the technically correct way to inspect rendered content now that a
// cell's own label can carry color tags (see highlightKey in
// buildButtonBar/chordHintBar): a tag consumes rune positions in the
// raw string but zero columns on screen, so naively slicing []rune(text)
// by column drifts out of alignment the moment any earlier cell
// contains one — exactly what broke here the first time this test was
// written against tagged output.
func renderedTextAt(t *testing.T, r *Root, startCol, endCol int) string {
	t.Helper()
	width := tview.TaggedStringWidth(r.buttonBar.GetText(true)) + 10
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(width, 24)
	r.buttonBar.SetRect(0, 0, width, 1)
	r.buttonBar.Draw(screen)

	rectX, _, _, _ := r.buttonBar.GetInnerRect()
	var b strings.Builder
	for col := startCol; col < endCol; col++ {
		ch, _, _ := screen.Get(rectX+col, 0)
		b.WriteString(ch)
	}
	return b.String()
}

// TestBuildButtonBarSpansLocateButtons pins that each button span in
// buildButtonBar's output actually covers that button's own rendered
// label, and nothing else — the click-routing tests below rely on this
// being right. Only the plain-letter entries are checked here; the
// chord-family cascade cells (keyed by their own prefix letter) have
// their own separate test, TestBuildButtonBarShowsChordCascades.
func TestBuildButtonBarSpansLocateButtons(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	_, spans := r.buildButtonBar()

	wantLabels := map[rune]string{
		'?': " ? Help",
		'l': " l Look",
		'e': " e Edit",
		'E': " E Exe",
		'W': " W With",
		'i': " i Props",
		'c': " c Copy",
		'x': " x Cut",
		'v': " v Paste",
		'd': " d Trash",
		'r': " r Ren",
		'.': " . Hide", // ShowHidden defaults to true — see config.DefaultSettings
		's': " s Split",
		'@': " @ Conn",
		't': " t Tabs",
		'T': " T Term",
	}
	found := map[rune]bool{}
	for _, s := range spans {
		if s.key == 'g' || s.key == 'p' || s.key == 'm' || s.key == 'z' || s.key == 'o' || s.key == 'j' {
			continue // a chord-family cascade cell — see TestBuildButtonBarShowsChordCascades
		}
		want, ok := wantLabels[s.key]
		if !ok {
			t.Errorf("unexpected key %q in spans", string(s.key))
			continue
		}
		if got := renderedTextAt(t, r, s.startCol, s.endCol); got != want {
			t.Errorf("span for key %q = %q, want %q", string(s.key), got, want)
		}
		found[s.key] = true
	}
	for key := range wantLabels {
		if !found[key] {
			t.Errorf("no span found for key %q", string(key))
		}
	}
}

// TestBuildButtonBarShowsChordCascades pins that every quick chord
// family (see chordFamily.quick) renders as "prefix… name" — the
// ellipsis is what marks it as leading to more keys rather than acting
// on its own, per the user's own explicit request that the bar show
// both single keypresses and cascades. The reserved "y" family is
// deliberately excluded (see chordFamilies' own doc comment): it has
// nothing real behind it yet, so it stays out of the one row that's
// always on screen.
func TestBuildButtonBarShowsChordCascades(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	_, spans := r.buildButtonBar()

	want := map[rune]string{'g': " g …goto", 'p': " p …perms", 'm': " m …menu", 'z': " z …disp", 'o': " o …opts", 'j': " j …tools"}
	for _, s := range spans {
		if label, ok := want[s.key]; ok {
			if got := renderedTextAt(t, r, s.startCol, s.endCol); got != label {
				t.Errorf("chord cascade for %q = %q, want %q", string(s.key), got, label)
			}
			delete(want, s.key)
		}
	}
	for key := range want {
		t.Errorf("no chord cascade span found for %q", string(key))
	}

	if strings.Contains(r.buttonBar.GetText(true), "y…") {
		t.Errorf("button bar should not advertise the reserved \"y\" chord")
	}
}

// buttonLabelFor returns the label currently rendered for the entry
// bound to key, read from the live r.buttonBarSpans/r.buttonBar (see
// buttonBarSpanFor/renderedTextAt) rather than calling buildButtonBar
// fresh — so this also pins that refreshButtonBar actually pushed a
// rebuilt bar into both fields after whatever state change the caller
// just made, not only that buildButtonBar would compute the right thing
// in isolation. false if key isn't showing at all right now.
func buttonLabelFor(t *testing.T, r *Root, key rune) (label string, present bool) {
	t.Helper()
	span, ok := buttonBarSpanFor(r, key)
	if !ok {
		return "", false
	}
	return renderedTextAt(t, r, span.startCol, span.endCol), true
}

// TestButtonBarHideUnhideLabelTracksShowHidden pins the one button whose
// own label is no longer fixed (see buildButtonBar's own doc comment):
// it names whichever action clicking it performs next, the same
// direction hiddenToggleLabel already uses for the context menu's own
// equivalent — "Hide" while dotfiles are shown, "Unhide" while they're
// not.
func TestButtonBarHideUnhideLabelTracksShowHidden(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	// ShowHidden defaults to true — see config.DefaultSettings.
	if got, ok := buttonLabelFor(t, r, '.'); !ok || got != " . Hide" {
		t.Errorf("label while shown = %q, present=%v, want %q", got, ok, " . Hide")
	}

	r.toggleHidden()

	if got, ok := buttonLabelFor(t, r, '.'); !ok || got != " . Unhide" {
		t.Errorf("label while hidden = %q, present=%v, want %q", got, ok, " . Unhide")
	}
}

// TestButtonBarStaysTheSameInsideTrash pins a deliberate simplification:
// unlike the button bar this replaced, "d Trash"/"D Remove" no longer
// relabel themselves while browsing the Trash — their own actions
// already branch on Root.inTrash (see moveSelectionToTrash/plainCommand
// 'D”s action in keymap.go), so the keys keep working correctly
// either way; only the permanent legend's own text stays fixed, which
// is what the help text and docs document instead of a bar that changes
// shape underfoot.
func TestButtonBarStaysTheSameInsideTrash(t *testing.T) {
	r, _, _ := newTestRootWithFile(t)

	before, ok := buttonLabelFor(t, r, 'd')
	if !ok {
		t.Fatal("setup: Trash should be showing before ever entering the trash")
	}

	r.moveSelectionToTrash()
	r.openTrash()

	after, ok := buttonLabelFor(t, r, 'd')
	if !ok || after != before {
		t.Errorf("label inside the trash = %q, present=%v, want unchanged %q", after, ok, before)
	}
}

// TestBuildStatusBarContainsUserNoButtons pins the split itself: the
// status bar shows the current user (and, best-effort, other system
// info — see buildStatusBar) but none of the button-bar labels any
// more, now that they live on their own row (see buildButtonBar). Before
// this split, a wide (e.g. CJK) username here could misalign every
// button span after it on the same line — that whole bug class is gone
// now that buttons never share a line with variable-width content at
// all (buildButtonBar's spans always start counting from column 0).
func TestBuildStatusBarContainsUserNoButtons(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.refreshStatusBar()
	text := r.statusBar.GetText(true)

	if !strings.Contains(text, r.currentUser) {
		t.Errorf("status bar text should contain the current user %q, got:\n%s", r.currentUser, text)
	}
	for _, label := range []string{"c Copy", "d Trash", "i Props", "I Details"} {
		if strings.Contains(text, label) {
			t.Errorf("status bar text should no longer contain button label %q, got:\n%s", label, text)
		}
	}
}

// TestBuildStatusBarEachSegmentToggleHidesOnlyThatSegment pins the
// user's own explicit request: every status-bar segment turns off
// independently, without disturbing any of the others (see the Status
// bar options category, optioncatalog.go).
func TestBuildStatusBarEachSegmentToggleHidesOnlyThatSegment(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	tests := []struct {
		name   string
		toggle *bool
		want   string // present by default, expected gone once toggled off
	}{
		{"username", &r.settings.StatusBarShowUsername, r.currentUser},
		{"mouse", &r.settings.StatusBarShowMouse, "Mouse on"},
		// "free " rather than "Disk free": the segment's own label now
		// depends on the real directory's own filesystem type (see
		// diskUsageText/fetchFstype), "EXT4"/"CIFS"/... in place of a
		// plain "Disk" wherever findmnt can actually resolve one, so a
		// literal "Disk free" would only match on a filesystem findmnt
		// doesn't recognize.
		{"disk", &r.settings.StatusBarShowDisk, "free "},
		{"inodes", &r.settings.StatusBarShowInodes, "Inodes used"},
		{"kernel", &r.settings.StatusBarShowKernel, kernelVersionText()},
		{"uptime", &r.settings.StatusBarShowUptime, "up "},
		{"load", &r.settings.StatusBarShowLoad, "load"},
	}
	for _, tt := range tests {
		if tt.want == "" {
			continue // e.g. kernelVersionText() empty on a platform without uname
		}
		t.Run(tt.name, func(t *testing.T) {
			before := r.buildStatusBar()
			if !strings.Contains(before, tt.want) {
				t.Skipf("%q not present with the default settings on this machine/platform, nothing to toggle off", tt.want)
			}

			*tt.toggle = false
			after := r.buildStatusBar()
			*tt.toggle = true // restore before the next subtest shares r

			if strings.Contains(after, tt.want) {
				t.Errorf("%s toggled off: status bar still contains %q:\n%s", tt.name, tt.want, after)
			}
			// Every other segment that was present before should still
			// be there — a toggle must never take out its neighbors.
			for _, other := range tests {
				if other.name == tt.name || other.want == "" || !strings.Contains(before, other.want) {
					continue
				}
				if !strings.Contains(after, other.want) {
					t.Errorf("toggling off %s also removed unrelated segment %q:\n%s", tt.name, other.want, after)
				}
			}
		})
	}
}

// TestClampFrac pins clampFrac's own [0,1] clamp, shared by every
// fraction pasteDualBar/pasteBytesColumn turn into a glyph or bar
// column.
func TestClampFrac(t *testing.T) {
	tests := []struct {
		in, want float64
	}{
		{-1, 0},
		{0, 0},
		{0.5, 0.5},
		{1, 1},
		{1.5, 1},
	}
	for _, tt := range tests {
		if got := clampFrac(tt.in); got != tt.want {
			t.Errorf("clampFrac(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// TestPasteDualBar pins pasteDualBar's own shape: width columns, each
// one a "▀" tagged with [fg:bg] — lit color when that column's own half
// has reached its fraction, dim otherwise — and a trailing reset tag so
// nothing appended after it inherits the bar's own last color.
func TestPasteDualBar(t *testing.T) {
	// topFrac 0.5 of 10 columns lights the top half of the first 5;
	// fileFrac 0.2 lights the bottom half of the first 2 of those same
	// 5 — so columns 0-1 are lit on both halves, columns 2-4 are lit on
	// top only, and columns 5-9 are dim on both.
	got := pasteDualBar(0.5, 0.2, 10)
	wantLitTopOnly := strings.Count(got, "["+pasteDualBarLit+":"+pasteDualBarDim+"]▀")
	if wantLitTopOnly != 3 {
		t.Errorf("pasteDualBar(0.5, 0.2, 10) has %d lit-top/dim-bottom columns, want 3", wantLitTopOnly)
	}
	wantLitBoth := strings.Count(got, "["+pasteDualBarLit+":"+pasteDualBarLit+"]▀")
	if wantLitBoth != 2 {
		t.Errorf("pasteDualBar(0.5, 0.2, 10) has %d lit-top/lit-bottom columns, want 2 (a fifth of 10)", wantLitBoth)
	}
	if !strings.HasSuffix(got, "[-:-]") {
		t.Errorf("pasteDualBar(0.5, 0.2, 10) = %q, want it to end with a reset tag", got)
	}

	full := pasteDualBar(1, 1, 4)
	if strings.Count(full, "["+pasteDualBarDim) != 0 {
		t.Errorf("pasteDualBar(1, 1, 4) = %q, want no dim columns at 100%%", full)
	}
	empty := pasteDualBar(0, 0, 4)
	if strings.Count(empty, "["+pasteDualBarLit) != 0 {
		t.Errorf("pasteDualBar(0, 0, 4) = %q, want no lit columns at 0%%", empty)
	}
}

// TestPasteBytesColumn pins pasteBytesColumn's own direction — 0%
// renders the thinnest of chordCountdownBlocks' own glyphs, 100% the
// full block — the opposite direction from chordIndicatorText's own
// draining countdown, since this fills up rather than runs out.
func TestPasteBytesColumn(t *testing.T) {
	if got := pasteBytesColumn(0, 100); got != "▁" {
		t.Errorf("pasteBytesColumn(0, 100) = %q, want the thinnest sliver", got)
	}
	if got := pasteBytesColumn(100, 100); got != "█" {
		t.Errorf("pasteBytesColumn(100, 100) = %q, want a full block", got)
	}
}

// TestPasteETA pins pasteETA's own "not meaningful yet" refusals (no
// time elapsed, nothing copied yet, or the total's already reached)
// alongside a real estimate from a known, steady rate.
func TestPasteETA(t *testing.T) {
	if _, ok := pasteETA(time.Now(), 0, 100); ok {
		t.Error("pasteETA with 0 bytes done should refuse an estimate, not divide by zero")
	}
	if _, ok := pasteETA(time.Time{}, 0, 100); ok {
		t.Error("pasteETA with a zero startedAt should refuse an estimate")
	}
	if _, ok := pasteETA(time.Now().Add(-time.Second), 100, 100); ok {
		t.Error("pasteETA once the total is already reached should refuse an estimate")
	}

	// 50 of 100 bytes done after 1 second of steady throughput: 50
	// bytes/sec, 50 bytes left, ~1s left.
	got, ok := pasteETA(time.Now().Add(-time.Second), 50, 100)
	if !ok {
		t.Fatal("pasteETA with real progress and elapsed time should return an estimate")
	}
	if got != "~1s left" {
		t.Errorf("pasteETA(1s ago, 50, 100) = %q, want %q", got, "~1s left")
	}
}

// TestFormatETA pins formatETA's own compact, at-most-two-unit shape.
func TestFormatETA(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "~0s left"},
		{5 * time.Second, "~5s left"},
		{90 * time.Second, "~1m 30s left"},
		{2*time.Hour + 15*time.Minute, "~2h 15m left"},
	}
	for _, tt := range tests {
		if got := formatETA(tt.d); got != tt.want {
			t.Errorf("formatETA(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

// TestPasteProgressText pins pasteProgressText's own shape: the verb
// naming Copy vs. Cut ("Copying"/"Moving"), the N/total count derived
// from total-remaining, the bar, and the current file's bare name (not
// its full path) appended when one is set — or nothing at all appended
// when it isn't (job.currentFile never stored to yet, e.g. right after
// startPaste before the first file's own onFile call has landed).
func TestPasteProgressText(t *testing.T) {
	job := &pasteJob{total: 5, remaining: 3}
	got := pasteProgressText(job, 0)
	if !strings.Contains(got, "Copying 2/5") {
		t.Errorf("pasteProgressText = %q, want it to contain %q", got, "Copying 2/5")
	}
	if strings.Contains(got, "/") == false {
		t.Errorf("pasteProgressText = %q, want a progress bar in it", got)
	}

	job.cut = true
	if got := pasteProgressText(job, 0); !strings.Contains(got, "Moving 2/5") {
		t.Errorf("pasteProgressText (cut) = %q, want it to contain %q", got, "Moving 2/5")
	}

	current := "/some/deep/path/apple.txt"
	job.currentFile.Store(&current)
	got = pasteProgressText(job, 0)
	if !strings.HasSuffix(got, "apple.txt") {
		t.Errorf("pasteProgressText with a current file = %q, want it to end with the bare name %q, not the full path", got, "apple.txt")
	}
	if strings.Contains(got, "/some/deep/path") {
		t.Errorf("pasteProgressText = %q, want only the bare file name, not its full path", got)
	}
}

// TestPasteProgressTextOmitsByteBasedPartsUntilTheScanFinishes pins
// pasteJob.bytesTotal's own doc comment: a job whose byte scan hasn't
// finished yet (or found nothing to size) shows no byte-percentage
// column and no ETA at all — only once bytesTotal is actually positive
// do those segments appear (see TestPasteProgressTextShowsByteProgressOnceScanned).
func TestPasteProgressTextOmitsByteBasedPartsUntilTheScanFinishes(t *testing.T) {
	job := &pasteJob{total: 2, remaining: 1}
	got := pasteProgressText(job, 0)
	for _, glyph := range chordCountdownBlocks {
		if strings.ContainsRune(got, glyph) {
			t.Errorf("pasteProgressText with no byte total yet = %q, should not contain a byte-percentage column glyph %q", got, string(glyph))
		}
	}
	if strings.Contains(got, "left") {
		t.Errorf("pasteProgressText with no byte total yet = %q, should not show an ETA", got)
	}
}

// TestPasteProgressTextShowsByteProgressOnceScanned pins the opposite
// case: once the background scan has stored a real bytesTotal (see
// scanPasteBytes) and at least one byte has actually copied, the
// leading byte-percentage column, the dual bar, and an ETA all appear.
func TestPasteProgressTextShowsByteProgressOnceScanned(t *testing.T) {
	job := &pasteJob{total: 2, remaining: 1, startedAt: time.Now().Add(-time.Second)}
	job.bytesTotal.Store(100)
	job.bytesBase.Store(40)
	job.currentFileSize.Store(20)
	job.currentFileBytes.Store(10) // 50 of 100 bytes done overall

	got := pasteProgressText(job, 0)
	if !strings.ContainsRune(got, '▁') && !strings.ContainsRune(got, '▄') && !strings.ContainsRune(got, '█') {
		t.Errorf("pasteProgressText with a known byte total = %q, want a byte-percentage column glyph", got)
	}
	if !strings.Contains(got, "▀") {
		t.Errorf("pasteProgressText with a known byte total = %q, want the dual bar's own half-block glyphs", got)
	}
	if !strings.Contains(got, "left") {
		t.Errorf("pasteProgressText with real progress and elapsed time = %q, want an ETA", got)
	}
}

// TestPasteProgressTextShowsQueuedCountOnlyWhenNonZero pins the
// "(+N queued)" suffix startPaste's own queue (see r.pasteQueue/
// advancePasteQueue) needs a visible sign of: present, naming the exact
// count, once something is waiting behind the job currently shown;
// completely absent — not "(+0 queued)" — once nothing is.
func TestPasteProgressTextShowsQueuedCountOnlyWhenNonZero(t *testing.T) {
	job := &pasteJob{total: 5, remaining: 3}

	if got := pasteProgressText(job, 0); strings.Contains(got, "queued") {
		t.Errorf("pasteProgressText with an empty queue = %q, should not mention queueing at all", got)
	}
	if got := pasteProgressText(job, 2); !strings.Contains(got, "(+2 queued)") {
		t.Errorf("pasteProgressText with 2 queued = %q, want it to contain %q", got, "(+2 queued)")
	}
}

// TestClipboardIndicatorText pins clipboardIndicatorText's own shape:
// empty once nothing is held, "Copy"/"Cut" naming the pending
// operation rather than a progressive "Copying"/"Cutting" (nothing is
// actually in flight until Paste runs), a zero count dropped entirely
// rather than shown as "0 dirs", and singular/plural picked correctly
// either way. The verb itself is wrapped in a color tag (see
// TestClipboardIndicatorTextColorsTheVerbLikeTheHeldRow below), so this
// checks the plain, uncolored tail of the string instead of an exact
// match on the whole thing.
func TestClipboardIndicatorText(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	tests := []struct {
		cut         bool
		dirs, files int
		wantVerb    string
		wantTail    string
	}{
		{false, 0, 0, "", ""},
		{false, 0, 1, "Copy", ": 1 file"},
		{false, 0, 3, "Copy", ": 3 files"},
		{false, 1, 0, "Copy", ": 1 dir"},
		{false, 2, 0, "Copy", ": 2 dirs"},
		{false, 1, 1, "Copy", ": 1 file, 1 dir"},
		{false, 2, 3, "Copy", ": 3 files, 2 dirs"},
		{true, 0, 1, "Cut", ": 1 file"},
		{true, 2, 3, "Cut", ": 3 files, 2 dirs"},
	}
	for _, tt := range tests {
		got := clipboardIndicatorText(tt.cut, tt.dirs, tt.files, theme)
		if tt.wantVerb == "" {
			if got != "" {
				t.Errorf("clipboardIndicatorText(cut=%v, dirs=%d, files=%d) = %q, want empty", tt.cut, tt.dirs, tt.files, got)
			}
			continue
		}
		if !strings.Contains(got, tt.wantVerb) || !strings.HasSuffix(got, tt.wantTail) {
			t.Errorf("clipboardIndicatorText(cut=%v, dirs=%d, files=%d) = %q, want it to contain %q and end with %q",
				tt.cut, tt.dirs, tt.files, got, tt.wantVerb, tt.wantTail)
		}
	}
}

// TestClipboardIndicatorTextColorsTheVerbLikeTheHeldRow pins the user's
// own explicit request: "Copy"/"Cut" carry the exact same background
// tint (ClipboardCopyBackground/ClipboardCutBackground) a held file's
// own row gets in the panel (see Panel.rowBackground) — so this segment
// doubles as a small legend for that tint.
func TestClipboardIndicatorTextColorsTheVerbLikeTheHeldRow(t *testing.T) {
	theme := config.DefaultTheme().Resolve()

	copyGot := clipboardIndicatorText(false, 0, 1, theme)
	if !strings.Contains(copyGot, colorTag(theme.ClipboardCopyBackground)) {
		t.Errorf("Copy text = %q, want it to carry ClipboardCopyBackground", copyGot)
	}

	cutGot := clipboardIndicatorText(true, 0, 1, theme)
	if !strings.Contains(cutGot, colorTag(theme.ClipboardCutBackground)) {
		t.Errorf("Cut text = %q, want it to carry ClipboardCutBackground", cutGot)
	}
}

// TestBuildStatusBarShowsClipboardIndicatorBetweenChordAndUser pins
// where the user's own explicit request placed this segment: between
// the chord indicator's own leading slot and the username, not
// trailing after everything else where an already-optional segment
// (disk usage, uptime, load) could end up shifting it around.
func TestBuildStatusBarShowsClipboardIndicatorBetweenChordAndUser(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	before := r.buildStatusBar()
	if strings.Contains(before, "Copy") {
		t.Fatalf("status bar already mentions Copy before anything was copied: %q", before)
	}

	r.panel.toggleCheckbox(2) // apple.txt — see fixtureDir
	r.copyToClipboard()

	// "Copy" itself is now wrapped in its own color tag (see
	// clipboardIndicatorText), so the segment is no longer one literal
	// "Copy: 1 file" substring — check the verb, the count, and the
	// username all appear in that order instead.
	got := r.buildStatusBar()
	verbIdx := strings.Index(got, "Copy")
	countIdx := strings.Index(got, "1 file")
	userIdx := strings.Index(got, r.currentUser)
	if verbIdx == -1 || countIdx == -1 || userIdx == -1 || verbIdx >= countIdx || countIdx >= userIdx {
		t.Errorf("status bar = %q, want \"Copy\" then \"1 file\" then the username %q, in that order", got, r.currentUser)
	}
}

// TestBuildStatusBarPrefersPasteProgressOverClipboardIndicator pins
// buildStatusBar's own precedence rule: a running Paste's progress
// takes the clipboard indicator's own leading slot for as long as
// r.pasteJob is non-nil, since "what's copying right now" is more
// specific and more time-sensitive than "what's staged to paste" — even
// though both would technically apply here (a Copy's own clipboard
// stays populated through its own Paste, on purpose, in case of a
// second one elsewhere).
func TestBuildStatusBarPrefersPasteProgressOverClipboardIndicator(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.toggleCheckbox(2) // apple.txt
	r.copyToClipboard()
	r.pasteJob = &pasteJob{total: 3, remaining: 1}

	got := r.buildStatusBar()
	if strings.Contains(got, "Copy: 1 file") {
		t.Errorf("status bar = %q, should not show the clipboard indicator while a paste is running", got)
	}
	if !strings.Contains(got, "Copying 2/3") {
		t.Errorf("status bar = %q, want it to show the running paste's own progress instead", got)
	}
}

// clickButtonBar simulates a real left-click on the button bar at the
// given column, the same way capturePropertiesMouse's own tests draw a
// real screen first so InRect/GetInnerRect have real layout to resolve
// coordinates against.
func clickButtonBar(t *testing.T, r *Root, col int) {
	t.Helper()

	// Sized to the text's own actual width, not a fixed guess — the
	// button labels are fixed, but leaving headroom here costs nothing
	// and matches the same defensive sizing the old combined bar needed
	// (see git history) back when a variable-width df/username prefix
	// shared this line.
	width := tview.TaggedStringWidth(r.buttonBar.GetText(true)) + 10
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(width, 24)
	r.buttonBar.SetRect(0, 0, width, 1)
	r.buttonBar.Draw(screen)

	rectX, _, _, _ := r.buttonBar.GetInnerRect()
	r.captureButtonBarMouse(tview.MouseLeftClick, tcell.NewEventMouse(rectX+col, 0, tcell.Button1, 0))
}

// TestPlainKeyEditRunsEditAction is TestCaptureButtonBarMouseEditClickRunsEditAction's
// own successor: "e" isn't one of the button bar's own quick entries any
// more (see plainCommands' own quick field in keymap.go), so this
// exercises the same editCurrentEntry/runEditor path through the
// keyboard dispatch instead of a button click.
func TestPlainKeyEditRunsEditAction(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(1) // off ".." (the table's default initial selection) onto a real entry, so this exercises editCurrentEntry for real
	r.app.SetFocus(r.panel.table)

	// app.Suspend is a no-op here (no real screen behind r.app — see
	// runEditor's own doc comment on why this codebase can't unit-test
	// the actual editor invocation), so this only pins that "e" reaches
	// editCurrentEntry/runEditor and the panel reloads cleanly
	// afterwards, not that an editor actually ran.
	if !r.HandlePlainKey(runeEvent('e')) {
		t.Fatal("'e' should have been consumed")
	}

	if r.activePage == errorPage {
		t.Errorf("pressing 'e' should not report an error here, got: %q", r.errorView.GetText(true))
	}
}

// TestCaptureButtonBarMouseTrashClickMovesFileToTrash pins the "d
// Trash" button (see buildButtonBar) to the same moveSelectionToTrash a
// right-click menu's "Move to Trash" and Entf already run — one action,
// three ways to reach it.
func TestCaptureButtonBarMouseTrashClickMovesFileToTrash(t *testing.T) {
	dir := fixtureDir(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(1) // off ".." onto a real entry

	_, target, ok := r.panel.CurrentRowPath()
	if !ok {
		t.Fatal("no current row to trash")
	}

	span, ok := buttonBarSpanFor(r, 'd')
	if !ok {
		t.Fatal("no Trash span found")
	}
	clickButtonBar(t, r, span.startCol)

	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("%s still exists after clicking the Trash button (err=%v)", target, err)
	}
	if r.activePage == errorPage {
		t.Errorf("clicking Trash should not report an error here, got: %q", r.errorView.GetText(true))
	}
}

// TestRunEditorSkipsReloadWhileSearchResultsShowing pins the reload
// guard runEditor gained alongside the search-results-open-in-editor
// feature (see Panel.onOpenSearchResult's own doc comment):
// r.panel.path stays whatever real directory was current before the
// search that produced the results being edited ever ran, completely
// unrelated to whatever file was actually opened, so reloading it
// would both do nothing useful and — since Panel.load always exits
// search mode (see its own doc comment) — silently discard the results
// themselves the moment the editor closes. searchMode staying true
// here is exactly what proves no reload happened: app.Suspend never
// actually runs the editor in this environment (see
// TestCaptureStatusBarMouseEditClickRunsEditAction's own doc comment
// just above), so this pins runEditor's own post-Suspend guard
// specifically, not anything about the editor invocation itself.
func TestRunEditorSkipsReloadWhileSearchResultsShowing(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.showSearchResults()

	r.runEditor(filepath.Join(dir, "apple.txt"), 0)

	if !r.panel.searchMode {
		t.Error("searchMode = false after runEditor while search results were showing, want still true (no reload)")
	}
}

// Note: this file used to also have a "...WithWideUsernameStillRoutesClicks"
// test here, pinning that a double-width (CJK) username ahead of the
// buttons on the same row didn't shift every button span after it. That
// whole bug class no longer exists now that the username (buildStatusBar)
// and the buttons (buildButtonBar) live on separate rows — buttonBar's
// spans always start counting from column 0, with nothing variable-width
// ever sharing that line. See TestBuildStatusBarContainsUserNoButtons for
// the split itself.

// TestCaptureButtonBarMouseMenuClickOpensTheContextMenu pins the part
// of the "m" menu button that is easy to get wrong: several context-menu
// entries read r.target/r.targetRow rather than the panel's own cursor,
// so opening the menu by any route other than a right-click has to set
// both, or the menu would act on whatever was last right-clicked.
// TestCaptureButtonBarMouseMenuClickStartsTheMenuChord pins that
// clicking the button bar's "m" cell now starts the "m" chord (see
// keymap.go) instead of opening the context menu directly — the same
// click-starts-a-cascade behavior every other chord-family button
// (g/p/z/o) already has. Reaching the context menu itself from the
// mouse takes a second click, on the chord hint bar's own "mm" cell
// that appears once this one starts (every chord member is mouse-
// clickable too, not just its keyboard letter).
func TestCaptureButtonBarMouseMenuClickStartsTheMenuChord(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(1) // off ".." (the table's default initial selection) onto a real entry

	span, ok := buttonBarSpanFor(r, 'm')
	if !ok {
		t.Fatal("no menu chord span found")
	}
	clickButtonBar(t, r, span.startCol)

	if r.pendingChord != 'm' {
		t.Errorf("pendingChord = %q, want 'm'", string(r.pendingChord))
	}
	if r.activePage != "" {
		t.Errorf("activePage = %q, want still closed until the chord resolves", r.activePage)
	}
}

func TestCaptureButtonBarMouseHiddenClickTogglesShowHidden(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	before := r.panel.showHidden

	span, ok := buttonBarSpanFor(r, '.')
	if !ok {
		t.Fatal("no Hidden span found")
	}
	clickButtonBar(t, r, span.startCol)

	if r.panel.showHidden == before {
		t.Error("clicking Hidden should have toggled showHidden")
	}
}

// buttonBarSpanFor returns the first span bound to key in
// r.buttonBarSpans.
func buttonBarSpanFor(r *Root, key rune) (buttonBarSpan, bool) {
	for _, s := range r.buttonBarSpans {
		if s.key == key {
			return s, true
		}
	}
	return buttonBarSpan{}, false
}

// TestAcceptsGlobalShortcutGuards pins acceptsGlobalShortcut's two
// conditions: blocked while any overlay is open, and blocked while the
// bash line has keyboard focus — both real, not just "activePage is the
// zero value" bookkeeping.
func TestAcceptsGlobalShortcutGuards(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	if !r.acceptsGlobalShortcut() {
		t.Error("should accept the shortcut with nothing open and the panel focused")
	}

	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	if r.acceptsGlobalShortcut() {
		t.Error("should not accept the shortcut while an overlay is open")
	}
	r.hideOverlay()

	r.app.SetFocus(r.bashLine)
	if r.acceptsGlobalShortcut() {
		t.Error("should not accept the shortcut while the bash line has focus")
	}
}

// TestToggleHiddenShortcutRespectsGuard pins that ToggleHiddenShortcut's
// own guarded action is a real no-op — not just individually harmless —
// while the guard says no: showHidden must stay untouched.
func TestToggleHiddenShortcutRespectsGuard(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.app.SetFocus(r.bashLine)
	before := r.panel.showHidden
	r.ToggleHiddenShortcut()
	if r.panel.showHidden != before {
		t.Error("ToggleHiddenShortcut should no-op while the bash line has focus")
	}

	r.app.SetFocus(r.panel)
	r.ToggleHiddenShortcut()
	if r.panel.showHidden == before {
		t.Error("ToggleHiddenShortcut should toggle once the guard passes")
	}
}

// TestRenameShortcutTargetsCurrentRow pins RenameShortcut's actual
// action: it targets whichever row the table's cursor is on, the same
// as pressing "r" or clicking the status bar's Rename button.
func TestRenameShortcutTargetsCurrentRow(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(1) // off ".." (the table's default initial selection) onto a real entry

	row, path, ok := r.panel.CurrentRowPath()
	if !ok {
		t.Fatal("setup: no current row")
	}

	r.RenameShortcut()

	if r.activePage != renamePage {
		t.Errorf("activePage = %q, want %q", r.activePage, renamePage)
	}
	if r.target != path || r.targetRow != row {
		t.Errorf("target/targetRow = %q/%d, want %q/%d", r.target, r.targetRow, path, row)
	}
}

// TestMenuShortcutOnDotDotTargetsPanelDirectory pins the user's own
// explicit complaint: chords like "mm" (MenuShortcut is the "m" key's
// own action) did nothing while the cursor sat on "..", even though
// most menu items obviously apply to "this directory" regardless. Since
// Panel.CurrentRowPath now reports the panel's own current directory
// for that row (see its own doc comment), MenuShortcut opens the
// context menu targeting it instead of silently no-op'ing.
func TestMenuShortcutOnDotDotTargetsPanelDirectory(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.SetRect(0, 0, 100, 40)
	// Row 0 ("..") is the table's default initial selection — no
	// focusRow call needed to reproduce the reported scenario.

	r.MenuShortcut()

	if r.activePage != contextMenuPage {
		t.Fatalf("activePage = %q, want %q", r.activePage, contextMenuPage)
	}
	if r.target != dir {
		t.Errorf("target = %q, want %q (the panel's own current directory)", r.target, dir)
	}
}

// TestPropertiesShortcutTargetsCurrentRow pins PropertiesShortcut's own
// guarded action (see its doc comment on why it's kept despite no longer
// being wired to Ctrl+P): it targets whichever row the table's cursor is
// on, the same as pressing "i", clicking the button bar's Properties
// button, or opening Properties from the context menu after a
// right-click.
func TestPropertiesShortcutTargetsCurrentRow(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(1) // off ".." (the table's default initial selection) onto a real entry

	row, path, ok := r.panel.CurrentRowPath()
	if !ok {
		t.Fatal("setup: no current row")
	}

	r.PropertiesShortcut()

	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q, want %q", r.activePage, propertiesPage)
	}
	if r.target != path || r.targetRow != row {
		t.Errorf("target/targetRow = %q/%d, want %q/%d", r.target, r.targetRow, path, row)
	}
}

// TestPropertiesShortcutRespectsGuard pins that PropertiesShortcut's own
// guarded action stays closed — not just individually harmless — while
// the guard says no, the same as ToggleHiddenShortcut (see
// TestToggleHiddenShortcutRespectsGuard).
func TestPropertiesShortcutRespectsGuard(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.app.SetFocus(r.bashLine)
	r.PropertiesShortcut()
	if r.activePage == propertiesPage {
		t.Error("PropertiesShortcut should no-op while the bash line has focus")
	}
}

// TestPanelOnLoadRefreshesStatusBar pins the wiring itself: navigating
// the panel calls back into Root and re-renders the status bar, rather
// than it only ever reflecting whatever directory was current when
// Root was constructed.
func TestPanelOnLoadRefreshesStatusBar(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.statusBar.SetText("")

	if err := r.panel.load(dir); err != nil {
		t.Fatalf("load: %v", err)
	}

	if r.statusBar.GetText(true) == "" {
		t.Error("navigating should have refreshed the status bar via Panel.onLoad")
	}
}

// TestBashLineRunsThroughRunShellCommand pins that Enter in the bash
// line dispatches to runShellCommand (app.Suspend no-ops without a real
// screen — see TestCaptureStatusBarMouseEditClickRunsEditAction's own
// doc comment — so this only pins the wiring and the "line clears
// afterwards" behavior, not that a command actually ran).
// isolateHistoryFile points $HISTFILE at a path scoped to this test's
// own t.TempDir() — used by every test below that exercises
// runShellCommand (the only thing that writes to it — see
// appendBashHistory), so they can't contaminate each other via
// TestMain's single shared default path.
func isolateHistoryFile(t *testing.T) {
	t.Helper()
	t.Setenv("HISTFILE", filepath.Join(t.TempDir(), "history"))
}

func TestBashLineRunsThroughRunBashCommand(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	// app.Suspend is a no-op here (no real screen behind r.app — see
	// TestCaptureStatusBarMouseEditClickRunsEditAction's own doc
	// comment), so this only pins that Enter reaches runBashCommand and
	// the line clears afterwards, not that a command actually ran.
	r.bashLine.SetText("echo hello", true)
	r.bashLine.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})

	if got := r.bashLine.GetText(); got != "" {
		t.Errorf("bash line text = %q after Enter, want cleared", got)
	}
}

// TestRunBashCommandEmptyIsNoop pins that submitting a blank (or
// whitespace-only) command does nothing — no Suspend, no captured run,
// no panel reload, no error.
func TestRunBashCommandEmptyIsNoop(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.runBashCommand("   ")

	if r.activePage == errorPage {
		t.Error("an empty command should not report an error")
	}
	if len(r.bashHistory) != 0 {
		t.Errorf("bashHistory = %v, want empty — a blank command should not be recorded", r.bashHistory)
	}
}

func TestParseCdCommand(t *testing.T) {
	tests := []struct {
		in         string
		wantTarget string
		wantOK     bool
	}{
		{"cd", "", true},
		{"  cd  ", "", true}, // stray whitespace around a bare cd
		{"cd /var/log", "/var/log", true},
		{"cd -", "-", true},
		{"cd ~", "~", true},
		{"cd ~/projects", "~/projects", true},
		{"ls", "", false},
		{"cdsomething", "", false},   // a different word, not "cd"
		{"cd a b", "", false},        // too many arguments to be plain cd
		{"echo cd", "", false},       // "cd" isn't the first word
		{"cd /foo && ls", "", false}, // compound command — left alone, see parseCdCommand's own doc comment
	}
	for _, tt := range tests {
		gotTarget, gotOK := parseCdCommand(tt.in)
		if gotOK != tt.wantOK || (gotOK && gotTarget != tt.wantTarget) {
			t.Errorf("parseCdCommand(%q) = (%q, %v), want (%q, %v)", tt.in, gotTarget, gotOK, tt.wantTarget, tt.wantOK)
		}
	}
}

// TestRunShellCommandCdNavigatesPanelDirectly pins the fix for the
// user's own report: "cd" in the bash line must change the panel's own
// directory, the same as Midnight Commander's command line does —
// running it as an ordinary subshell command (as everything else on
// this line does) can't do that, since a child process's own cd has no
// way to affect the parent's displayed directory once that child exits.
// app.Suspend is a no-op in this test (no real screen behind r.app — see
// TestCaptureStatusBarMouseEditClickRunsEditAction's own doc comment),
// so if this ran through the ordinary subshell path instead of being
// intercepted, the panel's directory would stay exactly where it
// started — which is exactly what this pins against.
func TestRunShellCommandCdNavigatesPanelDirectly(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	target := filepath.Join(dir, "app-data")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.runBashCommand("cd app-data")

	if r.panel.path != target {
		t.Errorf("panel.path = %q, want %q", r.panel.path, target)
	}
	if r.activePage == errorPage {
		t.Errorf("cd to a real directory should not report an error, got: %q", r.errorView.GetText(true))
	}
	if got := r.bashLine.GetText(); got != "" {
		t.Errorf("bash line text = %q after cd, want cleared", got)
	}
}

// TestChangeDirectoryBareGoesHome pins that a bare "cd" (target == "")
// goes home, the same as a real shell.
func TestChangeDirectoryBareGoesHome(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory in this environment: %v", err)
	}

	if err := syncChangeDirectory(r, ""); err != nil {
		t.Fatalf("changeDirectory(\"\"): %v", err)
	}
	if r.panel.path != home {
		t.Errorf("panel.path = %q, want home %q", r.panel.path, home)
	}
}

// TestChangeDirectoryDashGoesToPreviousPath pins "cd -" against a real
// navigation history: two hops in, "-" should land back on the first.
func TestChangeDirectoryDashGoesToPreviousPath(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	sub := filepath.Join(dir, "app-data")
	if err := syncNavigate(r.panel, sub); err != nil {
		t.Fatalf("navigate: %v", err)
	}

	if err := syncChangeDirectory(r, "-"); err != nil {
		t.Fatalf("changeDirectory(\"-\"): %v", err)
	}
	if r.panel.path != dir {
		t.Errorf("panel.path = %q, want the previous directory %q", r.panel.path, dir)
	}
}

// TestChangeDirectoryDashWithNoHistoryErrors pins that "cd -" reports an
// error rather than silently doing nothing when there's no previous
// directory to go back to.
func TestChangeDirectoryDashWithNoHistoryErrors(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	if err := syncChangeDirectory(r, "-"); err == nil {
		t.Error("changeDirectory(\"-\") with no previous directory should return an error")
	}
}

// TestPanelPreviousPath pins Panel.previousPath directly: false with no
// history to go back to, true (and the right path) once there is.
func TestPanelPreviousPath(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	if _, ok := r.panel.previousPath(); ok {
		t.Error("previousPath should be false right after construction")
	}

	sub := filepath.Join(dir, "app-data")
	if err := syncNavigate(r.panel, sub); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	got, ok := r.panel.previousPath()
	if !ok || got != dir {
		t.Errorf("previousPath() = (%q, %v), want (%q, true)", got, ok, dir)
	}
}

// TestRunShellCommandRecordsHistory pins that every submitted command is
// appended, unconditionally — the same as a real shell, which remembers
// what was typed regardless of whether it succeeded.
func TestRunShellCommandRecordsHistory(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.runBashCommand("echo one")
	r.runBashCommand("echo two")

	want := []string{"echo one", "echo two"}
	if len(r.bashHistory) != len(want) {
		t.Fatalf("bashHistory = %v, want %v", r.bashHistory, want)
	}
	for i, w := range want {
		if r.bashHistory[i] != w {
			t.Errorf("bashHistory[%d] = %q, want %q", i, r.bashHistory[i], w)
		}
	}
	if r.bashHistoryIdx != len(r.bashHistory) {
		t.Errorf("bashHistoryIdx = %d, want %d (not currently browsing)", r.bashHistoryIdx, len(r.bashHistory))
	}
}

// TestBashHistoryUpDownNavigation pins the full readline-style
// interaction — now Ctrl+P/Ctrl+N, not Up/Down, which TextArea's own
// default handling needs for moving the cursor between lines instead
// (see captureBashLineKey's own doc comment): Ctrl+P recalls older
// entries one at a time and stops at the oldest; Ctrl+N recalls newer
// entries and restores whatever was being typed (the draft) once it
// moves past the newest one.
func TestBashHistoryUpDownNavigation(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.runBashCommand("first")
	r.runBashCommand("second")
	r.bashLine.SetText("in progress", true)

	up := tcell.NewEventKey(tcell.KeyCtrlP, 0, tcell.ModNone)
	down := tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone)

	r.captureBashLineKey(up) // -> "second" (newest), remembering "in progress" as the draft
	if got := r.bashLine.GetText(); got != "second" {
		t.Errorf("after one Ctrl+P, text = %q, want %q", got, "second")
	}

	r.captureBashLineKey(up) // -> "first" (oldest)
	if got := r.bashLine.GetText(); got != "first" {
		t.Errorf("after two Ctrl+Ps, text = %q, want %q", got, "first")
	}

	r.captureBashLineKey(up) // already at the oldest entry — stays put, does not wrap
	if got := r.bashLine.GetText(); got != "first" {
		t.Errorf("Ctrl+P past the oldest entry = %q, want it to stay at %q", got, "first")
	}

	r.captureBashLineKey(down) // -> "second"
	if got := r.bashLine.GetText(); got != "second" {
		t.Errorf("after one Ctrl+N, text = %q, want %q", got, "second")
	}

	r.captureBashLineKey(down) // -> back past the newest entry: restores the draft
	if got := r.bashLine.GetText(); got != "in progress" {
		t.Errorf("Ctrl+N past the newest entry = %q, want the draft %q restored", got, "in progress")
	}
}

// TestBashHistoryDownWithNoHistoryIsNoop pins that Ctrl+N is harmless
// when nothing has been recalled yet (no history at all, or history
// exists but Ctrl+P was never pressed).
func TestBashHistoryDownWithNoHistoryIsNoop(t *testing.T) {
	isolateHistoryFile(t)
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.bashLine.SetText("untouched", true)
	r.captureBashLineKey(tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone))

	if got := r.bashLine.GetText(); got != "untouched" {
		t.Errorf("text = %q after a stray Ctrl+N, want unchanged %q", got, "untouched")
	}
}

func TestHistoryFilePathPrefersHISTFILE(t *testing.T) {
	t.Setenv("HISTFILE", "/some/explicit/path")
	if got := historyFilePath(); got != "/some/explicit/path" {
		t.Errorf("historyFilePath() = %q, want %q", got, "/some/explicit/path")
	}
}

func TestHistoryFilePathFallsBackToBashHistory(t *testing.T) {
	t.Setenv("HISTFILE", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory in this environment: %v", err)
	}
	want := filepath.Join(home, ".bash_history")
	if got := historyFilePath(); got != want {
		t.Errorf("historyFilePath() = %q, want %q", got, want)
	}
}

// TestLoadBashHistorySkipsTimestampComments pins that bash's own
// optional "#<unix timestamp>" history-file comment lines (written when
// HISTTIMEFORMAT is set) are skipped rather than mistaken for commands,
// while an ordinary line starting with "#" some other way (a command
// that's genuinely a shell comment, or coincidentally starts with a
// word after the #) is kept.
func TestLoadBashHistorySkipsTimestampComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	content := "ls -la\n#1700000000\ncd /tmp\n#not-a-timestamp\necho hi\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got := loadBashHistory(path)
	want := []string{"ls -la", "cd /tmp", "#not-a-timestamp", "echo hi"}
	if len(got) != len(want) {
		t.Fatalf("loadBashHistory() = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("loadBashHistory()[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestLoadBashHistoryMissingFileIsEmpty(t *testing.T) {
	got := loadBashHistory(filepath.Join(t.TempDir(), "does-not-exist"))
	if len(got) != 0 {
		t.Errorf("loadBashHistory() = %v, want empty for a missing file", got)
	}
}

func TestAppendBashHistoryThenLoadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")

	if err := appendBashHistory(path, "first command"); err != nil {
		t.Fatalf("appendBashHistory: %v", err)
	}
	if err := appendBashHistory(path, "second command"); err != nil {
		t.Fatalf("appendBashHistory: %v", err)
	}

	got := loadBashHistory(path)
	want := []string{"first command", "second command"}
	if len(got) != len(want) {
		t.Fatalf("loadBashHistory() after appends = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("loadBashHistory()[%d] = %q, want %q", i, got[i], w)
		}
	}
}

// TestNewRootLoadsExistingHistory pins the end-to-end wiring: a
// pre-existing history file is what Ctrl+P recalls from the moment Root
// is constructed, before any command has been run in this session at
// all — inheriting an old session's history, not just recording a new
// one.
func TestNewRootLoadsExistingHistory(t *testing.T) {
	t.Setenv("HISTFILE", filepath.Join(t.TempDir(), "history"))
	if err := appendBashHistory(os.Getenv("HISTFILE"), "old session command"); err != nil {
		t.Fatal(err)
	}

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.captureBashLineKey(tcell.NewEventKey(tcell.KeyCtrlP, 0, tcell.ModNone))
	if got := r.bashLine.GetText(); got != "old session command" {
		t.Errorf("Ctrl+P right after startup = %q, want the pre-existing history entry %q", got, "old session command")
	}
}

// TestRefreshActivePanelHeaderGlowAdvancesTheFilterButtonWhileActive
// pins refreshActivePanelHeaderGlow's own filter-button half (see
// renderFilterMenuBtn's own doc comment on why "Nx" glows the same way
// the header's own "@" connection button already does): called again
// with connectionGlowNow at a different point in the glow's own period,
// it must actually re-render the button so the animation visibly
// advances while sitting idle with a filter active — the same
// "otherwise stuck at whatever phase happened to be current at the last
// real redraw" gap this closes for the "@" button too.
func TestRefreshActivePanelHeaderGlowAdvancesTheFilterButtonWhileActive(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.filterField.SetText("ap*") // matches something — not filterMatchesNothing

	orig := connectionGlowNow
	t.Cleanup(func() { connectionGlowNow = orig })

	connectionGlowNow = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	r.refreshActivePanelHeaderGlow()
	first := r.panel.filterMenuBtn.GetText(false)

	// Half of connectionGlowPeriod (3s) later — the glow's own peak,
	// against the first sample's own rest point, so the two colors are
	// guaranteed to actually differ rather than risking an unlucky
	// same-phase coincidence.
	connectionGlowNow = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 1, 500_000_000, time.UTC) }
	r.refreshActivePanelHeaderGlow()
	second := r.panel.filterMenuBtn.GetText(false)

	if first == second {
		t.Error("refreshActivePanelHeaderGlow did not re-render the filter button — its own glow phase never advances")
	}
}

// TestRefreshActivePanelHeaderGlowLeavesFilterButtonAloneWhenNoFilterIsActive
// is the no-op counterpart: nothing to animate, so no reason to force a
// redraw a plain, unfiltered header never needs.
func TestRefreshActivePanelHeaderGlowLeavesFilterButtonAloneWhenNoFilterIsActive(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	before := r.panel.filterMenuBtn.GetText(false)

	r.refreshActivePanelHeaderGlow()

	if got := r.panel.filterMenuBtn.GetText(false); got != before {
		t.Errorf("filterMenuBtn text changed from %q to %q with no filter active", before, got)
	}
}

// TestNotifyBadgeCountPadsToAFixedThreeColumns pins the user's own
// explicit choice: a single digit centered, two right-aligned, three
// as-is — so the badge's own width barely shifts as the count changes
// digit count. "999+" (the overflow display) is left unpadded, already
// wider than the fixed field.
func TestNotifyBadgeCountPadsToAFixedThreeColumns(t *testing.T) {
	tests := []struct {
		unread int
		want   string
	}{
		{0, " 0 "},
		{3, " 3 "},
		{23, " 23"},
		{123, "123"},
		{1500, "999+"},
	}
	for _, tt := range tests {
		if got := notifyBadgeCount(tt.unread); got != tt.want {
			t.Errorf("notifyBadgeCount(%d) = %q, want %q", tt.unread, got, tt.want)
		}
	}
}

func TestNotifyBadgeTextAtZeroIsMuted(t *testing.T) {
	got := notifyBadgeText(0, config.DefaultTheme().Resolve())
	if !strings.Contains(got, "Msgs") {
		t.Errorf("got %q, want the plain \"Msgs\" label, no glyph", got)
	}
	if !strings.Contains(got, colorTag(config.DefaultTheme().Resolve().MutedTextColor)) {
		t.Errorf("got %q, want MutedTextColor at zero unread", got)
	}
}

func TestNotifyBadgeTextWithUnreadUsesWarningColor(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	got := notifyBadgeText(3, theme)
	if !strings.Contains(got, "3") {
		t.Errorf("got %q, want it to show the count", got)
	}
	if !strings.Contains(got, colorTag(theme.WarningText)) {
		t.Errorf("got %q, want WarningText once there's at least one unread", got)
	}
}

// TestNotifyBadgeTextUsesButtonBackgroundForTheCount pins the user's
// own explicit request: the count itself reads as real button chrome,
// not just colored text.
func TestNotifyBadgeTextUsesButtonBackgroundForTheCount(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	got := notifyBadgeText(3, theme)
	if !strings.Contains(got, colorTag(theme.ButtonBackground)) {
		t.Errorf("got %q, want theme.ButtonBackground behind the count", got)
	}
}

func TestNotifyBadgeTextCapsDisplayAt999Plus(t *testing.T) {
	got := notifyBadgeText(1500, config.DefaultTheme().Resolve())
	if !strings.Contains(got, "999+") {
		t.Errorf("got %q, want the display capped at \"999+\"", got)
	}
}

// TestBuildStatusBarLocatesTheNotifyBadge pins that buildStatusBar
// actually records a real, non-empty span for the badge — the click
// target captureStatusBarMouse routes to openMessages.
func TestBuildStatusBarLocatesTheNotifyBadge(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.buildStatusBar()

	if r.notifyBadgeSpan.endCol <= r.notifyBadgeSpan.startCol {
		t.Errorf("notifyBadgeSpan = %+v, want a real, non-empty column range", r.notifyBadgeSpan)
	}
	if r.notifyBadgeSpan.run == nil {
		t.Error("notifyBadgeSpan.run is nil")
	}
}

func TestCaptureStatusBarMouseClickOnBadgeOpensMessages(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar() // populates notifyBadgeSpan against this rect's own width

	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.notifyBadgeSpan.startCol+r.notifyBadgeSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage != messagesPage {
		t.Errorf("activePage = %q, want the Messages screen after clicking the badge", r.activePage)
	}
}

func TestCaptureStatusBarMouseClickElsewhereDoesNothing(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar()

	event := tcell.NewEventMouse(0, 0, tcell.Button1, tcell.ModNone) // column 0: the leading chord/clock area, not the badge
	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage == messagesPage {
		t.Error("a click away from the badge opened the Messages screen")
	}
}

// TestClipboardClearSpanClicksClearTheClipboard pins the user's own
// explicit request: a click on the clipboard indicator's own "✕"
// clears it.
func TestClipboardClearSpanClicksClearTheClipboard(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.toggleCheckbox(2) // apple.txt
	r.copyToClipboard()
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar() // populates clipboardClearSpan against this rect's own width

	if r.clipboardClearSpan.endCol <= r.clipboardClearSpan.startCol {
		t.Fatalf("clipboardClearSpan = %+v, want a real, non-empty column range", r.clipboardClearSpan)
	}
	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.clipboardClearSpan.startCol+r.clipboardClearSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if len(r.clipboard) != 0 {
		t.Errorf("clipboard = %v, want empty after clicking the ✕", r.clipboard)
	}
}

// TestClipboardClearSpanIsEmptyWithNothingOnTheClipboard guards that a
// stale span from an earlier non-empty clipboard can never still match
// a click once the clipboard itself is empty again.
func TestClipboardClearSpanIsEmptyWithNothingOnTheClipboard(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar()

	if r.clipboardClearSpan.run != nil {
		t.Error("clipboardClearSpan has a run func with nothing on the clipboard, want the zero value")
	}
}

// TestPasteCancelSpanClickOpensAConfirmation pins the status bar's own
// "✕" on the Paste progress segment (see bgjobcancel.go's own
// confirmCancelCurrentPaste) — per the user's own explicit request, it
// always asks first rather than cancelling immediately.
func TestPasteCancelSpanClickOpensAConfirmation(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	newPasteTestJob(r, false, dir, 3)
	r.statusBar.SetRect(0, 0, 120, 1)
	r.refreshStatusBar()

	if r.pasteCancelSpan.endCol <= r.pasteCancelSpan.startCol {
		t.Fatalf("pasteCancelSpan = %+v, want a real, non-empty column range", r.pasteCancelSpan)
	}
	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.pasteCancelSpan.startCol+r.pasteCancelSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage != confirmPage {
		t.Errorf("activePage = %q, want the confirmation dialog open", r.activePage)
	}
}

// TestPasteCancelSpanPositionIsUnaffectedByCurrentFileNameLength pins
// the user's own explicit, real-world report: a click target placed
// after the current file's own name — which changes completely, for
// every single file, throughout the whole job — was effectively
// unclickable, since its column position jumped around with every new
// file. The "✕" now sits between pasteProgressPrefix and
// pasteProgressSuffix (see pasteProgressText's own doc comment), so its
// own column range must stay identical regardless of how long the
// current file's own name is.
func TestPasteCancelSpanPositionIsUnaffectedByCurrentFileNameLength(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	job := newPasteTestJob(r, false, dir, 3)
	r.statusBar.SetRect(0, 0, 160, 1)

	short := "a.txt"
	job.currentFile.Store(&short)
	r.refreshStatusBar()
	shortSpan := r.pasteCancelSpan

	long := "a-much-much-longer-file-name-than-the-one-before-it.tar.gz"
	job.currentFile.Store(&long)
	r.refreshStatusBar()
	longSpan := r.pasteCancelSpan

	if shortSpan.startCol != longSpan.startCol || shortSpan.endCol != longSpan.endCol {
		t.Errorf("pasteCancelSpan moved with the current file name: %+v (short name) vs %+v (long name), want identical", shortSpan, longSpan)
	}
}

// TestPasteCancelSpanIsEmptyWithNoPasteRunning mirrors
// TestClipboardClearSpanIsEmptyWithNothingOnTheClipboard.
func TestPasteCancelSpanIsEmptyWithNoPasteRunning(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar()

	if r.pasteCancelSpan.run != nil {
		t.Error("pasteCancelSpan has a run func with no Paste running, want the zero value")
	}
}

// TestRsyncCancelSpanClickOpensAConfirmation mirrors
// TestPasteCancelSpanClickOpensAConfirmation for the rsync segment.
func TestRsyncCancelSpanClickOpensAConfirmation(t *testing.T) {
	r := newTestRootForRsyncJob(t)
	ctx, cancel := context.WithCancel(context.Background())
	r.rsync.Job = &rsyncJob{ctx: ctx, cancel: cancel}
	r.statusBar.SetRect(0, 0, 120, 1)
	r.refreshStatusBar()

	if r.rsync.CancelSpan.endCol <= r.rsync.CancelSpan.startCol {
		t.Fatalf("rsync.CancelSpan = %+v, want a real, non-empty column range", r.rsync.CancelSpan)
	}
	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.rsync.CancelSpan.startCol+r.rsync.CancelSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage != confirmPage {
		t.Errorf("activePage = %q, want the confirmation dialog open", r.activePage)
	}
	r.cancelRsyncJob() // don't leave a real rsync process running past this test
}

// TestRsyncCancelSpanIsEmptyWithNoRsyncRunning mirrors
// TestClipboardClearSpanIsEmptyWithNothingOnTheClipboard.
func TestRsyncCancelSpanIsEmptyWithNoRsyncRunning(t *testing.T) {
	r := newTestRootForRsyncJob(t)
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar()

	if r.rsync.CancelSpan.run != nil {
		t.Error("rsync.CancelSpan has a run func with no rsync running, want the zero value")
	}
}

// TestCompressCancelSpanClickOpensAConfirmation mirrors
// TestPasteCancelSpanClickOpensAConfirmation for the compress segment.
func TestCompressCancelSpanClickOpensAConfirmation(t *testing.T) {
	r := newTestRootForCompressJob(t)
	ctx, cancel := context.WithCancel(context.Background())
	r.compress.Job = &compressJob{ctx: ctx, cancel: cancel, verb: "Compressing", label: "test.zip"}
	r.statusBar.SetRect(0, 0, 120, 1)
	r.refreshStatusBar()

	if r.compress.CancelSpan.endCol <= r.compress.CancelSpan.startCol {
		t.Fatalf("compress.CancelSpan = %+v, want a real, non-empty column range", r.compress.CancelSpan)
	}
	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.compress.CancelSpan.startCol+r.compress.CancelSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage != confirmPage {
		t.Errorf("activePage = %q, want the confirmation dialog open", r.activePage)
	}
	r.cancelCompressJob() // don't leave a real process running past this test
}

// TestCompressCancelSpanIsEmptyWithNoCompressRunning mirrors
// TestClipboardClearSpanIsEmptyWithNothingOnTheClipboard.
func TestCompressCancelSpanIsEmptyWithNoCompressRunning(t *testing.T) {
	r := newTestRootForCompressJob(t)
	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar()

	if r.compress.CancelSpan.run != nil {
		t.Error("compress.CancelSpan has a run func with no Compress/Extract running, want the zero value")
	}
}

func TestMailBadgeTextAtZeroIsMuted(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	got := mailBadgeText(0, theme)
	if !strings.Contains(got, "0") {
		t.Errorf("got %q, want it to show 0", got)
	}
	if !strings.Contains(got, colorTag(theme.MutedTextColor)) {
		t.Errorf("got %q, want MutedTextColor at zero unread", got)
	}
}

func TestMailBadgeTextWithUnreadUsesWarningColor(t *testing.T) {
	theme := config.DefaultTheme().Resolve()
	got := mailBadgeText(3, theme)
	if !strings.Contains(got, "3") {
		t.Errorf("got %q, want it to show the count", got)
	}
	if !strings.Contains(got, colorTag(theme.WarningText)) {
		t.Errorf("got %q, want WarningText once there's at least one unread", got)
	}
}

func TestMailBadgeTextCapsDisplayAt999Plus(t *testing.T) {
	got := mailBadgeText(1500, config.DefaultTheme().Resolve())
	if !strings.Contains(got, "999+") {
		t.Errorf("got %q, want the display capped at \"999+\"", got)
	}
}

func TestBuildStatusBarLeavesMailBadgeEmptyWithNoPathConfigured(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.settings.MailMaildirPath = ""

	r.buildStatusBar()

	if r.mailBadgeSpan.run != nil {
		t.Error("mailBadgeSpan has a run func with no Maildir path configured, want the zero value")
	}
}

func TestBuildStatusBarLeavesMailBadgeEmptyOnAReadError(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.settings.MailMaildirPath = "/does/not/exist"
	orig := mailUnreadCount
	t.Cleanup(func() { mailUnreadCount = orig })
	mailUnreadCount = func(string) (int, error) { return 0, os.ErrNotExist }

	r.buildStatusBar()

	if r.mailBadgeSpan.run != nil {
		t.Error("mailBadgeSpan has a run func despite a read error, want the zero value")
	}
}

func TestBuildStatusBarLocatesTheMailBadgeWhenConfigured(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.settings.MailMaildirPath = "/some/maildir"
	orig := mailUnreadCount
	t.Cleanup(func() { mailUnreadCount = orig })
	mailUnreadCount = func(string) (int, error) { return 5, nil }

	r.buildStatusBar()

	if r.mailBadgeSpan.endCol <= r.mailBadgeSpan.startCol {
		t.Errorf("mailBadgeSpan = %+v, want a real, non-empty column range", r.mailBadgeSpan)
	}
	if r.mailBadgeSpan.run == nil {
		t.Error("mailBadgeSpan.run is nil")
	}
}

func TestCaptureStatusBarMouseClickOnMailBadgeLaunchesMail(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.settings.MailMaildirPath = "/some/maildir"
	origCount := mailUnreadCount
	t.Cleanup(func() { mailUnreadCount = origCount })
	mailUnreadCount = func(string) (int, error) { return 2, nil }
	isolateMailDetection(t) // nothing installed — clicking must reach openMail's own "not found" path

	r.statusBar.SetRect(0, 0, 80, 1)
	r.refreshStatusBar() // populates mailBadgeSpan against this rect's own width

	rectX, _, _, _ := r.statusBar.GetInnerRect()
	x := rectX + (r.mailBadgeSpan.startCol+r.mailBadgeSpan.endCol)/2
	event := tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone)

	r.captureStatusBarMouse(tview.MouseLeftClick, event)

	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want the \"no mail client found\" notice after clicking the badge", r.activePage)
	}
}

// TestBuildStatusBarShowsLabelOnCursorRow pins the "zl" chord's own
// status-bar companion: a label set on whatever row the cursor is on
// shows up as its own swatch-plus-name segment.
func TestBuildStatusBarShowsLabelOnCursorRow(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	path := filepath.Join(dir, "apple.txt")
	if err := r.labels.Set(path, 5); err != nil {
		t.Fatalf("Set: %v", err)
	}
	r.panel.focusRow(2) // apple.txt — see fixtureDir

	got := r.buildStatusBar()
	want := r.settings.LabelName(5)
	if !strings.Contains(got, want) {
		t.Errorf("status bar = %q, want it to contain the label's own name %q", got, want)
	}
}

// TestBuildStatusBarOmitsLabelForUnlabeledRow pins the common case:
// the cursor sitting on an ordinary, unlabeled row shows nothing extra.
func TestBuildStatusBarOmitsLabelForUnlabeledRow(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.focusRow(2) // apple.txt, never labeled

	if label, ok := labelStatusBarText(r.panel, r.theme, r.settings); ok {
		t.Errorf("labelStatusBarText = (%q, true), want ok=false for an unlabeled row", label)
	}
}

// TestBuildStatusBarLabelToggleHidesOnlyThatSegment pins
// status_bar_show_label's own independence from every other segment —
// the same guarantee TestBuildStatusBarEachSegmentToggleHidesOnlyThatSegment
// already pins for the others, kept separate since this one needs its
// own labeled-row setup first.
func TestBuildStatusBarLabelToggleHidesOnlyThatSegment(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	path := filepath.Join(dir, "apple.txt")
	if err := r.labels.Set(path, 5); err != nil {
		t.Fatalf("Set: %v", err)
	}
	r.panel.focusRow(2)
	want := r.settings.LabelName(5)

	before := r.buildStatusBar()
	if !strings.Contains(before, want) {
		t.Fatalf("setup: status bar should already contain %q:\n%s", want, before)
	}

	r.settings.StatusBarShowLabel = false
	after := r.buildStatusBar()
	if strings.Contains(after, want) {
		t.Errorf("status_bar_show_label off: status bar still contains %q:\n%s", want, after)
	}
	if !strings.Contains(after, r.currentUser) {
		t.Errorf("toggling off the label segment also removed an unrelated segment:\n%s", after)
	}
}

// TestLabelStatusBarTextExcludesDotDotRow pins the same rendering
// exclusion rowLabelBackground already enforces (see its own doc
// comment): the ".." row's own path is a real, otherwise-labelable
// directory (the parent), but the row itself must never show a label.
func TestLabelStatusBarTextExcludesDotDotRow(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "sub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	if err := r.labels.Set(parent, 2); err != nil {
		t.Fatalf("Set: %v", err)
	}
	r.panel.focusRow(0) // ".."

	if label, ok := labelStatusBarText(r.panel, r.theme, r.settings); ok {
		t.Errorf("labelStatusBarText on \"..\" = (%q, true), want ok=false", label)
	}
}

// TestBuildStatusBarLabelIsTheFirstSegmentWithoutClipboard pins the
// user's own explicit request: with nothing on the clipboard, the
// cursor row's own color label is the very first thing on the line —
// ahead of username, disk, everything.
func TestBuildStatusBarLabelIsTheFirstSegmentWithoutClipboard(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	path := filepath.Join(dir, "apple.txt")
	if err := r.labels.Set(path, 5); err != nil {
		t.Fatalf("Set: %v", err)
	}
	r.panel.focusRow(2) // apple.txt — see fixtureDir

	got := r.buildStatusBar()
	labelName := r.settings.LabelName(5)
	labelIdx := strings.Index(got, labelName)
	if labelIdx < 0 {
		t.Fatalf("status bar = %q, want it to contain the label's own name %q", got, labelName)
	}
	userIdx := strings.Index(got, r.currentUser)
	if userIdx >= 0 && labelIdx > userIdx {
		t.Errorf("label at %d, username at %d — want the label first, with nothing on the clipboard", labelIdx, userIdx)
	}
}

// TestBuildStatusBarLabelIsSecondSegmentWithClipboardActive pins the
// other half of the same request: once something is actually on the
// clipboard (Copy/Cut), that segment's own urgency wins the very first
// spot, and the color label moves to second place right behind it —
// still ahead of everything else.
func TestBuildStatusBarLabelIsSecondSegmentWithClipboardActive(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	path := filepath.Join(dir, "apple.txt")
	if err := r.labels.Set(path, 5); err != nil {
		t.Fatalf("Set: %v", err)
	}
	r.panel.focusRow(2) // apple.txt — see fixtureDir
	r.target = path     // clipboardTargets() falls back to r.target, not the bare cursor
	r.copyToClipboard()

	got := r.buildStatusBar()
	labelName := r.settings.LabelName(5)
	labelIdx := strings.Index(got, labelName)
	if labelIdx < 0 {
		t.Fatalf("status bar = %q, want it to contain the label's own name %q", got, labelName)
	}
	clipIdx := strings.Index(got, "Copy")
	if clipIdx < 0 {
		t.Fatalf("status bar = %q, want it to contain the clipboard's own \"Copy\" indicator", got)
	}
	if labelIdx < clipIdx {
		t.Errorf("label at %d, clipboard indicator at %d — want the clipboard indicator first once something is staged", labelIdx, clipIdx)
	}
	userIdx := strings.Index(got, r.currentUser)
	if userIdx >= 0 && labelIdx > userIdx {
		t.Errorf("label at %d, username at %d — want the label still ahead of username, just behind the clipboard indicator", labelIdx, userIdx)
	}
}

// TestRefreshButtonBarSwitchesToTerminalBarWhileViewingShells pins the
// user's own explicit report: the file-browsing legend (c Copy, x Cut,
// t Tabs, ...) made no sense once a Terminal had focus, since every
// one of those keys goes straight to the remote side instead — see
// buildTerminalButtonBar's own doc comment.
func TestRefreshButtonBarSwitchesToTerminalBarWhileViewingShells(t *testing.T) {
	r := newTestRootForShells(t)
	stubShellSession(t, func() *exec.Cmd { return exec.Command("sh", "-c", "sleep 5") })

	r.openNewShellEmbedded(testShellConn("one"))
	defer func() { _ = r.shells[0].session.Close() }()

	got := r.buttonBar.GetText(true)
	if !strings.Contains(got, "Leave") {
		t.Errorf("button bar while viewing a Terminal = %q, want it to contain the Terminal bar's own \"Leave\"", got)
	}
	for _, stale := range []string{"Copy", "Tabs", "Split"} {
		if strings.Contains(got, stale) {
			t.Errorf("button bar while viewing a Terminal = %q, want it to NOT contain the file-browsing bar's own %q", got, stale)
		}
	}
}

// TestRefreshButtonBarRestoresFileBarAfterLeavingShells is the other
// half: leaving a Terminal (any path through remountPanels) must put
// the ordinary file-browsing legend back, not leave the Terminal one
// showing over the panel it no longer describes.
func TestRefreshButtonBarRestoresFileBarAfterLeavingShells(t *testing.T) {
	r := newTestRootForShells(t)
	stubShellSession(t, func() *exec.Cmd { return exec.Command("sh", "-c", "sleep 5") })

	r.openNewShellEmbedded(testShellConn("one"))
	defer func() { _ = r.shells[0].session.Close() }()

	r.viewFiles()

	got := r.buttonBar.GetText(true)
	if strings.Contains(got, "Leave") {
		t.Errorf("button bar after viewFiles = %q, want the Terminal bar's own \"Leave\" gone", got)
	}
	if !strings.Contains(got, "Copy") {
		t.Errorf("button bar after viewFiles = %q, want the ordinary file-browsing bar back", got)
	}
}

// TestBuildTerminalButtonBarAltTSpanLeaves pins that the Alt+T button
// actually runs ExitTerminalViewShortcut when clicked — not just that
// its label says "Leave" (TestRefreshButtonBarSwitchesToTerminalBarWhileViewingShells
// already covers the text).
// TestBuildTerminalButtonBarAltTSpanOpensTheSwitcher pins that the
// Alt+T button actually opens the switcher when clicked — even from
// inside an open Terminal, per the user's own explicit request that
// Alt+T always reach the switcher there, never leave outright (that's
// Ctrl+\'s own job — see TestBuildTerminalButtonBarCtrlBackslashSpanLeaves
// just below).
func TestBuildTerminalButtonBarAltTSpanOpensTheSwitcher(t *testing.T) {
	r := newTestRootForShells(t)
	stubShellSession(t, func() *exec.Cmd { return exec.Command("sh", "-c", "sleep 5") })

	r.openNewShellEmbedded(testShellConn("one"))
	defer func() { _ = r.shells[0].session.Close() }()

	_, spans := r.buildTerminalButtonBar()
	if len(spans) == 0 || spans[0].run == nil {
		t.Fatal("setup: no runnable span for the Alt+T button")
	}
	spans[0].run(r)

	if r.activePage != terminalSwitcherPage {
		t.Errorf("activePage after running the Alt+T button's own span = %q, want %q", r.activePage, terminalSwitcherPage)
	}
	if !r.viewingShells {
		t.Error("viewingShells = false after opening the switcher from inside a Terminal, want it to still be viewing")
	}
}

// TestBuildTerminalButtonBarCtrlBackslashSpanLeaves pins that Ctrl+\
// remains the one button that actually leaves outright.
func TestBuildTerminalButtonBarCtrlBackslashSpanLeaves(t *testing.T) {
	r := newTestRootForShells(t)
	stubShellSession(t, func() *exec.Cmd { return exec.Command("sh", "-c", "sleep 5") })

	r.openNewShellEmbedded(testShellConn("one"))
	defer func() { _ = r.shells[0].session.Close() }()

	_, spans := r.buildTerminalButtonBar()
	if len(spans) < 2 || spans[1].run == nil {
		t.Fatal("setup: no runnable span for the Ctrl+\\ button")
	}
	spans[1].run(r)

	if r.viewingShells {
		t.Error("viewingShells still true after running the Ctrl+\\ button's own span, want it to have left")
	}
}

// TestBuildTerminalButtonBarCtrlCHasNoRun pins that Ctrl+C's own entry
// is informational only — there's no single action a click could mean
// for a key whose real effect depends on whether the Terminal has
// already exited (see cmd/breakthrough's own dispatch).
func TestBuildTerminalButtonBarCtrlCHasNoRun(t *testing.T) {
	r := newTestRootForShells(t)
	stubShellSession(t, func() *exec.Cmd { return exec.Command("sh", "-c", "sleep 5") })

	r.openNewShellEmbedded(testShellConn("one"))
	defer func() { _ = r.shells[0].session.Close() }()

	text, spans := r.buildTerminalButtonBar()
	found := false
	for _, s := range spans {
		if strings.Contains(renderedTextAt(t, r, s.startCol, s.endCol), "Ctrl+C") {
			found = true
			if s.run != nil {
				t.Error("Ctrl+C's own span has a run func, want nil — there's no single click action for it")
			}
		}
	}
	if !found {
		t.Fatalf("no Ctrl+C span found in %q", text)
	}
}
