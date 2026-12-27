// Command breakthrough is the entry point of the breakthrough TUI file
// manager — see internal/ui.Root for what it actually shows (see also
// docs/whitepaper.md for the overall concept and vision).
//
// The initial directory is the process's working directory unless a path
// is given on the command line, e.g. "breakthrough /var/log" — see
// startDir. That directory also becomes the header's Start button target.
// "breakthrough --version" (or "-v") prints version information instead
// of starting the TUI — see the version/commit/date/builtBy vars below.
// "breakthrough --help" (or "-h") prints the command line usage; any other
// flag is refused — see unknownFlag.
// "breakthrough --debug" redirects this process's own stderr to a log
// file for the whole run instead of starting normally — see
// enableDebugMode (debug.go) — a real, user-reported crash that came
// back as only a single, truncated stack frame is what this is for: a
// panic in one of this app's own background goroutines takes the whole
// process down without ever restoring the terminal first (see
// internal/ui/crash.go's own doc comment for the full, hand-verified
// reasoning), easy to miss on a broken terminal even when it prints in
// full — a durable log file survives that regardless.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/memlimit"
	"github.com/jagottsicher/breakthrough/internal/ui"
)

// version, commit, date, and builtBy are set via "go build -ldflags -X
// ..." by the release pipeline (see .goreleaser.yaml, which relies on
// exactly these four names existing here). builtBy stays "source" for
// any other build, always accurately — nothing else ever sets it. The
// other three would likewise stay at these bare, uninformative literals
// for a plain "go build ./..." too, if applyDevBuildVersion's own init
// call below didn't step in first: it overwrites version/commit/date
// from the binary's own embedded VCS info whenever version is still
// exactly this literal "dev", so a contributor's own ordinary build
// reports a real commit and dirty-tree flag instead — see version.go
// for the full reasoning.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
	builtBy = "source"
)

// usage is what --help prints. Kept to the command line itself; the keys
// are documented in the application's own help and in the manual page.
const usage = `Usage: breakthrough [--debug] [PATH]
       breakthrough --version | --help

A mouse-and-menu-driven file manager for the terminal.

  PATH           directory to open (default: the current directory)
      --debug    write stderr, including any crash, to a log file
  -v, --version  print version information and exit
  -h, --help     print this help and exit

Press ? inside breakthrough for all keys, Ctrl+Q to quit.
`

// unknownFlag returns the first argument that looks like a flag but isn't
// one, or "". Starting anyway would hide a typo ("--degub") behind a TUI
// that quietly does something else than what was asked for.
func unknownFlag(args []string) string {
	known := []string{"--debug", "--version", "-v", "--help", "-h"}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && !slices.Contains(known, arg) {
			return arg
		}
	}
	return ""
}

