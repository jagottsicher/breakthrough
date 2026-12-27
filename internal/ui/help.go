package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const helpPage = "help"

// helpMinWidth/Height are helpSize's own floor — a small terminal
// still gets a usable Help window, just not the width helpContentWidth
// would otherwise give it, or the generous 80% height share a bigger
// terminal gets (see helpSize).
const helpMinWidth, helpMinHeight = 60, 20

// helpText is the Help overlay's own content — every real keyboard
// shortcut in this app, grouped the way a user actually runs into
// them (global, then the file panel, then each dialog that layers its
// own extra keys on top) rather than alphabetically or by internal
// package. Verified directly against this app's own source, section
// by section, rather than recalled from memory — a stale hint here
// would be worse than no hint at all. "[::b]"/"[::-]" bold a heading;
// tview.Escape isn't needed anywhere here since nothing below happens
// to contain a literal "[".
var helpText = strings.TrimLeft(`
[::b]Keyboard — plain letters, while browsing[::-]

  No modifier key to get wrong, no terminal-layout risk — the same
  approach ranger/nnn/lf/vifm all use. Only active while the file
  listing itself has keyboard focus: typing in the filter box, the path
  editor, or the bash line is never affected by any of this, and
  neither is any open dialog.

  c   Copy           d     Move to Trash        i   Properties
  x   Cut            D     Remove permanently   I   Details sidebar
  v   Paste          u     Undo last rename     h   Compute hashes
  r   Rename         e     Edit                 k   Directory size
  f   Find           E     Execute              M   File metadata
  n   New tab        w     Close tab            l   Look
  s   Split view     @     Connect…             t   Tab switcher
  a   Select all     *     Invert selection     .   Toggle hidden
                     +/-   Select/deselect
                           by pattern
  B   Batch rename   S     Sed Replace          G   Go to last row
  C   Compare        R     Rsync                W   Open with…
  q   Quit           ?     This help            :   Bash command line
  L   Log Holepunch (same as "jL")

  h/k/M target whichever of Properties/Details is relevant (Properties
  first if both are open on the same file), opening the Details sidebar
  first if neither is — "select something, press the key" works from
  plain browsing, not only once one of the two is already open. h, k,
  M, l, and I all also work while Properties specifically is open, on
  top of their usual reach, so Look, Details, and the tool trio stay
  reachable without first closing it.

  "E" (Execute) runs the current entry directly, full screen — the same
  path typing its name into the bash line already takes (see ":" above
  and "Bash line" below), just without having to type it out. Does
  nothing on a directory; the shell itself reports "Permission denied"
  for a file that isn't actually marked executable, same as it would
  for anything run by hand.

  A capital letter is the bigger sibling of its own lowercase one where
  both exist: "d" is reversible (the Trash), "D" is not (asks first).
  "d" itself never asks either, unless "Confirm before moving to Trash"
  is turned on under Options (off by default) — "D" always does either
  way. While browsing the Trash itself, "r" restores and "D" empties it,
  instead of their ordinary meaning — the same two letters, read
  differently in the one place that makes sense. "V" is "v" Paste's own
  bigger sibling too, for symlinks specifically: plain "v" pastes using
  whichever "Follow symlinks" default is configured under Options for
  Copy or Move (off unless you've turned it on) — recreating a symlink
  as a symlink at the destination if that default is off, or replacing
  it (and any symlink nested inside a pasted folder) with a real copy
  of whatever it points to if it's on. "V" flips that default for this
  one paste only, without changing the setting itself. Only asks first
  when it's actually turning dereferencing on (the default was off) —
  a small, instant symlink can turn into an arbitrarily large copy that
  way; flipping it off instead never needs to ask. For a Cut that does
  dereference, only the original link itself is removed afterward,
  never its target, however far away that lives.

  Chords — a letter, then within about four seconds one more (while one
  is pending, the button bar shows a shrinking countdown and what the
  second key can be). That timeout itself is
  "Chord timeout (ms)" under Options (Behavior, Miscellaneous),
  4000ms by default:

    g  goto     gg top · gh home · gu up · gp back · gn forward ·
                gr / (root) · gb Trashbin · gc Connect… · gs Direct
                SSH shell… (a real, blocking interactive remote shell,
                same connection list as gc) · gT Terminal (same as
                plain "T" — a persistent, embedded one instead) ·
                gm Flareup · ge Email (launches neomutt/aerc/himalaya/
                mail/mailx, whichever is installed — configurable
                under Options) ·
                g: Bash prompt (same as plain ":") · gC AI Consigliere
                (chat sidebar reachable from any view — see its own
                section below)
    m  menu     mm Context menu (what a bare "m" always opened before
                this family existed) · mf New file · md New dir ·
                mw Open with… · mt tail -f · ma Select all · mA Deselect all ·
                mc Clear clipboard · mV Cancel Paste (same as Ctrl+C
                while one is running; does nothing otherwise) · mR
                Cancel Rsync (asks: current job only, or current plus
                its own queue) · mC Cancel Compress/Extract (same
                question) — mR/mC never touch each other or Paste
    j  tools    jc Compress… · je Extract · jE Extract, del org ·
                jg Git Breach dashboard (stage/commit for the repo
                under the active panel) ·
                jC Compare Faultline (same as plain "C") ·
                jm Mounts screen (what's mounted right now) ·
                ju Services screen (systemd service units, read-only) ·
                jn Network Tools screen · jf Firewall screen (this
                host's own actual rules) · jh Hardware Tools screen ·
                jl Action Log screen (what breakthrough itself did) ·
                js Sessions screen (local screen/tmux/zellij sessions) ·
                jk SSH Keys screen (local key pairs under ~/.ssh) ·
                jL Log Holepunch (same as plain "L" — see its own
                section below) · jt Undertow (what's running or
                recently finished — Paste, Rsync, Compress/Extract,
                hash computation)
    p  perms    pm chmod · po chown
    z  disp     zN sort by name · zS sort by size · zT sort by time ·
                zs size format · zt time format · zi Nerd Font icons
                (needs a terminal font that actually has them — off by
                default; the header row's own "░" button, right after
                the reload "⭯" one, does the same) · zl label (set/clear
                one of 9 colors on the focused or checked row(s)) · zf
                filter · zo split orientation · zw swap panes · zr
                reload
    y  yank     yp/yn/ya full path/name/all selected — reserved, not
                built yet (needs its own system-clipboard design first)
    o  opts     oo Options screen · om Mouse reporting on/off

  Escape cancels a pending chord; any other key that isn't one of its
  own members cancels it too and says so, in a notice that clears
  itself after a few seconds — Escape, Ctrl+C, or a click elsewhere
  dismiss it early, but nothing needs to. Letting the chord itself
  simply time out (the countdown in the button bar reaching empty)
  cancels silently — that's "changed my mind", not a mistake worth a
  message.

  Only two Ctrl-letter shortcuts remain, documented section by section
  below, for the one thing this layer genuinely can't do on its own
  (Quit, Cancel — see "Global" right below) — everything else, Options
  and the mouse-reporting toggle included, has exactly one keyboard
  path, the plain letter/chord above. Unlike its own former Ctrl-letter
  binding, "om" toggling mouse reporting only works while plainly
  browsing, not with a dialog open or the bash line focused — a
  deliberate trade-off, since a plain letter never safely can fire
  unconditionally the way a Ctrl combination could.

[::b]Global — work anywhere, even inside another dialog[::-]

  Ctrl+Q          Quit (asks first)
  Ctrl+C          Cancel/back out of whatever's open — never quits

[::b]File panel[::-]

  Ctrl+T          Tab switcher — same as "t", plus one thing "t" alone
                  can't: pressing it again while the switcher is already
                  open walks to the next tab
  Delete          Move the selection to Trash (reversible) — same as
                  "d"; already inside the trash itself, does a Remove
                  instead — nowhere left to move an already-trashed
                  item to
  Ctrl+Delete     Remove — permanently delete the selection (asks
                  first), best-effort depending on your terminal — same
                  as "D" regardless, which always works
  Enter           Open the selected directory, or try Look on a file —
                  double-clicking a name does the same either way. A
                  zip/tar/tar.gz/tar.bz2/tar.xz/7z/rar file opens into a
                  browsable listing of its own contents instead, right
                  here in the panel — navigate it exactly like a real
                  directory (".." steps back out), mark entries with
                  Space and Copy ("c") them out to a real destination
                  with Paste ("v"). zip/tar are read entirely in Go; 7z
                  and RAR need the real 7z and unrar tools installed
                  (nothing else here does). Read-only otherwise:
                  renaming, editing, chmod/chown, Cut, and Trash/Remove
                  are all refused while browsing inside one. An archive
                  found *inside* another archive is never opened this
                  way automatically — it stays a plain, copyable file.
  Space           Select/deselect the selected file
  Shift+Up/Down   Extend or shrink a range selection from wherever the
                  cursor sat when Shift was first pressed — the keyboard
                  equivalent of a right-button drag across rows; a plain
                  Up/Down afterwards ends the range, so the next
                  Shift+Up/Down starts a fresh one from there
  Click, pause,   Rename — the pause is deliberately generous (about a
  click again     second), so an unhurried second click still counts;
                  slower than that is just a fresh first click again
  Right-click     Context menu (Look, Rename, Edit, Open with…, Copy,
                  Cut, Multiply, Paste, Move to Trash, Properties, and
                  submenus for rarer actions — Label (set/clear one of
                  9 colors, also directly reachable as "zl"), New
                  file/New dir/tail -f/chown/chmod/sed/Batch rename/
                  Undo last rename/Remove/Paste following symlinks,
                  Selection, Tabs & Split).
                  "mm" opens the same menu from the keyboard (see the
                  "m" chord above). Once it's open, a plain letter fires
                  whichever entry already carries it as its own
                  mnemonic, without arrowing down to it first:
                  "l"/"e"/"r"/"c"/"x"/"d"/"i" (the same letters those
                  seven already have on their own outside the menu),
                  "o" for Open with… and "t" for tail -f ("t" also
                  directly reachable as "mt" without opening the menu
                  at all, and "o" similarly as "mw" — a deliberate
                  mismatch, see the "m" chord above), and "A" for Deselect
                  all (likewise "mA"). "m" again (so "mmm" from plain
                  browsing) fires Multiply — the one entry with no
                  keyboard route of its own anywhere else, since its
                  natural letter, "m", is already this family's own
                  prefix key.

                  Once drilled into "More actions"/"Selection"/"Tabs &
                  Split", the same idea continues one level in: every
                  entry there has its own mnemonic too, each reusing
                  whichever letter/case that same action already answers
                  to elsewhere (chown/chmod reuse the "p" chord's own
                  "po"/"pm", Compress/Extract reuse the "j" chord's own
                  "jc"/"je"/"jE", and so on — see contextmenu.go for the
                  full list) — and the status line at the bottom always
                  lists the current submenu's own legend, exactly like
                  the top level's.

[::b]Details sidebar ("I")[::-]

  A read-only, live-updating panel of file info (stat fields; for an
  image, PDF, or video (a frame grabbed ~10% into its own duration,
  via mpv — the same tool "l" hands full-screen playback to), a
  preview with its own click zone/"l" for fullscreen; hashes, or for a
  directory, its total size) for whichever entry is
  currently selected. The "<" button at the far end of the path bar
  (right after the tab strip) expands it the same way "I" does; once
  open, the ">" button in its own top-right corner collapses it again.

  The real filesystem root ("/") shows a selectable "/" row of its own
  in place of the usual ".." (there's no parent to go "up" to there) —
  selecting *that* row and opening Details shows "System Info" instead
  of a per-file stat block: an overview of the machine itself. Every
  other entry under "/" (etc, home, usr, ...) still gets its own
  ordinary per-file Details exactly like anywhere else — System Info
  is only ever for the "/" row itself, not for merely being somewhere
  under it. Host/OS/kernel/architecture/CPU, uptime/load/memory/swap/
  disk/inodes/open file handles (colored green/orange/red under 80% /
  from 80% / from 90%, same as the status bar's own scale — see its
  own help section above), and plain counts (mounted filesystems,
  processes, network interfaces, logged-in sessions) — everything a
  standard Linux install already exposes via /proc, os-release, or a
  POSIX command (uname, who) already installed everywhere, nothing
  needing an extra tool (no CPU temperature, for instance — unlike
  everything else here, it has no such universal source). Refreshes
  once a second, the same ticker the status bar's own clock uses, so
  it never sits there showing a minute-old load average.

  Selecting a real directory that's part of a git repository (any
  directory inside one, not just its own root) adds a git status
  section right below the stat block — the same "git:(branch)
  ⇡ahead ⇣behind +staged !unstaged ?untracked =conflicts" line and
  green/orange/red coloring the status bar's own git segment already
  shows (see above), just for whichever directory is currently
  selected rather than the one the panel itself is showing. Nothing
  shown for a plain file, or outside a git repository. Fetched a
  moment after the cursor actually stops on a directory, the same
  cursor-rests-briefly-first debounce the image/PDF/video preview above
  already uses, so holding an arrow key down through a long list of
  directories costs nothing.

  The "@" key (also the header's own "@" button right before the path,
  or "gc") opens a dropdown to browse another machine over SFTP —
  muted for a local panel, a slow
  pulse toward a lighter green and back (never darker than at rest)
  once connected. Recent history, cloud mounts (see their own section
  below) and "+ New" in a table like the tab switcher (bright green =
  active here, matte dimmer green = worked before, red = used to work and just failed, plain/uncolored =
  saved but never actually dialed — see "OK" below — a connection that
  failed its very first, real attempt isn't added to history at all,
  unlike one saved without ever trying; "x"/Delete or a row's own
  trailing "✕" cell drops one entry out of history; the active row's
  own leading "⏏" cell, or "e", disconnects — no separate "Disconnect"
  row anymore. Every other history row shows "✎" there instead: opens
  the Connect dialog prefilled from that entry without dialing it
  immediately, so a saved Host/Port/User can be fixed before
  reconnecting, rather than only ever being retyped from scratch or
  fired off as-is — "e" on that row does the same). Every row is a
  real User/@/Host-IP column table, not one merged string — User is
  the one keyboard stop for the whole label group (Left/Right skips
  straight from it to "✎"/"✕"; clicking anywhere across @/Host-IP
  still connects too). The Connect dialog itself has three buttons:
  "Cancel", "OK" and "Connect" — OK is the default (Enter in Tags, the
  last field, runs it) and only ever saves the typed Host/Port/User/Identifier/Tags
  into history, never dials; "Connect" actually attempts the
  connection. Opening the dialog via "+ New" or "✎" shows OK as the
  one to use for just saving (several connections can be prepared this
  way before the servers behind them even exist); clicking a history
  row's own label instead skips the dialog's buttons entirely and
  dials immediately, the same as before. Editing an existing entry
  ("✎") shows only "Cancel"/"OK" — no way to dial from there at all.
  Editing an entry's Identifier/Tags through OK never changes its
  position in the list or its real green/red status; saving under a
  changed Host/Port/User creates a separate, new, plain-colored entry
  instead of renaming the old one. The Connect dialog's own optional
  "Identifier" field (letters/digits/_/-, 32 characters max) tells apart
  several similarly-named connections that otherwise only differ by
  host; an optional "Tags" field next to it (comma-separated, up to 10,
  each up to 32 characters, letters/digits/_/-/space) adds a second,
  set-valued way to group and filter connections — normalized
  (trimmed, deduplicated, sorted) once the field loses focus, not while
  still typing. The "<"/">" button on the dropdown's own top-right
  corner (or typing either character while it has focus) switches
  between that compact three-column view and a wider one adding
  Identifier and Tags as a fourth and fifth column, spanning the whole
  terminal width instead of just the active panel; remembered across
  restarts ("connection_menu_expanded", also in Options → General).
  Each column has a label row above it (User/Host-IP, Identifier too
  once expanded) — click one, or "U"/"H"/"I" while the dropdown has
  focus, to sort by it (ascending, or descending on a second
  click/press of the same one), with an " ↑"/" ↓" suffix showing which;
  the header itself stays mouse-only, not reachable by arrow keys. Tags
  has no header mnemonic and isn't sortable, only filterable (a tag set
  has no single natural order). Sorting resets to "most recently used
  first" the next time the dropdown opens. A "Filter:" field fills the
  rest of the top row, always there — click it, press "/", or Tab/
  Shift+Tab from the list to type directly (there are only these two
  real keyboard stops, so either direction reaches it); Escape or
  Enter, or Tab/Shift+Tab again, returns focus to the list without
  clearing what was typed (Escape again closes the whole dropdown).
  The same AND/OR/NAND/NOR/NOT expression grammar Log
  Holepunch's own keyword field uses (see below) narrows the list live,
  across User/Host-IP (and Identifier/Tags too once expanded) — an
  incomplete expression, mid-keystroke, is treated as no filter yet
  rather than hiding everything. Resets empty the next time the
  dropdown opens, the same as sorting. Auth tries an ssh-agent, then
  ~/.ssh/id_ed25519 or id_ecdsa or id_rsa if unencrypted, then a typed
  password; host keys are checked against ~/.ssh/known_hosts, with a
  trust-on-first-use prompt for an unknown one and an outright refusal
  for one that changed, showing both fingerprints and a "Connect
  anyway" retry that skips the check once, never saved. Browsing,
  rename, permanent delete,
  chmod, and Copy/Cut/Paste all work once connected ("d" redirects
  straight to the same permanent-delete confirmation "D" uses — no
  remote trash exists to move into instead). A remote-involving Paste
  shares the exact same Overwrite/Merge/Skip conflict dialog a local
  one has, rather than refusing outright the moment a destination
  already exists; it doesn't yet preserve permissions/times or follow a
  symlink instead of skipping it — still local-only for now. The
  progress bar shows a real, live current-file size once it starts
  copying a given file, the same as a local Paste, but the job-wide
  byte total (and the ETA it drives) stays item-count only, since
  sizing a whole remote tree up front costs a full recursive listing
  this first version doesn't spend. Look, Edit, and Open with… all
  stage a real local temp copy behind the scenes for the ordinary
  built-in viewer/external pager/$VISUAL/$EDITOR/typed command to use
  unchanged — Edit and Open with… only upload it back if it actually
  changed. Opening a zip/tar
  that lives on the connection downloads and browses it the same
  transparent way, asking first above a configurable size (Options ->
  Remote connections, e.g. "10MB"). Copy'ing a member back out of one
  works too, straight from the local temp copy already downloaded to
  browse it — to a real local directory directly, or to another
  remote directory (same connection or a different one) via a local
  staging round trip; Cut is refused either way, same as for a local
  archive member. Details, status-bar Disk/Inodes, and System Info at
  "/" all
  describe the remote machine, not this one, once connected. chown,
  Compare Faultline, Batch rename, Sed Replace, and Properties as a whole still
  refuse outright for now.

  "gs" ("Direct SSH shell…") opens a second dropdown ("Open shell
  to"), shaped like the one above but for a real interactive SSH
  shell instead of mounting a panel — reads and writes the exact same
  connection history, so a host saved from either one shows up in
  both. Picking a row launches a real ssh process with the whole
  terminal handed over (same Suspend mechanism Email above uses), so
  a remote "sudo -i"/"su -" identity switch just works, the same as
  typing it at any other real shell. "Direct" is what tells this
  apart from the Terminal feature below (plain "T"/"gT"): this one
  suspends breakthrough itself for as long as the remote shell runs,
  one process, no switching away and back — the Terminal feature is
  the one to reach for instead whenever a connection should keep
  running in the background.
  "+ New connection" (or "✎" on an existing row) opens "Add new ssh
  connection": Host/Port/User plus four one-off flags — Agent forwarding (-A),
  Compression (-C), Verbose (-v), X11 forwarding (-X) — no password
  field, since the real ssh process prompts for one itself once it has
  the terminal. Unlike the connection dropdown above, the same Host/
  User can appear more than once here: each distinct combination of
  the four flags is kept as its own history entry (shown with a
  trailing "[A C]"-style suffix naming which ones), so "this host,
  with compression" and "this host, without it" don't overwrite each
  other. "x"/Delete removes a row from history, same as above.

  h   Compute hashes (SHA-256/SHA-1/MD5/SHA-512/BLAKE2b-512) for
      Properties if that's open, otherwise the Details sidebar; shown in
      both at once if both are open on the same file, however it was
      triggered
  k   Compute a directory's total size (du -hs), for whichever
      directory is currently selected — on demand, since it can take a
      real, visible amount of time on a large tree
  M   Load the selected file's own metadata: EXIF for images, plus PDF,
      Office Open XML (docx/xlsx/pptx), old binary Office (doc/xls/ppt),
      EPUB documents, and video containers (duration/codec/resolution,
      needs ffmpeg). Local files only

  Click a path segment in the header to jump straight there; click the
  path itself to type a new one (Tab completes it, Enter goes); click
  a column heading to sort by it; click the "f" button near the right
  edge of the path bar — or press "f" — to open Find (see its own
  section below); click the "Ÿ" button right next to it, one column
  of breathing room between them (an "Nx" count appears before it
  once one or more are actually narrowing the listing — glowing the
  same slow green breathing pulse the header's own "@" connection
  button uses, or turning solid red instead if a filter is hiding
  everything a directory would otherwise show) — or press "/" — to
  open the filter dropdown, four independently combinable (AND across
  rows) rows, each
  narrowing the listing live as you type:

    Glob/regex      type to narrow the list live; its own button
                    switches glob/regex, its own checkbox disables it
                    without clearing what's typed
    Size            "> 1m", ">= 500k", "= 0", or a range joined with
                    "and" ("> 1m and < 1g"); units b/k/m/g/t, binary
                    (1024-based) — a bare number means plain bytes
    Modified time   before/after/between <moment>, or a bare moment
                    alone meaning "within the last ..."; a moment is
                    absolute ("2026-09-01", optionally with a time) or
                    relative ("7 days", "2 hours ago", "last 30
                    minutes") — sec/min/hour/day/week/month/year,
                    singular or plural
    Labels          ten color-label swatches (0 "no label" through 9,
                    each its own color, no number shown), toggled
                    independently and OR'd together — Left/Right move
                    between them while the row has focus, Space/Enter
                    toggles whichever one the cursor is on

  A fifth row, "Exclude dirs", sits below all four: not a filter of
  its own, but a single on/off switch that applies to all four at
  once — while on, a directory is never hidden by any of them, however
  it would otherwise have matched (or failed to match); only plain
  files are ever actually filtered.

  Typing into a field auto-activates its own row. Tab/Shift+Tab cycle
  all nine of the dropdown's own pieces; "/" — once the dropdown is
  already open — jumps straight to the next of the three real fields
  instead (the Labels row has none of its own, so it's skipped), the
  same "press it again to advance further" trick Ctrl+T uses for the
  tab switcher. Enter on one of the three fields does the same jump,
  committing that field instead of closing the dropdown. Escape closes
  it. By default (filter_persistent) all
  five carry over across a directory change, so browsing a whole tree
  with the same filter on is the normal way to use it; set
  filter_persistent = false to have every new directory start
  unfiltered instead.

  While plainly browsing (not editing the path, not in the filter
  dropdown) and the Details sidebar is shown, Tab moves keyboard focus
  into it —
  its own scrolling (arrow keys, PageUp/PageDown, Home/End, mouse
  wheel) then works once its content is longer than it has room for —
  and Tab again moves focus back to the panel. A click anywhere in the
  sidebar that isn't one of its own click zones also focuses it, the
  same way.

[::b]Cloud mounts ("@"/"gc", then "+ New")[::-]

  Mounts cloud storage as an ordinary local directory, through the real
  rclone, which has to be installed. "+ New" in the connection dropdown
  asks for "SFTP connection" or "Cloud mount"; the latter needs a Remote
  (one already set up in rclone, or "+ Create new remote cloud location"
  for S3, WebDAV, FTP or Azure Blob Storage) and a Target directory,
  empty or not there yet. "OK" only saves it, "Mount" also mounts it.

  In the dropdown, a cloud mount's row is green while mounted. Enter
  mounts it, or unmounts it; browse to the target yourself. "✎" edits it
  while it isn't mounted, "⏏" unmounts it while it is. "✕" removes the
  entry and also deletes the remote with its credentials from rclone's
  own config, after asking; the files in the cloud stay.

  A mount stays active after breakthrough exits, until you unmount it.
  Deleting a file in it deletes it in the cloud.

[::b]AI Consigliere ("gC")[::-]

  A chat sidebar talking to a real AI provider (Anthropic, OpenAI,
  DeepSeek, Gemini, an Ollama server anywhere reachable on the
  network — not only this same machine — with no API key needed at
  all, or a Custom OpenAI-compatible endpoint for anything else, e.g.
  a self-hosted gateway or a hosted aggregator) about whatever's
  currently on screen — reachable from the
  file panel and every full-screen catalog screen: Log Holepunch, Git
  Breach, Firewall, Mounts, Sessions, SSH Keys, Action Log, Undertow,
  Toolbox, Compare Faultline, a remote connection, anywhere "gC" is
  pressed. Not reachable from the Viewer/Look screen ("g"/"G" already
  mean goto-top/goto-bottom there), terminal tabs (keystrokes go to
  the shell underneath), or one-shot dialogs. Docked flush against
  the right edge, a third of the screen's own width and half that many
  characters tall, vertically centered on the whole screen —
  non-modal, so it stays open and reachable while navigating the rest
  of the app underneath it, the same way the Details sidebar above
  does.

  "gC" again (once the sidebar's own input has focus), the title
  bar's own "✕", or Escape all close it — each asks for confirmation
  first if there's already a real conversation in it, since closing
  starts a completely fresh session next time; with nothing asked
  yet, closing is immediate.

  Along with the question itself, every request includes a
  description of whatever's currently on screen (the file panel's own
  directory and marked files, Log Holepunch's own directory/filters
  plus a fixed list of every field and key that screen offers, Git
  Breach's own branch/ahead-behind/staged/unstaged/untracked/conflict
  counts and recent commit subjects, Firewall's own current backend
  and rule count, Mounts/Sessions/SSH Keys' own entry lists, Action
  Log's own entry count and category breakdown, Undertow's own
  operation count and type breakdown, Toolbox's own full catalog of
  commands and help text, or Compare Faultline's own two roots, stats,
  and differing entries' relative paths — never a log line's, diff's,
  full ruleset's, action log message's, transfer path's, or file's own
  content), whatever documentation sections a local, lexical search
  over this help text and the online guide finds relevant, and the
  system prompt.

  Configured entirely under Options → AI Consigliere: Provider,
  Model, Effort (both stored per provider, fetched live once a key is
  configured; Enter/Space cycles through the list like a carousel,
  wrapping around — press "m" instead to type a model/effort ID
  manually, one that was never fetched or stored), the API key (environment variable, an opt-in
  plain-text file, or encrypted under a passphrase asked for once per
  run — none of this applies to Ollama, which needs no key at all;
  hidden entirely while Provider is "Ollama" for exactly that
  reason), "Ollama base URL" (overrides the built-in default,
  for an Ollama server anywhere reachable on the network, not only
  this same machine — only shown while Provider is "Ollama"),
  "Custom base URL" (the address of an OpenAI-compatible endpoint
  this app has no built-in default for at all, e.g. a self-hosted
  gateway or a hosted aggregator — only shown while Provider is
  "Custom"), an editable/resettable system prompt, "Context size"
  (also stored per provider: Tiny/Small/Medium/Large/Max, how much
  content Machiavelli Mode below is allowed to forward per question —
  Max, the default, keeps the original 50 lines/rules/entries/
  operations and 250 diff lines; Tiny drops to 3 of each; see the
  online guide's own table for Small/Medium/Large), and "Machiavelli
  Mode" — off by default, gated behind a warning you have to scroll to
  the end of before it does anything — which lets Log Holepunch
  forward the lines currently matching its own filters, Git Breach
  forward whatever diff is currently shown in Main, Firewall forward
  its full ruleset, Action Log forward the matching entries' own
  messages, and Undertow forward every operation's own source/target
  path, all verbatim rather than just their usual metadata, up to
  "Context size"'s own cap.

[::b]Status bar (the bottom line, purely informational)[::-]

  Left to right, whatever's actually staged or in flight (a running
  Paste's progress, the clipboard's own
  contents, or a running "Remove orphaned labels" scan — see Options
  below), then the cursor row's own color label (a swatch plus its
  name, shown only while the cursor is on a labeled, labelable path) —
  the very first segment on the whole line normally, but pushed to
  second place, right after it, whenever something is actually on the
  clipboard (Copy/Cut's own staged selection takes priority over
  whatever's merely under the cursor) — then: username (green, red
  while running as root), Mouse on/off, disk space, inode usage, git
  status, kernel version, uptime, load average, and a clock. Disk and
  inode usage, git, kernel, uptime and load each have their own fixed
  color so they stand out from one another at a glance. Every one of
  these segments switches off independently under
  Options → Status bar.

  Disk space reads "free/total" — how much room is left; inode usage
  reads "used/total" — how many you've used up, since that's the
  direction that actually creeps toward trouble. Both percentages are
  green under 80%, orange from 80%, red from 90%. Load average colors
  each of its three numbers the same way, scaled against this machine's
  own core count (a load of 2 is idle on 16 cores, overloaded on 2)
  rather than as a raw, meaningless-on-its-own number.

  Git status ("git:(branch) ⇡ahead ⇣behind +staged !unstaged
  ?untracked =conflicts", the same phrasing several zsh prompt themes
  already use) shows only while the current directory is actually part
  of a git repository — quietly nothing otherwise. Green while clean,
  orange the moment anything's staged, unstaged, or untracked, red the
  instant there's a real merge conflict; a figure that's zero is left
  out entirely rather than shown as "+0". Click it to open Git Breach
  ("jg") for the same repository.

  Every one of these nine segments can be turned off individually —
  see "oo" → Status bar below.

[::b]Options screen ("oo")[::-]

  Categories down the left, that category's settings on the right.

  Up / Down         Move between categories, or between settings
  Tab / Shift+Tab   Move between the categories, the settings and the
                    buttons underneath them
  Enter             Change the selected setting — toggles a yes/no
                    directly, opens a list for a choice, or a field for
                    a number (Enter commits it, Escape discards)
  ?                 Explain the selected setting in a small window
  Escape            Close the Options screen

  There is no save button: every change takes effect and is written to
  your config file the moment you make it.

  Each setting shows where its value comes from — "default",
  "system-wide" (set in /etc/breakthrough/config), or "changed by you".
  "Reset <category>" (its own label always names whichever category is
  currently selected, e.g. "Reset Behavior") and "Reset all" remove
  your own overrides rather than writing defaults over them, so a
  value falls back to the system-wide setting where there is one.

  "Edit config file" opens your config in your editor, creating it first
  with every setting listed and commented out if you don't have one yet.
  These three buttons are the only ones shown on most categories — a
  handful of further buttons only make sense for one specific category
  and appear only while it's selected: "New color scheme" (Appearance)
  copies the current scheme and opens that for editing, picked up when
  the editor closes. "Remove orphaned labels" (Label) scans every
  color-labeled path in the
  background (cancelable from the status bar while it runs) and, once
  done, asks before removing any whose own file or directory no longer
  exists where it was set — a path under a directory that isn't
  reachable right now (an unmounted drive, say) is left alone rather
  than guessed at. The "Label" category holds the 9 color labels' own
  renamable names.

[::b]Toolbox screen ("jn"/"jh")[::-]

  A browsable catalog of real networking and hardware tools — "jn"
  (Network Tools: Ping, Nmap, ip, route, ss, getent, wget, nslookup,
  dig, netcat, curl, a log-following Tail -f) and "jh" (Hardware Tools:
  lsblk, lsusb, lscpu, lsmem, lsdev, hwinfo, inxi, lsscsi) — each one a
  genuine external command, never reimplemented, the same "shell out to
  the real tool" approach Rsync and Sed Replace already take.

  Up / Down         Move between entries
  Enter             Run the selected tool — most ask for one further
                     argument first (a host, a URL, ...); five open a
                     small multi-field form instead, see below
  Escape            Close the Toolbox screen

  Every tool's output opens in its own tool window (see "Tool windows"
  below), floating on top of this screen rather than replacing it — pick
  another tool, or press Escape to get back to browsing, without losing
  anything already running.

  Five entries — curl, Nmap scan, dig, wget, netcat (nc) — open a small
  form of their own named fields instead of one free-text prompt, with
  a live preview of the exact command line, updated as each field
  changes, right above Cancel/Run:

    curl        URL, Method, Header, Follow redirects, Output
    Nmap scan   Target, Scan type, Ports, Timing template
    dig         Domain, Record type, Server
    wget        URL, Output path, Resume
    netcat (nc) Host, Port, Mode, UDP

  Tab/Shift+Tab cycle through every field, any toggle, and Cancel/Run in
  order, wrapping back around at either end — the same full keyboard
  reachability every other dialog in this app already has. Run refuses
  to start anything while a required field (marked in its own
  placeholder text) is still empty, closing the form without running a
  bare, argument-less command instead.

[::b]Undertow screen ("jt")[::-]

  A live view of every Paste (Copy/Cut), backgrounded Rsync, Compress/
  Extract, and hash computation (Properties'/the Details sidebar's own
  "h") currently running or recently finished — the Status column shows
  "running"/"paused" for a still-live one, or how it ended ("succeeded"/
  "partial"/"failed"/"cancelled") once done, with a short result summary
  (counts, and the first error for a failed one) in its own column.

  Up / Down         Move between entries
  c                 Cancel the selected entry, if it's still running —
                    Paste and Rsync only for now; selecting a Compress/
                    Extract or hash computation row does nothing yet
  p                 Pause/resume the selected entry (Paste only — every
                    other kind of entry here has nothing to pause
                    mid-run)
  r                 Re-read the live operation list (also updates live
                    on its own as jobs start/finish)
  Escape            Close the Undertow screen

  Finished jobs survive a restart (their own summary only, never a full
  file list) — a job still running when breakthrough exits is simply
  gone from this list afterward rather than shown as still running,
  since it isn't. Retrying a finished job isn't built yet.

[::b]Mounts screen ("jm")[::-]

  A read-only, live view of every currently mounted filesystem — real
  storage only (pseudo filesystems like proc/sysfs/tmpfs are left out),
  via the real findmnt command, never reimplemented.

  Up / Down         Move between mounts
  r                 Re-read the live mount table
  Escape            Close the Mounts screen

  The reload glyph (⭯) in the title bar's own top-right corner is a
  mouse-clickable equivalent to "r" — the mounted filesystems can change
  while this screen is open.

  "Bind" marks a bind mount (the same underlying filesystem attached a
  second time at another path). "Persistent" marks a mount also
  configured in /etc/fstab — it will still be there after a reboot; one
  without it was mounted by hand (or by something other than the
  boot-time fstab pass) at some point since, shown in a warning color so
  it stands out at a glance.

[::b]Services screen ("ju")[::-]

  A read-only, live view of every systemd service unit on this host
  (Linux only — systemd doesn't exist on macOS/BSD), via the real
  systemctl command, never reimplemented. Grouped Failed first, then
  Active, then Inactive, each a bold "<group> (N)" header row — a
  failed service always shown in red regardless of which group's
  count would otherwise bury it on a busy host.

  Up / Down         Move between units
  r                 Re-read the live unit list
  Escape            Close the Services screen

  The reload glyph (⭯) in the title bar's own top-right corner is a
  mouse-clickable equivalent to "r" — a unit's state can change while
  this screen is open. Starting, stopping, enabling, or disabling a
  unit isn't wired to a key yet — this first version is read-only.

[::b]Firewall screen ("jf")[::-]

  A live view of this host's own actual firewall rules — whichever
  single backend really governs traffic right now (UFW, nftables, or
  iptables, in that preference order; only one is ever read, since on a
  modern system they're different front ends onto the same underlying
  rules, and reading more than one would double-count), via the real
  ufw/nft/iptables-save commands, never reimplemented.

  Up / Down         Move between rules
  r                 Re-read the live firewall rules
  a                 Add a rule (UFW/iptables only, see below)
  t                 Simulate a request against the read rules (see below)
  Escape            Close the Firewall screen

  Rules are shown grouped into "Incoming" and "Outgoing", in the exact
  order each is actually evaluated — first match wins, so within a
  section a rule further down only ever applies once every rule above it
  has already been ruled out. A rule already fully covered by an earlier,
  broader-or-equal one in its own section can never actually fire; it's
  shown dimmed with a "shadowed by #N (...)" note instead of looking just
  as active as one that does. Allow rules and deny/reject rules are
  colored apart for a quick scan of what's actually open.

  "a" opens a form (Direction, Action, Protocol, Port, Source,
  Destination, Interface) and builds the exact ufw/iptables command that
  would apply it — never raw firewall syntax to type yourself. Not
  offered for nftables: its table/chain layout is host-specific and
  can't be safely guessed. The exact command is always shown for
  confirmation before it runs, via sudo through a real, attached
  terminal (sudo's own password prompt needs one). A rule that could
  plausibly affect an already-established SSH session (naming port 22 or
  the session's own port, or leaving the port unrestricted) reverts itself
  if it is a deny or reject rule and this breakthrough process is itself
  running over SSH: unless confirmed with "Keep this rule" within 30
  seconds, the rules go back to what they were — even if the rule cut
  your session off or you quit breakthrough in the meantime.

  "t" opens a form (Direction, Protocol, Port, Source, Destination,
  Interface) describing a hypothetical request and reports which rule —
  if any — actually decides it, in the same evaluation order the table
  above already shows, for a new connection. If an earlier rule might
  decide it first but that can't be told for certain, the answer says
  so. No packet is ever sent, this is a pure evaluation
  over the rules already read for this screen. Works for every backend,
  including nftables, unlike "a": there is no command to build here, so
  none of nftables' own table/chain limitations apply. Shows the
  matching rule's own number, action, protocol, port, and source, or
  says plainly that nothing matches (falling through to the backend's
  own default policy, which this app doesn't read).

[::b]Action Log screen ("jl")[::-]

  A read-only, live view of the real activity log file (see the
  "Activity log" Options category) — Copy/Cut/Paste, Rename, Trash,
  chmod/chown, Compress/Extract, Sed Replace/Batch Rename, Rsync runs,
  remote connections/transfers, and shell commands, whatever the
  configured level and categories actually record.

  Keyword          Filter by a case-insensitive substring of the
                    message — full text, not just a category or level
  Time             Filter by when it happened — the exact same
                    "before"/"after"/"between ... and ..."/relative
                    ("last 7 days") expressions the panel's own
                    Modified-time filter already accepts
  Tab / Shift+Tab   Move between Keyword, Time, and the list
  r                 Re-read the real log file (while the list has focus)
  Escape            Close the Activity Log screen, from any of the three

  Both fields narrow the list live as you type, the same feel the
  panel's own filter dropdown already has. Newest entries show first —
  the log itself is written oldest-first, but read the other way around
  here, the same "tail, not head" reasoning a live log is usually
  browsed with.

[::b]Git Breach dashboard ("jg")[::-]

  Like "jL" (Log Holepunch) below, not a fixed destination: "jg" resolves
  the git repository containing the active panel's own current
  directory — its own parent directories included, exactly the way a
  real "git status" typed there would find it — and opens a dashboard
  on it. Several boxes at once rather than one full-screen list: Status
  (branch, ahead/behind, a one-line summary, plus a fourth line
  whenever a merge/rebase/cherry-pick/revert is actually in progress),
  Files (its own Changes sub-tab: staged/unstaged/
  untracked, Conflicts first if any, real syntax coloring on every
  change — Left/Right cycle this box through Changes/Worktrees/
  Submodules and back, or click a label directly; "Enter" jumps into
  Main on Changes specifically, since Worktrees/Submodules have no
  diff to show. Worktrees lists every worktree —
  path, branch or "(detached)", lock status. Submodules lists each
  one's own path, status (up to date, modified, uninitialized, or
  conflicted), and the describe/hash it's pinned to — "u" updates the
  one under the cursor ("git submodule update --init", not
  recursive)), Branches (every local branch, the current one marked —
  "m" merges the one under the cursor into whatever is currently
  checked out (does nothing on the current branch itself), "w"
  creates a new linked worktree on it at a sibling path next to the
  repository root and switches the active panel straight into it.
  Only if "gh" is already installed: a colored circle next to any
  branch with its own pull request — green open, hollow yellow
  draft, purple merged, red closed — "o" opens it in the browser
  ("gh pr view --web"); no "gh" on $PATH means simply no icon at
  all, never an error. Only if the repository is already "git flow
  init"-ed and "git-flow" is on $PATH: "n" starts a new feature
  ("git flow feature start"), "F" on a feature branch finishes it
  ("git flow feature finish" — merges into develop and deletes it,
  always confirming first with the exact command); a conflicting
  finish lands in the same conflict view, and continuing it deletes
  the now-fully-merged feature branch too.
  Left/Right cycle this box through its own Tags and Remotes sub-tabs
  and back (one shared table either way, or click a label directly —
  mouse and keyboard reach the same three tabs); "a" on Tags creates a new,
  lightweight tag at HEAD, "d" deletes the one under the cursor after
  confirming, and Enter does nothing — a tag has no checkout
  equivalent; pushing a tag isn't part of this yet. Remotes lists
  every configured remote by name and URL; "f" fetches the one
  under the cursor in the background, no confirm — it only ever
  updates this repository's own remote-tracking refs, never the
  remote itself. "p" pushes the current branch to it — always
  confirms first, showing the exact "git push <remote> <branch>"
  about to run (the exact command, not just a yes/no question,
  since a push is the one real network write this dashboard makes).
  "P" pulls — a real fetch plus a real merge in one step, always
  via the merge strategy regardless of this repository's own
  pull.rebase setting, so a conflict always lands in the same
  conflict view a conflicting merge already does ("o"/"t" to
  resolve, then "C"/"A"/"K"). Confirms first only on a dirty tree,
  same restraint merge's own "m" already has),
  Commits (the most recent commits, newest first, each one colored by
  its own author — loads 200 at a time, reaching the last loaded row
  fetches 200 more automatically, with a "loaded/total" hint in the
  box's own header while there's still more to reach; "d" diffs the
  selected commit against a picked branch, tag, or other loaded
  commit; "B" starts a bisect with the selected commit as "good" —
  see the key list below), and Stash (every
  stashed change, newest first). The Main box on the right shows the
  diff of whichever box currently has keyboard focus: Files' own
  staged/unstaged diff (also syntax-colored, background tinted green/
  red for added/removed lines) or the raw content for an untracked
  file, or a Commits/Stash row's own full diff across every file it
  touched. "b" on a Files row shows that file's own blame there
  instead (see the key list below). Tab/Shift-Tab switches keyboard
  focus forwards/backwards
  between Files, Branches, Commits and Stash, the dashboard's own four
  real, navigable boxes. Still no checkout/revert/reset on a Commits
  row directly, but "d" diffs it against a picked branch/tag/other
  commit, "P" cherry-picks a chosen branch/tag/commit onto whatever is
  currently checked out, and "B" starts a bisect with it as "good". A Stash
  row can be applied, popped (apply and drop in one step), or dropped
  alone — see the key list below. Commits also draws a lane/branch graph to the left of each
  row — a merge commit forks its extra parents into their own, newly
  colored lanes, and two lanes converging back on a shared ancestor
  join into one again, the same shape git log --graph/lazygit/gitk all
  already draw, each lane's own color stable across the rows it spans
  and independent of the author color its own commit text already
  carries further right.
  Main itself can take real keyboard focus too, not just mirror
  whichever side box is active: Right (Files/Commits/Stash) jumps in,
  and Enter/Space do the same from Commits specifically (Space already
  stages a Files row, and Stash's own diff is already fully visible on
  selection with "a"/"d" as its real actions, so neither gains a
  second meaning there). Once inside, Up/Down/PgUp/PgDn page the diff
  itself instead of the side box's own list, and Left, Enter, Space or
  Esc all step back out to whichever box is still selected underneath
  — Esc here is the one exception to "Esc closes Git Breach": it only
  backs out of the diff, closing the dashboard everywhere else. Tab/
  Shift-Tab from inside the diff continue the same cycle from that
  box's own position, exactly as if pressed from there directly.
  Selecting a Files/Commits/Stash row you haven't viewed yet this
  session starts its diff fresh at the top; returning to one you have
  — even after visiting several others in between — picks back up
  exactly where you left its scroll, for the whole breakthrough
  session, not just the current "jg" call. Main's own header shows a
  right-aligned "Page X/Y" while
  there's real content loaded, X/Y counted in pages of the box's own
  current height (not raw line numbers) and updating live as the
  terminal resizes or the diff scrolls.
  Local only: there is no command-execution channel to run git against
  a remote session, so "jg" refuses visibly on a remote-connected panel
  or inside an archive view rather than reading the wrong repository on
  this machine under the same-looking path.

  Main's own diff has a second view, toggled by "v" while Main has
  focus: a side-by-side pane pair (old on the left, new on the right),
  the same two-pane shape Compare Faultline's own diff view (see "C" above) uses.
  Scrolling is always linked between the two sides here — there's no
  independent-scrolling mode to opt out of the way Compare Faultline's own "="/
  "≠" toggle offers, since both panes show the same file, not two
  unrelated things. Left scrolls the pair sideways for a long line,
  stepping back out to whichever box is still selected underneath (the
  same action Esc/Enter/Space already reach) once already scrolled all
  the way back to the left edge. A Commits/Stash row touching several
  files stacks each file's own pane content under its own path header,
  one after another; a gap between two hunks of the same file shows as
  a muted "⋮" row on both sides rather than disappearing silently.

  "w" while Main has focus wraps a line too long for the box onto
  further rows, pushed in two columns and tinted along with the rest
  of its own line, instead of leaving it reachable only by scrolling
  sideways. One setting for both of Main's views — the unified pager
  and the side-by-side pair show the same content, so "w" doesn't
  change meaning across "v". Off by default and remembered between
  runs ("git_breach_diff_wrap" under Options); the hint bar's own "w"
  button does the same. With wrapping on nothing overflows any more,
  so the horizontal scrollbar goes blank — and "s" still stages the
  hunk under the view, wrapped or not.

  "s" while Main has focus stages whichever hunk sits at the top of
  the visible area — a byte-exact patch for just that hunk, built
  from the already-fetched diff text. Only meaningful for Files' own
  unstaged diff (not a commit/stash diff, not a Staged row — there's
  nothing to stage those *into*); does nothing anywhere else. No
  separate cursor inside the diff: scroll the hunk you want to the
  top, then press "s". Line-level staging isn't part of this yet —
  a whole hunk at a time, see the key list below.

  A Files row still unresolved from a conflicting merge/rebase/
  cherry-pick/revert/stash-pop shows every "<<<<<<<"/"======="/
  ">>>>>>>" section Main found in the file instead of an ordinary
  diff — "ours" tinted the same green an added diff line already uses,
  "theirs" the same red a removed one does. "o"/"t" (while Main has
  focus) resolve the topmost still-unresolved section by keeping that
  side, re-staging the file automatically once every section in it is
  gone. "C"/"A"/"K" — available no matter which box has focus, not
  just Main — continue, abort, or skip whichever operation Status's
  own fourth line names: "C" only once every conflicted path in it is
  actually resolved (git itself refuses otherwise, naming which path
  still isn't), "A" always confirms first (discards any resolution
  made so far), and "K" does nothing during a plain merge, which git
  itself has no skip step for at all.

  "B" on a Commits row starts a "git bisect" with that commit as
  "good" — "bad" is picked from the same ref picker "d" opens (any
  local branch, tag, or other loaded commit). Once running, "G"/"X"
  mark the current step good/bad and "E" ends it; git's own real
  output (the next revision to test, or "<sha> is the first bad
  commit") shows in Main. Every step can check out a different
  commit, so both this dashboard and the active panel underneath it
  reload each time. "skip" isn't wired to a key yet, nor is
  "git bisect run", log/replay, or visualizing the remaining range.

  "P" on a Commits row opens the same ref picker "d"/"B" already use
  and cherry-picks whichever branch, tag, or loaded commit gets picked
  onto whatever is currently checked out — confirms first only if the
  working tree isn't clean. Deliberately not "the row under the
  cursor" itself: every row Commits shows is already part of the
  current branch's own history, so cherry-picking one back onto the
  same branch would just be refused as an empty pick; the picker is
  where a genuinely different commit actually comes from. Only a
  single commit at a time, and always onto whatever is already
  checked out — marking several at once, or picking onto a different
  branch without checking it out first, aren't part of this yet.

    Tab/     Switch keyboard focus forwards/backwards between Files,
    Shift-   Branches, Commits and Stash (or, from inside Main's own
    Tab      diff, continue the same cycle from whichever box is still
             selected underneath, exactly as if pressed from there)
    Space    (Files only) Stage the row under the cursor if it isn't,
             unstage it if it is (does nothing on a Conflicts row) —
             only shown in the hint bar while Files has focus, since
             it has no meaning on any other box's own row
    b        (Files only) Show the selected file's own blame in Main
             instead of its diff — each line prefixed with the short
             hash/date/author of the commit that last touched it
             (colored the same as Commits' own author coloring), an
             uncommitted change attributed to git's own "Not Committed
             Yet". A one-shot look: moving the cursor goes straight
             back to the ordinary diff. Does nothing useful on a
             Conflicts row (no single history to attribute lines to
             without resolving it first) or an untracked file (never
             added to the index, so no history yet) — both show a
             short message instead of attempting it
    Right    (Commits/Stash) Jump into Main's own diff, giving it real
             keyboard focus — only shown in the hint bar while one of
             these two has focus, since Branches has no diff of its
             own to jump into
    Left/    (Files only) Cycle this box backward/forward through its
    Right    own Changes/Worktrees/Submodules sub-tabs — one shared
             table either way
    Enter    (Files, Changes sub-tab only) Jump into Main's own diff
             for the row under the cursor — a no-op on
             Worktrees/Submodules, which have no diff to show
    Left/    (Branches only) Cycle this box backward/forward through
    Right    its own Branches/Tags/Remotes sub-tabs — one shared table
             either way, so nothing else about the focus ring changes
    Enter    (Branches sub-tab) Check out the branch under the
             cursor — confirms first if the working tree isn't clean
             — only shown in the hint bar while Branches has focus;
             does nothing on the Tags sub-tab (a tag has no checkout
             equivalent)
    Enter/   (Commits only) Same jump into Main as Right, plus two more
    Space    keys that are otherwise free there — Space already stages
             a Files row and Stash's own diff is already fully visible
             on selection, so neither gains this second meaning there
    d        (Commits only) Diff the commit under the cursor against a
             picked ref — opens a list of every local branch, tag, and
             other loaded commit; picking one shows the selected
             commit's own diff against it (not the other way around —
             the direction a user who selected this commit and picked
             something to compare it *to* actually expects). A
             one-shot look, like "b" on Files: moving the cursor
             afterward goes straight back to the ordinary commit diff.
             No reverse-diff key yet — swapping the two refs would be
             the whole of it, just not wired to a key
    d        (Branches sub-tab) Delete the branch under the cursor,
             after confirming — always confirms, unlike Enter, since
             deleting a branch is itself the irreversible action.
             Refuses with the same error git itself gives for an
             unmerged branch (never force-deletes); does nothing on
             the current branch
    m        (Branches sub-tab) Merge the branch under the cursor
             into whatever is currently checked out — confirms first
             only if the working tree isn't clean, same restraint as
             Enter's own checkout; does nothing on the current branch
             itself. A conflicting merge isn't an error: it lands you
             in the conflict view below with the merge already
             in progress, ready for "o"/"t" and then "C"
    f        (Remotes sub-tab) Fetch the remote under the cursor in
             the background — no confirm, it only ever updates this
             repository's own remote-tracking refs
    p        (Remotes sub-tab) Push the current branch to the remote
             under the cursor — always confirms first, showing the
             exact command about to run. Does nothing on a detached
             HEAD (no branch name to push)
    P        (Remotes sub-tab) Pull from the remote under the
             cursor — fetch plus merge in one step, confirming first
             only on a dirty tree. A conflicting pull lands in the
             same conflict view a conflicting merge already does
    a        (Tags sub-tab) Create a new, lightweight tag at HEAD,
             after typing a name in a prompt
    d        (Tags sub-tab) Delete the tag under the cursor, after
             confirming — always confirms, same reasoning as
             Branches' own "d"; no "unmerged" concept for a tag to
             safely refuse on the way a branch delete sometimes does
    a        (Stash only) Apply the entry under the cursor onto the
             working tree — confirms first only if the working tree
             isn't clean; the stash itself is never removed
    p        (Stash only) Pop the entry under the cursor — apply and
             drop in one step, same confirm restraint as "a". A
             conflicting pop keeps the stash entry anyway (matching
             real "git stash pop") and isn't an error: it lands you in
             the conflict view below, same as a conflicting merge
    d        (Stash only) Drop the entry under the cursor, after
             confirming — always confirms, like Branches' own "d",
             since dropping a stash is itself the irreversible action
    ↑ ↓/     (Main only) Scroll the diff line by line or page by page —
    PgUp/    native tview.TextView scrolling once Main actually has
    PgDn     keyboard focus; PgUp/PgDn page whichever side box's own
             list instead while one of the four side boxes has focus,
             the ordinary way to move through a long list
    Left/    (Main only) Step back out to whichever box is still
    Enter/   selected underneath, returning real keyboard focus there
    Space    — works no matter which key originally jumped into Main.
             In the side-by-side view (see "v" below) Left instead
             scrolls the pair left while there's still room to, only
             stepping back out once already at the left edge
    →        (Main, side-by-side view only) Scroll the pair right
    v        (Main only) Toggle Main's own diff between the unified
             pager and the side-by-side view
    s        (Main only, Files' own unstaged diff only) Stage the
             hunk currently at the top of Main's own visible area —
             a byte-exact patch for just that hunk. No separate
             cursor inside the diff: scroll first, then press "s".
             Does nothing on a commit/stash diff, a Staged row, or
             anywhere a cursor-moved reload has just replaced what
             was showing
    B        (Commits only) Start a bisect with the commit under the
             cursor as "good" — "bad" comes from the same ref picker
             "d" opens. Only reachable while no bisect is already
             running
    G/X      (Commits only, while bisecting) Mark the current step
             good/bad
    E        (Commits only, while bisecting) End the bisect —
             "git bisect reset"
    P        (Commits only) Open the ref picker and cherry-pick
             whichever branch, tag, or loaded commit gets picked onto
             whatever is currently checked out — confirms first only
             on a dirty tree
    o/t      (Main only, a Conflicts row's own view) Resolve the
             topmost still-unresolved section by keeping "ours"/
             "theirs" — re-stages the file automatically once every
             section in it is gone
    C        Continue whatever merge/rebase/cherry-pick/revert Status's
             own fourth line names — works no matter which box has
             focus; does nothing without one in progress
    A        Abort whatever operation is in progress, after
             confirming — always confirms, since this discards any
             conflict resolution made so far; works no matter which
             box has focus
    K        Skip the commit currently causing a conflict, during a
             rebase/cherry-pick/revert — does nothing during a plain
             merge, which git itself has no skip step for; works no
             matter which box has focus
    c        Commit whatever is currently staged, after typing a
             message (does nothing with nothing staged) — works no
             matter which box currently has focus, since committing
             doesn't depend on which row is selected anywhere
    r        Re-read the repository's current status/branches/commits/
             stash — works no matter which box currently has focus
    /        (Files/Branches/Tags/Stash) Filter that box by a plain,
             case-insensitive substring — press "/" again while one
             is active to clear it instead. Not this app's own
             glob/regex filter menu elsewhere; Commits has no filter,
             since its lane/branch graph needs the whole list
    Esc      Close — except from inside Main's own diff, where it only
             steps back out to whichever box is still selected
             underneath (the same as Left/Enter/Space above) instead of
             closing the dashboard

[::b]Log Holepunch screen ("jL")[::-]

  Not a fixed destination like every other member of the "j" family —
  "jL" reads whichever log files are in the active panel's own current
  directory right now, the same way "l" (Look) always acts on whatever
  is currently selected. No arguments, no flags: stand somewhere (e.g.
  /var/log, /var/log/nginx, a Docker container's own log directory) and
  press "jL". Works the same way while the active panel is connected
  to a remote session ("gc"/"@") — reads through that same connection
  instead of the local filesystem, since it's already open; the
  selection screen's own title names which connection in that case.

  Step 1 — file selection: every logrotate family found in that
  directory (e.g. access.log, access.log.1, access.log.2.gz, collapsed
  into one row) with a summary of how many of its own files are
  compressed, plus the family's own newest file's Size and Modified
  time. The "✕" glyph in the title bar's own top-right corner is
  a mouse-clickable equivalent to Escape — both screens below have one.

  On Linux, with "journalctl" on $PATH, a "systemd-journal" row is
  offered above the file list — the journal's own binary store is not
  a file this directory scan can ever find. Opening it reads the last
  2000 entries by default via "journalctl -o json" (Options → Log
  Holepunch → "Journal window (lines)" to change it); the rest of the
  view (filter, timeline, follow, Statistics) works exactly as it does
  for a file, but "r"/follow re-run that same bounded read rather than
  tailing it, and there's no unit/boot selection yet. Never offered on
  a remote-connected panel — no command-execution channel reaches
  "journalctl" on the other end, only ever this machine's own journal.

    Enter    Open the Log Holepunch view for the family (or the
             systemd-journal row) under the cursor
    r        Re-scan the directory
    z        Toggle skipping compressed rotations on the next open
             (global for this screen, not per family — the title
             bar and each family's own Info column always show the
             current state, and the next open is all this affects)
    Esc      Close

  Step 2 — Log Holepunch view: every selected file's own lines, merged into
  one chronological stream, opening with the list itself already
  focused (the row just above its header turns the same color as a
  focused input field while it is — Tab/Shift+Tab move focus to
  Filter/Time/Level/the timeline instead, see below).
  All times are shown in local time; a timestamp without a time zone is
  taken to be local already.
  The format of each file is detected automatically: JSON Lines;
  syslog RFC 3164/5424 (a classic "Mon _2 HH:MM:SS" or modern
  rsyslog's own ISO8601 timestamp, either one); Apache/nginx/CUPS's
  own access log (Common/Combined Log Format); a generic "timestamp
  [level[] message" line covering most everything else with a leading
  or bracketed timestamp — dash or slash date, dot or comma before the
  milliseconds, level itself optional (dpkg.log's own timestamped-
  but-level-less lines) or module-prefixed (Apache's own
  "[core:error[]"), PHP-FPM's and Apache's own bracketed date shapes
  included; apt's own /var/log/apt/history.log (a transaction's own
  Start-Date carried forward onto every untimestamped line in it,
  Commandline/Install/Upgrade/... included, until the next Start-Date
  or the transaction's own End-Date); apt's own eipp.log (no
  timestamp anywhere in this one at all — a snapshot of package
  state, not a sequence of timed events — but every field still shown
  under its own stanza's "Package:" as Source); or plain text as a
  fallback. .gz/.xz/.zst/.bz2 files are decompressed transparently,
  unless "z" on the selection screen skipped that family's own
  compressed rotations for this open — the title bar then also shows
  how many were excluded that way, separately from "skipped" (a file
  that failed to read or whose compression isn't recognized at all).
  When a line's own format gives no level at all (classic syslog
  RFC 3164 never does, and the generic format's own level is
  optional), the message text itself is checked for one: a leading
  "ERROR:"/"[WARN]"-style token, a Java/Logback-style
  "elapsed [thread] LEVEL logger - message" line, a logfmt-style
  "level="/"lvl="/"severity=" pair, or a whole second log line nested
  inside the message (some agents write their own fully-timestamped,
  leveled line straight into syslog). A level recovered this way shows
  in a paler shade of its usual color — real signal, but a scanned
  guess rather than a field the log format itself declared; an
  Apache/nginx/CUPS access log's own HTTP status is treated the same
  way for a 4xx response (paler Warn — a 404 is routine, not
  necessarily a server problem), while 5xx is a full-strength Error.
  A parse error in one file of the family (a corrupted rotation, say)
  only blanks the view when every file failed — otherwise the entries
  that did read fine still show, with the error noted in the title bar
  instead. The current (most recent) file's own lines show first,
  immediately — a logrotate family's older, rotated files stream in
  afterward in the background, an animated glyph in front of the
  files count in the title bar for as long as that is still happening.
  The title bar shows running counts (events/files/skipped/
  errors/warnings, plus how many entries currently match if the filters
  narrow it, and "● following" while follow is on). Once read, a
  rotated file is cached (in memory always; on disk too for a remote
  connection, see Options → "Log Holepunch") so reopening the same
  family later skips re-reading it. Clicking the Time
  column header reverses the list between newest-first (the default,
  so the most recent activity is right there without scrolling) and
  oldest-first, the same arrow-suffix convention the panel's own
  Name/Size/Modified column headers already use. A mini-timeline above
  the table shows the matching entries' own density over time, labeled
  with its own start/end time so the scale is clear — red where a
  bucket contains an error, the app's own warning color where it
  contains a warning but nothing worse. It reflects the same entries
  the table currently matches (every file in the family, narrowed by
  whichever Filter/Time/Level filters are active), not the family's
  full, unfiltered range.

  The timeline is its own Tab stop, right between Level and the list,
  and is itself interactive: click a single bar, or drag across
  several (either direction), to select a time range; with the
  keyboard, Tab onto it and use Left/Right to move one bucket at a
  time, Shift+Left/Right to extend the selection from wherever it
  started. Enter, Space, or simply releasing the mouse applies the
  current selection — writes "between <start> and <end>" straight into
  the Time field above, the same expression you could type by hand,
  which immediately narrows (and re-draws) the timeline to that range.
  Clear the Time field to go back to the full span. While follow mode
  is re-reading in the background, the timeline's own display freezes
  for as long as it holds keyboard focus or a drag is in progress —
  the list keeps updating live regardless, only the bar visibly pauses
  so an in-progress selection never has its buckets shift out from
  under it.

  The start/end labels show the bare time once the matching entries
  themselves all fall on the same calendar day — based on what was
  actually found, not on the Time field's own text, so a "between ...
  and ..." expression that crosses midnight can still show bare time
  if the data it matched happens to cluster within one day. The bar's
  own bucket counts and colors never depend on this, only the label
  text does. All three filter fields' own labels turn red while their
  current text doesn't parse — an unbalanced "(" for Filter, an
  out-of-range value like "29:59:59" for Time, a typo'd level name
  for Level — and green once it does, or while the field is empty. An
  unparseable filter is simply not applied (matching everything, as
  if that field were blank) rather than blocking the others, so the
  label color is the only sign anything was actually wrong.

    Filter          A boolean query over Source and Message, narrowing
                     the list live and highlighting every positively-
                     matching term (never one whose own absence is what
                     made an entry match — see "not"/"nand"/"nor"
                     below). A bare word is a case-insensitive substring
                     match, same as before; two words with nothing
                     between them ("foo bar") mean AND, the same as
                     typing several words always has. AND, OR, NAND,
                     NOR, NOT (case-insensitive) combine terms or
                     parenthesized groups — "nand"/"nor" are the negated
                     forms of "and"/"or" ("a nand b" is "not (a and
                     b)"), precedence is NOT tightest, then AND/NAND,
                     then OR/NOR, and parentheses override it:
                     "keyword1 and (keyword2 or keyword3)" means exactly
                     what it reads as. Quote a term in double quotes to
                     search for a literal "and"/"or"/"not"/"nand"/"nor",
                     or one containing a parenthesis or whitespace an
                     operator would otherwise swallow. An expression
                     that doesn't parse simply isn't applied, the same
                     "no error shown, that part of the filter is just
                     off" contract an unparseable Time/Level expression
                     already has
    Time            Same "before"/"after"/"between ... and ..."/
                     relative expressions the Action Log's own Time
                     field already accepts
    Level >=        A minimum severity ("warn" shows WARN and
                     everything worse — ERROR, FATAL — not just exact
                     WARN matches), a level a scanned guess recovered
                     from the message text included same as one the
                     format declared outright; an entry with no level
                     at all, recovered or not, never passes this
                     filter, even "trace"
    Tab / Shift+Tab Move between Filter, Time, Level, the timeline, and
                     the list
    e               Jump to the next error (wraps around)
    w               Jump to the next warning (wraps around)
    Enter           Show this entry's full text, with the current
                     filter still highlighted — plus a Raw section
                     with the original, unparsed line, but only when
                     it actually differs from the extracted message
    r               Re-read the same files
    f               Toggle follow (the same idea as "tail -f", merged
                     live across every selected file at once): re-reads
                     the same files every two seconds by default
                     (Options → Log Holepunch → "Follow interval
                     (ms)") and keeps rendering, the cursor following
                     along if it was already on the last row
    s               Statistics: counts by level and by source (top 10),
                     over whatever currently matches the three filters
    Esc             Back to file selection

  "e"/"w"/Enter/"r"/"f"/"s" all act on the list, not whichever filter
  field currently has focus — typed into a field instead, they're
  just ordinary characters. The title bar says this once ("...need the
  list focused"), rather than repeating it on each of those six keys.

  All three filters combine (AND, the same rule the Action Log's own
  keyword/time pair already follows) — an unparseable Time or Level
  expression simply isn't applied, no error state shown for it. The
  table itself renders at most 2,000 matching rows at once (a real
  /var/log/nginx/access.log family can run into the hundreds of
  thousands of lines); the title bar's own counts always report the
  true total regardless, so narrowing the filter further is still the
  visible next step.

[::b]Sessions screen ("js")[::-]

  This host's own local GNU screen, tmux, and Zellij sessions, listed
  together in one table (all three side by side, never just one) —
  Backend colored the same as its own status-bar segment (screen=disk
  blue, tmux=inode violet, zellij=kernel gold), Status shown as ✔
  (green, attached), ✘ (red, detached), or – (muted, unknown — Zellij's
  own list-sessions never reports this at all). Each row carries three
  of its own actions, reachable by clicking, or with the keyboard via
  the arrow keys to reach the cell and Enter or Space to run it:

  ⭢  Attach       Suspends breakthrough and hands the real terminal to
                   the session — screen -D -r / tmux attach -d / zellij
                   attach, taking over a session already attached
                   somewhere else the same way a real shell would
                   (Zellij needs no takeover at all — it natively
                   allows more than one attached client at once).
                   Returns to breakthrough automatically the moment you
                   detach or the session itself ends, with no extra key
                   to press.
  ⇶  New window   Not available yet — needs a real, embedded terminal
                   inside breakthrough itself; shows a notice that
                   clears on its own after a few seconds.
  ✕  Close        Ends the session outright (screen -X quit / tmux
                   kill-session / zellij kill-session) — asks first,
                   the same as Remove.

  mosh isn't listed here at all: unlike the three above, a mosh-server
  instance has no listing command and no way to be reattached to once
  the client that started it is gone — reconnecting needs the one-time
  secret key it printed at startup, never recoverable afterward.

  Clicking a row's own Name/Backend/Status cell attaches too, the same
  as pressing ⭢ — the row's own obvious action needs no separate cell
  of its own. "x" or Delete closes the currently selected row's session
  from anywhere in that row, the same shortcut Remove uses in the
  Connect dropdown. "r" re-reads the live session list; Escape closes
  the screen.

  Local sessions only, for now — attaching to a session on a remote
  host, and the "New window" action actually working, are both later
  work.

  The reload glyph (⭯) in the title bar's own top-right corner is a
  mouse-clickable equivalent to "r" — a session can be started, attached,
  or closed by something else entirely while this screen is open.

[::b]SSH Keys screen ("jk")[::-]

  An inventory of this user's own local SSH key pairs under ~/.ssh, plus
  forms to generate a new one and to copy a public key to a server for
  passwordless access.

  Up / Down         Move between key pairs
  r                 Re-scan ~/.ssh and re-check the running ssh-agent
  a                 Generate a new key pair (see below)
  c                 Copy the selected key pair to a server (see below)
  Escape            Close the SSH Keys screen

  Name/Type/Fingerprint/Comment come from parsing the actual key files
  (golang.org/x/crypto/ssh), never a second, hand-rolled key-format
  reader. Encrypted shows whether the private half is passphrase-
  protected; for a modern OpenSSH-format key this is known even without
  the passphrase, since such a key still carries its own public half in
  the clear. Perms shows the private key file's own permission bits, in
  a warning color when group or other has any access at all — sshd
  itself refuses to use such a key. Agent shows ✔ (loaded in the running
  ssh-agent), ✘ (not loaded — completely normal, never an error), or –
  when there's nothing to check against (no running agent, or no
  fingerprint at all to look up). A key pair missing one of its two
  halves, or a private key that failed to parse outright, says so in its
  own Note column rather than being silently dropped from the list.

  The reload glyph (⭯) in the title bar's own top-right corner is a
  mouse-clickable equivalent to "r" — a key can be generated, removed,
  loaded, or unloaded by something else entirely while this screen is
  open.

  "a" opens a form (Algorithm — ed25519/rsa/ecdsa, never dsa — a
  key-size/curve field for rsa/ecdsa only, Filename, Comment) and builds
  the exact ssh-keygen command that would create it, always into ~/.ssh
  under the filename you choose — never raw syntax to type yourself, and
  never a path outside ~/.ssh. A filename already in use (either half of
  the pair) is refused rather than silently overwritten. The exact
  command is always shown for confirmation before it runs, via a real,
  attached terminal. There is deliberately no passphrase field: the
  confirmed command never carries -N, so ssh-keygen itself prompts for
  one interactively right there in that same terminal — the only way to
  set one that never ends up sitting in this process's own argv or a
  shell's history.

  "c" opens a form (Host, Port, User — typed by hand, or filled in from
  an already-open remote tab via "Pick tab…") for the currently selected
  key pair, and installs its own public half into that user's remote
  authorized_keys, the same end result ssh-copy-id itself produces:
  never a duplicate line, the existing file backed up first, and the
  permissions sshd itself requires set explicitly. The exact ssh command
  is always shown for confirmation before it runs, via a real, attached
  terminal — whichever auth the target needs (agent, a passphrase, a
  password) needs one. Right after a successful install, this also runs
  a second, quick, non-interactive check that the new key alone — not
  some other identity an agent happens to already offer — now actually
  gets in with no prompt at all, and reports that result plainly.

[::b]Split view ("s")[::-]

  Two of your open tabs on screen at once, instead of one at a time.

  s                 Split / unsplit — the button bar's own "s Split"
                    does the same
  z then o          Flip between side by side and above/below (the "z"
                    chord's own display-toggle family)
  Tab               Move between the two panes; clicking a pane does the
                    same

  The pane you are in keeps the keyboard, the context menu, and every
  shortcut — the other one just sits there until you move to it, and the
  highlighted row shows you which is which at a glance. Each pane's own
  number strip marks the tab it holds.

  With only one tab open, "s" opens a second one on the same directory,
  which is the usual starting point for copying between two places in
  one tree. Otherwise it pairs you with the tab you last split with, or
  the next one along.

  To pick the other pane yourself, open the tab list ("t") and use a
  row's "◫" button — on a real tab to show that one beside the current
  one, or on the "+ New tab" row to make a fresh tab and split with it
  in one go.

  Switching tabs while split (Ctrl+1...Ctrl+0, or the list) replaces
  what the pane you are in shows; the other pane stays put, and neither
  ever swaps sides. Closing either pane's own tab ends the split.

  Whether panes sit side by side or stacked is a setting
  ("split_stacked", also in Options → Behavior), so it survives a
  restart — as does the split itself, along with the tabs.

[::b]Batch rename (context menu's "Batch rename")[::-]

  "Batch rename" is itself a submenu: "Rename..." opens the full
  pipeline below; "Prefix..." asks for just a prefix, then opens this
  same screen with the Template step already set to "<prefix>{name}"
  and focus on the preview — a shortcut into the same engine, not a
  second one.

  Steps down the left, that step's own settings on the right, a live
  preview of every selected file underneath — updated on every change,
  no separate "Preview" button to press first.

  Applied to a single folder (nothing else selected), it renames the
  files and subfolders inside that folder, not the folder itself.
  Select several items first to rename them directly, folders
  included.

  Left / Right      Move between the steps and the settings
  Up / Down         Move between steps, or between one step's settings
  Enter / Space     Change the selected setting — toggles a yes/no
                    directly, cycles a choice, or opens a field for
                    text/a number (Enter commits it, Escape discards)
  Tab / Shift+Tab   Move between the steps, the settings, the preview
                    and the buttons underneath them
  Escape            Close without renaming anything

  In the preview:
  Space             Skip this row (or take it back in) — a skipped
                    file isn't renamed and doesn't take a number
  u / d             Move this row up / down: the numbering order, by
                    hand ("Count in" switches to "As listed")
  n / p             Jump to the next / previous row that changes
  c / C             Jump to the next / previous conflict

  The steps always run in this order: Search & Replace, Case, Trim,
  Template, Numbering, Extension — a step left at its default setting does
  nothing, there's no separate on/off switch to also set; a ● in front
  of a step's name means it currently changes something. A line under
  the settings explains whichever setting is selected. Search &
  Replace and Case only ever touch the name, never the extension;
  Extension only ever touches the extension. With "Regex" on, the
  replacement may use $1 / ${1} / \1 for capture groups. A folder's
  name is never split at its last dot unless "Treat folder names as
  having extensions too" is on — "my.project" stays "my.project".

  The preview shows every selected file, changed or not: an unchanged
  name is dimmed, a conflict (would collide with something that isn't
  moving out of the way, on disk or in the same batch) is shown in
  red with why, right where it's about to happen — nothing is written
  until "Rename" is pressed and confirmed. A rename *chain* is fine:
  if 2.txt becomes 3.txt while 1.txt becomes 2.txt (or two names swap
  outright), the renames run in the order that makes it work, through
  a temporary name where needed. A rename that only changes letter
  case is fine too, even where the filesystem ignores case. "Reset all
  steps" clears the whole pipeline without closing the screen; "Undo
  last rename" (context menu, right below "Batch rename") reverses
  whatever the last confirmed rename actually did.

  Template rebuilds the name from a pattern: {name} (as it stands after
  the steps before it), {ext}, {counter} (Numbering's own counter),
  {parent} (the folder's name) and {date} (modification date, printed
  per "Date format" — a Go layout, or strftime with the switch on, the
  same choice Duplicate offers). "{parent}_{date}_{counter}" turns
  IMG_0042.JPG into Holiday_2026-03-09_001.JPG. Anything else in the
  pattern is literal.

  Numbering counts in the order the preview shows — "Count in" picks
  that order (as listed, by name, by modification time), "Reversed"
  flips it, and u/d in the preview arrange it by hand.

  "Save preset..." keeps the whole pipeline under a name; "Load
  preset..." lists the saved ones (Enter loads, d deletes after
  asking). Presets are plain JSON files, one per preset, under
  ~/.config/breakthrough/rename-presets/ (or $XDG_CONFIG_HOME) — easy
  to copy to another machine or keep in version control.

[::b]Sed Replace ("S", or context menu's "sed")[::-]

  Runs a real sed(1) substitution against the current selection, or the
  current row if nothing is marked — never reimplemented (see
  internal/replace). Not available in an archive view or on a remote
  panel.

  Three independent widgets stack top to bottom: the Find/Replace/
  Advanced-script fields, the five flag toggles below them, and
  Preview/Cancel at the bottom. Tab/Shift+Tab cycle only within the
  fields themselves (Find → Replace with → Advanced script, wrapping
  back); reaching the flags or Preview/Cancel is a click, the same way
  moving from the fields to a different widget entirely always is in
  this app. Escape closes from any of the three, typed text and all.

  Enter / Space       In the fields: commit and move to the next one.
                      On a flag: toggle it. On Preview/Cancel: run it

  Typing anything into "Advanced sed script" overrides Find/Replace/
  Regex/Case-insensitive/Replace all matches entirely — Extended regex
  (-E) still applies even then, since it's a real sed invocation flag,
  not just a guided-mode escaping choice. The other four flags: Regex
  (Find is a pattern, not literal text), Case-insensitive, Replace all
  matches per line, and Keep a .bak backup before overwriting — each
  remembered as its own default for next time, the same self-adapting
  behavior Rsync's own flags already have.

  "Preview" runs the substitution read-only against every target, in
  the background, with a live "Checking N of M" status — nothing is
  written yet. The result lists Name/Line/Excerpt per changed line; a
  script that shifts lines around (inserts or deletes a whole line)
  shows one summary row instead of a misleading line-by-line diff,
  since position no longer lines up 1:1 past that point; a target that
  couldn't be processed at all shows "skipped: <reason>" in its place.
  From here, "Apply" asks first (the same confirmation style Remove/
  Empty Trash already use) before writing anything back — "Cancel"
  discards the whole attempt and closes outright, "Back" (or Escape)
  returns to the form with Find/Replace/flags still exactly as typed,
  to fix a typo without starting over.

[::b]Compare Faultline ("C")[::-]

  Also reachable as "jC" (see the "j" chord family above) — the exact
  same action under both.

  Answers "are these the same, and if not, what's different" — for
  two files, or two whole directory trees. Needs exactly two things to
  compare: mark two entries (in either order — they're compared in
  the order they're listed), or open split view ("s") and put the
  cursor on one entry in each pane, nothing marked at all.

  Two files opens a small overlay: size and modification time side by
  side, with an immediate verdict — "Different" the moment sizes
  disagree, "Probably identical" when size and time both agree,
  "Uncertain" when only the size does (same size, different time is a
  real, common case: touched, re-saved, or copied without preserving
  timestamps — this heuristic genuinely can't tell). "Compute hash"
  settles it for certain (SHA-256, cancellable, the same progress
  animation Properties' own hashing shows); "Show diff" opens a real
  line-by-line comparison, two panes side by side (red/green, the same
  as any other diff), disabled for a binary pair or a directory. Tab
  switches which pane Up/Down/Page Up/Page Down scrolls; the title
  bar's own "=" / "≠" button links the two panes to scroll together or
  lets them scroll independently.

  "w" — or the "¶" / "…" button left of that one, or the hint bar's
  own "w" — wraps a line too long for its pane onto further rows
  instead of leaving it reachable only sideways ("¶" means wrapping,
  "…" means the line runs off the edge). The line-number gutter stays
  clear on those extra rows, and the two sides stay aligned with each
  other: a wrapped line and its counterpart always start on the same
  row, linked scrolling or not. Off by default and remembered between
  runs ("compare_diff_wrap" under Options).

  Two directories opens a full screen: every path that differs, plus
  every path that exists on only one side — a directory that's
  one-sided is shown once, never descended into, so an old untouched
  backup folder is one row, not thousands. Identical rows are hidden
  by default ("i" shows them too). "m" switches between the same
  quick size+time check the file overlay uses and a real hash
  comparison, re-scanning either way. Enter on a differing text pair
  opens the same diff view as above; "c" copies a one-sided item
  across to the other side, after asking.

[::b]Rsync ("R")[::-]

  Builds and runs a real rsync(1) command — the actual system binary,
  not a reimplementation — for anything too big or too fussy to trust
  to Copy/Paste: a huge tree, a flaky link worth resuming, a job that
  needs --delete or an exclude list. Opens with Source pre-filled from
  the current selection's single entry (or the panel's own directory
  with nothing selected) and, if a split view is open, Destination
  pre-filled from the other pane — the one case where "the other
  side" is unambiguous. If the tab a field defaults from is currently
  connected via the Connect dialog, that field opens already showing
  "user@host:path" instead of a bare local one, and the connection's
  own port (when it isn't the default 22) travels through to a real
  -e 'ssh -p PORT' flag automatically — lost again the moment the
  field is edited to anything other than exactly what was filled in,
  since there's no way to know a non-default port from typed text
  alone. Either field also accepts a typed "user@host:path" for a
  remote endpoint never connected to at all, exactly as rsync itself
  would expect. Syncing between two remote endpoints at once shows a
  warning line beneath the preview: rsync -e ssh has no server-to-
  server transfer mode of its own, so every byte still relays through
  this machine over two separate ssh connections, never directly
  between the two remote hosts.

  "Pick source tab…"/"Pick destination tab…" open a list of every
  currently open tab (local or already connected via the Connect
  dialog) as an alternative to typing or trusting the one-shot default
  above — picking one fills the field exactly the way opening Rsync
  fresh from that tab would have, connection and all, so a remote
  tab's own Host/User/port still travel through to the real invocation.

  The toggle "Copy the folder's contents in (not the folder itself)"
  turns rsync's own classic, easy-to-get-wrong trailing-slash-on-
  source ambiguity into one explicit, named choice instead of a typo
  risk. Off by default — the source folder itself lands inside the
  destination, matching how this app's own Copy/Paste already
  behaves; switching it on copies only what's inside the source
  folder, into the destination directly. Flipping it also adds or
  removes that same trailing "/" on the Source field itself, not just
  in the live preview below. Opened on a single file instead of a
  folder, turning it on substitutes that file's own parent directory
  (still with the trailing "/") rather than appending one to a
  filename, since "contents" has no meaning for a plain file — turning
  it back off restores the exact original file, not just that
  directory with the slash removed.

  Further toggles: Archive mode (-a, permissions/times/symlinks
  preserved — on by default), Compress data in transit (-z), Delete
  extraneous files from the destination (--delete — the one flag here
  that can permanently remove files at the destination, so it's shown
  in warning color the moment it's on, both in the toggle row and in
  the live preview below), and Dry run (-n, shows what would happen
  without changing anything). The toggles start out the way the last
  run left them, except --delete: it always starts off, and running
  with it on asks first, unless Dry run is on too. Exclude takes
  comma-separated patterns, each becoming its own --exclude=...; Extra flags appends any further
  raw rsync flags verbatim, for anything the toggles above don't cover.

  The exact command about to run is shown live underneath, updating on
  every keystroke and every toggle — never a guess, always the literal
  shell-quoted command line. "Run" suspends breakthrough the same way
  Edit or the bash command line already do and hands the real terminal
  to rsync, so its own --info=progress2 live progress renders exactly
  as it would from a shell; breakthrough resumes and reloads every
  open tab once it exits, not just the active one. "Run in background"
  instead keeps breakthrough fully
  usable the whole time — Copy/Cut/Paste included, running at the same
  time if you start one — showing a live "rsync N%" percentage in the
  status bar instead, parsed from that same --info=progress2 output;
  only one background rsync runs at a time, a second one asked for
  queues behind it the same way a second Paste already does. Ctrl+C
  asks to cancel a running background rsync — and a
  running Compress/Extract, if one happens to be active too, both in
  the same confirmation — unaffected by whatever a concurrently
  running Paste's own Ctrl+C pause dialog (see "Paste conflicts"
  above) ends up answering, and always all-or-nothing (both jobs,
  both their own queues). The status bar's own rsync segment has a
  clickable "✕" too, for stopping just the current run without a
  queue asked about at all; "mR" opens its own dialog instead, asking
  "current job only" or "current plus its own queue" specifically for
  rsync, leaving any running Compress/Extract completely untouched
  either way (see the Keyboard Reference's "m" family). The one thing
  none of these can do that "Run" can: answer an interactive prompt,
  since a backgrounded rsync's own stdin deliberately reads from
  nothing. "Run in background" refuses outright, before
  starting anything, if Source or Destination is still a connection
  that last authenticated with a typed password — pointing to "Run"
  instead, which can answer that prompt on its own attached terminal;
  a remote address typed by hand with no known connection at all has
  nothing to refuse, and an untrusted ssh host key still fails fast
  with a real error instead of hanging.

[::b]Tabs[::-]

  Several directories open at once in the same window, one visible at a
  time. Each tab keeps its own history, filter, sort order, selection
  and cursor position — switching away and back leaves everything
  exactly as you left it.

  Ctrl+1 ... Ctrl+0  Jump straight to that tab (...+0 is the tenth) —
  Alt+1 ... Alt+0    either modifier, whichever your terminal reports
  Ctrl+Tab           Open the switcher on the next tab; press again to
  Ctrl+Shift+Tab     keep moving, Enter to go there, Escape to stay put
  t / Ctrl+T         Open the switcher on the current tab; press again
                     to walk to the next one

  In the switcher: Up/Down picks a tab, Enter or Space goes to it,
  Escape stays put, and the last row opens a new one. Right steps onto
  that row's own "✕" button and Enter or Space there closes the tab
  (Delete does the same from anywhere in the row); the cursor then moves
  to the row above. The first tab has no "✕" — one tab always stays
  open.

  The numbered strip after the filter button shows the open tabs; the
  highlighted number is the one you're on. Click a number to switch,
  click "+" for a new tab, click anywhere else in the strip to open the
  switcher — which lists every tab's full directory, since the numbers
  themselves deliberately don't say what any tab holds. The context
  menu's own "Tabs" section reaches New tab, Close tab and the switcher
  too.

  Ctrl+1...Ctrl+0, Alt+1...Alt+0, and Ctrl+Tab/Ctrl+Shift+Tab each
  depend on the terminal actually reporting that key combination —
  most modern terminals report at least one of Ctrl or Alt, some older
  ones report neither, in which case nothing happens. "t", Ctrl+T, the
  strip, and the context menu all work regardless of what your terminal
  can report.

[::b]Terminals[::-]

  A separate, independent set of live embedded remote terminals — one
  per open connection, each a real background process that keeps
  running whether or not it's the one on screen right now. Unlike
  Tabs above, a Terminal has no directory or file list of its own;
  it's a terminal, not a panel.

  The Terminal strip sits right after the tab strip's own numbers and
  "+", in the same header row — a number per currently open Terminal,
  then its own "+" (click it for a new one), the identical
  numbers-then-"+" order the tab strip itself reads in. Deliberately
  drawn in a fixed gray-on-white look (white-on-gray for whichever one
  is active) that doesn't change with the color scheme, so it always
  reads as its own thing next to the themed tab numbers beside it.
  Click a number to switch, click anywhere else in the strip for the
  full switcher below.

  T                  Open the Terminal switcher — only while the panel
                     itself has focus, the same as "t" for Tabs above.
  gT                 The same action again, reachable through the "g"
                     chord (see Chords above) — a second, mnemonic
                     path to this one switcher, not a separate one.
  Alt+T              The same switcher, but reaches it regardless of
                     where the keyboard focus currently is — including
                     from inside an open Terminal, to switch straight
                     to a different one or reach "Go to file view"
                     there — the only one of the three that does.

  The switcher looks and works like the Tab switcher above, with one
  more column: every row — a currently open Terminal and every other
  connection the shared, disk-persisted connection history remembers
  (the same one the Connect dialog and the "gs" chord's own dropdown
  already keep across restarts) — gets a number, a label, an Action
  cell, and a "✕". A row's own label is colored the identical way the
  "@" connections menu above already colors its own rows: green if
  reached successfully before (a brighter green for whichever one is
  currently connected), red if the last attempt failed, plain white
  if it's never actually been dialed through yet. What those two
  right-hand cells do depends on the row:

    An open Terminal (live or exited): the label switches to it; the
    Action cell reads "⏏" and disconnects it; "✕" does the same — there
    being nothing else "remove" could mean for something still
    running. Disconnecting still leaves the connection in history,
    exactly as reopenable as any other entry there.

    A history-only connection (no open Terminal of its own right now
    — you closed it, or it's from a previous run entirely): the label
    opens a new Terminal straight to it, no dialog in between; the
    Action cell reads "✎" and opens the existing "Add new ssh
    connection" dialog prefilled, the same Edit the "gs" dropdown's
    own history already offers; "✕" here does mean delete — it drops
    the entry from history outright.

  "+  New terminal" opens that same "Add new ssh connection" dialog
  blank — Host/Port/User plus the agent-forwarding/compression/
  verbose/X11 flags — and, while a Terminal is actually on screen,
  "Go to file view" returns to the panel. Up/Down picks a row,
  Right/Left move between its three columns, Enter or Space
  activates whichever one's selected, Escape stays put. A bare
  digit (no Ctrl or Alt) jumps
  straight to that numbered row's own label action — switching to an
  open Terminal, or connecting straight to a history-only one — and
  closes the switcher immediately; only the first ten rows get a
  digit this way, the same "...0 is the tenth" numbering Tabs above
  uses. Both the digit jump and reusing the dialog with its submit
  pointed back here (rather than the "gs" dropdown's own one-off ssh
  launcher) are the two things this switcher has that the Tab
  switcher doesn't.

  A Terminal fills most of the screen, but not quite all of it: the
  panel's own top row stays visible above it (filter, the strips
  themselves), with the path bar's own spot repurposed to name which
  connection this particular Terminal is open to instead — one merged
  row, not a path that no longer means anything plus a separate line
  underneath it, so the screen while viewing a Terminal still looks
  like part of the same app, not a bare takeover.

  If a Terminal's own remote process ends on its own — the connection
  drops, you log out on the far side — nothing happens here
  automatically: the screen keeps showing whatever was last on it, the
  entry stays in the strip and the switcher (now marked "(exited)"),
  and leaving is exactly the same as for a live one — switch to a tab,
  open the switcher, Ctrl+\, or close it outright with "✕"/Delete.
  Once it has actually exited, Ctrl+C, Escape, and Tab leave it too —
  there's nothing left to send those to on the other end at that
  point, so this app takes them back instead. Nothing about an ended
  Terminal disappears until you tell it to.

  While a Terminal has focus, nearly every keystroke goes straight to
  the remote side, exactly as if you'd ssh'd in from a bare terminal —
  with two deliberate exceptions: Alt+T (above, always opening the
  switcher instead, even from inside the Terminal itself) and Ctrl+\,
  reserved exclusively while a Terminal is on screen as the one
  dedicated key to leave it outright — a guaranteed way back out even
  when neither Alt+T nor the switcher's own Escape reaches the app (a
  real report: some keyboards/terminal apps never deliver Option+T,
  Alt+T's own equivalent there, at all — the identical problem
  Option+S had before Alt+S was renamed to Alt+T). The same classic
  rare-control-character "detach" convention telnet and tmux/screen
  already use for the identical problem — a key that's otherwise
  almost never typed deliberately into a real shell session. A later
  Options setting is planned to let Alt+T's own interception be
  turned off, for the rare remote program that wants it for its own
  purposes.

  The open tabs are saved when you quit, but a bare "breakthrough"
  opens in the current directory rather than reopening them; setting
  "restore_tabs = true" in the config resumes your last layout instead.
  Starting breakthrough with an explicit directory
  ("breakthrough /some/path") always opens just that.

[::b]Properties dialog[::-]

  Tab / Shift+Tab   Move between fields
  Enter / Space     Activate or commit the focused one
  Escape            Cancel and close

  With a permission bit focused: r / w / x sets that bit directly,
  Space toggles it, Delete or - clears it.

  The octal value field opens pre-filled with the current mode: typing
  a digit (0-7 only) overwrites the one under the cursor and moves on,
  rather than replacing the whole thing — type just the digits you
  mean to change, leave the rest as they were.

  "h" (see the Details sidebar's own entry above) computes hashes here
  too — clicking the hash hint works as well.

  The title bar is draggable with the mouse, like a Toolbox tool
  window — grab it anywhere and move it, though it still opens anchored
  to the row it's about, same as always. Its own close glyph (✕), in
  the top-right corner, behaves exactly like Cancel.

[::b]Look ("l", or Enter/double-click a file)[::-]

  Escape            Close
  PageUp / PageDown  On a PDF: turn a page instead of scrolling (a
                    rendered page already fits the screen, so there's
                    nothing to scroll within one anyway)
  g / t             On a PDF: force graphic (rasterized) or text
                    rendering for the current page — a text-heavy page
                    can turn to illegible mush as a raster image at a
                    realistic terminal size, so this is a manual
                    override, not just whichever tier auto-detection
                    picked

  A video file hands the real terminal to mpv instead (install
  required) for full-screen playback — q or Ctrl+C to quit and return,
  exactly like Tail -f. Needs no graphical window: falls back to
  mpv's own true-color terminal renderer where none is available (an
  SSH/tmux/screen session, this app's usual home).

  A .csv/.tsv/.tab file renders as a plain, fixed-width-aligned table
  instead of its own raw, comma/tab-separated text — each column
  padded to its widest cell, the same shape the POSIX "column -t"
  command already produces. Falls back to ordinary syntax-highlighted
  text if the file isn't actually parseable as delimited data despite
  its own extension.

  A bare .gz/.xz file (syslog.1.gz, kern.log.4.xz, ... — never a
  .tar.gz/.tgz/.tar.xz/.txz, already browsable by entering it like a
  directory) is decompressed to a temp file first, then shown exactly
  as if it had never been compressed — binary content inside still
  gets the ordinary "no viewer for this file type" response, same as
  any other file.

[::b]Chmod dialog (context menu's "chmod")[::-]

  Tab / Shift+Tab   Move between fields/checkboxes
  Enter / Space     Toggle the focused checkbox, or open the focused
                    octal field for typing
  Escape            Cancel and close

  Permission bits and the octal value field work exactly like
  Properties' own above, for both the Directory and Files rows.

[::b]Multiply dialog ("mmm", or context menu's "Multiply")[::-]

  Creates one or more copies of the selection right beside it, each
  named by the current strategy — an ordinary Copy underneath (works on
  a directory just as well as a file), never a Move. Refused in a remote
  tab and inside an archive. Guided, not combined: the Strategy
  dropdown shows only the fields that strategy actually uses, never all three strategies' own fields at once.

  Target                 Read-only — what this Multiply run is for
  Strategy               Numbered (default): counts up from 1 until a
                         free name is found. Fixed suffix text: the
                         same literal text every time — duplicating the
                         result again doubles it ("_copy_copy"), rather
                         than retrying automatically. Date/time: a
                         timestamp, computed once
  Separator              Sits between the original name and the
                         strategy's own suffix — shown for every
                         strategy
  Suffix text            "Fixed suffix text"'s own literal suffix —
                         shown only for that strategy
  Number padding         Zero-pads "Numbered"'s own number ("_001"
                         instead of "_1") — shown only for that
                         strategy
  Date/time format type  Go format string (default), Strftime-style
                         Format, or Unix timestamp — a second dropdown,
                         shown only for the Date/time strategy
  Date/time format       Go's own reference-time layout or a
                         strftime-style format, each with its own
                         independently-edited example text that
                         survives switching back and forth; disabled
                         and showing today's real Unix timestamp
                         instead once "Unix timestamp" above is picked
  Number of duplicates   How many copies this one run creates, capped
                         by "Maximum number of duplicates" under
                         Options

  The suffix always lands after the original name's own *entire* text,
  extension included, never before it: "archive.tar.gz" duplicates to
  "archive.tar.gz_1", not "archive.tar_1.gz" or "archive_1.tar.gz" —
  nothing about a basename counts as more "real" than the rest of it
  just because it follows a dot. A live Preview line above
  Cancel/Duplicate shows the exact name the first duplicate would get
  right now, given every field's current value.

  Whatever's chosen here becomes the new default shown next time (all
  of the above, under Options → Duplicate). Only on actually pressing
  "Duplicate": editing a field and then Cancel never touches the sticky default at all.

[::b]Open with… (context menu, files only)[::-]

  Runs any program you type against the selected file, instead of
  always the configured editor (see "e" above) — prefilled with
  whatever you typed last time. Whatever you type is handed to your
  real shell exactly as written, so a multi-word command with its own
  flags ("libreoffice --writer", "code -w") works the same as typing it
  at a shell prompt would. A GUI program takes over the screen the same
  way a terminal editor does until it's closed; append "&" to the typed
  command to background it instead, exactly as at a real shell.

  Works for a remote file exactly like Edit already does: downloads a
  local temp copy, runs the typed command against it, and uploads the
  result back over the connection only if it actually changed —
  nothing extra to do differently for a file on another machine.

[::b]Compress ("jc", or context menu's "Compress…")[::-]

  Archives the current selection — one file, several files, or a whole
  directory — into a new file right beside it, or, once a split is
  active, straight into the other pane's own directory instead (the
  same default Rsync/Compare Faultline already use), via a real external tool
  (zip, tar, gzip, bzip2, xz, zstd, or 7z — never a reimplementation). Pick
  a Format, type an Output name (the extension is added automatically);
  the live Preview line shows exactly what will be created. Refuses a
  name that already exists at the destination rather than overwriting
  it.

  Whichever tool the chosen format needs (zip/unzip, tar, gzip, bzip2,
  xz, zstd, 7z) has to actually be installed — a missing one reports
  exactly which, rather than a bare "command not found".

  The panel doing the selecting has to be local. The destination may be
  a remote SFTP connection, though: compressing still only ever happens
  locally, into a throwaway staging copy, which is then uploaded to the
  connected pane — its own "Uploading" stage, shown right after
  "Compressing" in the status bar.

  Runs in the background, the same way Copy/Cut/Paste already do — no
  terminal takes over the screen, and the destination reloads on its
  own once it's actually done (see the status bar for a spinner and
  elapsed time while it runs). Ctrl+C asks to cancel it — and a
  running background rsync too, if one happens to be active — both in
  one confirmation, always all-or-nothing (see "Rsync: Run in
  background" above for the full reasoning). The status bar's own
  segment has a clickable "✕" for stopping just the current run,
  no queue involved; "mC" opens its own dialog for "current job only"
  vs. "current plus its own queue", leaving a running rsync completely
  untouched either way.

[::b]Extract ("je"/"jE", or the context menu's "Extract"/"Extract, del org")[::-]

  Unpacks the archive currently under the cursor in one step, without
  first entering it — into the archive's own directory, or, if a split
  is currently active, straight into the other pane's own current
  directory instead (the same default Rsync/Compare Faultline already use
  once a split exists) — local or, extracting locally into a throwaway temp
  directory first and uploading it, a remote SFTP connection. "jE"
  additionally moves the original archive to the Trash once extraction
  has actually succeeded (landed on the real destination, upload
  included) — if that fails (Trash unavailable, or the move itself
  errors), asks first, naming plainly that the fallback is a real,
  permanent delete, rather than either silently leaving the archive
  behind or deleting it without asking.

  If a file or folder the archive would create at its top level already
  exists in a local destination, Extract asks before overwriting it.

  Runs in the background exactly like Compress above — no terminal, a
  status bar spinner instead ("Uploading" too, once the destination is
  remote), and whichever tab shows the destination reloads once it's
  done.

[::b]Find dialog ("f")[::-]

  Tab / Shift+Tab   Move between fields
  Enter             Commit a field and stay — except in Filename,
                    where Enter runs the search immediately, same
                    as clicking Find
  Escape            Cancel and close; from the results page, back
                    to the form instead, with everything exactly as
                    it was left

  The title bar is draggable with the mouse, like the Properties
  dialog's own — grab it anywhere and move it, though it still opens
  centered on screen, same as always. Its own close glyph (✕), in
  the top-right corner, behaves exactly like Cancel.

  Start-at's own Tab always completes the path instead — it never
  moves on to the next field this way; click elsewhere, or Shift+Tab,
  to actually leave it.

  The results page's own header also carries a real, ordinary path
  breadcrumb next to the status line — click a button or segment (or
  edit the path directly) to keep browsing normally, the same as
  clicking a result already does, without needing to pick one first.

[::b]Paste conflicts ("v", when a destination already exists)[::-]

  With "Auto-merge directories" on under Options (off by default, set
  separately for Copy and Move), a conflict between two directories
  skips this dialog entirely and merges immediately, every time — the
  same outcome "Merge into existing folder" below gives by hand. A
  conflict between two files, or a file and a directory, always still
  opens this dialog regardless, since merging has no meaning there.

  Up / Down         Move between the options
  Enter / Space     Apply the highlighted option
  Escape            Skip — same as the preselected default

  Overwrite               Replace this one entry entirely (a
                          directory ends up identical to the source —
                          nothing extra left over), decide the next
                          conflict separately
  Overwrite all           Same, and apply it to every conflict this
                          Paste still runs into, with no further
                          asking
  Merge into existing folder      Directory conflicts only: copy the
                          source's files over it, keeping whatever's
                          already there the source doesn't have —
                          identical to Overwrite for a plain file
  Merge all into existing folders Same, for every conflict this
                          Paste still runs into
  Skip                    Leave the existing entry untouched, decide
                          the next conflict separately
  Skip all               Same, for every conflict this Paste still
                          runs into
  Overwrite all if source is newer      Overwrite only where the
                          copied file's own modified time is newer
                          than what's already there; skip the rest —
                          applies to every conflict, like the other
                          "all" options
  Overwrite all if source is not empty  Overwrite only where the
                          copied file actually has content; skip a
                          zero-byte source instead of replacing
                          something real with nothing — also applies
                          to every conflict
  Inside two folders of the same name, these last two decide file by
  file, and keep whatever only exists at the destination.

  Everything else in the Paste keeps copying/moving in the background
  while this dialog is open — a conflict found before this one is
  answered queues behind it instead of opening a second dialog on top,
  shown as "(N more waiting)" right in this one's own message.

  An overwritten local file or directory is only given up once its
  replacement is complete; if that fails or is cancelled, the old one is
  still there. Replacing a directory with something from inside it is
  refused. Sockets and devices can't be copied.

  Ctrl+C pauses the whole Paste, dialog open or not — replacing this
  conflict dialog (or, with none open, just the status bar's own
  progress) with a pause dialog: Continue (the safe default, also
  Escape), Cancel just this job and let whatever's queued behind it
  run, or cancel everything, queue included. Whatever was already
  mid-write when Ctrl+C landed finishes normally for a Copy; for a Cut,
  it stops right there instead, its own source left untouched, and only
  if one of the two Cancel answers is actually chosen — Continue picks
  up exactly where it paused, including re-showing this conflict dialog
  if one was open. A different overlay merely open while a Paste
  continues in the background is unaffected. "mV" reaches the same
  pause dialog as a second keyboard path, but only while a Paste is
  actually running — it does nothing otherwise, unlike Ctrl+C's own
  broader fallback chain. The status bar's own progress segment also
  has a clickable "✕" for a quicker, narrower answer: a plain yes/no
  "stop the current job?" — always just the current one, queue left
  running, no pause step at all.

  Whatever's currently on the clipboard shows two ways: every row it
  holds gets a full-row tint (bluish for Copy, pinkish for Cut),
  across every open tab showing that row, not just the one Copy/Cut
  was pressed in; and the status bar names it — "Copy: 3 files, 1
  dir ✕" — at the left end of the line, its own "✕"
  clickable to clear the clipboard outright. Pressing "c"/"x" again on
  the exact same selection already on the clipboard does the same —
  "mc" clears regardless of whatever's currently selected. Once Paste
  actually starts, that same spot shows its own live progress instead
  — a spinner, how many items are done, a two-row bar packed into one
  line of half-block characters (top half: item count, bottom half:
  the current file's own byte progress), and the real file currently
  being written. Once a background scan of the whole selection's size
  finishes (started the moment Paste was pressed, never delaying it),
  a leading character also fills in showing overall byte progress, and
  an estimated remaining duration appears after the bar. A
  same-filesystem move is instant regardless of size, so it usually
  finishes before any of this ever shows anything at all — expected,
  not a missed update.

[::b]Other dialogs (Options, Rename, pickers, Tree)[::-]

  Tab / Shift+Tab   Move between fields or buttons
  Enter / Space     Activate the focused one
  Escape            Cancel and close

[::b]Tool windows (every entry in the Toolbox screen, "jn"/"jh")[::-]

  A small floating window running one command's live output — unlike
  every dialog above, not modal: the panel underneath (and any other
  open tool window) stays fully usable while it floats on top.

  Escape                  Close it, stopping the process if it's still
                           running
  Drag the title bar       Move the window; Alt+arrow keys do the same
  Click the title bar's ✕  Close it, same as Escape
  Click the title bar's ⭯  Reload: run the same command again with the
                           same arguments, clearing the window first —
                           if it's still running, that run is stopped
                           first
  Drag the bottom-right ◢  Resize it — the title, its own reload and
                           close buttons, and one content row plus the
                           handle's own row are the smallest it'll ever
                           get
  Arrow keys/PageUp/       Scroll the output once it's longer than the
  PageDown/mouse wheel     window currently shows

[::b]Bash line[::-]

  Click to expand         Grows upward toward mid-screen while focused
                           (a legend of these same keys shows above it),
                           collapses back to one row on Escape/click away
  Enter                    Run the buffer — a real terminal, with your
                           shell's own ~/.bashrc, aliases and functions
                           sourced first, for every command, the same as
                           Midnight Commander's own command line. Once
                           it's done, press Escape to return (its own
                           output stays on screen to read until then) —
                           every open tab reloads its own directory
                           then, not just the active one, in case the
                           command changed something a different tab
                           happens to be showing
  Ctrl+J / Alt+Enter        Insert a newline (compose a multi-line script)
                           — Ctrl+J always works; Alt+Enter is intercepted
                           by some terminal emulators for their own use
  Up / Down or             Recall the previous/next command from history
  Ctrl+P / Ctrl+N          — Up/Down only at the first/last line of a
                           multi-line buffer, otherwise they move the
                           cursor as usual; Ctrl+P/Ctrl+N always recall
                           regardless of cursor position
  Tab                      Complete the filename/directory at the cursor
                           against the panel's own current directory —
                           several equally-possible matches show a
                           scrollable pick list instead of doing nothing
`, "\n")

