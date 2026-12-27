// Package acceptance checks breakthrough the way its users meet it: every
// test starts the real program in a real terminal, presses keys, reads the
// screen, and then looks at what is on disk. What it expects comes from
// docs/user-guide.md, never from the code.
//
// Two rules keep a test from passing for the wrong reason:
//
//   - What a file operation did is checked against the complete tree
//     (wantTree), never just "the file is there". That is what notices a
//     file too many, a source that disappeared, or a leftover.
//   - "Nothing happened" is only checked after something visible proved the
//     program had got the key and finished with it, and again after it quit.
package acceptance

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/hinshun/vt10x"
)

// program is the binary under test, built once by TestMain.
var program string

// patience is how long anything may take to show up. Generous: only a
// failing test ever waits this long.
const patience = 20 * time.Second

// running limits how many programs run at once, whatever -parallel says.
var running = make(chan struct{}, max(2, min(6, runtime.NumCPU())))

func TestMain(m *testing.M) { os.Exit(testMain(m)) }

func testMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "bt-acceptance-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	program = filepath.Join(dir, "breakthrough")
	// BREAKTHROUGH_BINARY tests an already built program instead, such as
	// one from a release archive.
	if given := os.Getenv("BREAKTHROUGH_BINARY"); given != "" {
		program = given
		return m.Run()
	}
	build := exec.Command("go", "build", "-o", program, "github.com/jagottsicher/breakthrough/cmd/breakthrough")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building breakthrough: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// world is one user's whole machine as far as breakthrough can tell: a home
// directory, a directory to work in, and tools that never do real harm.
// Nothing in it is shared with whoever runs the tests.
type world struct {
	t    *testing.T
	root string
	home string
	work string
	env  []string
}

// offLimits would leave the machine, change it, or ask for a password. Each
// is replaced by one that only leaves a note, and fails the test.
var offLimits = []string{
	"sudo", "su", "doas", "pkexec", "ssh", "scp", "sftp", "ssh-copy-id", "curl", "wget",
	"ufw", "nft", "iptables", "iptables-save", "systemd-run", "sshfs", "mpv",
}