func main() {
	if flag := unknownFlag(os.Args[1:]); flag != "" {
		fmt.Fprintf(os.Stderr, "breakthrough: unknown option %q (a directory of that name can be opened as %q)\n\n%s", flag, "./"+flag, usage)
		os.Exit(2)
	}
	if slices.Contains(os.Args[1:], "--help") || slices.Contains(os.Args[1:], "-h") {
		fmt.Print(usage)
		return
	}
	if slices.Contains(os.Args[1:], "--version") || slices.Contains(os.Args[1:], "-v") {
		fmt.Printf("breakthrough %s (commit %s, built %s by %s)\n", version, commit, date, builtBy)
		return
	}

	if slices.Contains(os.Args[1:], "--debug") {
		logPath, err := enableDebugMode()
		if err != nil {
			fmt.Fprintln(os.Stderr, "breakthrough: --debug:", err)
			os.Exit(1)
		}
		// To the real, still-unredirected stdout — enableDebugMode
		// already moved stderr to logPath by this point, so this is the
		// last thing that'll actually reach the visible terminal until
		// the TUI itself takes over the screen.
		fmt.Println("breakthrough: debug mode — stderr (including any crash) is being written to", logPath)
	}

	// Catches a panic on the main goroutine — a key handler, a mouse
	// handler, a draw callback, tview's own event loop — which is the
	// one place internal/ui's safeGo cannot reach.
	//
	// Without this such a crash left no evidence anywhere: tview's Run
	// restores the terminal and re-panics, so the traceback goes to a
	// stderr that has just been switched out of the alternate screen
	// buffer and is usually scrolled away or wiped before it can be
	// read, and nothing writes it to a file. A real, regularly
	// reproducible crash was consequently undiagnosable.
	//
	// Deliberately not an attempt to keep going: see ui.ReportPanic.
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		path := ui.ReportPanic("main", rec)
		fmt.Fprintf(os.Stderr, "\nbreakthrough: internal error: %v\n", rec)
		if path != "" {
			fmt.Fprintf(os.Stderr, "A full report was written to %s\n", path)
			fmt.Fprintln(os.Stderr, "Please include it when reporting this: https://github.com/jagottsicher/breakthrough/issues")
		}
		// The stack to stderr as well as to the log: someone watching a
		// terminal that did keep its scrollback should not have to go
		// find a file to see what happened.
		fmt.Fprintf(os.Stderr, "\n%s", debug.Stack())
		os.Exit(2)
	}()

	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "breakthrough:", err)
		os.Exit(1)
	}
}