// aboutText builds the Help overlay's own About section — version,
// license, and a disclaimer, per the user's own explicit request. The
// tagline and copyright line are the exact same wording README.md/
// NOTICE already use, not a separate description invented here.
//
// A method, not a plain const the way helpText itself is: appVersion/
// appCommit/appBuildDate/appBuiltBy only become known once main calls
// SetVersionInfo, which happens after helpText's own package-level
// initializer has already run — see fullHelpText's own doc comment for
// where this actually gets appended.
func (r *Root) aboutText() string {
	return fmt.Sprintf(strings.TrimLeft(`
[::b]About[::-]

  breakthrough — a mouse-and-menu-driven TUI file manager for your
  POSIX-compliant terminal, built around a real embedded bash shell.

  Version    %s
             commit %s
             built %s by %s
  License    Apache License, Version 2.0
  Copyright  hand knitted with ❤ by Jens Schendel in 2026
  Homepage   github.com/jagottsicher/breakthrough

  Provided "AS IS", WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND,
  either express or implied — see the LICENSE file for the full text.
`, "\n"), r.appVersion, r.appCommit, r.appBuildDate, r.appBuiltBy)
}

// fullHelpText is what helpView actually shows (see openHelp) —
// helpText plus aboutText, joined with a blank line the same way every
// other section break in helpText already has one. Computed fresh on
// every open rather than cached: version info never changes once
// SetVersionInfo has been called, so this costs nothing worth avoiding,
// and it sidesteps ever wondering whether a cache is stale.
func (r *Root) fullHelpText() string {
	return helpText + "\n" + r.aboutText()
}

