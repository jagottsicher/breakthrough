# breakthrough user guide

A reference for everything breakthrough can do. The
[README](../README.md) is the overview; this is the detail behind it.
`?` inside the application shows a condensed version of the same
material, always matching the version you are actually running.

## Contents

- [The keyboard layer](#the-keyboard-layer)
- [Getting around](#getting-around)
- [Selecting files](#selecting-files)
- [Tabs](#tabs)
- [Split view](#split-view)
- [Terminals](#terminals)
- [The context menu](#the-context-menu)
- [New file and New dir](#new-file-and-new-dir)
- [Multiply](#multiply)
- [Open with…](#open-with)
- [Execute](#execute)
- [Compress](#compress)
- [Extract](#extract)
- [Batch rename](#batch-rename)
- [Compare](#compare)
- [Rsync](#rsync)
- [Toolbox](#toolbox)
- [Tool windows](#tool-windows)
- [Undertow](#undertow)
- [Mounts](#mounts)
- [Services](#services)
- [Firewall](#firewall)
- [Git Breach](#git-breach)
- [Sessions](#sessions)
- [Email](#email)
- [SSH Keys](#ssh-keys)
- [Notifications](#notifications)
- [Sed Replace](#sed-replace)
- [Search](#search)
- [Look and Tail -f](#look-and-tail--f)
- [The Details sidebar](#the-details-sidebar)
- [AI Consigliere](#ai-consigliere)
- [Remote connections (SFTP)](#remote-connections-sftp)
- [Properties](#properties)
- [Copy, Cut and Paste](#copy-cut-and-paste)
- [Trash, Remove and Restore](#trash-remove-and-restore)
- [The command line](#the-command-line)
- [Status bar](#status-bar)
- [Options and configuration](#options-and-configuration)
- [Activity log](#activity-log)
- [Settings reference](#settings-reference)
- [Keyboard reference](#keyboard-reference)

---

## The keyboard layer

breakthrough's primary way to reach every everyday action is a plain
letter, typed while the file listing has keyboard focus — no modifier
key, no terminal/layout/multiplexer risk, the same approach ranger,
nnn, lf and vifm all settled on. It never fires while you're typing in
the filter box, the path editor, or the command line, or with any
dialog open.

| Key | Action | Key | Action | Key | Action |
|---|---|---|---|---|---|
| `c` | Copy | `d` | Move to Trash | `i` | Properties |
| `x` | Cut | `D` | Remove permanently | `I` | Details sidebar |
| `v` | Paste | `u` | Undo last rename | `l` | Look |
| `r` | Rename | `e` | Edit | `/` | Filter |
| `E` | Execute | `W` | Open with… | `.` | Toggle hidden files |
| `@` | Connect… (see [Remote connections (SFTP)](#remote-connections-sftp)) | `f` | Find | `t` | Tab switcher |
| `n` | New tab | `w` | Close tab | `s` | Split view on/off |
| `V` | Paste, following symlinks | `a` | Select all | `*` | Invert selection |
| `+`/`-` | Select/deselect by pattern | `B` | Batch rename | `S` | Sed Replace |
| `G` | Go to the last row | `q` | Quit | `h` | Compute hashes |
| `k` | Directory size | `M` | File metadata | `?` | This help |
| `:` | Bash command line | `C` | Compare | `R` | Rsync |
| `T` | [Terminal switcher](#terminals) | `L` | [Log Holepunch](#log-holepunch-screen-jl) | | |

A capital letter is the bigger sibling of its own lowercase one
wherever both exist: `d` is reversible (the Trash), `D` asks first and
isn't. Browsing the Trash itself flips two of these to their
trash-specific meaning: `r` restores instead of renaming, `D` empties
the whole Trash instead of removing one file. `V` is `v` Paste's own
bigger sibling too, for symlinks specifically — see [Paste, following
symlinks](#paste-following-symlinks) — flipping the configured "Follow
symlinks" default for one paste, and asking first only when that flip
is what actually turns dereferencing on.

`h`/`k`/`M` target whichever of Properties/Details is relevant right
now (Properties first if both are open on the same file), opening the
Details sidebar first if neither is — see [The Details
sidebar](#the-details-sidebar). They, along with `l` and `I`, are also
the one handful of plain letters that keep working while Properties
itself is open, rather than being blocked the way every other plain
letter correctly is once an overlay has focus.

**Chords** cover the rarer, related actions — one letter, then within
about four seconds one more (`chord_timeout_ms` under Options, Behavior's
own Miscellaneous subsection, `4000` by default). While one is pending,
the button bar becomes that chord's own legend, led by a small,
shrinking countdown (`▆g…`):

| Chord | Members |
|---|---|
| `g` — go to | `gg` top · `gh` home · `gu` up · `gp` back · `gn` forward · `gr` `/` (filesystem root) · `gb` Trashbin · `gc` Connect… (see [Remote connections (SFTP)](#remote-connections-sftp)) · `gs` Direct SSH shell… (see [Terminals vs. "gs"](#terminals-vs-gs)) · `gT` [Terminal switcher](#terminals) · `gm` [Messages](#notifications) · `ge` [Email](#email) · `g:` Bash command line (same as plain `:`) · `gC` [AI Consigliere](#ai-consigliere) |
| `p` — permissions | `pm` chmod · `po` chown |
| `m` — menu | `mm` [context menu](#the-context-menu) (what a bare `m` always opened before this chord existed) · `mf` New file · `md` New dir · `mw` [Open with…](#open-with) · `mt` `tail -f` · `ma` Select all · `mA` Deselect all · `mc` Clear clipboard · `mV` Cancel Paste (same as `Ctrl+C` while one is running, does nothing otherwise) · `mR` Cancel Rsync (asks: current job only, or current plus its own queue) · `mC` Cancel Compress/Extract (same question) — `mR`/`mC` never touch each other or Paste |
| `z` — display | `zN`/`zS`/`zT` sort by name/size/time (again reverses) · `zf` filter (same as `/`) · `zs` size format · `zt` time format · `zi` Nerd Font icons (needs a terminal font that actually has them — off by default) · `zl` label (opens a quick picker to set/clear one of 9 colors on the focused row, or every checked row at once — the one member here that mutates state rather than just toggling a display) · `zo` split orientation · `zw` swap panes · `zr` reload |
| `o` — options | `oo` Options screen · `om` Mouse reporting on/off |
| `y` — yank | reserved for a future system-clipboard feature (copy path/name); each member says so rather than doing nothing |
| `j` — tools | `jc` [Compress…](#compress) · `je` [Extract](#extract) · `jE` Extract, del org · `jg` [Git Breach](#git-breach) · `jC` [Compare](#compare) (same as plain `C`) · `jm` [Mounts](#mounts) screen (what's mounted right now) · `ju` [Services](#services) screen (systemd service units, read-only) · `jn` [Toolbox](#toolbox): Network Tools screen · `jf` [Firewall](#firewall) screen (this host's own actual rules) · `jh` Toolbox: Hardware Tools screen · `jl` [Action Log](#action-log-screen-jl) screen · `jL` [Log Holepunch](#log-holepunch-screen-jl) screen (reads other log files in the current directory, same as plain `L`) · `js` [Sessions](#sessions) screen · `jk` [SSH Keys](#ssh-keys) screen · `jt` [Undertow](#undertow) screen (running and finished background jobs) |

`Escape` cancels a pending chord, and so does any key that isn't one of
its members — which says so, the same as an unrecognized second key
would. Letting it simply run out is treated as "changed my mind" and
cancels without comment. Every member in that legend is also clickable
with the mouse, the same as an ordinary button — no need to type the
second letter if you'd rather point at it.

**The button bar** below the command line always shows a curated subset
of these keys as a quick legend — Copy/Cut/Paste, Look, Edit, Execute,
Open with…, Move to Trash, Rename, Properties, Split view, Connect…,
the tab switcher, toggle hidden files, Help, and the six chord families
(shown abbreviated — `goto`, `disp`, `opts`) — with the actual key to
press set off by its own background color, one space either side, so
the letter-to-action mapping is easy to scan at a glance. Details
sidebar (`I`) doesn't have its own slot here (it was crowding the row);
it's still fully live from the keyboard, and the header's own `<`
button reaches it with the mouse too. Every other key still works
exactly the same whether or not it's shown there; `?` documents all of
them.

This legend swaps to a different one entirely while a [Terminal](#terminals)
has focus: none of these keys reach breakthrough itself there (every
one of them goes straight to the remote side instead), so showing them
would be actively misleading — see that section's own "While viewing
one" paragraph for what the bar shows instead.

**No function keys anywhere in the application.** Every F-key is free
for your terminal or window manager to use however it likes. A handful
of Ctrl-letter shortcuts remain, documented section by section below,
for the few things this layer doesn't reach on its own (Quit, Cancel,
walking through the open tab switcher, ...). Options and the
mouse-reporting toggle are `oo` and `om`.

---

## Getting around

Arrow keys move the cursor, `Enter` opens a directory (or tries Look on
a plain file), and `..` goes up. The header row above the listing is a
clickable breadcrumb: click any path segment to jump straight there, or
click the path itself to type a new one — `Tab` completes it, `Enter`
goes.

Entering a directory always lands at the top of it — Enter, a
breadcrumb click, `..`, or Back/Forward, regardless of whatever row you
last left it scrolled to. The trash is loaded as an ordinary directory
path, so the same applies there too. A trip into search results is the
one exception: Back/Forward there restores the exact cursor row you
left it on, since a frozen result list isn't something to reset to the
top of the way a real, re-listable directory is — and the results
themselves come back as they were, rather than being re-run.

`⭯`, right before the path itself, is Reload — the `z` chord's own `r`
member (`zr`) does the same from the keyboard. Re-reads the current
directory straight from disk, for anything this app has no other way
to notice on its own: another process changing files underneath it, a
network/mounted filesystem's own content changing, and so on. While
search results are showing, this exits back to the plain directory
listing rather than re-running the search.

### Column widths

Size and Modified are sized from what they actually contain, and never
truncated — a clipped number or half a timestamp tells you nothing, and
there is no way to tell one from a real value. Human-readable sizes need
six columns, exact byte counts as many as the largest file needs, a Unix
timestamp ten, a full date and time nineteen; switching either format
reflows the columns straight away and hands the difference to the name.

The modification column's header is just "mtime" — the word anyone
working at a shell already uses, and short enough to fit whichever
format the column is in, so it never costs the name column room. Where a
label genuinely is too long for its data (the trash's own "Deletion
time" beside a column of Unix timestamps), the *label* abbreviates
rather than the value, because a shortened label still says what the
column is where a cut-off timestamp would not.

The name column takes whatever is left, and is the one thing shortened
when there isn't enough: with a middle ellipsis, so both the start (which
distinguishes it from its neighbours) and the extension survive —
`annual-report-2026-final.pdf` becomes `annual-re…final.pdf`. A
directory's trailing `/` and a symlink's `-> target` are kept whole where
they can be, since they say what kind of entry it is.

This matters most in [split view](#split-view), where each pane is half
the width.

Sort by clicking a column heading (Name, Size, Modified).

### The path bar

The seven buttons at the very start of it — Start, Root, Home, Up,
Back, Forward, Reload — are real, clickable buttons: a
background-colored square on either side of the glyph, with its own
plain-background column between one button and the next, so each reads
as its own separate control rather than a run of characters. Clicking
anywhere in a button's own colored square activates it, not just the
glyph's own single column. Root (`/`) sits right after Start and jumps
to the filesystem root — the breadcrumb's own leading "/" already
links there too, but as a plain, easy-to-miss character; Root gives
that same destination a proper, styled button of its own.

Right after Reload, one more button — `@` — sits directly before the
path itself: muted for an ordinary local panel, a slow green breathing
glow — brightening and dimming on a roughly three-second cycle, never a
flat, unmoving color — once connected to a remote host, so a live
connection is unmistakably visible at a glance rather than just another
static indicator. Clicking it (or the `g` chord's own `gc`) opens the
connection dropdown — see [Remote connections
(SFTP)](#remote-connections-sftp) below for the whole feature.

### Filtering

Click the "Y" button near the right edge of the path bar, or press
`/`, to open a small dropdown with four rows, all combinable, plus a
fifth "Exclude dirs" option that applies to all four at once. An "Nx"
count appears right before the button once one or more filters are
actually narrowing the listing (omitted while none are) — glowing the
same slow green breathing pulse the header's own "@" connection button
uses (see [Remote connections (SFTP)](#remote-connections-sftp) above)
— and turns solid red instead if a filter is currently hiding
*everything* a directory would otherwise show, which otherwise looks
exactly like a genuinely empty folder (a filter carried over from
browsing somewhere else entirely, say, after `filter_persistent` — see
below — brought it along into a directory it was never meant to apply
to).

- **Glob/regex filter** — the same live, type-to-narrow filter this app
  has always had, now living in the dropdown instead of always taking
  up its own space in the path bar: its own button still switches
  between glob and regular-expression matching, and its own checkbox
  switches the filter off without clearing whatever pattern is already
  typed — handy for temporarily seeing everything again without losing
  your place.
- **Size filter** — a comparison expression, typed straight into its
  own field: `> 1m`, `>= 500k`, `= 0` (empty files), or a range by
  joining two clauses with `and` — `> 1m and < 1g`. The operators are
  `<`, `<=`, `>`, `>=`, `=` (`==` also works, for anyone typing it out
  of habit); units are `b`/`k`/`m`/`g`/`t`, case-insensitive and
  binary (1024-based, the same convention the Size column's own
  human-readable mode already uses) — a bare number with no unit means
  plain bytes.
- **Modified-time filter** — also a typed expression: `before <moment>`,
  `after <moment>`, or `between <moment> and <moment>` for a range.
  A moment is either an absolute date/time (`2026-09-01`,
  `2026-09-01 14:30`, or with seconds/a timezone) or a relative one
  (`7 days`, `2 hours ago`, `30 minutes`) — `sec`/`min`/`hour`/`day`/
  `week`/`month`/`year` (singular or plural) are all recognized units,
  and month/year are necessarily approximate (30/365 days). Leaving
  off the `before`/`after`/`between` keyword entirely and just typing a
  relative moment on its own — `last 7 days`, or plain `7 days` — is
  shorthand for "modified within that span", the most common case.
- **Labels filter** — ten small toggles, one per color label ("0 no
  label" through 9 — see the `zl` chord), each shown as
  its own colored swatch with no number or text next to it, "0" in the
  dropdown's own plain background rather than a color, since "no
  label" has none of its own. Toggling more than one ORs them together
  — labels 2 and 3 toggled on shows anything carrying either one, not
  only files carrying both. `Left`/`Right` move between the ten
  swatches while this one row has focus (every other key below still
  works the same as on any other row) — the swatch the keyboard is
  currently on is marked with `<`/`>` around it, never by swapping out
  its own color, so you can always tell which color a given toggle
  actually is regardless of where the keyboard happens to be.
- **Exclude dirs** — a single on/off switch below the four filters
  above, applying to all of them at once rather than being a filter of
  its own: while it's on, a directory is never hidden by any of the
  four — the Labels filter included — however it would otherwise have
  matched (or failed to match); only plain files are ever actually
  filtered. Not counted toward the "Nx" indicator itself, since it has
  nothing of its own to match against.

Typing into the size or modified-time field auto-activates its own
checkbox, exactly the way typing into the glob field already does —
ticking the checkbox by hand is only for temporarily switching a
filter off without losing what's typed, the same "disable without
clearing" convenience the glob row has always had. An expression that
doesn't parse yet (still mid-keystroke, say) is treated as no filter
at all rather than an error, so half-typed text never throws the
listing into a confusing state.

The dropdown stays open while you tick or fill in more than one of
these — narrowing by name, size, modified time, and label all at once
is the point. `Tab`/`Shift+Tab` cycle keyboard focus through all nine
of its own pieces — the glob checkbox, its Glob/Regex button, the
pattern field, the size checkbox, the size expression field, the
modified-time checkbox, the modified-time expression field, the Labels
row, and the "Exclude dirs" checkbox, wrapping back to the first —
`Space` or `Enter` toggles whichever checkbox (or, on the Labels row,
whichever swatch) currently has focus. On one of the three expression
fields (glob pattern, size, modified time), `Enter` instead commits that
field and moves on to the next expression field — the same jump `/`
itself makes, see below — so confirming one filter never costs you the
others still sitting open. `Escape` closes the whole dropdown from any
of them, the same as clicking elsewhere or `Ctrl`+`C` already did.

`/` itself, pressed again once the dropdown is already open, is a
faster way to reach the size or modified-time field specifically: it
jumps straight to the next of the three real fields (glob → size →
modified-time → back to glob), skipping every checkbox, the Glob/Regex
button, and the Labels row in between (which has no field of its own
to jump to) — the same "press it again to advance further" behavior
`Ctrl`+`T` already has for the tab switcher. This is safe to repurpose
from typing a literal `/`: a bare filename can never contain one (it's
the OS's own path separator), so none of these three expressions — a
glob pattern, a size comparison, or a modified-time one — could ever
legitimately need to type it. By default (the `filter_persistent`
setting, see the reference below), all five carry straight over when
you navigate to a different directory — browsing a whole tree with the
same filter switched on is the point, and the "Nx" count in the path
bar is what keeps a still-active filter from going unnoticed while you
do. Set `filter_persistent = false` to go back to the original
behavior instead: navigating to a different directory resets all five
back to their own defaults (the glob/regex filter cleared and
re-enabled, size/modified-time switched off and cleared, every label
toggle switched off, "Exclude dirs" switched off), so every new
directory starts unfiltered.

A name's color tells you what it is at a glance: dark-yellow highlight
for anything `Enter` navigates into, dark green for executable, red for a
broken symlink, darker red for something you can't read, cyan for a
symlink to a file, orange for a socket/FIFO/device, magenta for a
recognized archive, dim gray for a dotfile.

## Selecting files

`Space` checks or unchecks the row under the cursor. Right-drag over
several rows toggles all of them. The context menu's own "▸ Selection"
submenu adds Select all, Deselect all, and glob-pattern Select +/− for
things like `*.log`.

Every bulk action — Copy, Cut, Move to Trash, Remove, Sed Replace, Batch
rename — acts on the checked selection if there is one, and otherwise on
the single row under the cursor. There is no separate "nothing is
selected" state to worry about.

## Tabs

Each tab is a complete browsing context: its own directory, history,
filter, sort order, selection and cursor position. Switching away and
back leaves all of it exactly as it was.

| Key | Action |
|---|---|
| `Ctrl`+`1`…`Ctrl`+`0` | jump to tab 1–10 |
| `Alt`+`1`…`Alt`+`0` | the same tabs, for terminals that can't report `Ctrl`+digit |
| `Ctrl`+`Tab` / `Ctrl`+`Shift`+`Tab` | step through the switcher |
| `t` or `Ctrl`+`T` | open the switcher on the current tab; press again to walk down it |

The switcher lists every tab's full directory — the numbered strip
beside the filter button deliberately shows numbers only, so the header
doesn't change width as you navigate. In the switcher, `Enter` or
`Space` goes to a tab, `Delete` closes one, `Escape` leaves things as
they are, and the last row opens a new tab. Each row also carries a `◫`
button ([split view](#split-view)) and, except the first tab, a `✕`.

The last remaining tab can't be closed — `q` or `Ctrl`+`Q` is how you
leave.

Your tabs are saved when you quit, but a bare `breakthrough` opens in
the current directory by default rather than reopening them — set
`restore_tabs = true` to have it resume your last layout instead.
Starting with an explicit directory (`breakthrough /some/path`) always
opens just that, regardless of this setting.

## Split view

Two of your open tabs on screen at once, side by side or stacked. Side
by side, a plain, background-colored column separates the two panes;
stacked panes need no such gap, since the row break already separates
them.

| Key | Action |
|---|---|
| `s` | split / unsplit |
| `z` then `o` | flip between side-by-side and stacked |
| `Tab` | move to the other pane |
| click | move to the pane you clicked |
| `z` then `w` | swap the panes — left and right trade places |

**Choosing the second pane.** `s` on its own picks for you, in this
order: the tab you last split with, then the next tab along, and — if
only one tab is open — a brand-new tab on the same directory. That last
case is the useful default: one keypress gives you the same directory in
two panes, which is where copying between two places in one tree
usually starts.

To choose deliberately, open the tab list (`t`) and use a row's `◫`
button: on a real tab to show that one beside the current one, or on the
`+ New tab` row to create a tab and split with it in one step.

**Which pane is which.** The pane you are in keeps the keyboard, the
context menu, and every shortcut — everything acts on it, and only on
it. Its selected row carries the "focused" highlight (petrol); the other
pane's is dimmed. Each pane's own number strip marks the tab it holds,
so you can always see which two tabs you have up.

**Layout rules.** The panes never swap sides on their own: moving focus
across the divider changes nothing about the layout, and the `z` chord's
own `zw` (or the context menu's "Swap panes") is the only thing that
exchanges them.
Swapping moves the pane you are in to the other side and leaves the
keyboard with it, rather than handing focus over — moving between panes
is its own action. Switching to a different tab
while split replaces what the pane you are in shows and leaves the other
alone. Closing either pane's own tab ends the split; closing an
unrelated tab doesn't.

Whether panes sit side by side or stacked is the `split_stacked`
setting, so it survives a restart — `z` then `o` and the Options screen
both write to it. Which one works better depends on your terminal: side by
side keeps every row of both listings visible, stacking keeps the full
column width for long filenames.

The split itself is saved and restored along with the tabs. If one
pane's directory has disappeared by the next start, breakthrough opens
single-pane rather than restoring half a layout.

## Terminals

A separate, independent collection of embedded remote terminals — not
file tabs, and deliberately kept apart from them. Each one is a real
background process the moment it opens: switching to a file tab, a
different Terminal, or back never pauses it, which is the whole point
of this over the "gs" chord's own one-off `ssh` shell (see
[below](#terminals-vs-gs)) — that one blocks the entire application
for as long as it runs.

| Key | Action |
|---|---|
| `T` | open the switcher — only while the panel itself has focus |
| `Alt`+`T` | open the switcher from anywhere, including from inside an open Terminal — the only one of the three that does, so it's also the way to switch straight to a different open Terminal or reach "Go to file view" without leaving first |
| `gT` | the same action as `T`, through the `g` chord |
| `Ctrl`+`\` | leave a Terminal, reachable from anywhere a Terminal is on screen — the fallback for a keyboard/terminal app that doesn't deliver `Alt`+`T`'s own equivalent (`Option`+`T` on some) at all |
| `Ctrl`+`C` / `Escape` / `Tab` | leave a Terminal, but only once its own process has already exited on its own — while it's still live, these go straight to the remote side instead, exactly as typing them over a real `ssh` session would |

**Opening one.** The terminal strip's own trailing `+` (next to the
tab strip's own, in the same header row), the plain `T`/`gT`/`Alt`+`T`
switcher's own "+ New terminal" row, or clicking anywhere in the strip
that isn't a number — all three open the same "Add new ssh connection"
dialog "gs" also uses: Host, Port, User, plus the agent-forwarding
(`-A`), compression (`-C`), verbose (`-v`), and X11 forwarding (`-X`)
one-off flags. Submitting it starts the embedded terminal straight
away and switches to it.

**The strip.** Numbers, then a trailing `+`, drawn in a fixed
gray-on-white look (white-on-gray for whichever one is active) that
doesn't change with the color scheme, so it always reads as its own
thing next to the themed tab numbers right beside it. Click a number
to switch, click anywhere else in the strip for the full switcher.

**The switcher** looks and works like the Tab switcher, with one more
column, and merges two different kinds of row into one list: every
currently open Terminal (live or exited), and every other connection
the shared, disk-persisted connection history remembers but doesn't
currently have an open Terminal of its own — the exact same history
"gs"'s own dropdown and the Connect dialog already keep across
restarts, so a host saved from any of them shows up in all three.
Colored the identical way the "@" connections menu already colors its
own rows: a brighter green for whichever one is currently connected, a
dimmer green for one that has worked before but isn't active right
now, red for one whose last attempt failed, plain white for one that's
never actually been dialed through yet.

Each row gets a number, a label, an Action cell, and a `✕` — what the
last two do depends on the row:

- An open Terminal (live or exited): the label switches to it; the
  Action cell reads `⏏` and disconnects it; `✕` does the same —
  nothing else "remove" could mean for something still running.
  Disconnecting still leaves the connection in history, exactly as
  reopenable as any other entry there.
- A history-only connection (no open Terminal right now — closed, or
  from a previous run entirely): the label opens a new Terminal
  straight to it, no dialog in between; the Action cell reads `✎` and
  opens the same "Add new ssh connection" dialog prefilled, the same
  Edit flow "gs"'s own history already offers; `✕` here does mean
  delete — it drops the entry from history outright.

"+ New terminal" opens that same dialog blank. "Go to file view",
shown only while a Terminal is actually on screen, leaves back to the
panel — named for the destination, not a direction ("Back"/"Return"),
since a Terminal isn't reached by leaving one single, particular file
view to begin with. A bare digit (no modifier) jumps straight to that
numbered row's own label action and closes the switcher immediately —
the same "...0 is the tenth" numbering Tabs use, and, unlike the Tab
switcher, works for a history-only row too.

**While viewing one.** The panel's own header row stays visible above
it — tab/terminal strips, filter button, Details button — with the
path bar's own spot repurposed to show this Terminal's connection
status instead, one merged row rather than a path that no longer means
anything plus a second line underneath it. If the remote process ends
on its own — the connection drops, you log out on the far side —
nothing happens automatically: the screen keeps showing whatever was
last on it, the entry stays in the strip and the switcher marked
"(exited)", and nothing about it disappears until `✕`/Delete actually
closes it.

The button bar below the command line swaps too, to a short, different
legend: `Alt+T` ("Switcher" — opens it, see its own entry above),
`Ctrl+\` ("Leave" — the one dedicated key to leave outright), `Ctrl+C`
("Forward / Leave once exited" — no single click action fits, since
its real effect depends on whether the Terminal has already exited),
`Ctrl+Q` (Quit), and a reminder that the terminal strip's own numbers
still switch between open Terminals with the mouse. The ordinary file-browsing legend (Copy, Cut, Tabs, the
chord families, ...) would be actively misleading here — none of those
keys reach breakthrough itself while a Terminal has focus, every one
of them goes straight to the remote side instead.

### Terminals vs. "gs"

Both reach a real, interactive `ssh` session, read and write the
identical shared connection history, and open through the same dialog
— but they serve opposite needs. "gs" (see [Remote connections
(SFTP)](#remote-connections-sftp) and [Sessions](#sessions) for its
own neighbors on the `g` chord) suspends breakthrough itself and hands
the whole terminal to one real, blocking `ssh` process — one
connection, no switching away and back, exactly like running `ssh`
directly from a shell. Terminals instead keep breakthrough running and
the connection alive in the background for as long as it's open,
switchable at will, any number at once — the trade is one more layer
(the switcher, the strip) in exchange for never having to choose
between browsing files and keeping a remote shell open.

## The context menu

`mm` (the `m` chord's own doubled prefix — see [the chords
table](#the-keyboard-layer)), or right-click anywhere in the listing.

Only what actually applies right now is shown — not a fixed list of
everything the menu can ever do. On a plain file, that's:

```
Look
Edit
Execute
Open with…
Rename
Copy
Cut
Multiply
Move to Trash
Properties
▸ Label
▸ More actions
▸ Selection
▸ Tabs & Split
```

A few of these come and go on their own: **Edit**, **Execute**, and
**Open with…** (and, one level into "More actions", **tail -f**) drop
out entirely for a directory — none of the four mean anything there.
**Paste** only
appears once Copy or Cut has actually put something in the clipboard.
Inside "Tabs & Split", **Split orientation** and **Swap panes** only
show up once a split is actually active — there's nothing to orient or
swap before that.

Once the menu is open, `l`/`e`/`E`/`r`/`c`/`x`/`d`/`i` — the same
letters **Look**/**Edit**/**Execute**/**Rename**/**Copy**/**Cut**/
**Move to Trash**/**Properties** already have as their own single-key
shortcuts — fire that entry directly, without arrowing down to it
first. A letter whose own entry isn't currently showing (`e`/`E` for a
directory, say) does nothing. `o`/`t`/`A` do too, for **Open with…**,
`tail -f`, and **Deselect all** — see [Open with…](#open-with) — even
though none of those three has a matching single-key shortcut of its
own outside the menu; `o`/`t` are instead directly reachable as
`mw`/`mt` from plain browsing (`A` as `mA`), without opening the menu at
all — `mw`, not `mo`, since the plain-letter layer's own key for Open
with… is `W`, not `o` (lowercase `o` is already the `o` chord's own
prefix). `m` again (`mmm` from plain browsing) fires **Multiply** — the
one entry with no keyboard route of its own anywhere else, since its
own natural letter is already this chord's own prefix key — see
[Multiply](#multiply).

Every entry one level into a submenu has its own mnemonic too, each
reusing whichever letter/case that same action already answers to
elsewhere in the app (chown/chmod reuse the `p` chord's own `po`/`pm`,
Compress/Extract reuse the `j` chord's own `jc`/`je`/`jE`, and so on —
see the bullet lists below for the full set) — and the button bar's own
legend always lists the currently open submenu's own entries, exactly
the same way it lists the top level's. A `◂ Back` button leads that
legend whenever a submenu is open, clickable the same way every other
button here is, alongside `Escape`/Left arrow/clicking the list's own
`◂ Back` row.

**While browsing the Trash itself**, the whole menu is replaced by a
much shorter one — almost nothing about the ordinary list still applies
to something already trashed:

```
Restore from Trash
Empty Trash
Properties
```

**Submenus** (marked with `▸`) replace the current list with just that
group's own entries, led by a `◂ Back` row — the same "drill in, one
level at a time" shape a settings app on a phone already uses, chosen
over a flyout beside the menu since it needs no horizontal room a
narrow terminal might not have. Right arrow drills into whichever
submenu the cursor is on, no Enter needed; `Escape` backs out one level
at a time (a second press closes the menu once you're back at the top),
and Left arrow does the same, alongside clicking or selecting `◂ Back`
itself. The menu's own title bar names where you are — "Menu" at the
top, "Menu › Selection" one level in — and the menu is always at least
as wide as that title, even when every row inside is shorter.

- **▸ Label** — set or clear one of the 9 color labels (also reachable
  directly as `zl`, without opening the menu at all) — each entry shows
  a small colored swatch next to its own name, "0 no label" first, not
  colored. No mnemonic of its own at the top level (unlike the three
  submenus below): `l` already belongs to **Look**.
- **▸ More actions** — New file (`f`, also `mf`), New dir (`d`, also
  `md`), `tail -f` (files only, `t`, also `mt`), `chown` (`o`), `chmod`
  (`m`), `sed` (`S`), **▸ Batch rename** — "Rename..." (`B`, the full
  pipeline below) and "Prefix..." (`p`, a quick action: asks for just a
  prefix, then opens the same pipeline with it already filled into the
  Template step and focus on the live preview) — Undo last rename (`u`),
  Compare (`C`), Rsync (`R`), [Compress…](#compress) (`c`, also `jc`),
  [Extract](#extract)/"Extract, del org" (`e`/`E`, also
  `je`/`jE`, shown only for a recognized archive), Remove (`D`, the
  permanent, asks-first sibling of Move to Trash above), Paste
  following symlinks (`V`).
- **▸ Selection** — Select all (`a`), Deselect all (`A`, also `mA`),
  Select + (`+`), Select - (`-`) — all four the same letters these
  already reach on their own outside the menu.
- **▸ Tabs & Split** — New tab (`n`), Close tab (`w`), Switch tab...
  (`t`), Split on/off (`s`), Split orientation (`o`), Swap panes (`W`
  — capital, since lowercase `w` already means Close tab in this one
  submenu).

Everything in the menu is also reachable from the keyboard or the
button bar — the menu is a discovery aid, never the only path to a
feature. The hidden-files/size-format/time-format toggles that used to
live at the bottom of this menu are Options-screen and keyboard-only
now (`.` and the `z` chord) — they're a view setting for the whole
panel, not an action on whatever the menu was opened for.

## New file and New dir

`mf`/`md`, or the context menu's **"More actions" → "New file"/"New
dir"**. Prompts for a name and creates an empty file (`mf`, the same as
a bare `touch`) or an empty directory (`md`, the same as a bare
`mkdir`) directly inside the active panel's own current directory —
neither depends on a selection or the cursor's own row, so both work
the same whether the cursor sits on a real entry or on `..`.

Refuses an empty name, a name containing a path separator (this only
ever creates directly inside the current directory, not somewhere
nested), or an existing destination — the same three refusals Rename
already has. Works the same way against a remote connection (see
[Remote connections (SFTP)](#remote-connections-sftp)): the new file or
directory is created through that connection instead of on this
machine, without needing to leave the panel.

## Multiply

`mmm` (`mm` opens the context menu, `m` again fires this one directly),
or the context menu's **Multiply**.

Creates one or more copies of the current selection right beside it.
An ordinary Copy underneath — a directory works just as well as a
plain file — never a Move; the originals are always left in place.
Refused in a remote tab and inside an archive.

**Guided, not combined**: a **Strategy** dropdown at the top picks
**Numbered**, **Fixed suffix text**, or **Date/time**, and only that
one strategy's own fields appear below it — never all three shown
together, which would read as if every method applied at once when
only one ever actually does. Switching strategy rebuilds the field
list but keeps whatever you've already typed into **Separator** and
**Number of duplicates**, since those two apply to every strategy and
are never hidden.

| Field | Shown for | Meaning |
|---|---|---|
| Target | always | Read-only — the file(s) or directory this run is for |
| Strategy | always | **Numbered** (default): counts up from 1 until a free name is found — `report.txt_1`, `report.txt_2`, however many already exist. **Fixed suffix text**: the same literal text every time (see "Suffix text" below) — duplicating the *result* again doubles it, `report.txt_copy_copy`, by applying the same one-shot rule a second time, not an automatic retry within one Multiply. **Date/time**: a timestamp, computed once, never retried if it happens to collide |
| Separator | always | Sits between the original name and whatever the strategy produces — free-form (`_`, `-`, `.`, ...), `_` by default |
| Suffix text | Fixed suffix text | Its own literal suffix — `copy` by default |
| Number padding (digits) | Numbered | Zero-pads the number — `3` gives `report.txt_001`, `report.txt_002`, ...; `0` (default) pads nothing |
| Date/time format type | Date/time | A second dropdown: **Go format string** (default), **Strftime-style Format**, or **Unix timestamp** — picks how the field right below it behaves |
| Date/time format | Date/time | Go's own reference-time layout (e.g. `2006-1-2 15:04:05`) or a strftime-style format (e.g. `%Y-%-m-%-d %H:%M:%S`) — both render the same `2026-11-9 23:59:59` — each with its own independently-edited example text, so switching the type above and back never loses either one. Once "Unix timestamp" is picked, this field is disabled and shows today's real Unix timestamp instead |
| Number of duplicates | always | How many copies this one run creates — `1` by default, capped by "Maximum number of duplicates" under Options |

The suffix always lands after the original name's own *entire* text,
extension included, never before it: `archive.tar.gz` duplicates to
`archive.tar.gz_1`, not `archive.tar_1.gz` or `archive_1.tar.gz` —
nothing about a basename counts as more "real" than the rest of it
just because it follows a dot; every dot-separated segment stays
exactly where it already was.

A live **Preview** line above the buttons shows the exact name the
*first* duplicate would get right now, given every field's current
value — real, not a guess: it actually checks the filesystem the same
way the eventual copy will. With more than one target selected, or
more than one duplicate requested, the preview names only the first
one and summarizes the rest by count, since the Numbered strategy's
own "next" name genuinely depends on the previous one already existing
on disk, which a preview alone can't simulate ahead of time for every
one of them. **Cancel** and **Duplicate** sit bottom-left/bottom-right,
the same as every other confirm/cancel pair in this app (Properties,
Search, chmod, ...).

**Self-adapting defaults** — whatever is chosen here becomes the new
default shown next time, under Options → Duplicate
(see [Settings reference](#settings-reference)). This only
happens once **Duplicate** is actually pressed; editing a field and
then **Cancel** never touches the sticky default at all.

## Open with…

`W`, or the context menu's **Open with…** (files only) — runs any
program you type against the selected file, instead of always the
configured editor (see [The keyboard layer](#the-keyboard-layer) for
`e`/Edit).
Prefilled with whatever you typed last time, so opening the next file
with the same program takes one Enter, not a full retype.

Whatever you type is handed to your real shell exactly as written — a
multi-word command with its own flags (`libreoffice --writer`,
`code -w`) works the same as typing it at a shell prompt would, the
same "hand it to a real shell, don't re-parse shell syntax by hand"
principle [Rsync](#rsync)'s own "Extra flags" field already follows. A
GUI program takes over the screen the same way a terminal editor does,
until it's closed; append `&` to background it instead, exactly as at
a real shell — there's no separate "run detached" mode to pick between,
just the one typed command.

Works for a remote file exactly like Edit already does (see [Remote
connections (SFTP)](#remote-connections-sftp)): downloads a local temp
copy, runs the typed command against it, and uploads the result back
over the connection only if it actually changed — nothing about a file
living on another machine needs a different command or a separate
step.

## Execute

`E`, or the context menu's **Execute** (files only). Runs the current
entry directly, full screen — the exact same path typing its path into
the command line already takes (see [The command
line](#the-command-line)), just without having to type it out. Useful
for a `.sh` script or any other executable program sitting right there
in the listing: Look and Edit both only ever read it; this runs it.

Does nothing for a directory — there's nothing to execute there. The
real shell underneath reports "Permission denied" for a file that isn't
actually marked executable, exactly as it would for anything run by
hand at a real prompt; breakthrough doesn't second-guess that, or offer
to flip the executable bit on your behalf.

Not supported yet for a remote connection — unlike Look/Edit/Open
with…, which stage a local copy first (see [Remote connections
(SFTP)](#remote-connections-sftp)), there's no local binary to actually
run for a file that only exists on the other end.

## Compress

`j` then `c`, or the context menu's **Compress…**. Archives the current
selection — one file, several files, or a whole directory — into a new
file right beside it, through a real external tool (never a
reimplementation of any compression algorithm): `zip`, `tar`,
`gzip`/`bzip2`/`xz`/`zstd` for the compressed tar variants, and `7z`.

| Field | Meaning |
|---|---|
| Target | Read-only — what this Compress run is for |
| Format | zip, tar, tar.gz, tar.bz2, tar.xz, tar.zst, or 7z |
| Output name | The archive's own name, without extension — the selected Format's own extension is added automatically |

A live Preview line always shows the exact file name that will be
created. Compress refuses a name that already exists at the destination
rather than silently overwriting it — pick a different one instead.

The destination depends on whether a split is currently active — the
same rule [Extract](#extract) below already follows:

| Split view | Destination |
|---|---|
| Off | The current directory, right beside the selection |
| On | The other pane's own current directory — the same default [Rsync](#rsync)/[Compare](#compare) already use once a split exists |

The panel doing the selecting has to be local — there is no remote
source path yet. The *destination* may be a remote SFTP connection,
though: the real archive tool still only ever runs locally, into a
throwaway local staging copy, which is then uploaded to the connected
pane — its own separate "Uploading" stage, shown in the status bar
alongside "Compressing" once the local half is done.

Every compressed tar variant is built as a plain `tar -cf -` piped
through the real compressor binary (`gzip`/`bzip2`/`xz`/`zstd`), rather
than relying on tar's own bundled compression support — that varies by
which `tar` is actually installed (GNU tar vs. macOS/BSD's own
`bsdtar`), while a plain pipe through the real compressor works
identically everywhere it's installed. 7z runs the real `7z` binary
(`7za`/`7zr` instead, whichever is actually installed — the same
resolution order [browsing into a `.7z`](#file-panel) already uses).
Whichever tool a format needs has to actually be on `$PATH` — a missing
one is reported by name ("`zstd` not found on \$PATH — install it
first…") rather than a bare, buried "command not found".

A symlink is stored as a symlink in every tar variant. `zip` stores a
copy of what it points to instead, and `7z` does one or the other,
depending on its version.

No "Compress to .rar": [Extract](#extract) can open an existing RAR
archive (the real, freeware `unrar` binary), but creating one needs the
proprietary `rar` command-line tool instead — not something this app
depends on or asks you to install, so RAR never appears in this Format
dropdown at all, only in Extract.

Runs in the background, the same as [Copy, Cut and Paste](#copy-cut-and-paste) —
no terminal takes over the screen; a spinner and elapsed time show in
the status bar while it runs, and the current directory reloads on its
own once the archive is actually done. `Ctrl+C` asks to cancel it — and
a running background rsync too, if one happens to be active — both in
one confirmation, always all-or-nothing (see [Rsync](#rsync) for the
full reasoning). The status bar's own segment has a clickable "✕" for
stopping just the current run, no queue involved; `mC` opens its own
dialog for "current job only" vs. "current plus its own queue",
leaving a running rsync completely untouched either way.

## Extract

`j` then `e` (keep the original) or `E` (also delete it), or the
context menu's **Extract**/**Extract, del org** (both shown
only once the cursor is actually on a recognized archive — zip, every
tar variant, 7z, or RAR). Unpacks the whole archive in one step, without
first browsing into it — real `unzip`/`tar` (piped through the matching
decompressor), `7z`, or `unrar`, never a reimplementation, the same as
[Compress](#compress) above. RAR is extract-only here too — see
[Compress](#compress)'s own note on why there's no "Compress to .rar".

The destination depends on whether a split is currently active:

| Split view | Destination |
|---|---|
| Off | The archive's own directory ("extract here") |
| On | The other pane's own current directory — the same default [Rsync](#rsync)/[Compare](#compare) already use once a split exists |

If a file or folder that the archive would create at its top level
already exists in a local destination, Extract asks before overwriting
it. What is in a `.tar.zst` can't be told beforehand, so there it always
asks.

`jE`/"Extract, del org" additionally moves the original archive
to the Trash, but only once extraction has actually succeeded. If that
move fails outright (Trash unavailable, or the move itself errors),
this never silently leaves the archive behind and never silently
hard-deletes it either — it asks first, naming plainly that the
fallback is a real, permanent delete, the same "irreversible actions
must be clearly flagged and confirmed" principle [Trash, Remove and
Restore](#trash-remove-and-restore) already follows.

The archive itself has to sit on a local panel, the same scope limit
[Compress](#compress) above has. The *destination* pane may be a remote
SFTP connection, though: extraction still only ever happens locally,
into a throwaway temp directory, which is then uploaded to the
connected pane — its own separate "Uploading" stage, shown in the
status bar once the local extraction is done. `jE`'s own Trash step
only runs once that upload has actually succeeded.

Runs in the background exactly like [Compress](#compress) above — no
terminal, a status bar spinner instead, and whichever tab shows the
destination reloads once it's done.

## Batch rename

Renames a whole selection through a fixed pipeline, with a live preview
of the result. Reached from the context menu's "Batch rename", itself
a `▸` submenu with two entries: "Rename..." opens the full pipeline
described here, and "Prefix..." is a quick action for the single most
common case — it asks for just a prefix, then opens this same screen
with the Template step (see below) already set to `<prefix>{name}`
and keyboard focus on the live preview instead of the fields, so the
result is the first thing you see rather than the step that produced
it. Nothing about the engine differs between the two: "Prefix..." is a
shorter way into the exact same Template step, not a second rename
path.

Applying it to a single folder (nothing else selected) renames the
files and subfolders *inside* it, not the folder itself — multi-select
several items first if you want to rename them, folders included.

The screen has the steps down the left, the selected step's own settings
on the right, and the preview underneath.

| Key | Action |
|---|---|
| `←` / `→` | move between the step list and its settings |
| `↑` / `↓` | move within whichever of the two you're in |
| `Enter` / `Space` | change the selected setting |
| `Tab` / `Shift`+`Tab` | cycle steps → settings → preview → buttons |
| `Escape` | close without renaming anything |

In the preview itself:

| Key | Action |
|---|---|
| `Space` (or a click on the `●`) | skip this row / take it back in — a skipped file is neither renamed nor counted by Numbering |
| `u` / `d` | move this row up / down — arranges the numbering order by hand ("Count in" switches to "As listed") |
| `n` / `p` | jump to the next / previous row that changes |
| `c` / `C` | jump to the next / previous conflict |

### The steps

They always run in this order, and a step left at its default does
nothing — there is no separate on/off switch to also set. A `●` in front
of a step's name in the list means it currently changes something, so
the shape of the whole pipeline is readable at a glance. A help line
under the settings explains whichever setting is selected.

| Step | Settings | Notes |
|---|---|---|
| **Search & Replace** | Find, Replace with, Regex | Literal text by default. With Regex on, Find is a [Go regular expression](https://pkg.go.dev/regexp/syntax) and Replace can use `$1`, `${1}` or sed-style `\1` for captured groups |
| **Case** | Unchanged / UPPERCASE / lowercase / Title Case / Sentence case | Title Case treats a run of letters *and digits* as one word, so `v2` stays `V2` |
| **Trim** | characters off the front, off the back | Counted in characters, not bytes, so accented and non-Latin names are never cut mid-character |
| **Template** | Template, Date format, Date format uses strftime | Off while empty. Rebuilds the name from a pattern: `{name}` (as it stands after the three steps above), `{ext}` (without the dot), `{counter}` (Numbering's counter — Start/Step/Digits apply even with Position = None), `{parent}` (the folder's name), `{date}` (modification date). Anything else is literal; unknown `{...}` stays as typed. `{date}` prints per "Date format": a Go layout (`2006-01-02 15:04`) or, with the switch on, strftime (`%Y-%m-%d`) — the same choice and the same directives as Duplicate/Multiply; empty means `2006-01-02` |
| **Numbering** | Position (None/Prefix/Suffix), Start at, Step, Digits, Count in, Reversed | Zero-padded to Digits, joined with `-`. "Count in" picks which file gets the first number — as listed in the preview (the panel's own order, rearrangeable with `u`/`d`), by name, or by modification time (oldest first) — and "Reversed" flips that. Skipped rows don't take a number. A number wider than Digits is never truncated |
| **Extension** | Keep / lowercase / UPPERCASE / Remove / Set to…, Treat folder names as having extensions too | "Set to…" uses the field below it; a leading dot is optional. Folders are off by default: `my.project` is one name with no extension, so no step ever splits it at the dot — switch the last setting on to treat folders like files |

Steps 1–5 only ever touch the name; step 6 only ever touches the
extension. So a Case transform can't quietly rewrite `.JPG`, and a
Search & Replace for `jpg` won't reach into it either — use the
Extension step for that.

A dotfile's leading dot is part of its name, not an extension separator:
`.bashrc` is the name `.bashrc` with no extension, and only the *last*
dot after that counts, so `archive.tar.gz` is `archive.tar` + `.gz`.

### The preview

Every selected file is listed, changed or not, and it updates on every
keystroke — there is no "Preview" button to press first, because
renaming has no file contents to read and nothing to wait for.

- **Changed** rows show the new name in full color.
- **Unchanged** rows are dimmed and marked `(unchanged)`.
- **Conflicts** are red, with the reason: either two files in the batch
  would land on the same new name, or the new name is already taken by
  something that isn't moving out of the way. Conflicting files are
  simply left out of the rename — the rest still goes through.

The status line underneath counts all three.

Two things that look like conflicts but aren't:

- **Rename chains.** Trimming `1-a.txt`, `2-a.txt` and numbering them
  from 2 turns `1-a.txt` into `2-a.txt` — a name that exists, but whose
  owner is itself becoming `3-a.txt`. That's allowed: the renames run in
  whatever order makes it work (here `2-a.txt` moves first), and a chain
  that closes into a swap goes through a temporary name in the same
  directory. Only a destination that *stays* occupied is a real conflict.
- **Case-only renames.** `Readme.TXT` → `readme.txt` works even on a
  filesystem that ignores case (macOS, Windows shares), where the new
  name technically "already exists" — because it's the same file.

### Presets

A pipeline worth building once is worth keeping: **Save preset…** stores
every step's settings under a name, **Load preset…** lists what's saved
(`Enter` loads one, replacing the current settings; `d` deletes one after
asking). Saving under an existing name asks before replacing it.

Presets are plain JSON files, one per preset, in
`~/.config/breakthrough/rename-presets/` (`$XDG_CONFIG_HOME/breakthrough/rename-presets/`
if that variable is set) — readable, diffable, and easy to copy to another
machine or drop into version control. Enum settings are stored by name
(`"case": "title"`, `"number_order": "by-mtime"`), not by number; a file
that names something unknown is skipped with an error and doesn't take the
other presets down with it.

### Applying and undoing

Nothing is written until you press **Rename** and confirm. "Reset all
steps" clears the whole pipeline without closing the screen.

Afterwards, the context menu's **"Undo last rename"** reverses the
entire batch in one go — one level deep, cleared once used. Renaming
never crosses filesystems (a new name always lands in the same
directory), so there is no partial-move case to recover from.

## Compare

`C` answers "are these two things the same, and if not, what's
different" — for two files, or two whole directory trees. Reached from
the file panel (`C`) or the context menu's **"More actions" → "Compare"**.

### Picking what to compare

Needs exactly two things, gathered from whatever's already on screen —
no separate picker dialog:

- **Two entries marked** (checkbox, either order) in the current panel.
- **Split view** (`s`), nothing marked at all: the cursor position in
  each pane stands in for the two things.

Anything else — fewer than two marked and no split — is refused with a
message explaining which of the two to do instead. A file compared
against a directory is refused the same way; compare two files, or two
directories.

### Two files

A small overlay: size and modification time side by side, with an
immediate verdict from the same "quick check" heuristic `rsync`'s own
default sync mode uses —

- **Different** the moment sizes disagree.
- **Probably identical** when size *and* modification time both agree.
- **Uncertain** when only the size does. Same size, different time is a
  real, common case (touched, re-saved, copied without preserving
  timestamps) that this heuristic genuinely can't resolve on its own.

**Compute hash** settles it for certain — SHA-256, cancellable, the same
progress animation Properties' own hashing shows — and always wins over
the heuristic once it has run. **Show diff** opens a real line-by-line
comparison, two panes side by side (colored like any other diff),
disabled for a binary pair or a directory.

The diff view's two panes scroll independently — `Tab` switches which
one `Up`/`Down`/`Page Up`/`Page Down` scrolls — or together, toggled by
the `=`/`≠` button in the view's own title bar (`=` means linked,
scrolling one pane scrolls both; `≠` means independent). `Escape` or the
title bar's own close button returns to the overlay.

`w` soft-wraps: a line too long for its pane is broken onto further
rows instead of only being reachable by scrolling sideways. The
line-number gutter stays clear on those extra rows, and both sides
stay aligned with each other — a wrapped line and its counterpart
always start on the same row, whether the panes are currently linked
or not. The same toggle sits on the `¶`/`…` button in the title bar,
left of the `=`/`≠` one (`¶` means wrapping, `…` means the line runs
off the edge), and in the hint bar. Off by default, remembered between
runs (`compare_diff_wrap`), and also switchable from Options.

### Two directories

A full screen listing every path that differs, plus every path that
exists on only one side. A directory that's one-sided is shown once,
never descended into — an old, untouched backup folder is one row, not
thousands of them.

| Key | Action |
|---|---|
| `Enter` | open a differing text pair in the diff view |
| `c` | copy the selected one-sided item to the other side, after asking |
| `m` | switch between the quick size+time check and a real hash comparison, and re-scan |
| `i` | show/hide rows that compared identical (hidden by default) |
| `Esc` | close |

The status line tallies how many rows differ, are one-sided, uncertain,
identical, or errored (a permission-denied directory along the way, for
instance — reported, not fatal to the rest of the walk).

## Rsync

`R`, or the context menu's **"More actions" → "Rsync"**. Builds a real
`rsync(1)` invocation from a small dialog, rather than typing one by
hand — never reimplements any of rsync's own transfer logic, the same
"shell out to the real tool" approach this app already takes for
`du`/`df`/`grep`/`sed`/`find`.

### The dialog

- **Source** defaults to the single currently selected item, or the
  active panel's own directory if nothing (or more than one thing) is
  marked.
- **Destination** defaults to split view's own other pane, when one is
  open — the one case where "the other side" is unambiguous — and is
  otherwise left blank on purpose: guessing a destination for a
  command that can permanently delete files (see `--delete` below) is
  worse than asking. Both fields accept a plain local path, or a
  `user@host:path`/`host:path` remote one exactly the way a real
  `rsync` or `ssh` command line would — typed by hand, or filled in for
  you automatically: if the tab a field defaults from is currently
  connected via the Connect dialog (see [Remote connections
  (SFTP)](#remote-connections-sftp)), the field opens already showing
  `user@host:path` instead of a bare local one, and that connection's
  own port (if it isn't the default 22) travels through to a real
  `-e 'ssh -p PORT'` flag automatically — something rsync's own compact
  `host:path` syntax has no room to express on its own, and which is
  otherwise lost the moment you edit the field to anything other than
  exactly what was filled in (there's no way to know a non-default port
  from typed text alone, the same as a bare `ssh host` wouldn't either).
  Syncing between two remote endpoints at once — whether both came from
  connected tabs, one did, or both were typed by hand — shows a warning
  line beneath the preview: `rsync -e ssh` has no server-to-server
  transfer mode of its own, so every byte still relays through this
  machine over two separate ssh connections, never directly between the
  two remote hosts, which can matter a lot over a slow local link.
- **Pick source tab…**/**Pick destination tab…** open a list of every
  currently open tab as an alternative to typing a path (or trusting
  the one-shot default above) by hand — the same "choose from what's
  already open" idea the tab switcher (`t`) already offers, applied
  here to Source/Destination specifically. Picking one fills the field
  exactly as if the dialog had been opened fresh from that tab: a
  remote tab's own connection (Host/User/port) travels through to the
  real invocation the same way the field's own one-shot default already
  does, not just its visible `user@host:path` text.
- **Copy the folder's contents in (not the folder itself)** is the one
  choice this dialog makes explicit rather than implicit: real `rsync`
  decides this from whether the *source* path ends in a trailing
  `/` — `rsync -a src/ dst/` copies `src`'s own children into `dst`,
  while `rsync -a src dst/` creates `dst/src` instead. A single,
  easy-to-miss character silently deciding between two very different
  outcomes is exactly the kind of trap this toggle exists to remove —
  off by default, matching how this app's own ordinary Copy/Paste
  already behaves (a new folder inside the destination, not a
  content-merge). Turning it on (or off again) also adds (or removes)
  that same trailing `/` on the Source field itself, not just in the
  live preview below — so the field always shows exactly what's about
  to run, never something that quietly disagrees with the preview.
  Opening the dialog on a single *file* (the cursor's own row, or one
  marked item) puts that file itself into Source — obviously only it
  is meant to sync. "Contents" has no meaning for a plain file the way
  it does for a directory, so turning this on then instead substitutes
  the file's own parent directory (still with the trailing `/`); turning
  it back off restores the exact file the dialog originally opened on,
  not just that directory with the slash removed again.
- **Archive mode** (`-a`), **Compress** (`-z`), **Delete extraneous
  files from destination** (`--delete`), and **Dry run** (`-n`, report
  what would happen, change nothing) are each their own toggle row.
  They, and the "contents" switch above, start out the way the last run
  left them (at first: only Archive mode on) — except `--delete`. It is
  the one flag here that permanently removes files, namely those that no
  longer exist in Source, so it always starts switched off.
- **Exclude** takes one or more comma-separated patterns
  (`--exclude=PATTERN`, one per entry). **Extra flags** is a free-text
  escape hatch for anything else real rsync understands — spliced into
  the real command exactly as typed, the same "hand it to a real shell,
  don't re-parse shell syntax by hand" principle Edit's own
  `$VISUAL`/`$EDITOR` invocation already follows.

A live preview line always shows the exact command that would actually
run, updated on every keystroke and every toggle — `--delete` in its
own warning color the moment it's on, so it never blends into the rest
of the line unnoticed. Starting a run with `--delete` on asks for
confirmation first, with Cancel preselected, unless **Dry run** is on
too. The same goes for a `--delete` typed into Extra flags.

### Running it

**Run** hands the previewed command to a real `rsync` process with the
real terminal attached — the same way the embedded bash line already
runs anything that benefits from a directly attached terminal rather
than a background task, since `--info=progress2`'s own live,
carriage-return-driven progress line needs one to render correctly.
Press Esc once it's done to return to breakthrough; the panel reloads
automatically. Source and Destination are both required — Run refuses
outright, before ever reaching a real shell, if either is empty (an
empty, unquoted shell argument doesn't produce a plain "missing
argument" error the way you'd expect — it silently vanishes from the
argument list instead, shifting everything after it).

**Run in background** runs the exact same command without taking over
the terminal at all: breakthrough itself stays fully usable the whole
time — Copy/Cut/Paste included, running at the same time if you start
one — while a live "rsync N% ▀▀▀▀▀▀▀▀▀▀ rate elapsed" segment tracks
progress in the status bar, parsed straight from rsync's own
`--info=progress2` output (which is why that flag is always on,
whichever way you run it). Only one background rsync runs at a time; a
second one asked for while one is still going queues behind it, the
same way a second Paste already queues behind one still copying.
`Ctrl+C` asks to cancel a running background rsync — and
a running Compress/Extract, if one happens to be active too, both in
the same confirmation — independently of whatever a concurrently
running Paste's own `Ctrl+C` pause dialog (see [Copy, Cut and
Paste](#copy-cut-and-paste)) ends up answering, and always
all-or-nothing (both jobs, both their own queues). The status bar's
own rsync segment has a clickable "✕" too, for stopping just the
current run without a queue asked about at all; `mR` opens its own
dialog instead, asking "current job only" or "current plus its own
queue" specifically for rsync, leaving any running Compress/Extract
completely untouched either way. The one thing this path can't do that Run's own
directly-attached terminal can: answer an interactive prompt, since a
backgrounded rsync's own stdin deliberately reads from nothing rather
than from breakthrough's own keyboard. "Run in background" itself
refuses outright, before ever starting anything, when Source or
Destination is still a connection that last authenticated with a typed
password (see [Remote connections (SFTP)](#remote-connections-sftp)) —
pointing to "Run" instead, which *can* answer that same prompt on its
own directly-attached terminal. This only ever applies to a connection
actually made via the Connect dialog; a remote address typed straight
into the field by hand has no known connection to check at all, so
there's nothing to refuse — an `ssh` host key that isn't already
trusted still fails fast with a real, reported error instead of hanging
with no visible prompt.

## Toolbox

`j` then `n` (Network Tools) or `j` then `h` (Hardware Tools). A
full-screen, browsable catalog of external networking and hardware
tools — never reimplemented, the same "shell out to the real tool"
approach Rsync and Sed Replace already take. Two categories, each with
its own dedicated entry point:

- **Networking**: Ping, Nmap scan, IP addresses (`ip addr`), Routing
  table (`route -n`), Sockets (`ss -tulpn`), `getent`, `wget`,
  `nslookup`, `dig`, netcat (`nc`), `curl`, and a Logviewer that runs a
  real `tail -f` on a file you name (defaulting to `/var/log/syslog`).
- **Hardware**: Block devices (`lsblk -f`), USB devices (`lsusb`), CPU
  info (`lscpu`), Memory devices (`lsmem`), Kernel devices (`lsdev`),
  Hardware summary (`hwinfo --short`), System overview (`inxi -Fxz`),
  and SCSI devices (`lsscsi`).

`Up`/`Down` move between entries, `Enter` (or a click) runs the one
selected. Ping, `getent`, `nslookup`, and the Logviewer ask for one
argument first, in a small field floated on top of the screen; what you
type there is split on whitespace and appended to the command. `Escape`
cancels without running anything.

`curl`, Nmap, `dig`, `wget`, and netcat open a small form with named
fields instead, above a live preview of the exact command line:

| Tool | Fields |
|---|---|
| `curl` | URL, Method, Header, Follow redirects, Output |
| Nmap scan | Target, Scan type, Ports, Timing template |
| `dig` | Domain, Record type, Server |
| `wget` | URL, Output path, Resume |
| netcat (`nc`) | Host, Port, Mode, UDP |

`Tab`/`Shift+Tab` move through the fields and buttons.

Every tool's output opens in its own tool window (see [Tool
windows](#tool-windows) below), floating on top of the Toolbox screen
rather than replacing it. That means you can start Ping, then pick
another entry right after — each tool keeps running independently
until you close its window or the command finishes on its own.

Not every one of these commands ships by default on every distribution
(`lsdev`, `hwinfo`, and `inxi` especially vary) — running one that isn't
installed reports a real "command not found" in its own tool window,
the same as typing it at a shell would.

`jn` and `jh` share the exact same underlying screen — each simply
opens it pre-filtered to its own category, so reaching one specific
tool never means scrolling past the other category's entries first.

## Tool windows

A small, freely positioned window showing one command's own live
output — what every Toolbox entry (see [Toolbox](#toolbox) above)
actually opens. Unlike every other dialog in this app, it is
deliberately not modal: the panel underneath, the Toolbox screen if
it's still open, and any other tool window all stay fully usable while
this one floats on top of them.

| Action | Effect |
|---|---|
| `Escape` | Close it, stopping the process first if it's still running |
| Drag the title bar | Move the window; `Alt`+arrow keys do the same |
| Click the title bar's `✕` | Close it, same as `Escape` |
| Click the title bar's `⭯` | Reload: run the same command again with the same arguments, clearing the window first — stops the current run first if it's still going |
| Drag the bottom-right `◢` | Resize it by hand |
| Arrow keys / `PageUp`/`PageDown` / mouse wheel | Scroll the output once it's longer than the window currently shows |

Left alone, a tool window auto-fits its own width to whatever it's
currently showing — growing the moment a long line arrives, shrinking
back once that line scrolls out of view — until the resize handle is
ever dragged by hand, which turns that auto-fit off for that window for
good. A window that finishes on its own (the command exits) never
closes itself, so its last output stays readable until you close it
yourself — a genuine failure or a stop still says so, right in the
window's own content area, but a clean exit says nothing further: the
output already speaks for itself.

## Undertow

`j` then `t`. A live list of every Paste (Copy/Cut), backgrounded Rsync,
Compress/Extract, and hash computation that is running or recently
finished. The Status column says "running" or "paused" while a job is
live, and "succeeded", "partial", "failed", or "cancelled" afterwards,
with a short result summary beside it.

| Key | Action |
|---|---|
| `↑` / `↓` | move between jobs |
| `c` | cancel the selected job, after asking (Paste, Rsync, and Compress/Extract); the queue behind it goes on |
| `p` | pause or resume the selected job (Paste only) |
| `r` | re-read the list; it also updates on its own |
| `Escape` | close |

Finished jobs stay listed after a restart, as a summary without the
individual files. A job still running when breakthrough exits is not
listed any more.

## Mounts

`j` then `m`. A third full-screen catalog, alongside Options and the
Toolbox, kept deliberately separate from the Toolbox's own command list:
a read-only, live table of every currently mounted filesystem, rather
than a list of commands to run.

Built entirely from the real `findmnt` command (never reimplemented,
never a hand-rolled `/etc/fstab` parser): one call for what's actually
mounted right now (real storage only — `proc`, `sysfs`, `tmpfs` and
other pseudo filesystems are left out), a second for what `/etc/fstab`
itself configures, cross-referenced by mountpoint. Six columns: Target,
Source, Type, Bind, Persistent, and Options.

- **Bind** marks a bind mount — the same underlying filesystem attached
  a second time at another path (`mount --bind`).
- **Persistent** marks a mount whose mountpoint is also configured in
  `/etc/fstab` — it will still be there after a reboot. One without it
  was mounted by hand (or by something other than the boot-time fstab
  pass) at some point since, and is shown in a warning color so it
  stands out at a glance — the whole reason this column exists.

`Up`/`Down` move between mounts, `r` re-reads the live mount table (a
USB stick plugged in, or a network share that dropped, while this
screen is open won't otherwise be noticed on its own), `Escape` closes
it. The reload glyph (⭯) in the title bar's own top-right corner is a
mouse-clickable equivalent to `r`. Read-only for now — no mount/unmount
actions yet.

## Services

`j` then `u`. A fifth full-screen catalog, alongside Options, the
Toolbox, and Mounts: a read-only, live table of every systemd service
unit on this host — Linux only, since systemd doesn't exist on
macOS/BSD.

Built entirely from the real `systemctl list-units --all --type=service
--output=json` command (never reimplemented). Five columns: Name,
Active, Sub, Load, Description. Grouped into a bold "<group> (N)"
header row per state — Failed first, then Active, then Inactive, plus
an "Other" group (empty on every real system this was built against,
but never silently dropped) for any `active` value this screen hasn't
specifically named — so a failed service never scrolls off below a
long Active list on a busy host; a failed unit's own row is always
shown in red regardless of which group it's in.

`Up`/`Down` move between units, `r` re-reads the live unit list (a
crash, restart, or manual stop while this screen is open won't
otherwise be noticed on its own), `Escape` closes it. The reload glyph
(⭯) in the title bar's own top-right corner is a mouse-clickable
equivalent to `r`. Read-only for now — starting, stopping, enabling, or
disabling a unit isn't wired to a key yet.

## Firewall

`j` then `f`. A sixth full-screen catalog, alongside Options, the
Toolbox, Mounts, and Services: a read-only, live view of this host's
own actual firewall rules.

Exactly one backend is read — UFW if it's active, otherwise nftables if
it has any rules, otherwise iptables, otherwise none — never more than
one, since on a modern system these are different front ends onto the
same underlying rules, and reading more than one would double-count.
Built entirely from the real `ufw`, `nft`, and `iptables-save` commands,
never reimplemented.

Rules are grouped into "Incoming" and "Outgoing" sections, listed in the
exact order each is actually evaluated — first match wins, so a rule
further down a section only ever applies once every rule above it has
already been ruled out. Columns: `#` (evaluation order), Dir, Action,
Proto, Port, Source, Destination, Interface, and Note.

- **Allow** rules and **Deny**/**Reject** rules are colored apart (green
  vs. red) for a quick scan of what's actually open.
- A rule already fully covered by an earlier, broader-or-equal rule in
  its own section can never actually fire — it's shown dimmed, with a
  "shadowed by #N (...)" note explaining which earlier rule makes it
  unreachable and what that rule itself does.
- **Note** also says what limits a rule beyond the other columns: IPv6
  only, only certain connection states, or further conditions this app
  shows verbatim but doesn't evaluate. Such a rule is never taken as
  covering another one. The actions **Log** and **Other** mark rules that
  decide nothing by themselves.

`Up`/`Down` move between rules, `r` re-reads the live rules, `a` opens
the Add-rule form, `t` opens the Simulate form (see below), `Escape`
closes it.

**Add a rule** (`a`, UFW and iptables only — nftables is refused
outright, since its table/chain layout is host-specific and can't be
safely guessed): a form for Direction, Action, Protocol, Port, Source,
Destination, and Interface, never raw firewall syntax typed by hand.
Submitting it shows the exact `ufw`/`iptables` command it would run for
confirmation, then applies it via `sudo` through a real, attached
terminal — the same reasoning breakthrough runs everywhere else that
might need to answer sudo's own interactive password prompt.

If breakthrough itself is running over SSH, a Deny or Reject rule that
could affect SSH (TCP or any protocol, on port 22, on the port your
session uses, or with no port given) reverts itself after 30 seconds
unless you explicitly choose "Keep this rule" in time, so a mistake can't
lock you out for good. The revert is a separate root process, started
before the rule takes effect: it needs no second password, and it still
happens if the rule cuts your session off or you quit breakthrough. If
`ufw` replaced an existing rule, that one comes back. While a rule is
waiting to be kept or reverted, another one for the same traffic is
refused. There is no rollback on a local console, or for an Allow rule.

**Simulate a request** (`t`): a form for Direction, Protocol, Port,
Source, Destination, and Interface describing a hypothetical request —
reports which rule, if any, actually decides it, in the same evaluation
order the table above already shows. The request counts as a new
connection, over IPv4 unless you give an IPv6 address. If an earlier rule
might decide it first — because it covers only part of the request, or
has a condition this app can't evaluate — the answer names that rule and
says so, instead of claiming a definite result. Purely an evaluation over the
rules already read for this screen; no packet is ever sent, and no
command is ever built or run, so it works for every backend, including
nftables (unlike Add a rule, which nftables refuses outright). Shows
the matching rule's own number, action, protocol, port, and source, or
says plainly that nothing matches — falling through to the backend's
own default policy, which this app doesn't read.

## Git Breach

`j` then `g`. Resolves the git repository containing the active
panel's own current directory — parent directories included, the
same way a real `git status` typed there would find it — and opens a
dashboard on it: several boxes at once rather than one full-screen
list.

| Box | Shows |
|---|---|
| Status | Branch, ahead/behind, a one-line summary, plus a fourth line naming whichever merge/rebase/cherry-pick/revert is actually in progress, if any |
| Files | Its own Changes sub-tab: staged/unstaged/untracked changes (Conflicts first, if any), real syntax coloring on every change — `Left`/`Right` cycle this box through Changes/Worktrees/Submodules and back (see below) |
| Branches | Every local branch, the current one marked — `m` merges it into whatever is checked out, a colored circle next to any branch with its own GitHub PR if `gh` is installed, `Left`/`Right` cycle this box through its Tags and Remotes sub-tabs and back (see below) |
| Commits | The most recent commits, newest first, each colored by its own author, with a lane/branch graph; loads 200 at a time, fetching 200 more automatically once you reach the last loaded row — `d` diffs the selected commit against a picked branch, tag, or other loaded commit; `B` starts a bisect with the selected commit as "good" |
| Stash | Every stashed change, newest first |

Main, on the right, shows the diff of whichever box currently has
keyboard focus — Files' own staged/unstaged diff (background tinted
green/red for added/removed lines), the raw content for an untracked
file, or a Commits/Stash row's own full diff across every file it
touched. `v` (with Main focused) toggles between a unified pager and a
side-by-side pane pair.

`w` (with Main focused) toggles soft wrap: a diff line too long for
Main is broken onto further rows, pushed in two columns and tinted
along with the rest of its own line, instead of only being reachable
by scrolling sideways. One setting covers both of Main's views — the
unified pager and the side-by-side pair are two presentations of the
same content, so `w` doesn't change meaning across `v`. Off by
default, remembered between runs (`git_breach_diff_wrap`), and also
switchable from the hint bar's own `w` button or from Options. With
wrapping on nothing overflows any more, so the horizontal scrollbar
goes blank; `s` still stages the hunk under the view, wrapped or not.

`s` (with Main focused, while Files' own unstaged diff is showing)
stages whichever hunk is currently at the top of the visible area —
a byte-exact patch for just that hunk, nothing else in the file.
Scroll so the hunk you want is at the top, then press `s`; there's no
separate cursor inside the diff to move. Line-level staging isn't
part of this yet — a whole hunk at a time.

`B` (Commits) starts a `git bisect` with the commit under the cursor
as "good" — pick "bad" from the same ref picker `d` opens (any local
branch, tag, or other loaded commit). Once running, `G`/`X` mark the
current step good/bad and `E` ends it; git's own real output (the
next revision to test, or "`<sha>` is the first bad commit") shows in
Main. Checking out a different commit changes files on disk, so both
the dashboard and the active panel reload after every step. `skip`
isn't wired to a key yet.

`P` (Commits) opens the same ref picker `d`/`B` already use and
cherry-picks whichever branch, tag, or loaded commit gets picked onto
whatever is currently checked out — confirms first only on a dirty
tree. Deliberately not the row under the cursor itself: every row
Commits shows is already part of the current branch's own history,
so picking one back onto the same branch would just be refused as an
empty pick. A single commit at a time, always onto whatever's already
checked out — marking several at once, or picking onto a different
branch without checking it out first, aren't part of this yet.

`b` (Files) shows the selected file's own blame instead — each line
prefixed with the short hash, date and author of the commit that last
touched it (colored the same way the Commits box colors its own rows),
an uncommitted change attributed to git's own "Not Committed Yet"
placeholder. A one-shot look, not a persistent mode: moving the cursor
to another row goes straight back to the ordinary diff. Not available
on an unresolved conflict (no single history to attribute lines to
without resolving it first) or an untracked file (never added to the
index, so there's no history yet).

`m` (Branches) merges the branch under the cursor into whatever is
currently checked out — confirms first only if the working tree isn't
clean, the same restraint `Enter`'s own checkout already has; does
nothing on the current branch itself. A conflicting merge isn't an
error: it lands you in the conflict view below, merge already in
progress.

`w` (Branches) creates a new linked worktree on the branch under the
cursor — at a sibling path next to the repository root
(`<repo>-<branch>`, a numeric suffix added if that path's already
taken), then switches the active panel straight into it. No confirm:
unlike deleting a branch, this never touches anything already on
disk. Does nothing on the branch already checked out in the main
worktree itself — git itself would just refuse it.

Only if `gh` (the GitHub CLI) is already installed, each branch with
its own pull request shows a colored circle next to its name — a
filled green circle for an open PR, a hollow yellow circle for a
draft, filled purple for merged, filled red for closed. `o`
(Branches) opens it in the browser (`gh pr view --web`) — a no-op on
a branch with no known PR. Fetched once per "jg" open/reload in one
single `gh pr list` call, not one per branch; no `gh` on `$PATH`
means simply no icon at all anywhere, never an error — this is a
purely cosmetic, opt-in feature, matching the "external tool used
optionally, never a hard dependency" pattern rsync/zstd already
follow elsewhere in breakthrough.

Only if this repository is already `git flow init`-ed and `git-flow`
is on `$PATH` (same opt-in pattern as the PR icon above, except both
conditions have to hold — an uninitialized repository has none of
`git flow`'s own config keys set at all): `n` (Branches) prompts for a
name and starts a new feature (`git flow feature start`), creating
and checking out `feature/<name>` off develop. `F` (Branches) on a
feature branch finishes it (`git flow feature finish`) — always
confirms first, showing the exact command — merging it into develop
and deleting it in one step; a no-op on any branch without the
configured feature prefix. A conflicting finish lands in the same
conflict view every other merge does; continuing it deletes the
now-fully-merged feature branch too, the one cleanup step `git flow`
itself doesn't get to run when a finish conflicts.

An unresolved Files row — from a conflicting merge, rebase,
cherry-pick, revert, or `p` (stash pop, below) — shows every
`<<<<<<<`/`=======`/`>>>>>>>` section in Main instead of an ordinary
diff: "ours" tinted the same green an added diff line already uses,
"theirs" the same red a removed one does. `o`/`t` (with Main focused)
resolve the topmost still-unresolved section by keeping that side,
re-staging the file automatically once every section in it is gone.
`C`/`A`/`K` — available no matter which box has focus, not just Main
— continue, abort, or skip whichever operation Status's own fourth
line names: `C` only once every conflicted path is actually resolved
(git itself refuses otherwise, naming which path still isn't), `A`
always confirms first (discards any resolution made so far), and `K`
does nothing during a plain merge, which git itself has no skip step
for at all.

`Left`/`Right` on the Files box cycle it through its own three
sub-tabs — Changes (above), Worktrees, and Submodules, one shared
table either way; clicking a label directly jumps straight to that
one. `Enter` jumps into Main's own diff for the row under the cursor
— on Changes specifically; a no-op on Worktrees/Submodules, which
have no diff to show. Worktrees lists every worktree this repository
has (`git
worktree list --porcelain`) — path, branch (or "(detached)" for one
on no branch), and lock status; `w` on a Branches row creates a new
one (see below). Submodules lists each one's own path, status (`git
submodule status`'s own four states: up to date, modified,
uninitialized, or conflicted), and the describe or hash it's pinned
to — `u` updates the one under the cursor (`git submodule update
--init`, not recursive; clones it first if it's still
uninitialized).

`Left`/`Right` on the Branches box cycle it through its own three
sub-tabs — Branches (above), Tags, and Remotes, one shared table
either way; clicking a label directly jumps straight to that one.
Remotes lists every configured remote by name and URL
(`git config --get-regexp`, not the human-facing `git remote -v`).
`f` fetches the remote under the cursor in the background (no
confirm — it only ever updates this repository's own remote-tracking
refs, never the remote itself). `p` pushes the current branch to it
— always confirms first, showing the exact command (`git push
<remote> <branch>`) about to run; does nothing on a detached HEAD.
`P` pulls from it — a real fetch plus a real merge in one step,
always via the merge strategy regardless of this repository's own
`pull.rebase` setting, so a conflicting pull lands in the same
conflict view a conflicting merge already does (`o`/`t` then
`C`/`A`/`K`). Confirms first only on a dirty tree, the same restraint
`m` (merge) already has.

On the Tags sub-tab: `a` prompts for a name and creates a new,
lightweight tag at `HEAD`; `d` deletes the one under the cursor,
after confirming. `Enter` does nothing there — a tag has no
equivalent of a branch checkout. Pushing a tag to a remote isn't part
of this yet.

| Key | Action |
|---|---|
| `Tab` / `Shift+Tab` | Switch focus between Files, Branches, Commits and Stash |
| `Space` | (Files) Stage/unstage the row under the cursor |
| `b` | (Files) Show the selected file's own blame in Main |
| `Right` | (Commits/Stash) Jump into Main's own diff |
| `Left`/`Right` | (Files) Cycle this box backward/forward through its own Changes/Worktrees/Submodules sub-tabs |
| `Enter` | (Files, Changes sub-tab) Jump into Main's own diff for the row under the cursor — a no-op on Worktrees/Submodules |
| `Left` / `Right` | (Branches) Cycle backward/forward through the Branches, Tags, and Remotes sub-tabs |
| `Enter` | (Branches sub-tab) Check out the branch under the cursor, confirming first if the working tree isn't clean |
| `m` | (Branches sub-tab) Merge the branch under the cursor into whatever is checked out, confirming first if the working tree isn't clean — does nothing on the current branch |
| `w` | (Branches sub-tab) Create a new linked worktree on the branch under the cursor at a sibling path, switching the active panel into it — does nothing on the current branch |
| `u` | (Files, Submodules sub-tab) Update the submodule under the cursor (`git submodule update --init`) |
| `o` | (Branches sub-tab) Open the branch under the cursor's own pull request in the browser — only if `gh` is installed |
| `n` | (Branches sub-tab) Start a new git-flow feature (`git flow feature start`) — only if the repository is `git flow init`-ed and `git-flow` is installed |
| `F` | (Branches sub-tab) Finish the feature branch under the cursor (`git flow feature finish`), confirming first — same gating as `n` |
| `Enter` / `Space` | (Commits) Jump into Main's own diff |
| `d` | (Commits) Diff the commit under the cursor against a picked ref — any local branch, tag, or other loaded commit |
| `s` | (Main, Files' own unstaged diff only) Stage the hunk at the top of the visible area |
| `w` | (Main) Soft-wrap lines too long for the box onto further rows instead of scrolling sideways — covers both the unified and the side-by-side view |
| `o` / `t` | (Main, a Conflicts row's own view) Resolve the topmost still-unresolved section by keeping "ours" / "theirs" |
| `B` | (Commits) Start a bisect with the selected commit as "good", picking "bad" from the ref picker |
| `G` / `X` | (Commits, while bisecting) Mark the current step good / bad |
| `E` | (Commits, while bisecting) End the bisect |
| `P` | (Commits) Open the ref picker and cherry-pick whichever branch, tag, or loaded commit gets picked onto whatever is currently checked out, confirming first only on a dirty tree |
| `d` | (Branches sub-tab) Delete the branch under the cursor, after confirming — refuses on an unmerged branch the same way `git` itself does |
| `f` | (Remotes sub-tab) Fetch the remote under the cursor in the background — no confirm |
| `p` | (Remotes sub-tab) Push the current branch to the remote under the cursor, confirming first with the exact command — does nothing on a detached HEAD |
| `P` | (Remotes sub-tab) Pull from the remote under the cursor — fetch plus merge, confirming first only on a dirty tree; a conflict lands in the same conflict view a conflicting merge does |
| `a` | (Tags sub-tab) Create a new tag at `HEAD`, after typing a name |
| `d` | (Tags sub-tab) Delete the tag under the cursor, after confirming |
| `a` | (Stash) Apply the entry under the cursor (never pops it) |
| `p` | (Stash) Pop the entry under the cursor — apply and drop in one step; a conflicting pop keeps the stash anyway and lands you in the conflict view |
| `d` | (Stash) Drop the entry under the cursor, after confirming |
| `c` | Commit whatever is currently staged, after typing a message — in the background, so a long pre-commit hook doesn't block the screen |
| `r` | Re-read status/branches/commits/stash |
| `C` | Continue whatever operation Status's own fourth line names — does nothing without one in progress |
| `A` | Abort whatever operation is in progress, after confirming |
| `K` | Skip the commit currently causing a conflict during a rebase/cherry-pick/revert — does nothing during a plain merge |
| `/` | (Files/Branches/Tags/Stash) Filter that box by a plain substring, or clear its filter if one is already active |
| `Esc` | Back out of Main's own diff, or close the dashboard from anywhere else |

`/` filters Files, Branches, Tags, and Stash independently — a
plain, case-insensitive substring (not this app's own glob/regex
filter menu), matched against a file's path, a branch/tag's name, or
a stash entry's ref and message together. Pressing `/` again while a
filter is active clears it instead of prompting for a new one; the
box's own header shows the active filter so a short list never reads
as missing data. Commits has no filter — its own lane/branch graph
is computed over the whole, unfiltered list.

Selecting a Files/Commits/Stash row you haven't viewed yet this
session starts its diff fresh at the top; returning to one you have —
even after visiting several others — picks back up exactly where you
left its scroll, for the whole breakthrough session.

Commits, checkouts, merges, stashes and other actions that can take a
while run in the background, one at a time; Status shows which one is
running. Starting another one meanwhile offers to cancel it, and it is
stopped after ten minutes at the latest. Quitting asks first while one is
still running.

Local only: there's no command-execution channel to run git against a
remote session, so `jg` refuses visibly on a remote-connected panel or
inside an archive view rather than reading the wrong repository on
this machine under the same-looking path.

## Sessions

`j` then `s`. A full-screen table listing this host's own local GNU
screen, tmux, and Zellij sessions together — never just one of them — styled
like the Tab switcher/Connection dropdown (a real table with its own
per-row action cells), not the Toolbox's own scrolling command output:
attaching to a session needs a real, interactive terminal, which a
plain scrolling-text window can't provide.

Columns: Name, Backend (`screen`/`tmux`/`zellij`, each in the same
color its own status-bar segment already uses — `screen` the disk-usage
blue, `tmux` the inode-usage violet, `zellij` the kernel-version gold —
so "which subsystem is this" reads consistently wherever this app
already colors something that way), and Status — a green `✔` for
attached, a red `✘` for detached, or a muted `–` when the backend
itself can't say (Zellij's own `list-sessions` never reports attach
status at all, unlike screen/tmux, so this app never guesses one).
Three actions per row, each its own clickable cell (or reach it with
the arrow keys and press `Enter`/`Space`):

- **⭢ Attach** — hands the real terminal to the session (`screen -D -r`
  / `tmux attach -d` / `zellij attach`), taking over a session already
  attached somewhere else the same way a real shell would (Zellij needs
  no such takeover at all — it natively supports more than one
  simultaneously attached client). breakthrough suspends itself for the
  duration and resumes automatically the moment you detach or the
  session itself ends — no extra key to press, no special handling
  either way. Clicking a row's own Name/Backend/Status cell does the
  same thing; it's the row's own obvious action, so it needs no
  separate cell of its own.
- **⇶ Attach in new window** — not implemented yet. The embedded PTY
  primitive this would need now exists ([Terminals](#terminals)), but
  wiring this specific action to reuse it for an existing local
  screen/tmux/Zellij session hasn't been done; pressing it shows a
  notice that clears itself after a few seconds.
- **✕ Close** — ends the session outright (`screen -X quit` / `tmux
  kill-session` / `zellij kill-session`), asking first, the same as
  Remove. `x` or `Delete` does the same for the currently selected
  row's own session from anywhere in that row.

`r` re-reads the live session list, `Escape` closes the screen. The
reload glyph (⭯) in the title bar's own top-right corner is a
mouse-clickable equivalent to `r` — a session can be started, attached,
or closed by something else entirely while this screen is open. If none
of `screen`, `tmux`, or `zellij` is installed at all, that shows as a
plain, understandable error rather than an empty list.

mosh is deliberately not included here: unlike the three above, a
`mosh-server` instance has no listing command and no way to be
reattached to at all once the client that started it is gone —
reconnecting needs the one-time secret key `mosh-server` prints to its
own stdout at startup, which is never recoverable afterward. There is
nothing this screen could list or attach to that would actually work.

Local sessions only, for now — attaching to a session on a remote host
reuses the same real-terminal mechanism (`ssh -t <host> screen -r ...`)
in principle, but needs its own connection-reuse design first.

## Email

`g` then `e` ("go email") launches whichever terminal mail client is
installed — the same Suspend-and-exec mechanism Sessions' own Attach
already uses: breakthrough hands over the real terminal and resumes
automatically the moment you quit the client, no separate mail client
or IMAP/SMTP implementation of its own. Candidates, checked in this
order: `neomutt`, `aerc`, `himalaya`, `mail`, `mailx` (two different
binary names for the same POSIX-standard tool, depending on the
distribution — both are checked). Exactly one found — that one runs
directly. More than one found — whichever one is picked under Options
(Mail, "Mail client") runs; "Automatic" (the default) always follows
that same priority order, and a client chosen there that's since been
uninstalled falls back to it too, rather than failing. None found at
all — a clear, dismissible notice, never a crash or silent no-op.

**Unread badge.** The status bar shows `Email <N>` (see [Status
bar](#status-bar)) once a mailbox resolves, in this order:

1. Options → Mail → "Maildir path" — a local Maildir's own root (the
   directory holding `new`/`cur`/`tmp`); `N` is how many messages sit
   in its `new/` folder. Never guessed from a common location like
   `~/Mail` on its own — Maildir has several genuinely ambiguous
   candidate locations, so this one is opt-in only, empty by default.
2. Options → Mail → "IMAP host" — the unread count of a mailbox on that
   server, `INBOX` unless "IMAP mailbox" names another. It is polled in
   the background every two minutes, from the next start of breakthrough
   on. The password comes from `~/.netrc`, under the same host name;
   breakthrough never stores it.
3. Options → Mail → "Mbox path (override)" — an explicit classic Unix
   mailbox file (`From `-separated messages, one flat file — the
   format `mail`/`mailx` themselves read and write). `N` counts every
   message whose `Status:` header — if it has one at all — doesn't
   contain `R`: a message with no header, and a message already marked
   `Status: O` ("old" — seen at least once, even if never actually
   opened) both count as unread; only `Status: R`/`RO` (read) doesn't.
4. If none of these is set: the current user's own system mailbox,
   auto-detected — `/var/mail/<user>` or `/var/spool/mail/<user>`,
   whichever exists. Unlike Maildir's own ambiguous candidates, this
   is the one well-defined POSIX convention per user, so it's the one
   case this feature detects on its own rather than requiring an
   explicit path.

A misconfigured or unreadable path just omits the badge rather than
showing an error. Clicking the badge launches the configured mail
client, exactly like `ge`.

## SSH Keys

`j` then `k`. A full-screen inventory of this user's own local SSH key
pairs under `~/.ssh`, plus forms to generate a new one (`a`) and to copy
a public key to a server for passwordless access (`c`).

Every key is parsed with this app's own already-vendored
`golang.org/x/crypto/ssh` (already a dependency for the SFTP client
behind Connect), never a second, hand-rolled reader for OpenSSH's key
formats. Columns:

- **Name** — the private key's own filename, e.g. `id_ed25519`, the same
  base name `ssh`/`scp`/`-i` would take.
- **Type** — algorithm and size the same way `ssh-keygen -lf` itself
  would show it (`ed25519 256`, `rsa 4096`, …), or `unknown` when
  neither half could be read at all.
- **Encrypted** — whether the private half is passphrase-protected. A
  modern OpenSSH-format key still shows this correctly even while
  encrypted: such a key carries its own public half in the clear
  alongside the encrypted private one, the same reason `ssh-keygen -lf`
  can show a fingerprint for an encrypted key without ever asking for
  its passphrase.
- **Agent** — a green `✔` if this key is currently loaded in the running
  `ssh-agent` (checked over the agent's own wire protocol, never the
  `ssh-add` binary, which has no safe way to list fingerprints without
  risking an interactive passphrase prompt), a muted `✘` if it simply
  isn't (completely normal, never an error), or a muted `–` when there's
  nothing to check against at all — no running agent, or no fingerprint
  to look up in the first place.
- **Perms** — the private key file's own permission bits, shown in a
  warning color whenever group or other has any access to it at all:
  `sshd` itself refuses to use such a key.
- **Fingerprint** / **Comment** — straight from the key itself.
- **Note** — flags whatever a row's own scan couldn't cleanly resolve: a
  key pair missing one of its two halves, or a private key that failed
  to parse outright, rather than either case being silently dropped from
  the list.

`r` re-scans `~/.ssh` and re-checks the running agent, `Escape` closes
the screen. The reload glyph (⭯) in the title bar's own top-right corner
is a mouse-clickable equivalent to `r` — a key can be generated,
removed, loaded, or unloaded by something else entirely while this
screen is open.

`a` opens a form — Algorithm (`ed25519`/`rsa`/`ecdsa`, never `dsa`), a
key-size/curve field for `rsa`/`ecdsa` only, Filename, and an optional
Comment — and builds the exact `ssh-keygen` command that would create
it, always into `~/.ssh` under the filename you choose, never raw
syntax typed yourself and never a path outside `~/.ssh`. Changing
Algorithm updates Filename to match (`id_ed25519` → `id_rsa`) as long as
you haven't already typed one of your own. A filename already taken by
either half of an existing pair is refused outright rather than
silently overwritten. The exact command is always shown for
confirmation before it runs, via a real, attached terminal.

There is deliberately no passphrase field: the confirmed command never
carries `-N`, so `ssh-keygen` itself prompts for one interactively right
there in that same terminal once confirmed — the only way to set a
passphrase that never ends up sitting in this process's own argument
list or a shell's history.

`c` opens a form — Host, Port, User, typed by hand or filled in from an
already-open remote tab via "Pick tab…" — for the currently selected key
pair, and installs its own public half into that remote user's
`authorized_keys`, the same end result `ssh-copy-id` itself produces:

- Never a duplicate line — an exact match is checked for first.
- The existing `authorized_keys` is backed up to a timestamped copy
  right beside it before anything is appended.
- `~/.ssh` and `authorized_keys` both get the strict permissions
  (`700`/`600`) `sshd` itself requires — a key installed with looser
  ones is silently refused.

The public key is never reconstructed from the parsed row — it's read
byte-for-byte from the actual `.pub` file, exactly as it sits on disk.
The exact `ssh` command is always shown for confirmation before it runs,
via a real, attached terminal. Right after a successful install, a
second, quick, non-interactive check follows automatically: whether the
new key *alone* — `-o IdentitiesOnly=yes`, never falling back to some
other identity an already-running agent happens to offer — now actually
gets in with no password or passphrase prompt at all (`-o
BatchMode=yes`). The result (confirmed working, or not yet — e.g. the
private key still needs to be unlocked or loaded into the agent) is
reported plainly rather than just assuming the install succeeding also
means it works.

## Notifications

A short, curated list of background events — a backgrounded Rsync run
finishing, the paste/move queue completing, the Firewall screen's own
self-lockout rollback firing — surface even while you're looking
elsewhere, so the outcome doesn't just disappear the moment its
status-bar progress line does. Deliberately not every action: an
ordinary, immediately visible one (Rename, chmod, Compress...) already
shows its own result right in the panel and would just be noise here.
This is a separate, active "something happened just now" mechanism,
distinct from the passive [Activity log](#activity-log) — that's a
self-opened, after-the-fact record, this is the opposite.

**Transient toast.** A new notification briefly covers the status
bar's own row for a few seconds — `[HH:MM] <glyph> <message>`, the
same ✔/✘ (green/red) glyph/color language the [Sessions](#sessions)
screen's own Status column and the Firewall screen's own Action column
already use, plus a warning-colored `⚠` for a trigger that isn't
itself a plain success/failure (the self-lockout rollback firing). A
newer notification replaces an older one still showing outright rather
than queuing; nothing is lost either way — the full history stays in
the Messages screen (below). Purely informational: never takes
keyboard focus, never interactive.

**Status bar badge.** `Msgs <N>` (see [Status bar](#status-bar)) — a
permanent segment between the clipboard indicator and the username,
clickable, opening the Messages screen. `N` is the unread count,
right-padded to a fixed 3 columns so the badge's own width barely
shifts as it changes, capped at `999+` display.

**Messages screen.** The badge, or chord `gm` ("go messages"), opens a
full-screen table — cell navigation like Sessions, not just row
navigation, since every row carries its own checkboxes and a close
action:

- **○ Select** — a checkbox for the bulk actions below. `Space`
  toggles it; `Shift+↑`/`Shift+↓` spans a range, the same mechanic the
  file panel's own checkbox column already has.
- **○ New** — checked means unread. Two ways to clear it: sitting on
  the row for about 1.5 seconds marks it read automatically (the dwell
  timer); clicking the circle itself, or `Space`/`Enter` on it, toggles
  it by hand independently of that timer.
- **Time**.
- **Message** — the wide, variable column, colored by the same
  success/error/warning language the toast uses. Truncated in the
  middle (`…`) rather than wrapped, so one row always stays one line;
  `Enter` or a click opens the full, untruncated text in a small modal
  regardless of any Select checkbox.
- **✕** — deletes just that one row. `x`/`Delete` does the same for
  whichever row is currently focused, from anywhere in it. No
  confirmation dialog: a notification is session state, not a file or
  system one.

Three bulk actions at the bottom, each acting on the checked Select
rows, or — nothing checked — just the current row: `a` selects/deselects
everything, `r` toggles read/unread, `d` deletes. Newest first.

**Persisted across restarts.** The message history survives quitting
and reopening breakthrough — saved as a plain, human-readable JSON file
under the XDG State directory (`$XDG_STATE_HOME/breakthrough/` or
`~/.local/state/breakthrough/`), updated after every real change. The
999-entry cap keeps that file small regardless of how long a session
runs; a missing or unreadable file just starts empty rather than
failing.

## Sed Replace

`S`, or the context menu's "sed". Runs a real `sed(1)`
substitution against the selected file(s) — contents, not names.

Fill in Find and Replace with, and set any of the four toggles (Regex,
Extended regex `-E`, Case-insensitive, Replace all matches per line), or
ignore all of that and write a sed script yourself in the advanced
field — address ranges, multiple commands, backreferences, anything real
sed does.

Preview first, always: a Name/Line/Excerpt table with one row per
changed line, files that were skipped listed with why (a directory,
unreadable, or binary). Only Apply writes, behind a confirmation, and it
can keep a `.bak` of each original.

breakthrough never uses sed's own `-i`: GNU and BSD/macOS sed take
incompatible arguments for it, so this runs sed as a plain filter and
writes the result back itself, atomically.

## Search

`f`. Two modes:

- **By name** — glob, plain keyword, or regex, via `find`, or `locate`
  where its index is available.
- **By content** — via `grep`. "Include compressed files" also searches
  gzip, bzip2 and xz files and the members of zip and tar archives.

Scope it to any directory. Results stream in live and you can jump
straight to any hit. A search stops after 50,000 hits and says so. A
content match opens in your editor at the matched line.

The results view is a real browsing context, not a dead end: its header
carries a full clickable breadcrumb starting at the search scope, so you
can keep navigating from there without backing out first.

## Look and Tail -f

`l`, `Enter` on a file, a double-click, or the context menu.
Read-only, full-screen.

- **Text, source, configs, diffs, logs** get syntax coloring for around
  200 languages, with no external dependency. Files larger than 8 MiB
  show their first 8 MiB rather than loading entirely.
- **Images** (PNG, JPEG, GIF, BMP, TIFF, WebP) render in the terminal,
  decoded and scaled in pure Go. Anything past 50 megapixels is refused
  with a note saying so, rather than spending seconds and hundreds of
  megabytes decoding a picture the terminal shows a few hundred
  characters of — the size is read from the header, so the refusal is
  free.
- **PDFs** open page by page: as real rendered images where
  [poppler-utils](https://poppler.freedesktop.org/)' `pdftoppm` is
  installed, as extracted text otherwise. `PageUp`/`PageDown` turn
  pages; `g` and `t` switch a single page between rendered and text
  view, which matters because a text-heavy page downsamples into mush
  as an image at terminal resolution.
- **Formats with no decoder** (HEIC, AVIF, RAW…) still open the
  overlay, with a suggested external tool and the install command for
  your actual package manager.
- **Video** (MP4, MKV, WebM, AVI, MOV, and the other common container
  formats) hands the real terminal to [mpv](https://mpv.io/) instead of
  opening the overlay, for full-screen playback — `--vo=gpu,tct`, so it
  uses a real window locally but falls back to mpv's own true-color
  terminal renderer where there's no display at all (SSH, tmux,
  screen). `q` or `Ctrl+C` quits back into breakthrough, same as
  Tail -f below. Needs mpv installed; without it, Look reports that
  directly rather than opening an empty overlay.
- **CSV/TSV** (`.csv`, `.tsv`, `.tab`) renders as a plain, fixed-width-
  aligned table instead of its own raw delimited text — each column
  padded to its own widest cell, the same shape the POSIX `column -t`
  command already produces. Falls back to ordinary syntax-highlighted
  text if a file merely named that way isn't actually parseable as
  delimited data.

Set `pager = external` to hand text files to `bat`/`batcat`, `$PAGER`,
or `less`/`more` in your real terminal instead.

"Tail -f", beside Look in the context menu, follows a growing log
through the real `tail -f`.

## The Details sidebar

`I`, or the `<` button at the far end of the path bar, right after the
tab strip. A live, read-only panel on the right that follows the
cursor.

### Per-file view

It shows the full stat block (type, permissions, owner, group, size,
timestamps, path), and on demand:

- `h` — SHA-256, SHA-1, MD5, SHA-512 and BLAKE2b-512.
- `k` — a directory's total size via `du -hs`. On a symlink or
  mount point it resolves the whole link chain first and reports the
  target's real size, naming what it actually measured.
- `M` — the file's own metadata: EXIF for images, plus PDF, Office
  (`docx`/`xlsx`/`pptx` and the old `doc`/`xls`/`ppt`), EPUB, and video
  files. Video needs `ffprobe`, part of ffmpeg. Local files only.

Each of `h`/`k`/`M` opens the sidebar first if it isn't already showing,
so "select something, press the key" works straight from plain
browsing. All three, along with `l` (Look) and `I` itself, also keep
working while Properties is open on the same file, rather than needing
it closed first — pressing `h` there fills in Properties' own hash
section instead of Details', so it never fills in a window you can't
see.

### Git status

Selecting a real directory that's part of a git repository (any
directory inside one, not just its own root — git itself resolves
that the same way `git status` typed there directly would) adds its
own section right below the stat block: the same `git:(branch)
⇡ahead ⇣behind +staged !unstaged ?untracked =conflicts` line and
green/orange/red coloring the [status bar's own git
segment](#status-bar) shows, just for whichever directory is currently
selected rather than the one the panel itself is showing. Nothing
shown for a plain file — this is directory-only — or outside a git
repository, or with the `show_git_status` setting off.

Fetched a moment after the cursor actually stops on a directory (the
same short debounce the image/PDF preview above uses), and cancelled
outright the instant the cursor moves on, so holding an arrow key down
through a long list of directories never queues up one `git status`
invocation per row.

### System Info (selecting "/" itself)

The real filesystem root shows a selectable "/" row of its own, in
place of the usual `..` (there's no parent to go "up" to there).
Selecting that row and opening Details replaces the whole per-file
view above with an overview of the machine itself instead. Every
other entry under "/" (`etc`, `home`, `usr`, ...) still gets its own
ordinary per-file Details exactly like anywhere else — System Info is
only ever for the "/" row itself, never for merely being somewhere
under it. The title bar switches to "System Info" to match, and
switches back to "Details" the instant the selection moves off that
row.

| Field | Source | Color |
|---|---|---|
| Host, OS, Architecture, CPU | `os.Hostname`, `/etc/os-release`, `uname -m`, `/proc/cpuinfo` + core count | Amber |
| Kernel | `uname -r` | Gold — the same color it has in the status bar |
| Uptime | `/proc/uptime` | Teal — same as the status bar |
| Load | `/proc/loadavg`, each number scaled against this machine's own core count | Slate blue label, numbers green/orange/red |
| Memory, Swap | `/proc/meminfo` (`MemTotal`/`MemAvailable`, `SwapTotal`/`SwapFree`) | Rose / terracotta, percentage green/orange/red |
| Disk, Inodes | the root filesystem's own usage (same source as the status bar) | Blue / violet — same as the status bar |
| Open files | `/proc/sys/fs/file-nr` (allocated vs. `fs.file-max`) | Cyan, percentage green/orange/red |
| Mounted filesystems, Processes, Network interfaces, Logged-in sessions | `/proc/mounts`, `/proc` PIDs, `/proc/net/dev`, `who` | Muted blue-grey (plain counts, no threshold) |

Every percentage here — memory, swap, disk, inodes, open files, and
each of the three load numbers — follows the exact same scale the
status bar uses: green under 80%, orange from 80%, red from 90%. Load
average has no percentage of its own to work with, so it's scaled
against `runtime.NumCPU()` instead — a load of 2 is idle on a 16-core
machine and badly overloaded on a 2-core one.

Deliberately nothing that needs a package installed beyond what this
app already assumes elsewhere (`uname`, `who`) — which is exactly why
there's no CPU temperature: unlike everything above, it has no such
universal built-in source (that needs `lm-sensors` or a vendor tool,
neither ever assumed present). A field whose source doesn't exist on
this platform (anything without `/proc`, or without a given command)
is quietly left out of its own line, same as the status bar's own
kernel/uptime/load segments. Refreshes once a second, the same ticker
the status bar's own clock uses.

Images, PDFs, and videos get an inline preview with its own click zone
for fullscreen — a video's own preview is a still frame, grabbed via
mpv 10% into its own duration (the same convention most desktop file
managers' own video thumbnailers use, to skip past a typically
black/blank opening). Previews load in the background and only once
the cursor has rested briefly, so holding an arrow key through a
directory costs nothing: each row passed over cancels the one before
it, and for a PDF or video that cancellation kills the `pdftoppm`/`mpv`
subprocess rather than leaving it running. Only the stat block is read
synchronously — one syscall, and
it is what the sidebar shows first anyway. `Tab` moves keyboard focus into the sidebar so its own
scrolling works; `Tab` again comes back. The `>` button in its corner
closes it.

## AI Consigliere

A chat sidebar talking to a real AI provider (Anthropic, OpenAI,
DeepSeek, Gemini, an Ollama server anywhere reachable on the network —
not only this same machine — with no API key needed at all, or a
Custom OpenAI-compatible endpoint for anything else, e.g. a
self-hosted gateway or a hosted aggregator) about whatever's currently
on screen — reachable with `gC` from
the file panel and every full-screen catalog screen: Log Holepunch,
Git Breach, Firewall, Mounts, Sessions, SSH Keys, Action Log,
Undertow, Toolbox, Compare Faultline, a remote connection, anywhere
`gC` is pressed. Not reachable from the Viewer/Look screen (`g`/`G`
already mean goto-top/goto-bottom there), terminal tabs (keystrokes go
to the shell underneath), or one-shot dialogs. Docked flush against
the right edge, a third of the screen's
own width and half that many characters tall (roughly square, since a
terminal's own character cells are about twice as tall as wide),
vertically centered on the whole screen — non-modal, so it stays open
and reachable while navigating the rest of the app underneath it, the
same way the Details sidebar (`I`) does.

`gC` again (once the sidebar's own input has focus), the title bar's
own "✕", or Escape all close it — each asks for confirmation first if
there's already a real conversation in it, since closing starts a
completely fresh session next time; with nothing asked yet, closing
is immediate.

### What it sees

Along with the question itself, every request includes:

- A description of whatever's currently on screen — the file panel's
  own directory and marked files, Log Holepunch's own directory/time
  range/filters plus a fixed list of every field and key that screen
  offers, Git Breach's own repository root, branch, ahead/behind
  count, staged/unstaged/untracked/conflict counts, and a handful of
  recent commit subjects, Firewall's own current backend and rule
  count, Mounts/Sessions/SSH Keys' own entry lists, Action Log's own
  entry count and category breakdown, Undertow's own operation count
  and type breakdown, Toolbox's own full catalog of commands and help
  text, or Compare Faultline's own two roots, stats, and differing
  entries' relative paths. Never a log line's own text, a diff's own
  content, a full firewall ruleset, an Action Log entry's own message,
  an Undertow operation's own source/target path, or a file's own
  content — only metadata already visible in each screen's own
  headers (see "Machiavelli Mode" below for the deliberate exceptions
  to that).
- Whatever sections of breakthrough's own documentation (the built-in
  help plus this guide) best match the question, found by a local,
  lexical search — no embeddings, no index built from a network call.
  A question in a language other than English falls back to asking
  the same provider for a translation first, only if the direct search
  found nothing at all.
- The system prompt (see below).

### Options → AI Consigliere

| Setting | What it does |
|---|---|
| Provider | `anthropic`, `openai`, `deepseek`, `gemini`, `ollama` (no API key needed — the server doesn't have to be this same machine, see "Ollama base URL" below), or `custom` (any other OpenAI-compatible endpoint, see "Custom base URL" below) |
| Model | Overrides the selected provider's own default — stored per provider, so switching Provider never shows another provider's own override. The dropdown is filled from that provider's own live model list, fetched once a real API key is configured. Enter/Space cycles through it like a carousel — wrapping around, never stopping on "(enter manually...)" along the way; press `m` instead to open that free-text field directly and type an ID that was never fetched or stored before. For Ollama specifically, a server whose own GET /v1/models 404s (some Ollama-compatible servers never implement it, only their native API) falls back to GET /api/tags automatically |
| Effort | Overrides the model's own default reasoning effort — also stored per provider. Anthropic/DeepSeek offer whichever levels that specific model actually supports (in descending order: max, xhigh, high, medium, low), OpenAI's own fixed set otherwise (its API never reports this per model); the same `m`-key free-text entry as Model above |
| API key file (plain text) | An optional path to a plain-text file holding the selected provider's own key — stored per provider (OpenAI and Custom, or any two providers, never read the same file), not as one shared field. Tab completes a path while typing, a non-empty value must resolve to a real file, and this row warns (without blocking) if the file's own permissions are looser than 0600. Hidden while Provider is `ollama`, which needs no key at all |
| Ollama base URL | Overrides Ollama's own built-in default server address (`http://localhost:11434/v1`) — only shown while Provider above is `ollama`. For an Ollama server running on a different machine, not the one breakthrough itself is on (e.g. `http://192.168.1.50:11434/v1` — keep the trailing `/v1`). `""` (the default) means use the built-in default |
| Custom base URL | The address of an OpenAI-compatible endpoint this app has no built-in default for at all (a self-hosted gateway, a hosted aggregator such as `https://api.publicai.co/v1`, ...) — only shown while Provider above is `custom`. `""` (the default) means no server is configured yet |
| API key (encrypted) | Stores the key encrypted under a passphrase you choose, asked for once per run and kept in memory only — never written to disk. Hidden while Provider is `ollama`, which needs no key at all |
| Context size | How much actual content Machiavelli Mode forwards for the selected provider — stored per provider, see below |
| Machiavelli Mode | See below |

Resolution order for the key actually used: a well-known environment
variable (`ANTHROPIC_API_KEY`/`OPENAI_API_KEY`/`DEEPSEEK_API_KEY`/
`GEMINI_API_KEY`/`BREAKTHROUGH_CUSTOM_API_KEY`, matching the provider
above) first, then the plain-text file, then the encrypted tier. If
the encrypted tier is what ends up supplying the key and it's still
locked this run, opening the sidebar forces a passphrase prompt right
there before any question can be typed, rather than only discovering
the lock after a question already failed. Ollama needs none of this
at all — it talks to its own server (`http://localhost:11434` by
default, or wherever "Ollama base URL" above points it instead)
rather than a real API, so none of the three tiers above ever apply to
it, and the API key rows above are hidden entirely while it's
selected. "Custom" does need a real key, the same three-tier way every
other provider but Ollama does — there's no way to know in advance
whether a given OpenAI-compatible endpoint requires one. This also
means listing available models is a real, authenticated call to the
provider — a stored-but-locked encrypted key blocks the live model
list the exact same way it would block Reply itself; Machiavelli Mode
has nothing to do with this at all, since it only controls what
*context* is forwarded alongside a key that's already resolved.

Model/Effort's own "" (default) choice shows one of three things
instead of a model name, depending on why: "(enter passphrase to
see)" when a key is stored but the encrypted tier is still locked;
"(no API key configured)" when nothing at all is configured yet for
this provider; "(not available)" for any other reason the live list
isn't available (still fetching, the fetch failed outright, or the
provider — currently only "custom" — has no built-in default model of
its own to report in the first place).

Two buttons, also under this category: "Edit system prompt" opens
`~/.config/breakthrough/consigliere-system-prompt.txt` (created with a
sensible default the first time) in your own `$EDITOR`; "Reset system
prompt" overwrites it back to that default, after confirming.

### Machiavelli Mode

Off by default. Log Holepunch's, Git Breach's, Firewall's, Action
Log's, and Undertow's own context (see above) normally never includes
an actual log line's or diff's own text, the ruleset itself, an
entry's own message, or an operation's own source/target — only
filter/commit metadata, a rule count, or a type/category breakdown.
Turning this on lets Log Holepunch forward the lines currently
matching the Filter/Time/Level fields, verbatim, in the same order the
Time column is currently sorted — the table's own newest-first/
oldest-first arrow decides which end of a long, filtered result the
forwarded lines actually come from, so asking about "these lines"
means the ones actually at the top of the table, not always the
oldest ones regardless (the same on Log Holepunch's own Detail page,
forwarding that one full entry instead);
Git Breach forward whatever diff is currently shown in Main; Firewall
forward its full ruleset; Action Log forward the entries currently
matching its own Keyword/Time fields; and Undertow forward every
operation's own source/target path. Real log lines, diffs, firewall
rules, action log messages, and transfer paths can carry credentials,
IP addresses, internal network layout, real filesystem paths, or
other data that would otherwise never leave this machine. Log
Holepunch's own Statistics page is the one exception: its counts by
level and by source are a pure aggregate, never a line's own content,
so they are always included, the same as a rule count or a category
breakdown. Client IP addresses, which is what the source is in a web
server's access log, are still left out unless Machiavelli Mode is on.

How much of that gets forwarded per question is "Context size" above
— one of five named tiers, chosen per provider (a small local model
behind Ollama most likely needs a smaller tier than Claude ever
would):

| Tier | Log lines / firewall rules / Action Log entries / Undertow operations | Git Breach diff lines |
|---|---|---|
| Tiny | 3 | 3 |
| Small | 10 | 20 |
| Medium | 25 | 75 |
| Large | 40 | 160 |
| Max (the default) | 50 | 250 |

Whenever the real count exceeds the active tier's own cap, a trailing
line says exactly how many further lines/rules/entries/operations were
left out — the cut is never silent. Terminal's own forwarding (the
shell's current visible screen content) and Toolbox's own catalog are
unaffected by this setting: Terminal has no cap of its own at all,
only the terminal's own visible width/height already bounds it, and
Toolbox is never gated behind Machiavelli Mode in the first place
(it's a fixed, built-in list of tool names and descriptions, never a
live read of this host's own state). This is a line/entry *count*, not
a byte or token count — a handful of unusually long lines can still
exceed a small model's own context window even at Tiny.

Turning Machiavelli Mode on requires scrolling a full warning to its
own end before the confirming choice does anything — a question short
enough to reflexively dismiss isn't the point here. Turning it back
off is immediate, no ceremony; while it's on, the sidebar's own title
bar stays in a warning color as a standing reminder.

## Remote connections (SFTP)

The `@` key, the `@` button right before the path itself (see [The path
bar](#the-path-bar)), or the `g` chord's own `gc` — all three open a
dropdown for browsing a directory tree on another machine over SFTP,
exactly the way SSH itself already reaches it. Muted while a panel is
local; once
connected it pulses gently toward a lighter green and back, never
dipping darker than its resting color — a settled, alive connection,
not a "still trying to reach it" search light.

The dropdown itself is a table, styled like the tab switcher: each row
is its own set of clickable cells rather than markup-colored text
glued into one string. It lists, in order: recent history, then [cloud
mounts](#cloud-mounts), then **+ New**. History comes most recently used
first, colored by state: bright green for the connection currently
active in this panel, a matte, dimmer green for one that has connected
successfully before but isn't active right now, red for one that used to
connect and just failed, plain for one that was saved but never dialed.
A connection whose very first attempt fails isn't added to history at
all.
Selecting a history entry (anywhere but its own trailing cells)
reopens the Connect dialog prefilled from it and immediately retries —
nothing about *how* it authenticated is ever remembered (see
Authentication below), so a connection that needs a typed password
will stop there with the dialog open, ready for it. Every history row
ends with a small "✕" cell — click it (or press `x` or Delete while
that row is highlighted) to drop just that one entry out of history,
without ever connecting to it. The one row that's this panel's own
active connection additionally carries a leading "⏏" cell — click it
(or press `e` while that row is highlighted) to disconnect; there's no
separate "Disconnect" row anymore. Every *other* history row carries a
"✎" there instead — click it (or press `e`) to open the Connect dialog
prefilled from that entry without immediately retrying it, so a saved
Host/Port/User can be fixed first (a typo, a port that's since
changed) rather than only ever being retyped as a brand-new connection
or fired off exactly as saved.

**+ New** first asks which kind: "SFTP connection" or "Cloud mount" (see
[Cloud mounts](#cloud-mounts)). An SFTP connection opens a small form:
Host, Port (blank means 22), User (blank means this machine's own local
username, the same assumption a bare `ssh host` already makes), Password
— tried only as a last resort, see below — and an optional Identifier
and Tags, for telling saved connections apart. **OK** only saves the
entry, **Connect** dials it, in the background with a "Connecting…"
progress line in place of the buttons. `Enter` moves on to the next
field; in Tags, the last one, it does the same as OK.

### Authentication

Tried in this order, the same as a real `ssh` client:

1. A running `ssh-agent` (`$SSH_AUTH_SOCK`), if any keys are loaded.
2. The conventional default identity files, in this order:
   `~/.ssh/id_ed25519`, `id_ecdsa`, `id_rsa` — whichever exist and are
   unencrypted. An *encrypted* default key without a running agent
   holding it isn't usable here yet — this first release doesn't ask
   for a key's own passphrase inline, only for the account's password
   itself (the next step).
3. The Connect form's own Password field, if anything was typed into
   it.

### Host keys

Checked against the real `~/.ssh/known_hosts` — the exact same file
and format `ssh`/`scp`/`sftp` themselves already read and write, so a
host trusted from a terminal session is trusted here too, and vice
versa. A host whose key isn't in there yet raises its own prompt —
"Unknown host key for `host` (`type` `fingerprint`) — trust it and
connect?" — the same trust-on-first-use question a real `ssh` client
asks interactively; accepting appends it to `known_hosts` so it's only
ever asked once per host. A host whose key has *changed* since it was
last trusted is always rejected outright instead — that's exactly the
shape a machine-in-the-middle attack produces, so there's no prompt
offering to silently trust it. The Connect dialog's own status line
shows both fingerprints (the one `known_hosts` already has, and the one
the server just presented) and relabels its Connect button to "Connect
anyway": clicking it retries the same attempt once, skipping host key
verification entirely for that one attempt only — nothing is ever
written to `known_hosts` this way, so the same warning reappears on
every later attempt until `known_hosts` is fixed by hand (or the key
changes back). Meant for a host whose key changed for a known, benign
reason (a reinstalled server, a host that's rebuilt on a schedule), not
as a routine way to wave the warning away.

### What works so far, and what doesn't yet

Once connected, the panel browses the remote filesystem exactly like a
local one: same columns, same sorting, the Home button (`~`) goes to
the remote account's own home directory instead of this machine's.

Look (`l`), Edit (`e`), and [Open with…](#open-with) all stage the file
into a real local temp copy first (there's no other way to hand it to
the built-in viewer, an external pager, `$VISUAL`/`$EDITOR`, or a typed
"Open with…" command — none of them have any notion of a remote
connection) and remove that copy again once they're done with it. Edit
and Open with… specifically only upload it back if it actually
changed, compared by its own mtime and size, not a second full read —
opening a file, looking at it, and closing the program without
touching anything never writes back to the remote copy at all. A PDF's
own staged copy sticks around for as long as Look stays open, since
page turns keep reading from it on demand; everything else is removed
the moment its content is rendered.

Rename (`r`), permanent delete (`d`/`D` — see below), chmod (the `p`
chord's own `pm`, including its recursive dirs/files options), and
Copy/Cut/Paste all work against a remote target the same way they do
locally. `d` ("Move to Trash") redirects straight to the same
permanent-delete confirmation `D` already uses instead: a remote
session has no trash of its own to move into — the confirmation itself
says so ("A remote connection has no trash to move … into — permanently
delete instead?"), since `d` means something reversible everywhere
else in this app and silently switching that to a permanent delete
would otherwise be an easy trap. `D` skips that explanation: it
already means "permanently delete" on its own. Paste dispatches by
which side (or both) is remote: uploading, downloading, or copying/
moving between two remote directories all work, including across two
different connections at once, through the exact same [conflict
dialog](#copy-cut-and-paste) a purely local Paste already has —
Overwrite, Merge, Skip, every "all"/"if newer"/"if not empty" variant
included — rather than an older, simpler engine that just refused
outright the moment a destination already existed. A symlink anywhere
in a copied tree is still skipped outright rather than followed or
recreated on the other end ("following symlinks" isn't offered as a
Paste option here; a "N symlink(s) skipped" summary reports it plainly
once the Paste finishes, rather than passing by silently). The live
progress bar's current-file half is real: it reads that file's own
actual size before copying it, the same as a purely local Paste, so a
single large file's progress still moves visibly instead of sitting
frozen at 0 for its entire transfer. The job-wide byte total (and the
ETA it drives) stays item-count only, though, since sizing a whole
remote tree up front costs a full recursive listing this first version
doesn't spend — that one omits the byte count it can't cheaply know
rather than pretending to have it. Permissions/ownership/modification
time are not preserved on a
remote-involving Paste the way a purely local one always preserves
them, and a move between two ends of the exact same live connection
still copies the file across the connection and then deletes the
original, rather than a single, wire-free server-side rename.

Details (`i`/`I`), the status bar's own Disk/Inodes segment, and
System Info at the remote's own "/" all describe *that* machine now,
not this one — Details through the same Stat call every other
per-file view already needs, Disk/Inodes through the
`statvfs@openssh.com` SFTP extension every real OpenSSH server
supports, and System Info by reading straight from the remote's own
`/proc`/`/etc/os-release` over the same connection (no separate
command-execution channel needed for any of that) — except logged-in
sessions, which does need one and is simply left off remotely, the
same "one less line" treatment a source this project can't reach at
all already gets elsewhere.

Opening a zip/tar/... that itself lives on a remote connection
downloads it into a local temp copy first — there's no way around
that: a zip's own central directory sits at the end of the file
regardless of where it lives, so browsing one means having the whole
thing local either way. Below **Confirm before downloading archives
over** (Options → Remote connections, a size typed as e.g. "10MB",
"500KB", or "1GB" — 10MB by default), that download just happens on
its own, the same proactively-transparent way every other remote
operation here already works; at or above it, a confirmation names the
real size first, so a large archive over a slow link can't turn one
Enter keypress into an unexpected, unwarned multi-minute wait.
Everything about browsing it afterward — navigating in and out,
Copy'ing a member to a real destination — works the same as a local
archive, member-marked-inside-a-remote-archive case included: the
local temp copy already downloaded to browse it is right there, so
Copy'ing a marked member back out just extracts from that same copy,
exactly like a local archive would. Pasting into a real local
directory extracts straight there; pasting into another remote
directory (same connection or a different one) extracts into a
throwaway local temp directory first and uploads the result, the same
way an ordinary local-source Paste to a remote destination already
does. Cut is refused either way, same as for a local archive member —
there's no writing back into a read-only archive to make the "move"
half of it real.

Everything else that changes files does not yet: chown, Compare, Batch
rename, Sed Replace, and Properties as a whole (its own Save button
combines Name/Permissions with Owner/Group and Modified/hash into one
action, and only some of those are remote-aware yet) all refuse
outright with a clear message — chown specifically because there's no
remote user/group database to resolve a typed name against, the rest
because they'd need a real remote command-execution channel this
project doesn't have. Disconnecting (the active row's own "⏏" in the
dropdown, or `e` while it's highlighted) closes the session and
returns the panel to browsing this machine's own home directory.

### Cloud mounts

A cloud mount makes cloud storage appear as an ordinary local directory.
breakthrough uses the real [`rclone`](https://rclone.org/) for this,
which has to be installed, along with FUSE; without rclone the dialog
refuses to open. Whether something is mounted is read with `findmnt`,
which is part of Linux; without it, as on macOS and the BSDs, mounting
and unmounting from the dropdown ends in an error.

**Adding one.** Choose **+ New** in the connection dropdown, then "Cloud
mount":

| Field | Meaning |
|---|---|
| Remote | Which storage to mount, from the remotes already set up in rclone and not used by another entry here. "+ Create new remote cloud location" sets up a new one |
| Target | The local directory to mount it on. It is created if needed; an existing one has to be empty |
| Identifier, Tags | Optional, the same as for an SFTP connection |

**OK** saves the entry without mounting it, **Mount** saves and mounts
it. **Delete** removes the selected remote and its credentials from
rclone, after asking.

A new remote can be S3 (including Aliyun OSS, MinIO, Wasabi, and other
compatible services), WebDAV (Nextcloud, MagentaCloud, ownCloud), FTP, or
Azure Blob Storage. The credentials go into rclone's own config, never
into breakthrough's. OneDrive, Dropbox, and Google Drive need a login in
the browser: set those up with `rclone config` in a terminal first, and
they then show up under Remote.

**Using one.** Cloud mounts are listed in the connection dropdown below
the SFTP history, green while mounted:

- Selecting a row mounts it, or unmounts it if it is mounted. It does not
  open the directory; browse to the target like to any other directory.
- `✎` edits an entry that isn't mounted. On a mounted one, `⏏` in the same
  place unmounts it.
- `✕` removes the entry **and deletes the remote, with its credentials,
  from rclone's config**, after asking. It is refused while mounted. The
  files in the cloud are not touched.

A mount stays active after breakthrough exits, until you unmount it or
restart the machine. Everything in it is the real thing: deleting a file
there deletes it in the cloud. So unmount before clearing out the
directory it is mounted on.

By default each mount gets a directory of its own under
`~/.local/share/breakthrough/mounts/<user>/`. Options → Remote
connections → "Cloud mount base directory" (`cloud_mount_base_dir`)
changes that for new ones.

## Properties

`i`, or the context menu. Editable: name, permission bits
(click a bit, press `r`/`w`/`x`, or type the octal value directly),
owner and group through a scrollable picker of every local user and
group, and the modified date and time.

`Tab` moves between fields, `Enter` or `Space` activates the focused
one, `Escape` cancels.

The title bar is draggable with the mouse, the same as a Toolbox tool
window — it still opens anchored to the row it's about, only moving
once you actually drag it. Its own close glyph (`✕`), in the top-right
corner, closes it exactly like Cancel does.

## Copy, Cut and Paste

`c`/`x` copy or cut the current selection — the whole selection, not
just the file under the cursor — onto an internal clipboard; `v` pastes
it into whatever directory the panel is showing. The context menu
offers all three too, with Paste only appearing once the clipboard
actually has something in it.

Pasting into the very directory a file is already in, or a directory
into one of its own subdirectories, is refused outright rather than
started at all — the first would destroy the only copy of the file
there ever was, the second would recurse into itself without any
bound.

Paste runs in the background rather than one file at a time in a
blocking loop. A file that copies or moves cleanly just lands at its
destination with no interruption. One that already exists there opens
a small dialog instead, without stopping anything else in the same
Paste:

| Option | Effect |
| --- | --- |
| Overwrite | Replace this one entry; the next conflict (if any) gets its own dialog |
| Overwrite all | Same, and apply it to every conflict the rest of this Paste runs into |
| Merge into existing folder | For a directory conflict specifically: copy the source's own files over it, keeping whatever's already there that the source doesn't have; the next conflict gets its own dialog |
| Merge all into existing folders | Same, for every conflict the rest of this Paste runs into |
| Skip | Leave the existing entry untouched; the next conflict gets its own dialog |
| Skip all | Same, for every conflict the rest of this Paste runs into |
| Overwrite all if source is newer | Overwrite only where the copied file's modified time is newer than the existing one; skip the rest — applies to every remaining conflict |
| Overwrite all if source is not empty | Overwrite only where the copied file actually has content, so a zero-byte source never replaces something real; skip the rest — applies to every remaining conflict |

For a plain file conflict, Overwrite and Merge behave identically —
there's nothing to merge, only a whole file's content to replace
either way. The distinction is real for a directory: **Overwrite makes
the destination identical to the source**, removing anything already
there that the source doesn't have, while **Merge keeps it**. Replacing
a compromised directory from a known-clean copy (a WordPress install's
own core files, say) needs Overwrite specifically — a merge would
leave anything an attacker planted there, that the clean source never
had to begin with, completely untouched.

The two conditional options look inside folders: where both sides have a
folder of the same name, the rule is applied to each file in it, and
files that only exist at the destination are kept.

An overwritten file or directory on this machine is only given up once
its replacement is complete. If the copy or move fails or is cancelled,
the old one is still there; until then, the disk has to hold both. A file
overwritten on or from a remote machine is likewise transferred under a
temporary name first. The result is a new file: it keeps the old one's
permissions, but may belong to a different owner, and it needs write
access to the directory it is in.

Replacing a directory with something from inside it is refused —
pasting `project/project` one level up over `project`, say — since that
would delete the source along with it.

Named pipes are recreated at the destination. Sockets and devices can't
be copied and are reported as failures.

This whole dialog can be skipped for directory-vs-directory conflicts
specifically — see [Auto-merge directories](#auto-merge-directories)
below.

`Up`/`Down` move between the options, `Enter`/`Space` applies the
highlighted one, `Escape` is the same as the preselected "Skip" — a
stray keypress can never overwrite anything by accident. Clicking
anywhere outside the dialog does nothing at all, on purpose — unlike
every other dialog in breakthrough, this one can't be dismissed by an
outside click: one of its own options, or `Escape`, is the only way
past it, so a conflict can never be left half-answered by an accidental
click elsewhere.

Everything that doesn't conflict keeps copying or moving in the
background while this dialog is open. Paste doesn't scan the whole
selection for conflicts before starting either — it checks each item
in order and starts copying/moving it immediately if nothing's in the
way, so most of a large selection is often already done, or well under
way, before you've even answered the first conflict. If Paste runs into
a second conflict before the first is answered, it doesn't stack a
second dialog on top — it queues behind the one already showing,
reflected right in that dialog's own message as "(N more waiting)" the
moment it's found (which, since checking whether something's in the
way is quick, usually means well before you've answered the one
currently shown), and gets its own dialog (or resolves automatically,
if an "all" option was already chosen) once the current one is
answered.

Starting a further Paste while one is already running doesn't run it
alongside the first, and doesn't replace it either — it queues behind
it, shown as "(+N queued)" right in the status bar's own progress line,
and starts automatically, in the order each was asked for, the moment
the one ahead of it finishes.

`Ctrl+C` pauses a running Paste, whether or not its own conflict dialog
happens to be open at the time (it replaces that dialog if so), and
opens a pause dialog with three answers: **Continue** (the safe
default, also `Escape`) picks the walk back up exactly where it left
off, re-showing the conflict dialog first if one was pending;
**Cancel current job, keep queue** stops just this Paste and lets
whatever's already queued behind it start; **Cancel everything** stops
this Paste and drops the whole queue behind it too. Whatever item was
already mid-transfer when `Ctrl+C` landed finishes normally for a Copy
either way — interrupted only if you actually choose one of the two
Cancel answers, and only then; for a Cut, choosing to cancel stops that
item immediately instead, its own source left completely untouched,
rather than letting it finish. A *different* dialog (Properties, say)
happening to be open while a Paste merely continues in the background
is unaffected — `Ctrl+C` there closes that dialog as it always has,
since it's what you're actually looking at.

The `mV` chord reaches the exact same pause dialog, but only while a
Paste is actually running — it does nothing at all otherwise, unlike
`Ctrl+C`'s own broader fallback (see the [Keyboard
Reference](#keyboard-reference)'s "m" family). The status bar's own
Paste progress segment also has a clickable "✕" for a quicker, narrower
answer instead: a plain yes/no "stop the current job?", always just the
current one, no pause step and the queue left running either way.

A backgrounded Rsync or Compress/Extract (see [Rsync](#rsync)/
[Compress](#compress)) is cancelled separately from Paste: `Ctrl+C`
with no Paste running, and at least one of the two active, asks to
cancel both together, dropping both their own queues too — always
all-or-nothing. `mR`/`mC` reach past that, each asking specifically
about Rsync or Compress/Extract on its own, with the same "current job
only" vs. "current job plus its own queue" choice; the status bar's
own "✕" on either progress segment skips straight to "current job
only", asked first.

Any real failure along the way — a permission error, a full disk, and
so on, never a conflict, which always has a decision — is collected
rather than stopping the whole Paste at the first one, and reported
together once every item has a final outcome.

Every open tab showing the destination reloads automatically as items
actually land — not just once the whole Paste is fully done — in every
tab it's open in, not just wherever Paste was pressed, and not gated on
answering a conflict dialog that's still sitting open: whatever doesn't
conflict keeps landing in the background regardless (see above), and
now shows up there too, live, while the dialog waits. No manual
`zr`/`⭯` needed to see what's already landed. Cut gets the same
treatment on the other side: every open tab showing one of the moved
items' own source directories reloads too, as items actually leave, so
a tab you cut something from never keeps listing a file that's already
gone — which, within the same filesystem, can happen almost the
instant Paste is pressed, moves being close to instant there. Copy
leaves its own source list alone, since nothing there was ever removed.

### What's on the clipboard right now

Two indicators, both live for as long as there's actually something to
Paste:

- **Every row the clipboard holds** gets a full-row background tint —
  not just its checkbox, the whole row — so it stays visible while
  scrolling past it or browsing elsewhere. Cut and Copy get their own
  distinct colors rather than two shades of the same one
  (`clipboard_cut_background`/`clipboard_copy_background` in the active
  color scheme): a slightly pinkish-tinted gray for Cut, a slightly
  bluish-tinted gray for Copy — Cut is the more consequential of the
  two operations, since the original disappears once Paste actually
  succeeds, so it's worth being able to tell the two apart at a glance
  rather than needing a brightness comparison. This tint stays visible
  even on whichever row the cursor happens to be on — a selection that
  includes the cursor's own row (the common case: checking several
  files, or a right-drag, naturally leaves the cursor on the last one)
  still reads as staged for Cut/Copy instead of looking deselected the
  moment focus moves elsewhere, say to a different tab. Exactly how
  depends on whether this panel currently has the keyboard's real
  focus: while it does, the ordinary focus highlight wins outright over
  the tint for that one row, so the cursor's own position among several
  tinted rows is never ambiguous; once focus moves away, that row shows
  its own tint again instead, but a dimmer variant of it — clearly
  still Cut- or Copy-colored, just distinguishable from every other
  tinted row in the same selection, which keep their full-brightness
  color regardless. That dimmer variant is computed automatically from
  a scheme's own `clipboard_cut_background`/`clipboard_copy_background`
  (no extra configuration needed for a custom scheme to get a sensible
  one), but a scheme can also set
  `clipboard_cut_background_inactive`/`clipboard_copy_background_inactive`
  explicitly to override it, for a tint the automatic computation
  doesn't suit. A directory that's also on the clipboard shows this
  tint across its whole row instead of its usual gold name highlight —
  the two would otherwise compete for the same
  characters, so the clipboard tint wins outright rather than the two
  blending. This applies across every open tab currently showing that
  row, not only the tab Copy/Cut was pressed in, since the clipboard
  itself is shared by the whole application, not scoped to one tab.
- **The status bar** names what's held — "Copy: 3 files, 1 dir ✕" or
  "Cut: 2 files ✕" (a zero count is dropped rather than shown as "0
  dirs") — at the left end of the line, ahead of the username. The verb itself
  (`Copy`/`Cut`) carries the exact same background tint the held row gets in the panel, so this segment
  doubles as a small legend explaining what that tint means. Disappears
  the moment the clipboard is empty again, the same "just show one less
  segment" shape as the disk-usage/uptime/load segments further along
  the same line.

**Clearing the clipboard.** Three ways, all equivalent: click the
trailing `✕` in the status bar; press `c`/`x` again on the exact same
selection already held (a toggle — pressing Copy or Cut again on
whatever's already on the clipboard clears it instead of re-setting
it); or the `m` chord's own `mc`, which clears regardless of whatever's
currently selected — for when the selection has since moved on from
what's actually held. Copy and Cut on the *same* selection don't
toggle against each other, though — Cut right after Copy (or the other
way around) overwrites the intent instead of clearing.

### Watching a Paste while it runs

The moment a Paste actually starts, that same status bar spot switches
from the clipboard indicator to its own live progress instead, for
example:

```
● Copying 2/5 ▅ ▀▀▀▀▀▄▄▄▄▄ ~14s left holiday-photo.jpg
```

- A spinner (cycling dots, the same one Properties' own hash
  computation already uses) — a "still working" cue even during a
  single very large file, where the rest of this line might otherwise
  sit still for a while.
- "Copying"/"Moving", naming which of the two this is.
- How many of the selection's own top-level items have a final outcome
  so far, out of the total — a directory only advances this once, when
  the whole thing finishes, not per file inside it.
- A single character showing what percentage of the *entire
  selection's own byte size* has copied so far, filling up from a thin
  sliver to a solid block — the same glyph style the chord countdown
  uses to drain, just running the other way. This (and the estimated
  time below) only appears once a one-time background scan of the
  whole selection has measured its total size — started the moment
  Paste is pressed, running alongside the copy itself rather than
  delaying it, so a very large selection still starts copying
  immediately even though this one character and the estimate after
  the bar take a moment longer to show up.
- A two-row progress bar packed into a single line of half-block
  characters: the *top* half of each character is the same item-count
  fraction the count above already shows; the *bottom* half is the
  file currently being written's own byte progress. Both halves fill
  left to right independently, so a bar can show (for example) its top
  half half-full while its bottom half is already nearly done with the
  one file currently in flight.
- An estimated remaining duration, once the background scan above has
  a total to measure against and at least some progress to extrapolate
  from — based on the average throughput since the Paste started, so
  it settles down after the first moment rather than jumping around.
- The real file currently being written — its bare name, not the full
  path, so a long one doesn't crowd out everything after it. Inside a
  large directory, this keeps changing file by file even while the
  count/top bar above sit still waiting for that one directory to
  finish.

Only one file actually copies or moves at a time, in whatever order
each one happens to start, regardless of how large the selection is —
so this line's own "current file" is always a single, unambiguous
answer, and a very large Paste never launches more than one real disk
operation at once.

A same-filesystem move is atomic regardless of size — `mv` on the same
disk doesn't copy bytes at all, it just relinks a name — so cutting and
pasting within one filesystem usually finishes before this ever has a
chance to show anything at all. That's correct, not a missed update:
there is no meaningful "progress" to report for an operation that's
already done by the time it started.

### Paste, following symlinks

Whether plain Paste (`v`) recreates a symlink as a symlink at the
destination, or instead replaces it with a real, independent copy of
whatever it points to, is a configured default — "Follow symlinks"
under Options, set separately for Copy and Move (`copy_follow_symlinks`/
`move_follow_symlinks`, both `false` by default). With the default off,
plain `v` recreates the link itself; the target is never touched. With
it on, plain `v` dereferences instead — any symlink among the pasted
items, including one nested somewhere inside a folder being pasted, is
replaced with a real copy of whatever it resolves to, following a
multi-hop chain of links if there is one.

`V` (Shift+Paste, or the context menu's "Paste, following symlinks")
flips that default for this one paste only, without changing the
setting itself: if the default is off, `V` dereferences for this paste;
if it's already on, `V` instead recreates the link as a link for this
one paste, the same as plain `v` would with the setting off.

This works the same way whether the clipboard is holding a Copy or a
Cut selection. For a Cut that ends up dereferencing, only the *original
link itself* is removed once its content has safely landed at the
destination — never whatever it pointed to, no matter how far away that
actually lives (a different directory, a different filesystem, a
network mount like NFS or EFS). A real (non-symlink) folder that merely
contains a symlink somewhere inside it is handled the same careful way:
only that nested symlink's own entry is ever removed, the target it
pointed to is left untouched.

Because dereferencing can turn a small, instant symlink into an
arbitrarily large copy — and, for a Cut, permanently removes the
original link — `V` only asks for confirmation first when it's actually
the thing turning dereferencing on for this paste (the configured
default was off). Declining leaves the clipboard and everything on disk
exactly as it was, ready for an ordinary Paste instead. Flipping
dereferencing back *off* for one paste (the default was already on)
needs no such confirmation — that's the safer of the two directions, no
different from an ordinary Paste that was never going to dereference
anything at all. Turning the setting itself on in Options, so that
plain `v` dereferences by default, is its own deliberate consent and is
never asked about again on every single paste after that.

One trade-off worth knowing: dereferencing always copies an item's full
content before removing its source (for a Cut), even for a large folder
that only contains a symlink somewhere deep inside it — there's
currently no fast path that moves the non-symlink parts of a selection
instantly and only dereferences the symlinks it actually finds along
the way. For the common case (dereferencing an actual symlink, or a
folder that mostly consists of one) this doesn't matter; it's only a
real cost for a huge, mostly-ordinary folder pasted this way by mistake.

### Preserve attributes

"Preserve attributes" under Options (`copy_preserve_attributes`/
`move_preserve_attributes`, both `true` by default, set separately for
Copy and Move) controls whether a paste carries the source's own
permissions, ownership, and modification time over to the destination.
Turning it off leaves the destination at whatever creating it just
produced instead — its own default permissions (narrowed by your
umask, the same as any newly created file) and its own real creation
time.

This has no effect on a same-filesystem Move: that's a single atomic
rename, the same inode throughout, so its attributes never change
regardless of the setting. It only matters once a Move falls back to a
real copy — across filesystems, or when merging into an existing
directory.

### Auto-merge directories

"Auto-merge directories" under Options (`copy_auto_merge_directories`/
`move_auto_merge_directories`, both `false` by default, set separately
for Copy and Move) skips the conflict dialog entirely for a
directory-vs-directory conflict and resolves it as a merge immediately,
every time — the same outcome "Merge into existing folder" gives by
hand (see the table above). A conflict between two files, or a file and
a directory, always still opens the dialog regardless of this setting,
since merging has no meaning for either of those shapes.

### Stable symlinks

"Stable symlinks" under Options (`copy_stable_symlinks`/
`move_stable_symlinks`, both `false` by default, set separately for
Copy and Move, matching Midnight Commander's own default for the
equivalent option) rewrites a copied symlink's target to point at its
new location, if that target lives somewhere inside the very tree being
copied — rather than keeping the original target string verbatim, the
default behavior.

Without it, a symlink pointing elsewhere in the tree being copied can
end up broken once the original source is later moved, renamed, or
removed: an *absolute* target still points back at the original
source's own path, which may no longer exist or no longer be what it
was; a *relative* target that climbs out of the copied root and back in
by its old name resolves nowhere at all once that root has a different
name or lives in a different place. A plain relative target that never
climbs out of the tree being copied (the common case — e.g. a link
sitting next to its target, or one directory below it via `../`) is
already unaffected either way, since copying always mirrors the whole
tree's own structure, keeping such a target correct without any
rewriting needed.

## Trash, Remove and Restore

`Delete` moves the selection to your trash — recursively for a
directory, without a confirmation by default, because it is the
reversible action by design. "Confirm before moving to Trash" under
Options (`trash_confirm`, off by default) asks first anyway, the same
way `D` always does, for anyone who wants that extra safety net
regardless.

`D` (or `Ctrl`+`Delete`, terminal permitting) permanently deletes
instead, always behind a confirmation with Cancel preselected, so a
stray `Enter` can never trigger it.

The `g` chord's own `gb` browses the trash directly. While you're in it, `Delete`
means Remove — there is nowhere left to move an already-trashed item to
— and `r` restores instead of renaming. The button labels stay the same.
`D` empties the whole trash, after asking, including anything in it whose
record of where it came from is missing and that can't be restored.

Browsing the trash shows each item's **original path** in place of its
real on-disk name (which carries a collision-avoidance hash), and labels
the Modified column "Deletion time". Both respect the timestamp
formatting toggle and the column sort, so the same file trashed twice
from the same place stays distinguishable.

Restoring puts an item back exactly where it was. If the directory it was
in is gone by now, it is created again.

### Restoring into a conflict

Restoring something whose original path now has an unrelated file
sitting on it — recreated after the original was trashed, say — opens
the exact same conflict dialog a Paste collision already does
(Overwrite, Overwrite all, Merge/Merge all for a directory, Skip, Skip
all, "overwrite all if source is newer", "overwrite all if source isn't
empty"), rather than silently overwriting whatever's there or refusing
outright with nothing but an error message to explain why. Skip is
preselected by default — the same safety-first convention every other
confirmation in this app already follows — so restoring a whole
selection at once, some of them conflicting and some not, never
accidentally clobbers anything on a stray `Enter`. Restoring a
multi-item selection whose members came from entirely different
original folders works the same way a single item does — each one is
resolved against its own real destination independently.

The trash is persistent by default, under
`~/.local/share/breakthrough/trash`. Set `trash_persistent = false` for
a session-scoped one under `$XDG_RUNTIME_DIR`, discarded when your login
session ends. Running as root always gets the persistent path — root has
no real session for the other mode to mean anything against.

It's kept from growing forever by two settings, both checked once at
startup rather than on every operation: `trash_max_age_days` (30 by
default; anything older goes unconditionally) and `trash_quota_percent`
(10 by default; a backstop that removes oldest-first only if the age
rule alone didn't bring the trash back under that share of its
filesystem). Either is `0` to disable. Anything removed this way is
reported on the next start — a trash that quietly empties itself would
be worse than no trash.

## The command line

The row below the panel is a real shell command line. Click into it and
it expands upward toward mid-screen as a multi-line editor.

- Every command runs through your actual `$SHELL`, started the way an
  interactive login shell is — so your startup files, aliases and
  functions are all in effect and `ll` works exactly as it does in a
  normal terminal.
- `cd` is handled directly, so it actually moves the panel instead of
  uselessly changing a subshell's directory.
- History is shared with `$HISTFILE`, or `~/.bash_history` otherwise.
  `Up`/`Down` or `Ctrl`+`P`/`Ctrl`+`N` recall it.
- `Tab` completes the filename at the cursor against the panel's current
  directory; where several matches agree on nothing further, it opens a
  pick list instead of doing nothing.
- `Enter` runs the buffer; `Ctrl`+`J` (always) or `Alt`+`Enter` (where
  your terminal doesn't intercept it) inserts a newline for multi-line
  scripting.
- Output stays on screen until you press `Escape`, so nothing flashes
  past.

While the command line has focus it keeps the keys it needs for
readline-style editing, so global shortcuts that would collide with them
fall through to it. `Escape` or a click on the panel gets you back out.

## Status bar

The bottom line, almost entirely informational — several real
exceptions, all clickable (see below). Left to right: whatever's
actually staged or in flight (a running Paste's
progress — with its own "✕" to stop just the current job, no queue
involved (see [Copy, Cut and Paste](#copy-cut-and-paste)) — or the
clipboard's own contents), then a running background rsync's own
progress and a running background Compress/Extract's own progress if
either is active, each with the identical "✕" (see
[Rsync](#rsync)/[Compress](#compress)), then the notification badge, then the
mail badge (only once a mailbox actually resolves — see
[Email](#email)), then nine further segments, each independently
switchable off (see [Options and configuration](#options-and-configuration)
below), and finally a clock. A transient one-line notice can also
briefly cover this whole row for a few seconds — see
[Notifications](#notifications) below.

| Segment | Shows | Color |
|---|---|---|
| Clipboard | `Copy`/`Cut: <N> files, <M> dirs ✕` while something's on the clipboard — the verb itself carries the exact same background tint a held file's own row gets in the panel, and the trailing `✕` is clickable, clearing the clipboard outright (see [Copy, Cut and Paste](#copy-cut-and-paste)) | The verb: bluish (Copy) / pinkish (Cut) background |
| Label | The color label of the row under the cursor, swatch and name — only while that row has one. Ahead of everything else, or right after the clipboard | The label's own color |
| Messages badge | `Msgs <N>`, `N` right-padded to a fixed 3 columns — clickable, opens the [Messages screen](#notifications) | Muted at 0, warning-colored once there's at least one unread |
| Mail badge | `Email <N>`, shown once a mailbox resolves — a configured Maildir or mbox path (Options → Mail), or the auto-detected system mailbox — and is readable; clickable, launches the configured mail client, same as `ge` (see [Email](#email)) | Muted at 0, warning-colored once there's at least one unread |
| Paste/Rsync/Compress cancel | Each of the Paste, Rsync, and Compress/Extract progress segments ends with a clickable "✕" once it's showing at all — a plain yes/no "stop the current job?" confirmation, always just the current job, the queue behind it left running (see [Copy, Cut and Paste](#copy-cut-and-paste)) | Muted |
| Remote archive download | `Downloading <name>…` plus a clickable "✕" while opening a zip/tar/... on a remote connection is still downloading it — cancels immediately, no confirmation (nothing destructive is riding on a download); the transfer itself still finishes in the background either way, just discarded once it lands | Muted |
| Remote navigation load | `Loading <dir>…`, no cancel of its own, shown while moving into a directory on a remote connection — Enter, "..", Back/Forward, Home, Up, a breadcrumb click, or submitting the path field — is still fetching the listing; the panel keeps showing whatever it already had on screen the whole time rather than going blank | Muted |
| Username | The current user | Green — red while running as root |
| Mouse | "Mouse on"/"Mouse off" (see the `om` chord) | unchanged |
| Disk space | `<TYPE> free <free>/<total> (<percent>%)` for the current directory's own filesystem — `<TYPE>` is the real filesystem type (`EXT4`, `CIFS`, `NFS4`, `ECRYPTFS`, ...), the same one the [Mounts](#mounts) screen shows, or a plain `Disk` if it can't be determined | Blue, percentage green/orange/red |
| Inode usage | `Inodes used <used>/<total> (<percent>%)` for the same filesystem — omitted entirely on a filesystem that can't report a count at all (some CIFS/SMB mounts) rather than showing a misleading 0/0 | Violet, percentage green/orange/red |
| Git status | `git:(branch) ⇡ahead ⇣behind +staged !unstaged ?untracked =conflicts` for the current directory, only while it's part of a git repository — clickable, opens Git Breach (`jg`) for the same repository | Green (clean) / orange (dirty) / red (conflicts) |
| Kernel version | `uname -r`'s own output | Gold |
| Uptime | `up <days> <HH:MM>` (Linux's own `/proc/uptime`) | Teal |
| Load average | The 1/5/15-minute load average (Linux's own `/proc/loadavg`) | Slate blue label, each number green/orange/red |

Disk space and inode usage deliberately read in opposite directions:
disk space as **free**/total (how much room is left, the number you
check before starting something large), inode usage as **used**/total
(how many you've used up — inode exhaustion creeps up from zero, not
down from the total, so that's the direction worth watching).

Every percentage — disk, inodes, and each of the three load numbers —
uses the same green/orange/red scale: green under 80%, orange from
80%, red from 90%. Load average has no natural percentage of its own,
so it's scaled against this machine's own core count instead (a load
of 2 means idle on a 16-core machine, overloaded on a 2-core one) —
the raw number alone from the old status bar told you nothing without
doing that division yourself.

Kernel version, uptime, and load average are quietly omitted on a
platform that doesn't expose them (anything without `/proc/uptime` or
`/proc/loadavg`, or without `uname` at all) rather than shown wrong.
Git status is likewise omitted entirely outside a git repository, or
without `git` itself on `$PATH` — its phrasing ("git:(branch)") is the
same one several popular zsh prompt themes already use, and it drops
each figure that's zero rather than padding the line with "+0"s. A
figure that's zero across the board (a totally clean tree with an
up-to-date upstream, or no upstream at all) shows as just the branch
name on its own.

## Options and configuration

The `o` chord's own `oo` (`o` then `o` again — see [The keyboard
layer](#the-keyboard-layer)), or the button bar's own `o…` cascade
followed by `o`. Categories down the left, that category's settings on
the right, action buttons underneath.

| Key | Action |
|---|---|
| `←` / `→` | move between the two panes |
| `↑` / `↓` | move within one |
| `Enter` / `Space` | change the selected setting |
| `?` | explain the selected setting in its own window |
| `Tab` / `Shift`+`Tab` | cycle categories → settings → buttons |
| `Escape` | close |

**There is no save button.** Every change takes effect and is written to
your config file the moment you make it. Booleans toggle in place,
choices cycle, numbers open a one-line field where `Enter` commits and
`Escape` discards.

A setting whose value differs from the built-in default shows a dim
`default: …` hint beside it, so you can always see what you've changed.

**Reset removes, it doesn't overwrite.** "Reset \<category\>" (its own
label always names whichever category is currently selected, e.g.
"Reset Behavior") and "Reset all" delete your override from your own
config file rather than writing a default into it, so the value falls
back through the tiers — to your administrator's system-wide setting
where there is one, and only to breakthrough's built-in default where
there isn't. Both ask first.

"Edit config file" opens your config in your editor, creating it — fully
commented, every setting listed — if you don't have one yet.

The button row shows only three buttons — "Reset \<category\>", "Reset
all", "Edit config file" — on most categories; these three are the
only ones that work from anywhere. A handful of further buttons only
make sense for one specific category and appear only while it's
selected: "New color scheme" (Appearance, copies the active scheme
under a fresh name and opens that), "Remove orphaned labels" (Label,
see below), and "Edit system prompt"/"Reset system prompt" (AI
Consigliere, see below). Changes from any of these are picked up as
soon as the editor closes.

"Remove orphaned labels" scans every path that currently carries a
color label (see the `zl` chord) in the background — the status bar
shows "Scanning for orphaned labels…" with a clickable `✕` to stop it
early — and, once finished, asks before removing any it found (a path
whose own parent directory is reachable but demonstrably no longer
contains it; a path under a directory that isn't reachable right now,
such as an unmounted drive, is left alone rather than guessed at).
"No orphaned labels found" shows as a quick notification instead when
there's nothing to remove.

### Config file format and locations

Plain `key = value` lines, `#` for comments — deliberately the
`sshd_config`/`nginx.conf` shape rather than TOML or YAML, because it is
what this program's audience already reads without thinking.

| Tier | Path |
|---|---|
| System-wide | `/etc/breakthrough/config` |
| Yours | `~/.config/breakthrough/config` (or `$XDG_CONFIG_HOME/breakthrough/config`) |

Both are read at startup and merged key by key, with yours winning. A
key listed in neither uses the built-in default; there is no need to
list settings you don't want to change. Booleans accept
`true`/`false`, `1`/`0` or `yes`/`no`.

A malformed line costs that one setting and is reported at startup — it
never stops breakthrough from starting.

## Activity log

Off by default. Turn it on under Options → Activity log with `log_level`:
`off`, `errors`, `actions`, `detailed`, or `debug` — each level records
everything the one before it does, plus more. `actions` is the level
most people want: one line per real, state-changing action (a Copy, a
Rename, a chmod, a Compress, a Rsync run, an SFTP connect…), enough to
answer "what did I actually do with breakthrough" after the fact, and a
future Undo's own foundation. `errors` alone still records a failed
action even with everything else dialed down; `detailed` adds each
file within a batch; `debug` adds internal diagnostic detail.

Independently of the level, eight categories — File operations,
Permission changes, Archives, Sed Replace/Batch Rename, Rsync, Remote
connections/transfers, Shell, and Firewall rules — can each be switched off on their
own, so you can log everything about, say, permission changes while
staying silent about the shell. Generating or copying an SSH key and
storing an API key are logged too, without a switch of their own — only
that it happened, never the key.

The log itself is a plain, one-line-per-entry text file, greppable with
ordinary tools (`tail -f`, `grep`, `less`): `/var/log/breakthrough/
breakthrough.log` if that directory is writable, otherwise the same
per-user state directory the crash log already uses (see [Config file
format and locations](#config-file-format-and-locations)), with a
one-time notice the first time that fallback happens. Append-only —
breakthrough never rotates or truncates it; that is `logrotate`'s job.

### Action Log screen ("jl")

Shows only breakthrough's own recorded actions — never other log files
on disk; for those, see [Log Holepunch](#log-holepunch-screen-jl)
(`jL`) instead. A read-only, live view of the real log file above — no
second, parallel recording, just `activitylog.ParseLine` reading the
same file back. Named "Action Log" (not "Activity Log") so it doesn't
read as a sibling of that other screen, right next to it in the same
chord family — nothing about the screen itself changed, only the
label.

| Key | Action |
|---|---|
| `jl` | Open the Action Log screen |
| Keyword field | Filter by a case-insensitive substring of the message |
| Time field | Filter by when it happened — a typed expression: `before <moment>`, `after <moment>`, or `between <moment> and <moment>`. A moment is an absolute date/time, or a relative one such as `7 days`, `2 hours ago`, or `30 minutes`; typing a relative moment on its own (`last 7 days`) is shorthand for "within that span". Exact same syntax as the panel's own Modified-time filter — see [Filtering](#filtering) for the full unit list. |
| `Tab` / `Shift+Tab` | Move between Keyword, Time, and the list |
| `r` | Re-read the real log file (while the list has focus) |
| `Escape` | Close the screen, from any of the three |

Both fields narrow the list live as you type, the same feel the panel's
own filter dropdown already has. Entries show newest first — the file
itself is written oldest-first, but a log is usually read the other way
around, the same "tail, not head" reasoning as a live log.

### Log Holepunch screen ("jL")

Reads *other* log files on disk — unlike every other member of the `j`
chord family, `jL` has no fixed destination: it acts on whichever
directory the active panel currently shows, the same "act on wherever
you are" idea `l` (Look) already has for a single file. Stand in
`/var/log`, `/var/log/nginx`, a Docker container's own log directory,
or any other directory, and press `jL` — no arguments, no flags.

Step 1 — file selection: `internal/logview.Discover` lists that
directory's own files (one level, not recursive) and groups them into
logrotate families (`access.log`, `access.log.1`, `access.log.2.gz`
collapse into one row). The "✕" glyph in the title bar's own top-right
corner is a mouse-clickable equivalent to `Escape` — both this screen
and the Log Holepunch view below have one.

On Linux, with `journalctl` on `$PATH`, a "systemd-journal" row is
offered above the file list — the systemd journal's own binary store
is not a file this directory scan can ever find on its own. Opening it
runs `journalctl -o json -n <log_audit_journal_lines>` (`2000` by
default, see [Settings reference](#settings-reference)) and decodes
the result into the same
Entry shape every other format already reduces to (timestamp, syslog
severity, `SYSLOG_IDENTIFIER`/`_COMM`/`_SYSTEMD_UNIT` as Source,
`MESSAGE`), so the rest of the view — keyword/time/level filtering,
the timeline, follow, Statistics — works exactly as it does for a
file. "r" and follow both re-run that same bounded `journalctl -n`
read rather than tailing it continuously; there is no unit (`-u`) or
boot (`-b`) selection yet. Never offered while the active panel is
connected to a remote session — there is no command-execution channel
to run `journalctl` against one, only ever this machine's own journal.

| Key | Action |
|---|---|
| `Enter` | Open the Log Holepunch view for the family (or the systemd-journal row) under the cursor |
| `r` | Re-scan the directory |
| `z` | Toggle whether opening a family reads its compressed rotations too — global for this screen, not per family; the title bar and each family's own Info column always show the current state |
| `Escape` | Close |

Step 2 — the Log Holepunch view: every selected file's own lines, merged into
one chronological stream (`internal/logview.Merge`). Each file's
format is detected automatically from a sample of its own lines
(`internal/logview.Detect`) — JSON Lines (including Docker's
`json-file` log driver), syslog RFC 3164, syslog RFC 5424, a generic
"timestamp level message" line, or plain text as a fallback — and
`.gz`/`.xz`/`.zst`/`.bz2` files are decompressed transparently. The current
(most recent) file's own lines show first, immediately — a logrotate
family's older, rotated files stream in afterward in the background,
an animated glyph in front of the files count in the title bar for as
long as that is still happening. The title bar shows running counts
(events/files/skipped/errors/warnings).

All times are shown in this machine's local time. A timestamp in a log
that names no time zone is taken to be local time already.

Once a rotated file has been read and parsed, it's cached so re-opening
the same family later doesn't mean re-reading and re-parsing it again —
a rotated file never changes once logrotate renames it away, so a cache
hit is always correct. Two layers: an in-memory cache (`log_audit_cache_size`,
2GB by default, cleared when breakthrough exits) for any source, local
or remote, and — for a remote connection specifically, where re-reading
means another trip over the network — a persistent, on-disk cache
(`log_audit_disk_cache_enabled`/`log_audit_disk_cache_size`, on by
default, 20GB) that survives past this process exiting, so a family
read once stays a fast local decode even in a future run. Options →
Log Holepunch offers "Clear disk cache for the active panel's
connection" (whichever connection the active panel has right now, at
the moment this is activated — not necessarily the one a family was
last read from if you've since switched tabs or panels; with several
tabs on different hosts, there's no way yet to target a specific
non-active cached connection, only this one or every connection) and
"Clear disk cache (every connection)" to empty it on demand, and
"Disk cache location" (`log_audit_disk_cache_path`) to relocate it —
moving whatever is already cached there to the new path first, in the
background, rather than starting over empty. Refuses a target that
already holds unrelated files, so a typo can't delete anything real;
blocked while a family is still progressively loading.

A mini-timeline above the table shows the matching entries' own
density over time — one block per time bucket, colored red if that
bucket contains an error, the app's own warning color if it contains a
warning but nothing worse. It's its own Tab stop, between the Level
field and the list, and is interactive: click a bucket, or drag across
several (either direction), to select a time range; `Tab` onto it and
use `Left`/`Right` to move one bucket at a time, `Shift+Left`/`Right`
to extend the selection, and `Enter`/`Space` (or simply releasing the
mouse) to apply it — writes `between <start> and <end>` straight into
the Time field above, the exact same expression you could type by
hand. Applying a selection re-buckets the timeline over just that
narrower range (a drill-down); clear the Time field to go back to
seeing the whole span. While follow mode is re-reading in the
background, the timeline's own display freezes for as long as it has
keyboard focus or a drag is in progress, so an in-progress selection
never has the buckets shift out from under it — the list keeps
updating live regardless.

The start/end labels either side of the bar show the bare time
(`15:04:05`) when the matching entries themselves all fall on the
same calendar day, or the full date too once they don't — based on
what was actually found, not on the Time field's own text: a
`between ... and ...` expression that crosses midnight can still end
up with every matching entry clustered within one calendar day (data
simply isn't spread across the whole span asked for), correctly
showing bare time there even though the Time field above still names
two different dates. The bar's own bucket counts and colors are
unaffected either way — only the label text depends on this.

All three filter fields' own labels turn red while their current
text doesn't parse — an unbalanced `(` for Filter, an out-of-range
value like `29:59:59` for Time, a typo'd level name for Level — and
green once it does, or while the field is empty. An unparseable
filter is simply not applied (matching everything, as if that field
were blank) rather than blocking the others, so the label color is
the only sign anything was actually wrong.

| Key | Action |
|---|---|
| Filter field | A boolean query over Source and Message, narrowing the list live and highlighting every positively-matching term (never one whose own absence is what made an entry match — see `not`/`nand`/`nor` below). A bare word is a case-insensitive substring match, same as before; two words with nothing between them (`foo bar`) mean AND, the same as typing several words always has. `AND`, `OR`, `NAND`, `NOR`, `NOT` (case-insensitive) combine terms or parenthesized groups — `nand`/`nor` are the negated forms of `and`/`or` (`a nand b` is `not (a and b)`), precedence is `not` tightest, then `and`/`nand`, then `or`/`nor`, and parentheses override it: `keyword1 and (keyword2 or keyword3)` means exactly what it reads as. Quote a term in double quotes to search for a literal `and`/`or`/`not`/`nand`/`nor`, or one containing a parenthesis or whitespace an operator would otherwise swallow. An expression that doesn't parse simply isn't applied, the same "no error shown, that part of the filter is just off" contract an unparseable Time/Level expression already has |
| Time field | Filter by when the entry happened — `before <moment>`, `after <moment>`, or `between <moment> and <moment>`, where a moment is an absolute date/time or a relative one such as `7 days`, `2 hours ago`, or `30 minutes`; a relative moment on its own (`last 7 days`) is shorthand for "within that span". Exact same syntax as the Action Log's own Time field (and the panel's own Modified-time filter — see [Filtering](#filtering)). |
| Level field (`>=`) | A *minimum* severity ("warn" shows WARN and everything worse — ERROR, FATAL — not just exact matches), counting a level recovered from the message text the same as one the format declared outright; an entry with no level at all, recovered or not, never passes this filter, even "trace" |
| `Tab` / `Shift+Tab` | Move between Filter, Time, Level, the timeline, and the list |
| Click the Time column header | Toggle the list between newest-first (the default) and oldest-first |
| `e` | Jump to the next error (wraps around) |
| `w` | Jump to the next warning (wraps around) |
| `Enter` | Show this entry's full text, with the current filter still highlighted, plus a Raw section with the original, unparsed line — shown only when it actually differs from the extracted message |
| `r` | Re-read the same files |
| `f` | Toggle follow — the same idea as `tail -f`, but merged live across every selected file at once: re-reads the same files every `log_audit_follow_interval_ms` (2 seconds by default) and re-renders; the cursor follows along if it was already on the last row |
| `s` | Statistics: counts by level and by source (top 10), over whatever currently matches the three filters |
| `Escape` | Back to file selection |

`e`/`w`/`Enter`/`r`/`f`/`s` all act on the list, not whichever filter
field currently has focus — typed into a field instead, they're just
ordinary characters. The title bar says this once ("...need the list
focused") rather than repeating it on each of those six keys.

All three filters combine (the same AND rule the Action Log's own
keyword/time pair already follows); an unparseable Time or Level
expression simply isn't applied, no error shown for it. The table
itself renders at most 2,000 matching rows at once (a real
`/var/log/nginx/access.log` family can run into the hundreds of
thousands of lines) — the title bar's own counts always report the
true total, so narrowing the filter further is still the visible next
step. Follow re-reads every file from scratch on each tick (no
byte-offset tailing yet) on a background goroutine, so even a large,
actively-growing file doesn't stall the rest of breakthrough while
following.

`.gz`, `.xz`, `.zst`, and `.bz2` files are all decompressed
transparently and inline — the selection screen's own Info column
notes how many of a group's files are compressed. The current
(unrotated) file is never affected — only an older, already-rotated
file can be compressed at all. Pressing `z` on the selection screen
skips reading those compressed rotations the next time a family is
opened — a large family's own full history can mean reading and
decompressing dozens of gigabytes just to get at the handful of most
recent events; skipping them trades that history away for a faster
open. The current scope ("compressed: included"/"compressed:
skipped") always shows in both the selection screen's and the Log
Holepunch view's own title bar, and the Info column spells out
"skipped" right next to the compressed count while the scope excludes
them. A family opened with compressed rotations skipped shows how many
were left out in the title bar ("N compressed excluded"), alongside
the existing "N skipped" count for a file that failed to read or whose
compression isn't recognized at all — a different, unrelated count,
kept apart deliberately so a real read failure never hides behind a
deliberate exclusion. Toggling `z` only changes what the *next* open
reads; it has no effect on a family already open in the Log Holepunch
view.

When a line's own format leaves Level empty — classic syslog
(RFC 3164) never carries one at all, and the generic
"timestamp [level[] message" format's own level is optional —
`internal/logview` scans the extracted message text itself for one,
in this order: a logfmt-style `level=`/`lvl=`/`severity=` pair; a
whole second log line nested inside the message (confirmed against a
real production host: AWS's `amazon-ssm-agent` writes its own
fully-timestamped, leveled line straight into the syslog message
RFC 3164 already stripped a tag off of, parsed the same way a
top-level generic-format file would be); a leading token such as
`"Error: 404 Not Found"` or `"[WARN] disk usage high"`; or a
Java/Logback-style `"<elapsed> [<thread>] LEVEL <logger> - message"`
line (also confirmed against a real production host). The first two
are exactly as authoritative as a level the format itself declared
(a JSON `"level"` key, RFC 5424's PRI); the last two are a genuine
guess from the message's own shape, shown in a paler version of the
usual severity color so a weaker, scanned recovery never looks
identical to a level the source log actually named. A guess never
overrides a level the format already gave — a JSON line whose own
`"level"` field says `"info"` keeps that level even if its message
text happens to contain the word "error". None of this is a bare
substring search: `"errors=remount-ro"` (a real `kern.log` ext4 mount
option), `"0 errors"`, and `"/var/log/error.log"` all contain "error"
without being one.

An Apache/nginx/CUPS access log's own HTTP status is mapped to a
Level the same authoritative/guessed distinction applies to: 5xx is a
full-strength Error (an unambiguous server-side failure), 4xx is a
paler Warn (a 404 is routine on a public endpoint, not necessarily a
problem — treating every one as a flat, undistinguished warning would
make "w" useless on exactly the file it matters most for), and every
other status is left without a Level at all.

## Settings reference

Every key breakthrough recognizes, with its default. Where one row names
several keys, the default holds for each of them:

| Key | Default | Meaning |
|---|---|---|
| `color_scheme` | `default` | Active color scheme — the filename stem of a `colorschemes/*.json` file |
| `show_hidden` | `true` | Show dotfiles and dot-directories |
| `size_bytes` | `false` | Size column as exact bytes instead of human-readable |
| `mtime_unix` | `false` | Time column as a Unix timestamp instead of a formatted date |
| `file_icons` | `false` | Type column shows a Nerd Font icon per entry instead of the plain type character — needs a terminal font that actually has them |
| `restore_tabs` | `false` | Reopen the tabs (and split) that were open on last exit |
| `connection_menu_expanded` | `false` | The connection dropdown opens in its wide view, with the Identifier and Tags columns |
| `split_stacked` | `false` | Split view stacks its panes above each other instead of side by side |
| `mouse_enabled` | `true` | Mouse reporting on at startup (clicks/drags work, but blocks the terminal's own native text selection) |
| `filter_persistent` | `true` | Keep the filter menu's own filter active across a directory change instead of resetting it |
| `chord_timeout_ms` | `4000` | How long, in milliseconds, a chord's second key stays live for |
| `status_bar_show_username` | `true` | Show the current username in the status bar |
| `status_bar_show_mouse` | `true` | Show the "Mouse on"/"Mouse off" segment in the status bar |
| `status_bar_show_disk` | `true` | Show free/total disk space for the current directory in the status bar |
| `status_bar_show_inodes` | `true` | Show used/total inode count for the current directory in the status bar |
| `status_bar_show_kernel` | `true` | Show the running kernel version (`uname -r`) in the status bar |
| `status_bar_show_uptime` | `true` | Show system uptime in the status bar, where the platform exposes it |
| `status_bar_show_load` | `true` | Show the 1/5/15-minute load average in the status bar, where the platform exposes it |
| `show_git_status` | `true` | Show git status (branch, changes, ahead/behind) in the status bar and the Details sidebar |
| `copy_preserve_attributes` | `true` | Copy jobs carry the source's permissions/ownership/mtime over to the destination |
| `move_preserve_attributes` | `true` | Move jobs carry the source's permissions/ownership/mtime over to the destination |
| `copy_follow_symlinks` | `false` | Copy jobs dereference a symlink by default instead of recreating it as a link |
| `move_follow_symlinks` | `false` | Move jobs (cut/paste) dereference a symlink by default instead of recreating it as a link |
| `copy_auto_merge_directories` | `false` | Copy jobs resolve a directory-vs-directory paste conflict as a merge automatically, without asking |
| `move_auto_merge_directories` | `false` | Move jobs resolve a directory-vs-directory paste conflict as a merge automatically, without asking |
| `copy_stable_symlinks` | `false` | Copy jobs rewrite a symlink's target to the new location if it points inside the tree being copied |
| `move_stable_symlinks` | `false` | Move jobs rewrite a symlink's target to the new location if it points inside the tree being moved |
| `pager` | `builtin` | How Look renders a file: `builtin` or `external` |
| `trash_confirm` | `false` | Ask for confirmation before Move to Trash, the same way Remove permanently always has |
| `trash_persistent` | `true` | Keep trashed files across login sessions |
| `trash_max_age_days` | `30` | Remove trashed items older than this at startup; `0` disables |
| `trash_quota_percent` | `10` | Keep the trash at or under this share of its filesystem; `0` disables |
| `duplicate_separator` | `_` | Multiply's own separator between the original name and its suffix |
| `duplicate_strategy` | `numbered` | Multiply's own naming strategy: `numbered`, `suffix_text`, or `datetime` |
| `duplicate_suffix_text` | `copy` | Multiply's own literal suffix for the `suffix_text` strategy |
| `duplicate_number_padding` | `0` | Multiply's own zero-padding width for the `numbered` strategy |
| `duplicate_datetime_format` | `2006-01-02_15-04-05` | Multiply's own format string for the `datetime` strategy |
| `duplicate_datetime_strftime` | `false` | Interpret `duplicate_datetime_format` as strftime instead of Go's reference-time layout |
| `duplicate_datetime_use_unix` | `false` | Multiply's `datetime` strategy appends a raw Unix timestamp instead of a formatted one |
| `duplicate_count` | `1` | How many duplicates one Multiply run creates at once |
| `duplicate_count_max` | `100` | Upper bound `duplicate_count` can be set to |
| `compress_format` | `zip` | The format Compress starts with: `zip`, `tar`, `tar.gz`, `tar.bz2`, `tar.xz`, `tar.zst`, or `7z`; remembers the last one used |
| `open_with_command` | (empty) | The command "Open with…" starts with; remembers the last one typed |
| `rsync_archive` | `true` | Rsync's own "Archive mode" switch (`-a`), as the last run left it |
| `rsync_compress` | `false` | Rsync's own "Compress" switch (`-z`), as the last run left it |
| `rsync_copy_contents` | `false` | Rsync's own "Copy the folder's contents in" switch, as the last run left it |
| `rsync_dry_run` | `false` | Rsync's own "Dry run" switch (`-n`), as the last run left it |
| `sed_regex`, `sed_extended_regex`, `sed_case_insensitive`, `sed_backup` | `false` | Sed Replace's own switches "Regex", "Extended regex", "Case-insensitive", and "Keep a .bak backup", as last used |
| `sed_global` | `true` | Sed Replace's own "Replace all matches per line" switch, as last used |
| `search_engine` | `find` | Find's own engine, `find` or `locate`, as last used |
| `search_shell_patterns` | `true` | Find's own "Using shell patterns" switch, as last used |
| `search_case_sensitive`, `search_skip_hidden` | `false` | Find's own switches "Case sensitive" and "Skip hidden", as last used |
| `mail_client` | (empty) | The mail client `ge` launches: `neomutt`, `aerc`, `himalaya`, `mail`, or `mailx`; empty means the first one installed, in this order |
| `mail_maildir_path` | (empty) | Maildir the mail badge counts unread messages in |
| `mail_imap_host` | (empty) | IMAP server the mail badge asks for the unread count; the password comes from `~/.netrc` |
| `mail_imap_port` | `0` | IMAP port; `0` means 993, or 143 with `mail_imap_starttls` |
| `mail_imap_mailbox` | (empty) | Mailbox the count is for; empty means `INBOX` |
| `mail_imap_starttls` | `false` | Connect without encryption first, then switch to TLS (STARTTLS), instead of TLS from the start |
| `mail_mbox_path` | (empty) | Mbox file the mail badge counts in; empty means the system mailbox |
| `cloud_mount_base_dir` | (empty) | Where new [cloud mounts](#cloud-mounts) get their directory; empty means `~/.local/share/breakthrough/mounts/<user>` |
| `firewall_default_direction` | `in` | What the Firewall screen's Add-rule form starts with for Direction: `in` or `out` |
| `firewall_default_action` | `allow` | The same for Action: `allow`, `deny`, or `reject` |
| `firewall_default_protocol` | (empty) | The same for Protocol: `tcp`, `udp`, or empty for any |
| `consigliere_provider` | `anthropic` | AI Consigliere's own provider: `anthropic`, `openai`, `deepseek`, `gemini`, `ollama`, or `custom` |
| `consigliere_anthropic_model`, `consigliere_openai_model`, `consigliere_deepseek_model`, `consigliere_gemini_model`, `consigliere_ollama_model`, `consigliere_custom_model` | (empty) | Model to use with that provider; empty means its built-in default (`custom` has none) |
| `consigliere_anthropic_effort`, `consigliere_openai_effort`, `consigliere_deepseek_effort`, `consigliere_gemini_effort`, `consigliere_ollama_effort`, `consigliere_custom_effort` | (empty) | Reasoning effort to use with that provider; empty means the model's own default |
| `consigliere_anthropic_api_key_file`, `consigliere_openai_api_key_file`, `consigliere_deepseek_api_key_file`, `consigliere_gemini_api_key_file`, `consigliere_custom_api_key_file` | (empty) | Plain-text file holding the API key for that provider |
| `consigliere_anthropic_context_tier`, `consigliere_openai_context_tier`, `consigliere_deepseek_context_tier`, `consigliere_gemini_context_tier`, `consigliere_ollama_context_tier`, `consigliere_custom_context_tier` | (empty) | How much content [Machiavelli Mode](#machiavelli-mode) forwards to that provider: `tiny`, `small`, `medium`, `large`, or `max`; empty means `max` |
| `consigliere_ollama_base_url` | (empty) | Address of the Ollama server; empty means `http://localhost:11434/v1` |
| `consigliere_custom_base_url` | (empty) | Address of the OpenAI-compatible server behind the `custom` provider |
| `consigliere_hardcore_mode` | `false` | [Machiavelli Mode](#machiavelli-mode); best switched on in Options, which explains the risk first |
| `language` | `en` | Reserved for future translations — parsed, no effect yet |
| `remote_archive_confirm_size` | `10MB` | Opening a remote zip/tar at or above this size asks first — a size with a unit, e.g. `500KB` or `1GB` |
| `git_breach_diff_wrap` | `false` | Git Breach's diff breaks a line too long for the Main box onto further rows instead of scrolling sideways — covers the unified and the side-by-side view alike; `w` toggles it from either |
| `compare_diff_wrap` | `false` | Compare Faultline's two diff panes break a line too long for the pane onto further rows instead of scrolling sideways — both sides stay row-aligned either way; `w` toggles it |
| `log_audit_cache_size` | `2GB` | Log Holepunch's own session-only cache of already-read rotated log files, by estimated size not file count — `0` turns caching off |
| `log_audit_disk_cache_enabled` | `true` | Log Holepunch's own persistent, on-disk cache for remote log families — survives past this process exiting, unlike `log_audit_cache_size`'s RAM-only cache |
| `log_audit_disk_cache_size` | `20GB` | Maximum total size of the disk cache above, across every cached connection combined, by estimated size not file count |
| `log_audit_disk_cache_path` | (empty) | Where the disk cache lives; empty means `~/.cache/breakthrough/logaudit`. Best changed via Options → Log Holepunch → "Disk cache location", which moves existing data — hand-editing this only changes where new data goes |
| `log_audit_journal_lines` | `2000` | How many of the systemd journal's own most recent entries the "systemd-journal" row reads at once (`journalctl -n`) — Linux only |
| `log_audit_follow_interval_ms` | `2000` | How often, in milliseconds, Log Holepunch's own follow mode ("f") re-reads — both a file family and the systemd journal |
| `log_level` | `off` | Activity log detail: `off`, `errors`, `actions`, `detailed`, or `debug` |
| `log_category_fileops` | `true` | Log File operations (copy, move, rename, trash, remove, multiply, new file/dir) |
| `log_category_permissions` | `true` | Log permission changes (chmod, chown) |
| `log_category_archive` | `true` | Log Compress/Extract |
| `log_category_textops` | `true` | Log Sed Replace and Batch Rename |
| `log_category_rsync` | `true` | Log Rsync runs |
| `log_category_remote` | `true` | Log remote connections and SFTP transfers |
| `log_category_shell` | `true` | Log the bash line, "Open with…", and Edit |
| `log_category_firewall` | `true` | Log Firewall rule changes (Add rule and its automatic rollback) |
| `hide_activity_log_fallback_notice` | `false` | Skip the one-time "logging to a user directory instead of /var/log/breakthrough" dialog |
| `label_1_name` | `Red Alert` | Display name of color label 1 (the `zl` chord); label 0 ("no label") is fixed and has no key of its own |
| `label_2_name` | `Green Day` | Display name of color label 2 |
| `label_3_name` | `Yellow Stone` | Display name of color label 3 |
| `label_4_name` | `Blue Moon` | Display name of color label 4 |
| `label_5_name` | `Orange Crush` | Display name of color label 5 |
| `label_6_name` | `Purple Rain` | Display name of color label 6 |
| `label_7_name` | `Teal Deer` | Display name of color label 7 |
| `label_8_name` | `Pink Panther` | Display name of color label 8 |
| `label_9_name` | `Lime Disease` | Display name of color label 9 |
| `status_bar_show_label` | `true` | Show the cursor row's own color label (swatch and name) in the status bar |

## Keyboard reference

### The keyboard layer (primary)

The plain letters and `g`/`p`/`z` chords covered in
[The keyboard layer](#the-keyboard-layer) above are the primary route
to everyday actions — see that section for the full table. Everything
below this point is still fully working, kept for muscle memory built
on it before that layer existed.

### Anywhere

| Key | Action |
|---|---|
| `Ctrl`+`Q` | Quit (asks first) |
| `Ctrl`+`C` | Back out of whatever is open — never quits |

### File panel

Almost everything that used to live here as its own Ctrl-letter binding
now has exactly one keyboard path — the plain letter or chord on [The
keyboard layer](#the-keyboard-layer) above (Options and mouse reporting
most recently, via the `o` chord's own `oo`/`om`) — with no Ctrl
equivalent left at all. What remains below reaches something the plain
letter genuinely can't (`Ctrl`+`T` while the tab switcher itself is
already open).

| Key | Action | also on |
|---|---|---|
| `Enter` | Open a directory, or Look at a file | |
| `Space` | Select / deselect | |
| `Shift`+`Up`/`Down` | Extend or shrink a range selection from wherever the cursor sat when Shift was first pressed; a plain `Up`/`Down` afterwards ends it | right-button drag |
| `Tab` | Cycle focus: panes, Details sidebar, tool windows | |
| `Delete` | Move to Trash | `d` |
| `Ctrl`+`Delete` | Remove permanently (asks first), best-effort depending on terminal | `D` (always reliable) |
| `Ctrl`+`1`…`0`, `Alt`+`1`…`0` | Jump to a tab | |
| `Ctrl`+`T` | Tab switcher; also walks to the next tab while the switcher is already open, which `t` alone can't | `t` |
| `Ctrl`+`Tab` / `Ctrl`+`Shift`+`Tab` | Step through tabs | |
| `Alt`+`T` | [Terminal switcher](#terminals); the only one of the three that reaches it from inside an open Terminal too | `T` |
| `Ctrl`+`\` | Leave a Terminal — the one reachable from anywhere a Terminal is on screen, regardless of focus | |

`Enter` on a `.zip`, `.tar`, `.tar.gz`, `.tar.bz2`, `.tar.xz`, `.7z`, or
`.rar` file opens a browsable listing of its own contents right here in
the panel, instead of Look — navigate it exactly like a real directory
(`..` steps back out to the real one it lives in), mark entries with
`Space`, and Copy (`c`) them out to a real destination with Paste
(`v`). zip and tar are read entirely in Go; 7z and RAR shell out to the
real `7z` and `unrar` binaries instead (see [Optional external
tools](installation.md) — neither format has a pure-Go story this
project depends on). Browsing inside one is read-only otherwise:
renaming, editing, chmod/chown, Cut, and Move to Trash/Remove are all
refused there. An archive found *inside* another archive is never
opened this way automatically — it stays a plain, copyable file,
extracted whole if you copy it out.

Click, pause, click again on an already-selected name renames it. The
pause is deliberately generous — about a second — so an unhurried second
click still counts.

### Command-line flags

| Flag | Effect |
|---|---|
| `breakthrough <path>` | Open that directory, and skip the saved-tab restore |
| `--version`, `-v` | Print version, commit, build date and builder, then exit |
| `--help`, `-h` | Print a short usage summary, then exit; any other option is refused with exit status 2 |
| `--debug` | Redirect stderr — including a Go panic and its full traceback — to `~/.local/state/breakthrough/debug.log` instead of losing it behind the TUI |

`--debug` is what to use when reporting a crash: a TUI owns the screen,
so anything written to stderr would otherwise be overwritten or wiped
by the terminal reset before you could read it. The log is appended to,
with a timestamped header per session, and tracebacks are set to `all`
so every goroutine is captured. Recovered panics are additionally shown
in the error overlay and logged to `crash.log` in the same directory,
with or without this flag.

### Terminal recovery over a dropped connection

breakthrough responds to SIGHUP, SIGTERM and SIGINT by restoring the
terminal (exiting the alternate screen buffer, turning off mouse
reporting) before the process actually exits — the same reason
vim/htop/less and most other full-screen terminal programs install a
handler like this. A dropped SSH connection delivers exactly one of
these (SIGHUP — literally "hang up") once the session tears down, and
without a handler, an unhandled signal terminates a Go process
immediately, skipping every bit of cleanup: whichever raw modes were
on stay on at the terminal emulator itself, showing up afterward as
garbled output and mouse movements arriving as stray character
sequences.

This can only help, not guarantee a fix in every case: a connection
that's already fully, physically severed leaves no channel left to
send a reset sequence over, so nothing running remotely can undo that
after the fact. For that situation — or simply to keep breakthrough
(and whatever it's running in its own embedded shell) alive across a
dropped connection at all, rather than relying on a signal handler to
merely leave a clean terminal behind — running it inside a remote
`tmux` or `screen` session is the robust fix: the session keeps
running, completely undisturbed, independent of any one SSH
connection to it, and reattaching afterward needs no recovery of any
kind because the new connection's own terminal was never touched by
breakthrough in the first place.