func run() error {
	// A soft process-wide memory ceiling, from the host's own total
	// RAM — see memlimit's own package doc for why: a real,
	// user-reported case where opening a multi-million-entry log
	// family under WSL2 hit an OOM kill rather than ever giving the
	// GC a chance to collect harder first. A no-op wherever
	// /proc/meminfo isn't available (every non-Linux platform).
	memlimit.Apply()

	start, err := startDir()
	if err != nil {
		return err
	}
	explicitDir := startDirWasGiven()

	// EnablePaste turns on tcell's bracketed-paste support: without it, a
	// terminal paste arrives as a burst of ordinary key events, which for
	// a multi-line clipboard (or one containing a stray control
	// character) can misfire an InputField's own key handling instead of
	// just inserting the text. This is what makes pasting into any of
	// breakthrough's text fields — the new bash line (see
	// ui.Root.StartClock's neighbors in bottombar.go) most of all —
	// reliable.
	app := tview.NewApplication().EnableMouse(true).EnablePaste(true)

	root, err := ui.NewRoot(app, start)
	if err != nil {
		return err
	}
	// For the Help overlay's own About section — see Root.SetVersionInfo's
	// own doc comment for why this can't just be read directly from
	// within internal/ui itself.
	root.SetVersionInfo(version, commit, date, builtBy)

	// Reopen the tabs the last run left behind (see
	// Root.RestoreSavedTabs, which additionally honours the restore_tabs
	// setting). Skipped entirely when a directory was named on the
	// command line: "breakthrough /some/path" says where to open in
	// unambiguous terms, and burying that under a restored layout would
	// be answering a different question than the one asked.
	if !explicitDir {
		root.RestoreSavedTabs()
	}

	// Only meaningful once Application.Run is about to start draining its
	// update queue — see StartClock's own doc comment for why NewRoot
	// itself doesn't do this.
	stopClock := root.StartClock()
	defer stopClock()

	// Same "only meaningful once Run is about to drain QueueUpdateDraw"
	// reasoning as StartClock just above — see StartMailImapPoll's own
	// doc comment.
	stopMailImapPoll := root.StartMailImapPoll()
	defer stopMailImapPoll()

	// tcell puts the terminal in raw mode, so these arrive as regular key
	// events rather than signals. These are global captures (not tied to
	// any one primitive) so they work regardless of what currently has
	// focus.
	//
	// Ctrl+Q only opens a confirmation overlay rather than stopping
	// immediately, since a stray keypress shouldn't lose your place
	// without asking first. Ctrl+C deliberately does not quit at all —
	// it backs out of whatever is open, like Escape.
	//
	// Every other Ctrl-letter binding this app once had has since been
	// retired, each once its own action gained a plain-letter or chord
	// home on the primary keyboard layer (see internal/ui/keymap.go's
	// own package doc) that covers the exact same ground — including,
	// for Look/Details/hashes/directory-size/metadata, the same "also
	// works while Properties is open" reach those five once needed a
	// dedicated Ctrl combination for at all (see
	// plainCommand.alsoOverProperties and acceptsPropertiesAwareKey in
	// keymap.go). Options (formerly Ctrl+O) and mouse reporting
	// (formerly Ctrl+_, which fired completely unconditionally — even
	// with a dialog open or the command line focused, since a plain
	// letter never safely can) moved to the "o" chord (oo/om) despite
	// that trade-off, per the user's own explicit, deliberate choice: no
	// Ctrl-letter binding is worth keeping just for that one edge case.
	//
	// One exception remains here, for a reason a plain letter genuinely
	// can't replace:
	//
	//   - Ctrl+T (tab switcher) stays alongside "t" for one capability
	//     "t" alone can't have: pressing it again while the switcher
	//     itself is the open overlay walks to the next tab, which needs
	//     to keep working precisely in the one state (an overlay
	//     already open) every plain letter is correctly blocked in — see
	//     its own case below.
	//
	// Tab cycles focus among the panel, the Details sidebar (if it's
	// showing) and every currently open tool window (see
	// Root.CycleFocusShortcut) - considered and rejected first: Ctrl+Tab,
	// the more obvious "cycle between things" mnemonic. Verified directly
	// against tcell's own key.go, not assumed: there's no KeyCtrlTab
	// constant at all, because the classic terminal encoding tcell parses
	// here has no room left to represent it - Tab itself already
	// occupies the one byte (0x09) Ctrl+I would also use, so a real
	// Ctrl+Tab keypress arrives as plain Tab, indistinguishable, on most
	// terminals - and separately, most terminal emulators intercept
	// Ctrl+Tab themselves for their own tab-switching before it would
	// ever reach an application at all. Plain Tab is safe here
	// specifically because it's genuinely unclaimed while any of those
	// has focus: none of them installs a SetDoneFunc, so it was already
	// a pure no-op in every state this repurposes it for.
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		// The primary keyboard layer (see internal/ui/keymap.go): plain
		// letters, and the g/p/z chords built on top of them. Checked
		// next, ahead of every Ctrl-letter/F-key case below, so a chord
		// waiting on its second key intercepts it before anything else
		// gets a chance to — see HandlePlainKey's own doc comment for
		// why nothing may fall through while a chord is pending.
		if root.HandlePlainKey(event) {
			return nil
		}

		// Deny-by-default while a Terminal has focus: everything not
		// named in ui.TerminalReservedKey falls straight through to its
		// own InputHandler unconsumed, rather than reaching the switch
		// below at all — see that function's own doc comment for why
		// this replaced a per-case guard added only once a specific key
		// was reported broken (Ctrl+C, then Delete, each a real bug
		// before this existed; Delete's own could delete a real file).
		if root.ViewingTerminal() && !ui.TerminalReservedKey(event) {
			return event
		}

		switch event.Key() {
		case tcell.KeyCtrlQ:
			root.RequestQuit()
			return nil
		case tcell.KeyCtrlC:
			// Falls through unconsumed while a Terminal is on screen —
			// a real, live-tested bug this would otherwise be: Ctrl+C
			// is a remote shell's own interrupt signal, arguably the
			// single most essential keystroke a terminal has to
			// forward, and this global case ran unconditionally before
			// the fix, swallowing it every time regardless of focus.
			// termTabView's own InputHandler is what actually receives
			// it from here on — writes byte 0x03 to a live session
			// (termKeyBytes), or, once that session has exited on its
			// own, calls onLeave instead (see termtabview.go's own
			// isTermLeaveKey) — the one case Ctrl+C still means "leave"
			// rather than "forward", per the user's own explicit
			// request.
			if root.ViewingTerminal() {
				// Not a bare `return event`: tview's own Application.Run
				// has a hardcoded fallback — "Ctrl-C closes the
				// application" — that fires whenever the event coming
				// back from this very capture is the *same* object it
				// was called with (event == originalEvent, checked by
				// pointer), on the theory that an unmodified passthrough
				// means nothing claimed it. Found by instrumenting both
				// ends of this path live: this case's own code ran
				// (confirmed), but termTabView's own InputHandler never
				// did — tview's Stop() fired first and the whole
				// process exited, taking the rest of this file's own
				// explanation of "falls through to the focused widget"
				// with it. A new EventKey carrying the identical key/
				// rune/modifiers sidesteps that fallback while still
				// reaching termTabView exactly the same way.
				return tcell.NewEventKey(event.Key(), event.Rune(), event.Modifiers())
			}
			root.RequestCancel()
			return nil
		case tcell.KeyCtrlT:
			// A second keyboard path to the tab switcher, alongside "t"
			// (see Root.TabSwitcherShortcut) — kept for the one thing
			// "t" alone can't do: press it again while the switcher
			// itself is already the open overlay to walk to the next
			// tab, rather than being blocked outright the way every
			// plain letter correctly is once any overlay is open (see
			// acceptsPlainKeyCommand). Ctrl+T's own gating below is
			// narrower than that on purpose, precisely to keep this one
			// case working.
			//
			// Falls through to bashLine's own default handling (readline-
			// style Ctrl+T is "transpose characters") while it has focus,
			// rather than always consuming the key the way Ctrl+Q/Ctrl+C
			// above do.
			//
			// Checked via BashLineHasFocus alone, not the full
			// AcceptsGlobalShortcut: that also refuses whenever *any*
			// overlay is open, and the tab switcher is one — so pressing
			// Ctrl+T again to walk to the next tab (see
			// Root.TabSwitcherShortcut) never reached it and did nothing
			// at all. A real bug, and one the unit tests missed entirely
			// by calling the shortcut method directly rather than through
			// this dispatch. TabSwitcherShortcut applies the remaining
			// guard itself, so every other overlay still blocks it.
			if root.BashLineHasFocus() {
				return event
			}
			root.TabSwitcherShortcut()
			return nil
		case tcell.KeyTab:
			// Ctrl+Tab steps through the panel tabs (see
			// Root.NextTabShortcut); plain Tab keeps its existing
			// meaning, below. Both arrive as KeyTab — the modifier is
			// the only thing telling them apart, which is exactly why
			// this is one case with a check rather than two.
			if event.Modifiers()&tcell.ModCtrl != 0 {
				root.NextTabShortcut()
				return nil
			}
			// Only consumed when it actually means something (see
			// Root.CycleFocusShortcut's own doc comment) - cycling focus
			// among the panel, the Details sidebar once it's shown, and
			// any open tool window, so each one's own already-built-in
			// scrolling works once its content outgrows the space it has.
			// Everywhere else (a Properties field, the header path edit,
			// the filter box, bash-line completion, ...), it reports
			// false and this falls through completely untouched, exactly
			// as Tab already worked everywhere before this existed.
			if root.CycleFocusShortcut() {
				return nil
			}
			return event
		case tcell.KeyBacktab:
			// Ctrl+Shift+Tab, the other direction. tcell folds Shift+Tab
			// into KeyBacktab and strips ModShift while doing it
			// (verified directly against its own NewEventKey, and live
			// against a real terminal), so what arrives here for
			// Ctrl+Shift+Tab is KeyBacktab still carrying ModCtrl —
			// which is what distinguishes it from a plain Shift+Tab,
			// left untouched below.
			if event.Modifiers()&tcell.ModCtrl != 0 {
				root.PrevTabShortcut()
				return nil
			}
			return event
		case tcell.KeyRune:
			// Ctrl+1..Ctrl+9/Ctrl+0 and Alt+1..Alt+9/Alt+0 both jump
			// straight to a tab by its own number, with …+0 meaning the
			// tenth — the numbering the tab strip itself shows, per the
			// user's own explicit request. Two modifiers bound to the
			// same action because neither is reliable everywhere on its
			// own — a terminal missing one of them is the whole reason
			// the other exists here too, not redundancy.
			//
			// Ctrl+digit depends on the terminal: the classic control-
			// code encoding has no room for most Ctrl+digit combinations
			// (Ctrl+3 is byte-identical to Escape, Ctrl+8 to Delete, and
			// Ctrl+1/9/0 have no encoding whatsoever), so they only
			// become distinguishable once one of the enhanced keyboard
			// protocols is in play — kitty's CSI-u or xterm's
			// modifyOtherKeys, both of which tcell requests at startup
			// on any xterm-like terminal, but which several real
			// terminals (VTE-based ones among them, per a real user
			// report) simply don't implement.
			//
			// Alt+digit instead relies on the older, near-universal
			// ESC-prefixed "Meta" convention (plain ESC followed by the
			// key) — verified live, not assumed, the same as the
			// Ctrl+digit path above. Its own tradeoff: this is
			// inherently ambiguous with a bare Escape keypress followed
			// immediately by an unrelated digit, told apart only by
			// tcell's own short timing heuristic after seeing ESC alone
			// — the same mechanism vim/tmux already rely on for their
			// own Alt+key bindings, and an accepted, low-probability
			// tradeoff per the user's own explicit request to add this
			// anyway.
			//
			// Whichever modifier a given terminal can't report, the
			// bound one simply never matches this case at all and falls
			// through exactly as before — which is why binding both
			// costs nothing where neither is supported.
			if event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 && event.Rune() >= '0' && event.Rune() <= '9' {
				n := int(event.Rune() - '0')
				if n == 0 {
					n = 10 // …+0 is the tenth tab, continuing the row of digits
				}
				root.SwitchToTabShortcut(n)
				return nil
			}
			// Alt+T toggles the Terminal switcher/leaving a Terminal —
			// a single modifier, deliberately not Alt+0..9's own
			// Ctrl-or-Alt pairing above: those two are already taken,
			// permanently, by the existing tab-switch fallback just
			// above, and Ctrl+Shift+digit was ruled out as commonly
			// intercepted by the terminal emulator itself before ever
			// reaching this app (GNOME Terminal, iTerm2, Windows
			// Terminal, Konsole all reserve it for their own tab
			// switching). Always intercepted globally for now; a
			// planned Options toggle (mirroring the existing "Mouse
			// on/off" setting) will let this be disabled later so
			// Alt+T can instead reach an embedded remote terminal that
			// wants it for its own purposes.
			//
			// Renamed from Alt+S (same mechanism, same ESC-prefixed
			// Meta encoding, verified live the identical way) per the
			// user's own explicit report: "S" carried no mnemonic
			// connection to "Terminal" at all, unlike Ctrl+T for Tabs,
			// which the user already found intuitive by comparison.
			//
			// Always opens the switcher, regardless of whether a
			// Terminal already has focus — this briefly toggled
			// instead (leaving a Terminal outright once one was
			// already on screen), but the user's own later, explicit
			// report reversed that: Ctrl+\ already covers "one key to
			// leave," and Alt+T toggling meant there was no single key
			// left to reach the switcher *from inside* an open
			// Terminal at all — e.g. to switch straight to a
			// *different* one, or to reach "Go to file view" there
			// rather than only via Ctrl+\'s own unconditional leave.
			// The plain "T" key (keymap.go) still only ever opens the
			// switcher too, but is gated on the panel having focus in
			// the first place, so it was never reachable from inside
			// an open Terminal to begin with — Alt+T is the only one
			// of the three that is.
			if event.Modifiers()&tcell.ModAlt != 0 && event.Rune() == 't' {
				root.OpenTerminalSwitcherShortcut()
				return nil
			}
			return event
		case tcell.KeyCtrlBackslash:
			// The one way out of a Terminal when neither Alt+T nor the
			// terminal switcher's own Escape is reachable — the same
			// real iPad report just above. Reserved exclusively while a
			// Terminal is actually on screen (ExitTerminalViewShortcut's
			// own guard), the user's own explicit choice among the
			// classic rare-control-character "detach"/"escape"
			// conventions telnet and tmux/screen already use for the
			// identical problem (a key that's otherwise almost never
			// typed deliberately into a real shell session) — Ctrl+]
			// was the other candidate offered. Falls through unconsumed
			// whenever no Terminal is showing, so it never takes this
			// combination away from bashLine or anything else that
			// might one day want it.
			if root.ExitTerminalViewShortcut() {
				return nil
			}
			return event
		case tcell.KeyDelete:
			// Entf triggers the safe action (Trash), matching both the
			// physical key's own label and the near-universal
			// file-manager convention — see TrashShortcut's own doc
			// comment for the full reasoning. Ctrl+Delete for Remove is
			// best-effort: tcell's own EventKey.Modifiers doc notes "it
			// will not always be possible" to detect a modifier together
			// with a non-alphanumeric key across every terminal — the
			// plain-letter layer's "D" (see openRemoveConfirm/keymap.go)
			// is the reliable path to Remove regardless of what this
			// resolves to on any given terminal.
			//
			// Falls through un-consumed while bashLine has focus — Entf
			// is tview's own TextArea binding for "delete forward" (the
			// same as the physical Delete key), and losing that while
			// typing a command would be a real, working feature silently
			// broken. The same goes for every other text field (the path
			// header, the AI Consigliere input): only the file list itself
			// takes Entf as "delete this file".
			if !root.AcceptsDeleteShortcut() {
				return event
			}
			if event.Modifiers()&tcell.ModCtrl != 0 {
				root.PurgeShortcut()
			} else {
				root.TrashShortcut()
			}
			return nil
		}
		return event
	})

	// See installSignalHandler's own doc comment for why this matters at
	// all for a full-screen terminal application — a dropped SSH
	// connection is exactly the scenario this exists for. ui.
	// SuspendedForExternalProcess is what tells a SIGINT meant for
	// whatever full-screen command currently holds the terminal (Ctrl+C
	// during `tail -f` from the bash console, say) apart from one that
	// actually means "quit breakthrough" — see its own doc comment.
	installSignalHandler(app.Stop, ui.SuspendedForExternalProcess)

	return app.SetRoot(root, true).Run()
}