// newHelpView builds the Help overlay's own scrollable content (see
// helpText/aboutText) — no interactive fields, so none of the
// span-tracking machinery Properties/Search need for their own
// clickable text. Escape/Enter/Tab/Backtab all dismiss it
// (TextView.SetDoneFunc fires for all four — see errorView's own doc
// comment for the same shape), as does a click outside (Root's own
// captureOutsideClick, unchanged), Ctrl+C, or the title bar's own close
// button (see captureHelpTitleBarMouse).
//
// Its own text is set by openHelp instead of here (see fullHelpText's
// own doc comment): appVersion/appCommit/appBuildDate/appBuiltBy aren't
// known yet this early — SetVersionInfo only runs once NewRoot itself
// has already returned.
func (r *Root) newHelpView() *tview.TextView {
	v := tview.NewTextView()
	v.SetDynamicColors(true)
	v.SetWrap(true)
	v.SetBorderPadding(0, 0, 1, 1)
	v.SetDoneFunc(func(tcell.Key) { r.hideOverlay() })
	return v
}

// newHelpTitleBar builds Help's own one-row title bar — the same shape
// toolWindow's/Details' own title bars have (see toolwindow.go/
// detailssidebar.go), plus a close button (see captureHelpTitleBarMouse),
// per the user's own explicit request that Help get both. Its own text
// (the "Help" label plus the close glyph, right-aligned) is set by
// renderHelpTitleBar, not here, since it depends on the bar's own
// width, not known yet at construction time.
func (r *Root) newHelpTitleBar() *tview.TextView {
	bar := tview.NewTextView()
	bar.SetWrap(false)
	bar.SetBackgroundColor(r.theme.InputBackground)
	bar.SetMouseCapture(r.captureHelpTitleBarMouse)
	return bar
}