func newWorld(t *testing.T, files map[string]string) *world {
	t.Helper()
	t.Parallel()
	// Not t.TempDir(): its path is too long to be shown in full.
	root, err := os.MkdirTemp("/tmp", "bt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := removeAll(root); err != nil {
			t.Error(err)
		}
	})
	if root, err = filepath.EvalSymlinks(root); err != nil { // macOS: /tmp is a link
		t.Fatal(err)
	}
	w := &world{t: t, root: root, home: filepath.Join(root, "home"), work: filepath.Join(root, "work")}
	bin := filepath.Join(root, "bin")
	for _, dir := range []string{w.home, w.work, bin, filepath.Join(root, "tmp"), filepath.Join(root, "run")} {
		w.must(os.MkdirAll(dir, 0o700))
	}
	alarm := filepath.Join(root, "off-limits")
	for _, name := range offLimits {
		script := "#!/bin/sh\necho \"" + name + " $*\" >>'" + alarm + "'\nexit 97\n"
		w.must(os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	}
	t.Cleanup(func() {
		if calls, err := os.ReadFile(alarm); err == nil {
			t.Errorf("a program that is off limits was called:\n%s", calls)
		}
	})
	t.Cleanup(func() {
		if report, err := os.ReadFile(filepath.Join(w.home, ".local", "state", "breakthrough", "crash.log")); err == nil {
			t.Errorf("breakthrough crashed:\n%s", report)
		}
	})
	// The complete environment, on purpose: nothing of the caller's own
	// (HOME, SSH_AUTH_SOCK, API keys, ...) may get through.
	w.env = []string{
		"HOME=" + w.home,
		"XDG_CONFIG_HOME=" + filepath.Join(w.home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(w.home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(w.home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(w.home, ".cache"),
		"XDG_RUNTIME_DIR=" + filepath.Join(root, "run"),
		"TMPDIR=" + filepath.Join(root, "tmp"),
		"PATH=" + bin + ":/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin",
		"SHELL=/bin/bash",
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
		"USER=tester",
		"EDITOR=" + filepath.Join(bin, "editor"),
		"VISUAL=" + filepath.Join(bin, "editor"),
		"GIT_CONFIG_NOSYSTEM=1",
	}
	// Only asked for cloud remotes and pull requests: there are none.
	for _, name := range []string{"rclone", "gh"} {
		w.must(os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho '[]'\n"), 0o700))
	}
	w.must(os.WriteFile(filepath.Join(bin, "editor"), []byte("#!/bin/sh\necho edited >>\"$1\"\n"), 0o700))
	w.add(files)
	return w
}

// removeAll also gets rid of directories a test made read-only.
func removeAll(root string) error {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	return os.RemoveAll(root)
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// add creates files below the work directory. A name ending in "/" is a
// directory; content starting with "-> " makes it a symlink.
func (w *world) add(files map[string]string) {
	w.t.Helper()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path, content := filepath.Join(w.work, name), files[name]
		if strings.HasSuffix(name, "/") {
			w.must(os.MkdirAll(path, 0o755))
			continue
		}
		w.must(os.MkdirAll(filepath.Dir(path), 0o755))
		if target, isLink := strings.CutPrefix(content, "-> "); isLink {
			w.must(os.Symlink(target, path))
			continue
		}
		w.must(os.WriteFile(path, []byte(content), 0o644))
	}
}

// config writes the user's own configuration file. The time for the second
// key of a chord is always the longest there is: a busy machine can take
// more than the default four seconds from one key to the next.
func (w *world) config(lines ...string) {
	w.t.Helper()
	dir := filepath.Join(w.home, ".config", "breakthrough")
	w.must(os.MkdirAll(dir, 0o700))
	lines = append([]string{"chord_timeout_ms = 10000"}, lines...)
	w.must(os.WriteFile(filepath.Join(dir, "config"), []byte(strings.Join(lines, "\n")+"\n"), 0o600))
}

// path is the absolute path of something in the work directory.
func (w *world) path(name string) string { return filepath.Join(w.work, name) }

func (w *world) read(name string) string {
	w.t.Helper()
	data, err := os.ReadFile(w.path(name))
	w.must(err)
	return string(data)
}

// run runs a real tool in the work directory, to prepare or to verify.
func (w *world) run(name string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = w.work, w.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// needs skips the test where a tool the feature relies on isn't installed.
func needs(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// tree describes everything below dir in the notation add takes: content
// for a file, "-> target" for a symlink, "" for a directory ("name/").
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		switch {
		case d.IsDir():
			found[name+"/"] = ""
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			found[name] = "-> " + target
			return err
		case d.Type().IsRegular():
			data, err := os.ReadFile(path)
			found[name] = string(data)
			return err
		default:
			found[name] = d.Type().String()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (w *world) tree() map[string]string {
	w.t.Helper()
	return tree(w.t, w.work)
}

func brief(content string) string {
	if len(content) > 200 {
		return fmt.Sprintf("%d bytes with SHA-256 %x", len(content), sha256.Sum256([]byte(content)))
	}
	return fmt.Sprintf("%q", content)
}

// differences lists what is missing, unexpected, or changed.
func differences(got, want map[string]string) []string {
	var diff []string
	for name, content := range want {
		if now, ok := got[name]; !ok {
			diff = append(diff, fmt.Sprintf("missing: %q", name))
		} else if now != content {
			diff = append(diff, fmt.Sprintf("changed: %q is %s, want %s", name, brief(now), brief(content)))
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			diff = append(diff, fmt.Sprintf("unexpected: %q", name))
		}
	}
	slices.Sort(diff)
	return diff
}

// with returns a copy of files with the given changes; a nil-like "\x00"
// content removes a name.
func with(files map[string]string, changes map[string]string) map[string]string {
	out := maps.Clone(files)
	for name, content := range changes {
		if content == gone {
			delete(out, name)
		} else {
			out[name] = content
		}
	}
	return out
}

const gone = "\x00"

// withDirs adds the directories the given files are in, so that a test can
// describe a tree without spelling them out.
func withDirs(files map[string]string) map[string]string {
	out := maps.Clone(files)
	for name := range files {
		for dir := filepath.Dir(strings.TrimSuffix(name, "/")); dir != "."; dir = filepath.Dir(dir) {
			out[dir+"/"] = ""
		}
	}
	return out
}

// wantTree waits until the work directory holds exactly files.
func (w *world) wantTree(files map[string]string) {
	w.t.Helper()
	want := withDirs(files)
	var diff []string
	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		if diff = differences(w.tree(), want); len(diff) == 0 {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("the files are not as expected:\n  %s", strings.Join(diff, "\n  "))
		}
	}
}

// app is one running breakthrough and the terminal it runs in.
type app struct {
	*world
	term    vt10x.Terminal
	tty     *os.File
	cmd     *exec.Cmd
	cols    int
	rows    int
	output  atomic.Int64 // when the program last wrote something, Unix nanoseconds
	clicked time.Time
	exited  chan struct{}
	exitErr error
}

// open starts breakthrough in the work directory, in a 100x30 terminal.
func (w *world) open(args ...string) *app {
	w.t.Helper()
	return w.openSized(100, 30, args...)
}

func (w *world) openSized(cols, rows int, args ...string) *app {
	w.t.Helper()
	a := w.start(cols, rows, args...)
	a.waitFor("the file list", func(s string) bool { return strings.Contains(s, "Name") && strings.Contains(s, "..") })
	return a
}

// start is openSized without waiting for the file list.
func (w *world) start(cols, rows int, args ...string) *app {
	w.t.Helper()
	if _, err := os.Stat(filepath.Join(w.home, ".config", "breakthrough", "config")); err != nil {
		w.config()
	}
	running <- struct{}{}
	cmd := exec.Command(program, args...)
	cmd.Dir, cmd.Env = w.work, w.env
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		<-running
		w.t.Fatal(err)
	}
	a := &app{world: w, tty: tty, cmd: cmd, cols: cols, rows: rows, exited: make(chan struct{})}
	a.term = vt10x.New(vt10x.WithSize(cols, rows), vt10x.WithWriter(tty))
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		in := bufio.NewReader(tty)
		for a.term.Parse(in) == nil {
			a.output.Store(time.Now().UnixNano())
		}
	}()
	go func() {
		a.exitErr = cmd.Wait()
		close(a.exited)
		<-running
	}()
	w.t.Cleanup(func() {
		if w.t.Failed() {
			w.t.Logf("the screen at the end:\n%s", a.screen())
		}
		select {
		case <-a.exited:
		default:
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-a.exited
		}
		_ = tty.Close()
		<-drained
	})
	return a
}

// screen is what the user sees, one line per row.
func (a *app) screen() string {
	a.term.Lock()
	defer a.term.Unlock()
	var b strings.Builder
	for y := range a.rows {
		var line strings.Builder
		for x := range a.cols {
			if c := a.term.Cell(x, y).Char; c != 0 {
				line.WriteRune(c)
			} else {
				line.WriteByte(' ')
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

func (a *app) hasExited() bool {
	select {
	case <-a.exited:
		return true
	default:
		return false
	}
}

func (a *app) waitFor(what string, ok func(screen string) bool) {
	a.t.Helper()
	for deadline := time.Now().Add(patience); !ok(a.screen()); time.Sleep(10 * time.Millisecond) {
		if a.hasExited() {
			a.t.Fatalf("breakthrough ended (%v) while waiting for %s", a.exitErr, what)
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("waited in vain for %s", what)
		}
	}
}

var lineBreak = regexp.MustCompile(`\s*\n\s*`)

// shows also finds text a dialog wrapped onto its next line, which depends
// on how long the paths in it are.
func shows(screen, text string) bool {
	return strings.Contains(screen, text) || strings.Contains(lineBreak.ReplaceAllString(screen, " "), text)
}

// see waits until every one of texts is on the screen.
func (a *app) see(texts ...string) {
	a.t.Helper()
	for _, text := range texts {
		a.waitFor(fmt.Sprintf("%q on the screen", text), func(s string) bool { return shows(s, text) })
	}
}

// notSee waits until none of texts is on the screen any more.
func (a *app) notSee(texts ...string) {
	a.t.Helper()
	for _, text := range texts {
		a.waitFor(fmt.Sprintf("%q to disappear", text), func(s string) bool { return !shows(s, text) })
	}
}

var keys = map[string]string{
	"Enter": "\r", "Esc": "\x1b", "Tab": "\t", "Shift+Tab": "\x1b[Z", "Space": " ", "Backspace": "\x7f",
	"Up": "\x1bOA", "Down": "\x1bOB", "Right": "\x1bOC", "Left": "\x1bOD", "Home": "\x1bOH", "End": "\x1bOF",
	"PgUp": "\x1b[5~", "PgDn": "\x1b[6~", "Delete": "\x1b[3~", "Shift+Down": "\x1b[1;2B", "Shift+Up": "\x1b[1;2A",
	"Ctrl+Q": "\x11", "Ctrl+C": "\x03", "Ctrl+T": "\x14", "Ctrl+U": "\x15", "Ctrl+A": "\x01", "Ctrl+J": "\n",
	"Alt+1": "\x1b1", "Alt+2": "\x1b2", "Alt+3": "\x1b3",
}

// press sends keys one at a time, each after the program is done drawing
// its answer to the one before. A name from the keys table, or the
// character itself.
func (a *app) press(names ...string) {
	a.t.Helper()
	for _, name := range names {
		seq, ok := keys[name]
		if !ok {
			if len([]rune(name)) != 1 {
				a.t.Fatalf("no such key: %q", name)
			}
			seq = name
		}
		a.send(seq)
		if name == "Esc" {
			// A terminal can't tell Escape from the start of a longer
			// sequence except by nothing following it for a while.
			time.Sleep(120 * time.Millisecond)
		}
		a.settle()
	}
}

// write types text into whatever field has the focus.
func (a *app) write(text string) {
	a.t.Helper()
	a.send(text)
	a.settle()
}

func (a *app) send(s string) {
	a.t.Helper()
	a.output.Store(time.Now().UnixNano())
	if _, err := a.tty.WriteString(s); err != nil {
		a.t.Fatalf("typing %q: %v (exited: %v)", s, err, a.hasExited())
	}
}

// settle waits for a moment without output. It only makes tests quicker to
// write, it proves nothing: what matters is always checked with see,
// notSee, or wantTree, which wait for as long as it takes.
func (a *app) settle() {
	a.settleFor(40 * time.Millisecond)
}

func (a *app) settleFor(quiet time.Duration) {
	for deadline := time.Now().Add(time.Second + quiet); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if time.Since(time.Unix(0, a.output.Load())) > quiet {
			return
		}
	}
}

// replace clears the focused field and types text instead.
func (a *app) replace(text string) {
	a.t.Helper()
	a.press("End", "Ctrl+U")
	a.write(text)
}

// cursorColor is the background of the focused pane's own selected row in
// the default color scheme; the other pane's is dimmed.
const cursorColor = vt10x.Color(30)

// pane is the file list that has the keyboard: the screen rows of its
// entries, cut to its own part of the screen, and the cursor's index in it.
func (a *app) pane() (rows []string, cursor int) {
	lines := strings.Split(a.screen(), "\n")
	a.term.Lock()
	defer a.term.Unlock()
	left, cursor := -1, -1
	for y := 2; y < a.rows-2 && cursor < 0; y++ {
		for x := range a.cols - 3 {
			if a.term.Cell(x, y).BG == cursorColor && a.term.Cell(x+3, y).BG == cursorColor {
				left, cursor = x, y-2
				break
			}
		}
	}
	if cursor < 0 {
		return nil, -1
	}
	if left > 2 { // the second pane, whose first column isn't highlighted
		left = max(0, left-2)
	} else {
		left = 0
	}
	for y := 2; y < a.rows-2; y++ {
		line := []rune(lines[y])
		if len(line) <= left {
			break
		}
		rows = append(rows, string(line[left:]))
	}
	return rows, cursor
}

var entryRow = regexp.MustCompile(`^\s*[○●]?\s*\S?\s+(.*?)\s*(│.*)?$`)

// entries lists the names in the focused pane, as shown, ".." left out.
func (a *app) entries() []string {
	rows, _ := a.pane()
	var names []string
	for _, row := range rows {
		m := entryRow.FindStringSubmatch(row)
		if m == nil || !strings.Contains(row, "│") {
			break
		}
		if m[1] != "../" {
			names = append(names, m[1])
		}
	}
	return names
}

// lists waits until the focused pane shows exactly these names, in order.
func (a *app) lists(names ...string) {
	a.t.Helper()
	var got []string
	for deadline := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		if got = a.entries(); slices.Equal(got, names) {
			return
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("the list shows %q, want %q", got, names)
		}
	}
}

// on moves the cursor onto the entry called name ("dir/" for a directory).
func (a *app) on(name string) {
	a.t.Helper()
	target := -1
	a.waitFor(fmt.Sprintf("%q in the list", name), func(string) bool {
		rows, cursor := a.pane()
		target = slices.IndexFunc(rows, func(row string) bool {
			m := entryRow.FindStringSubmatch(row)
			return m != nil && (m[1] == name || strings.HasPrefix(m[1], name+" -> "))
		})
		return cursor >= 0 && target >= 0
	})
	_, cursor := a.pane()
	for ; cursor < target; cursor++ {
		a.press("Down")
	}
	for ; cursor > target; cursor-- {
		a.press("Up")
	}
	a.waitFor(fmt.Sprintf("the cursor on %q", name), func(string) bool {
		_, now := a.pane()
		return now == target
	})
}

// enter opens the directory called name.
func (a *app) enter(name string) {
	a.t.Helper()
	a.on(name + "/")
	a.press("Enter")
	a.waitFor("the inside of "+name, func(s string) bool {
		header, _, _ := strings.Cut(s, "\n")
		return strings.Contains(header, "/"+name+" ")
	})
}

// mark checks entries for a bulk action.
func (a *app) mark(names ...string) {
	a.t.Helper()
	for _, name := range names {
		a.on(name)
		a.press("Space")
	}
	a.waitFor(fmt.Sprintf("%d marks", len(names)), func(s string) bool { return strings.Count(s, "●") >= len(names) })
}

// dismiss expects a message, and that Escape gets rid of it.
func (a *app) dismiss(message string) {
	a.t.Helper()
	a.see(message)
	a.press("Esc")
	a.notSee(message)
}

// row finds a dialog's own line, which may have the file list to its left
// and right.
func (a *app) row(label string) int {
	return a.lineWith(`(^\s?|\s\s)` + regexp.QuoteMeta(label) + `(\s\s|$)`)
}

// choose picks an answer from a dialog's list; first is its topmost one.
func (a *app) choose(first, answer string) {
	a.t.Helper()
	a.waitFor("the answers "+first+", "+answer, func(string) bool { return a.row(first) >= 0 && a.row(answer) >= 0 })
	steps := a.row(answer) - a.row(first)
	a.press("Home")
	for range steps {
		a.press("Down")
	}
	a.press("Enter")
}

// completeFrame is how long to wait before looking for a place to click. A
// dialog arrives in pieces, and its title, which often says the same as its
// button, comes first.
const completeFrame = 200 * time.Millisecond

// click presses the left mouse button on the first place text is shown, the
// rightmost one in its row: a dialog's title and buttons repeat words.
func (a *app) click(text string) {
	a.t.Helper()
	a.see(text)
	a.settleFor(completeFrame)
	for y, line := range strings.Split(a.screen(), "\n") {
		if x := strings.LastIndex(line, text); x >= 0 {
			a.clickAt(len([]rune(line[:x])), y)
			return
		}
	}
}

// clickButton is click for a button, which stands alone between spaces.
func (a *app) clickButton(label string) {
	a.t.Helper()
	button := regexp.MustCompile(`(?:^\s?|\s\s)` + regexp.QuoteMeta(label) + `(?:\s\s|$)`)
	a.waitFor("the button "+label, func(s string) bool { return button.MatchString(s) })
	a.settleFor(completeFrame)
	lines := strings.Split(a.screen(), "\n")
	for y := len(lines) - 1; y >= 0; y-- { // buttons are at the bottom
		if at := button.FindStringIndex(lines[y]); at != nil {
			x := at[0] + strings.Index(lines[y][at[0]:], label)
			a.clickAt(len([]rune(lines[y][:x])), y)
			return
		}
	}
}

func (a *app) clickAt(x, y int) {
	a.t.Helper()
	// Two clicks in quick succession are a double-click, wherever they land.
	time.Sleep(time.Until(a.clicked.Add(600 * time.Millisecond)))
	a.clicked = time.Now()
	a.send(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1))
	a.settle()
}

// quit leaves the way a user does and expects a clean end.
func (a *app) quit() {
	a.t.Helper()
	const running = "still running. Cancel it and quit"
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		a.press("q")
		a.waitFor("the question about quitting", func(s string) bool {
			return shows(s, running) || a.row("Quit breakthrough") >= 0
		})
		if !shows(a.screen(), running) {
			break
		}
		// The files can be complete a moment before the job that wrote
		// them is. One that never ends is a failure.
		if time.Now().After(deadline) {
			a.t.Fatal("a job doesn't end")
		}
		a.press("Esc")
		a.notSee(running)
	}
	a.choose("Quit breakthrough", "Quit breakthrough")
	a.wantExit(0)
}

// wantUnchanged proves that nothing happened: whatever was still on its way
// is done once the program has quit.
func (a *app) wantUnchanged(files map[string]string) {
	a.t.Helper()
	a.quit()
	if diff := differences(a.tree(), withDirs(files)); len(diff) > 0 {
		a.t.Fatalf("something was changed:\n  %s", strings.Join(diff, "\n  "))
	}
}

// wantExactly is wantTree, checked again after quitting: right in between
// but wrong in the end doesn't count.
func (a *app) wantExactly(files map[string]string) {
	a.t.Helper()
	a.wantTree(files)
	a.wantUnchanged(files)
}

func (a *app) wantExit(code int) {
	a.t.Helper()
	select {
	case <-a.exited:
	case <-time.After(patience):
		a.t.Fatal("breakthrough is still running")
	}
	got := 0
	var exit *exec.ExitError
	if errors.As(a.exitErr, &exit) {
		got = exit.ExitCode()
	} else if a.exitErr != nil {
		a.t.Fatal(a.exitErr)
	}
	if got != code {
		a.t.Errorf("exit status %d, want %d", got, code)
	}
}

// lineWith returns the first screen row matching pattern, or -1.
func (a *app) lineWith(pattern string) int {
	re := regexp.MustCompile(pattern)
	return slices.IndexFunc(strings.Split(a.screen(), "\n"), re.MatchString)
}