// installSignalHandler arranges for stop to run, in its own goroutine,
// the first time this process receives a signal shouldStop (see its
// own doc comment) says should actually quit — split out from run
// itself so a test can pass a fake stop (and a fake suspended) and
// send a real signal to the very process running it, without needing
// a real tview.Application/tcell.Screen at all.
//
// tcell only ever installs its own signal handler for SIGWINCH
// (terminal resize) — verified directly against its own tty_unix.go,
// not assumed. Left uncaught, Go's runtime applies each of SIGHUP/
// SIGTERM/SIGINT's own default disposition, which is to terminate the
// process immediately: no deferred cleanup runs at all, tcell's own
// screen.Fini() included. A dropped SSH connection delivers exactly
// one of these (SIGHUP — literally "hang up", the name predating SSH
// by decades but describing exactly this) once the session tears
// down; so does `kill`/systemd stopping the process (SIGTERM). Left
// this way, whichever raw modes tcell turned on (mouse reporting, the
// alternate screen buffer, ...) stay switched on at the terminal
// emulator itself once the process is simply gone — showing as garbled
// output and mouse movements arriving as literal escape-sequence
// garbage, a real, reported symptom. Confirmed live, side by side, not
// just reasoned about: sending SIGHUP to an unpatched build leaves a
// tmux pane frozen on breakthrough's own last-drawn screen ("Pane is
// dead (signal 1, ...)"); the same signal against a build with this
// handler installed leaves a blank pane instead ("Pane is dead (status
// 0, ...)") — the alternate screen was actually exited before exit.
//
// SIGINT is a different story from the other two, which is exactly why
// shouldStop needs suspended at all: ordinarily Ctrl+C never generates
// one here in the first place — tcell's raw mode intercepts it as a key
// event first, see run's own SetInputCapture — but a full-screen
// command run through one of Root's own suspend calls (the bash
// console's full-screen commands, Look/Edit, mail, the SSH key/shell
// dialogs, Sessions' own screen/tmux attach, ...) hands the real
// terminal to a child process, raw mode and all, for exactly as long as
// that command runs. A real SIGINT reaches this process for the whole
// of that window, and the user almost always meant it for whatever
// they're watching (`tail -f`, `less`, an editor, ...), not for
// breakthrough itself — a real, user-reported bug otherwise: Ctrl+C
// during `tail -f` from the bash console used to exit breakthrough
// outright instead of just interrupting tail and returning to it. Kept
// registered via signal.Notify regardless (never simply dropped from
// the call below), so a genuine stray SIGINT from outside this
// process's own terminal — `kill -INT`, say — still gets the same
// graceful screen.Fini() as SIGHUP/SIGTERM, once shouldStop says yes.
//
// stop is app.Stop in production — tview's own documented, concurrency-
// safe way to call screen.Fini() from outside its own event loop
// (verified directly against tview's own application.go: Stop locks the
// Application, calls Fini() on its current screen, and signals Run's
// own internal loop to return cleanly) — the exact same path confirmQuit
// already uses for an ordinary "q". Deliberately not also saving the
// open tab layout the way confirmQuit does: this fires on a signal, not
// the user's own deliberate choice to leave, the same "a crash or a
// kill should not persist a half-finished state nobody actually chose"
// reasoning saveTabs' own doc comment already gives for skipping it
// there too.
func installSignalHandler(stop func(), suspended func() bool) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for sig := range sigCh {
			if !shouldStop(sig, suspended()) {
				continue
			}
			stop()
			return
		}
	}()
}