// renderHelpTitleBar sets helpTitleBar's own text to " Help ", padded
// out to width columns, with the close glyph placed
// toolWindowCloseButtonCol's own one-column-in-from-the-edge spacing —
// the same convention toolWindow's own close button uses (see
// toolwindow.go), reused here rather than duplicated with a different
// number, per the user's own explicit request that this button behave
// consistently everywhere it appears. Called from openHelp, since width
// can change (a live terminal resize) between one open and the next —
// there's no live-resize-while-open support for Help yet (see
// handleBeforeDraw's own doc comment), so this only needs to run at
// open time, not on every Draw the way toolWindow's own Draw override
// does for its own close button.
func (r *Root) renderHelpTitleBar(width int) {
	const label = " Help "
	closeCol := toolWindowCloseButtonCol(0, width)
	padding := closeCol - len(label)
	if padding < 0 {
		padding = 0
	}
	r.helpTitleBar.SetText(label + strings.Repeat(" ", padding) + string(toolWindowCloseGlyph) + " ")
}

// captureHelpTitleBarMouse closes Help when the click lands exactly on
// its own close glyph (see renderHelpTitleBar/toolWindowCloseButtonCol)
// — every other click on the title bar is otherwise inert, the same as
// every other modal overlay's own title bar in this app (Properties',
// the context menu's, ...), none of which are draggable the way a
// non-modal toolWindow's is.
func (r *Root) captureHelpTitleBarMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	rectX, rectY, width, _ := r.helpTitleBar.GetRect()
	if y != rectY || x != rectX+toolWindowCloseButtonCol(0, width) {
		return action, event
	}
	r.hideOverlay()
	return tview.MouseConsumed, nil
}

// openHelp shows the Help overlay, centered and sized generously (see
// helpSize) — pushed on top of whatever's already open (pushOverlay),
// not replacing it the way every other overlay in this app does (see
// showOverlay) — so pulling up Help in the middle of something else
// (Properties half-edited, Search's own fields half-filled) doesn't
// lose any of it. Closing Help (see newHelpView's own SetDoneFunc,
// captureHelpTitleBarMouse, or captureOutsideClick) returns to exactly
// that, still intact — the same "floats on top rather than replacing"
// behavior openOwnerGroupPicker already has over Properties.
//
// Sizes/positions helpLayout (the title bar + helpView, stacked — see
// NewRoot), not helpView directly, so the title bar always occupies
// the same rect helpView itself used to.
func (r *Root) openHelp() {
	// A no-op while Help is already the front overlay, rather than
	// pushing a second copy of it on top of itself — every caller gets
	// this for free rather than each having to guard it separately (see
	// "?"'s own action in keymap.go, currently the only one).
	if r.activePage == helpPage {
		return
	}
	r.helpView.SetText(r.fullHelpText())
	width, height := r.helpSize()
	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.renderHelpTitleBar(width)
	r.helpLayout.SetRect(x, y, width, height)
	r.pushOverlay(helpPage, r.helpLayout, nil)
}