// shouldStop decides whether sig, arriving while suspended reports
// whatever installSignalHandler's own call currently says, should
// actually call stop — split out as a pure function so a test can pin
// every combination directly, without needing to raise a real signal
// at all (see installSignalHandler's own doc comment for the SIGINT/
// suspended reasoning this implements). SIGHUP/SIGTERM always do;
// SIGINT only while suspended is false.
func shouldStop(sig os.Signal, suspended bool) bool {
	if sig == syscall.SIGINT && suspended {
		return false
	}
	return true
}

// startDir picks the directory breakthrough opens in: an explicit
// "breakthrough /some/path" argument if one was given, otherwise the
// process's current working directory. Whichever it resolves to also
// becomes the panel's "Start" button target (see ui.Panel's header) — an
// invalid or unreadable argument is left for Panel's own load to reject,
// rather than duplicating that validation here.
//
// Skips over any flag (--debug, --version, -v, or anything else
// starting with "-") rather than blindly taking os.Args[1] — otherwise
// "breakthrough --debug" would try to open a directory literally named
// "--debug" instead of enabling debug mode and opening the current
// directory, and "breakthrough --debug /some/path" wouldn't find its
// own path argument at all.
func startDir() (string, error) {
	if dir, ok := explicitStartDir(); ok {
		return dir, nil
	}
	return os.Getwd()
}

// startDirWasGiven reports whether a directory was actually named on the
// command line, as opposed to startDir having fallen back to the working
// directory.
//
// The distinction matters only to the saved-tab restore (see run): an
// explicitly named directory suppresses it, while a bare "breakthrough"
// reopens the previous layout. startDir alone can't answer this — the
// working directory it falls back to is a perfectly ordinary path, and
// indistinguishable afterwards from the same path having been typed.
func startDirWasGiven() bool {
	_, ok := explicitStartDir()
	return ok
}

// explicitStartDir is the argument scan both of the two above share: the
// first non-flag argument, if there is one.
func explicitStartDir() (string, bool) {
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, "-") {
			return arg, true
		}
	}
	return "", false
}