// helpContentWidth returns the widest line helpText/aboutText actually
// have between them (via tview.TaggedStringWidth, so a "[::b]"/"[::-]"
// bold tag around a section heading doesn't count against it) —
// helpSize's own real target width, plus helpView's own 1-column
// left/right border padding (see newHelpView's SetBorderPadding).
// helpText is hand-wrapped at a fixed width for readability in the
// source, not reflowed to fill whatever width the window happens to be
// (SetWrap(true) only wraps a line *longer* than the window, never
// un-wraps one that already fits to use more of it) — a real,
// user-reported problem this fixes: sizing the window against a
// screen-width percentage the way it used to left most of a wide
// terminal's own width as dead space down the right side, with every
// line still breaking at the same narrow point regardless.
func (r *Root) helpContentWidth() int {
	width := 0
	for _, line := range strings.Split(r.fullHelpText(), "\n") {
		if w := tview.TaggedStringWidth(line); w > width {
			width = w
		}
	}
	return width + 2
}

// helpSize sizes Help against its own content's real width
// (helpContentWidth) — not clamped to one panel the way most overlays
// are (see clampToPanel), since it's a read-only reference, not a form
// tied to the current panel's own context — and generously tall
// (80% of the whole terminal): its content is long enough that more
// visible height genuinely means less scrolling, unlike width, which
// past helpContentWidth just leaves dead space (see its own doc
// comment).
func (r *Root) helpSize() (width, height int) {
	_, _, screenWidth, screenHeight := r.GetRect()
	width = r.helpContentWidth()
	if width > screenWidth {
		width = screenWidth
	}
	height = screenHeight * 8 / 10
	if width < helpMinWidth {
		width = helpMinWidth
	}
	if height < helpMinHeight {
		height = helpMinHeight
	}
	return width, height
}
