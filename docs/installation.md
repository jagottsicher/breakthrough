# Installing breakthrough

The [README's own Installing section](../README.md#installing) has the
short version — the copy-paste commands for the apt, rpm and Homebrew
repositories, and for a direct download. This page covers the rest: what
your terminal needs, exactly which files end up where, how to run
breakthrough without installing it at all, and how to remove it again.

## Contents

- [Supported platforms](#supported-platforms)
- [Terminal requirements](#terminal-requirements)
- [What gets installed where](#what-gets-installed-where)
- [Files breakthrough creates while running](#files-breakthrough-creates-while-running)
- [System-wide defaults for administrators](#system-wide-defaults-for-administrators)
- [Optional external tools](#optional-external-tools)
- [Running without installing](#running-without-installing)
- [Upgrading](#upgrading)
- [Uninstalling](#uninstalling)
- [Troubleshooting](#troubleshooting)

## Supported platforms

Prebuilt binaries are published for these targets:

| `GOOS`/`GOARCH` | Typical hardware | Formats |
|---|---|---|
| `linux/amd64` | Ordinary PCs and servers (x86_64) | repo, `.deb`, `.rpm`, `.tar.gz` |
| `linux/arm64` | Raspberry Pi 4/5 in 64-bit mode, ARM servers, AWS Graviton, Apple Silicon under Linux | repo, `.deb`, `.rpm`, `.tar.gz` |
| `linux/armv7` | 32-bit ARM: Raspberry Pi 2/3/4 running a 32-bit OS (`armhf`) | repo, `.deb`, `.rpm`, `.tar.gz` |
| `linux/armv6` | Original Raspberry Pi, Pi Zero | `.tar.gz` |
| `darwin/amd64` | Intel Macs | Homebrew, `.tar.gz` |
| `darwin/arm64` | Apple Silicon Macs (M1 and later) | Homebrew, `.tar.gz` |
| `freebsd/amd64` | FreeBSD on x86_64 | `.tar.gz` |
| `freebsd/armv7` | FreeBSD on 32-bit ARM | `.tar.gz` |
| `openbsd/amd64`, `openbsd/arm64` | OpenBSD | `.tar.gz` |
| `netbsd/amd64`, `netbsd/arm64` | NetBSD | `.tar.gz` |

"repo" means the signed apt and rpm repositories at
`pkg.breakthrough.jens-schendel.com`, which is how Linux installs are
meant to happen — see the README for the three commands. ARMv6 is an
archive only: Debian packaging has exactly one 32-bit ARM identity,
`armhf`, so an ARMv6 and an ARMv7 package cannot coexist in one
repository.

Every one of these is a single statically linked binary built with
`CGO_ENABLED=0`. There are no shared-library dependencies, no runtime,
and nothing to install alongside it — the binary that works today keeps
working across a libc or distribution upgrade.

Anything else Go itself can target builds from source in one command
(see [Building from source](../README.md#building-from-source)): 32-bit
x86, for instance. That one isn't published as a release only because it
isn't regularly tested, not because anything in breakthrough is specific
to the targets above.

Windows is not supported. breakthrough is built around POSIX filesystem
semantics (permission bits, owner/group, symlinks) and shells out to
real POSIX tools; WSL is the way to run it on a Windows machine.

## Terminal requirements

breakthrough asks very little of a terminal, and degrades rather than
breaking when something is missing:

- **256 colors or true color** for the color schemes to look as
  intended. On a 16-color terminal it still runs, with the nearest
  available colors.
- **UTF-8** for the file-type glyphs, box-drawing characters and the
  `◫`/`✕`/`●` control glyphs. Check with `locale` — you want a `UTF-8`
  suffix on `LC_CTYPE`.
- **Mouse reporting** (SGR extended mode) for clicking, the context
  menu and drag-selection. Practically every terminal from the last
  decade has it. It is entirely optional: every mouse action has a
  keyboard equivalent, by design, because a lot of this program's use
  happens over SSH. `om` toggles mouse reporting off when you want your
  terminal's own text selection back.
- **An enhanced keyboard protocol** (kitty's CSI-u or xterm's
  `modifyOtherKeys`) *only* for `Ctrl`+digit and `Ctrl`+`T`. Terminals
  that don't implement either — several VTE-based ones among them —
  simply never deliver those combinations. Every feature they reach has
  a second path that needs no such support: `Alt`+digit for the same
  tabs, and the plain `t` key for the tab switcher itself (`Ctrl`+`T`
  only adds the convenience of pressing it again, while the switcher is
  already open, to walk to the next tab).

`tmux` and `screen` are fully supported, including mouse reporting
(`set -g mouse on` in tmux).

## What gets installed where

### `.deb` / `.rpm`

| Path | Purpose |
|---|---|
| `/usr/bin/breakthrough` | the binary |
| `/usr/bin/brk` | symlink to `breakthrough` — a short alternative invocation |
| `/usr/share/man/man1/breakthrough.1.gz` | the manual page, plus a `brk.1.gz` symlink to it |
| `/etc/breakthrough/config` | system-wide settings, fully commented, all values inactive |
| `/etc/breakthrough/colorschemes/` | empty directory for system-wide color schemes |

`/etc/breakthrough/config` is registered as a conffile (Debian) and
`%config(noreplace)` (RPM), so an administrator's edits survive package
upgrades instead of being overwritten by a newer template.

### The package repositories

Adding a repository, as the README describes, also leaves a file or two
of its own behind — worth knowing for a configuration-management
rollout, and for a clean uninstall:

| Path | Added by |
|---|---|
| `/usr/share/keyrings/breakthrough.gpg` | apt setup (the dearmored signing key) |
| `/etc/apt/sources.list.d/breakthrough.list` | apt setup |
| `/etc/yum.repos.d/breakthrough.repo` | dnf setup |
| `/etc/zypp/repos.d/breakthrough.repo` | zypper setup |

On RPM-based systems the signing key is imported into the rpm database
itself (`rpm --import`) rather than dropped into a file; `rpm -qa
'gpg-pubkey*'` lists it.

### Homebrew

The formula installs into Homebrew's own prefix — `brew --prefix`, so
`/opt/homebrew` on Apple Silicon, `/usr/local` on Intel Macs,
`~/.linuxbrew` or `/home/linuxbrew/.linuxbrew` on Linuxbrew: the binary
as `bin/breakthrough` with a `bin/brk` symlink, and the manual page with
the same `brk.1.gz` symlink. No `/etc/breakthrough` is created; Homebrew
packages deliberately stay inside their own prefix.

### `.tar.gz`

The archive contains the binary, the manual page (`breakthrough.1.gz`),
`LICENSE`, `NOTICE` and `README.md`. Nothing is placed anywhere for you — where the binary goes
is your choice (`/usr/local/bin` and `~/.local/bin` are the usual two).
No `/etc/breakthrough` is created; breakthrough runs perfectly well
without one, falling back to its built-in defaults, and the Options
screen's own "Edit config file" button creates your personal config on
first use. There is no `brk` alias either unless you create one yourself
(`ln -sf breakthrough /usr/local/bin/brk` or the `~/.local/bin`
equivalent) — see the README's own [tar.gz install
section](../README.md#any-linux-macos-or-bsd-targz).

## Files breakthrough creates while running

All of them follow the XDG Base Directory specification, and all are
created lazily — on first actual use, not at startup — regardless of how
breakthrough was installed:

| Path | Created when | Contents |
|---|---|---|
| `~/.config/breakthrough/config` | you change a setting, or use "Edit config file" | your own settings, overriding the system tier |
| `~/.config/breakthrough/colorschemes/` | you use "New color scheme" | your own color schemes |
| `~/.config/breakthrough/connections.json` | you save or make a remote connection | connection history, without passwords (mode `0600`) |
| `~/.config/breakthrough/cloudmounts.json` | you add a cloud mount | the list of cloud mounts; their credentials are in rclone's own config |
| `~/.config/breakthrough/apikeys.json` | you store an API key for the AI Consigliere | the keys, encrypted under your passphrase |
| `~/.config/breakthrough/consigliere-system-prompt.txt` | you edit the system prompt | the prompt |
| `~/.config/breakthrough/rename-presets/` | you save a Batch rename preset | one JSON file per preset |
| `~/.local/state/breakthrough/tabs` | you quit cleanly | which tabs and split were open, for the next start (mode `0600`) |
| `~/.local/state/breakthrough/crash.log` | a recovered panic occurs | the panic and its traceback, for a bug report |
| `~/.local/state/breakthrough/debug.log` | you pass `--debug` | everything the program writes to stderr that run |
| `~/.local/state/breakthrough/labels.json` | you set a color label | which path has which label |
| `~/.local/state/breakthrough/messages.json` | a notification arrives | the message history |
| `~/.local/state/breakthrough/operations.json` | a background job finishes | the list of finished jobs |
| `/var/log/breakthrough/breakthrough.log`, or `~/.local/state/breakthrough/breakthrough.log` if that isn't writable | you turn the activity log on | the activity log |
| `~/.cache/breakthrough/logaudit/` | you open remote log files in Log Holepunch | a cache of them, 20GB at most by default |
| `~/.local/share/breakthrough/mounts/<user>/` | you add a cloud mount | the directories cloud storage is mounted on |
| `~/.local/share/breakthrough/trash/<user>/` | you first move something to the trash | the persistent trash, with `files/` and `info/` subdirectories |
| `$XDG_RUNTIME_DIR/breakthrough/trash/<user>/<session>/` | as above, with `trash_persistent = false` | the session-scoped trash, discarded when your login session ends |

`$XDG_CONFIG_HOME`, `$XDG_STATE_HOME`, `$XDG_DATA_HOME` and
`$XDG_CACHE_HOME` are honored where set, and the paths above are what
those default to when they aren't. Without `$XDG_RUNTIME_DIR`, the
session-scoped trash goes into the system's temporary directory.

breakthrough also appends to your shell history file — `$HISTFILE` where
set, `~/.bash_history` otherwise — for commands run in its own command
line, so they show up in your normal shell history too. It adds host keys
you trust to `~/.ssh/known_hosts`, and puts key pairs you generate into
`~/.ssh`.

Apart from what you do with it yourself, nothing is written outside
these paths. Nothing phones home: breakthrough only uses the network for
features you set up or start, such as remote connections, cloud mounts,
an IMAP mailbox, or the AI Consigliere.

## System-wide defaults for administrators

The two config tiers are merged at startup, key by key: a value in
`~/.config/breakthrough/config` beats the same key in
`/etc/breakthrough/config`, which beats breakthrough's own built-in
default. A key that appears in neither file simply uses the default —
there is no need to list every setting in either.

That makes rolling breakthrough out across a fleet straightforward: ship
one `/etc/breakthrough/config` with your house defaults via Ansible,
Puppet, or whatever you already use, and leave every user free to
override individual keys for themselves. The Options screen's own
"Reset" removes a user's override rather than writing a default over it,
so a reset falls back to *your* system-wide value, not to breakthrough's.

The packaged `/etc/breakthrough/config` is generated from the same code
that documents the settings inside the application, so it can never
list a key breakthrough doesn't actually recognize. See the
[settings reference](user-guide.md#settings-reference) for every key.

## Optional external tools

breakthrough deliberately calls real POSIX tools rather than
reimplementing them — a sysadmin already knows exactly how these behave.
None of them is required to start; each only affects one feature:

| Tool | Used for | Without it |
|---|---|---|
| `find`, `grep` | Search | Search is unusable — these are effectively required in practice |
| `locate` | faster indexed filename search | Search falls back to `find` |
| `gzip`, `bzip2`, `xz` | searching inside files and tar archives compressed that way | those files are skipped; zip and plain tar archives are searched without any extra tool |
| `sed` | Sed Replace | that dialog can't run |
| `du`, `df` | directory sizes, status-bar disk usage | those readings are omitted |
| `tail` | "Tail -f" | that menu entry can't run |
| `pdftoppm` ([poppler-utils](https://poppler.freedesktop.org/)) | rendering PDF pages as images | PDFs open as extracted text instead, still fully in Go |
| [`mpv`](https://mpv.io/) | full-screen video playback (Look), and the video thumbnail in the Details sidebar | video files show no preview at all — install mpv for either |
| `7z` (p7zip) | browsing, creating and extracting `.7z` archives | `.7z` files are opened like any other regular file instead |
| `unrar` | browsing and extracting `.rar` archives | `.rar` files are opened like any other regular file instead |
| `zip`, `unzip`, `tar`, `gzip`, `bzip2`, `xz`, `zstd` | Compress and Extract; each format needs its own | Compress and Extract name the missing tool; browsing zip and tar archives still works |
| `rsync` | Rsync | that dialog can't run anything |
| `ssh` | direct SSH shells, Terminals, copying an SSH key | those can't connect; browsing over SFTP needs no `ssh` |
| `ssh-keygen` | generating SSH keys | that form can't run |
| [`rclone`](https://rclone.org/) and FUSE | cloud mounts | that dialog refuses to open |
| `git` | Git Breach, git status in the status bar and Details | no git status; Git Breach refuses to open |
| `gh`, `git-flow` | pull-request icons, git-flow features in Git Breach | those extras are missing |
| `ffprobe` (ffmpeg) | video metadata (`M`) | an error says that it is missing |
| `findmnt` | Mounts, cloud mounts | the Mounts screen shows an error, and cloud mounts can't be mounted, unmounted or removed |
| `systemctl`, `journalctl` | Services, the systemd journal in Log Holepunch | those are unavailable |
| `screen`, `tmux`, `zellij` | Sessions | only the installed ones are listed |
| `bat`, `less`, `$PAGER` | `pager = external` | only relevant if you set that; the built-in viewer needs nothing |

Image viewing, syntax highlighting, PDF text extraction and hashing are
all pure Go and need nothing installed.

## Running without installing

The binary is self-contained, so it runs from wherever it happens to be:

```sh
tar xzf breakthrough_0.18.0_linux_amd64.tar.gz
./breakthrough /some/directory
```

Useful for trying it on a machine you'd rather not install anything on,
or for keeping a copy on a USB stick. It still reads and writes the
config and trash paths above, under the invoking user's own home
directory.

Starting with an explicit directory argument, as above, also suppresses
the saved-tab restore for that run — an explicit path is an unambiguous
instruction about where to open.

## Upgrading

- **From a repository**: nothing specific to breakthrough — it comes
  along with `sudo apt upgrade`, `sudo dnf upgrade`,
  `sudo zypper update` or `brew upgrade` like every other package. To
  pull just this one: `sudo apt install --only-upgrade breakthrough`,
  `sudo dnf upgrade breakthrough`, `sudo zypper update breakthrough`,
  `brew upgrade breakthrough`.
- **Manual `.deb` / `.rpm`**: install the newer package the same way you
  installed the first one. Your `/etc/breakthrough/config` is kept.
- **`.tar.gz`**: overwrite the binary. Nothing else changes.

Your settings, color schemes, saved tabs and trash all live outside the
installed files and are untouched by an upgrade.

Check what you're actually running with:

```sh
breakthrough --version
# breakthrough 0.18.0 (commit 1a2b3c4, built 2026-08-28T20:11:03Z by goreleaser)
```

## Uninstalling

```sh
sudo apt remove breakthrough        # Debian/Ubuntu — also removes /usr/bin/brk
sudo dnf remove breakthrough        # Fedora/RHEL — also removes /usr/bin/brk
sudo zypper remove breakthrough     # openSUSE — also removes /usr/bin/brk
brew uninstall breakthrough         # Homebrew
sudo rm /usr/local/bin/breakthrough # tar.gz install
sudo rm -f /usr/local/bin/brk        # tar.gz install, only if you created the alias
sudo rm -f /usr/local/share/man/man1/breakthrough.1.gz # tar.gz install
```

`apt purge breakthrough` instead of `apt remove` also drops
`/etc/breakthrough/config`; `remove` deliberately keeps it, since an
administrator's settings are usually the thing worth surviving a
reinstall.

If you added a repository and want that gone as well:

```sh
sudo rm -f /etc/apt/sources.list.d/breakthrough.list \
           /usr/share/keyrings/breakthrough.gpg      # apt
sudo rm -f /etc/yum.repos.d/breakthrough.repo        # dnf
sudo rm -f /etc/zypp/repos.d/breakthrough.repo       # zypper
```

On RPM-based systems the imported signing key stays in the rpm database
until you remove it explicitly: find it with `rpm -qa 'gpg-pubkey*'`
(`rpm -qi` on a candidate shows "breakthrough package signing" as the
summary) and remove that one package.

All of that leaves your own files alone. To remove those too, first
unmount every cloud mount, if you use any. They stay mounted after
breakthrough exits, by default below
`~/.local/share/breakthrough/mounts`, and deleting that directory while
something is mounted there **deletes the files in your cloud storage**.
This must not list anything below it:

```sh
mount | grep -e rclone -e /breakthrough/
```

`fusermount -u <directory>` (`umount <directory>` on macOS) unmounts
whatever it still lists. Only then:

```sh
rm -rf --one-file-system ~/.config/breakthrough ~/.local/state/breakthrough \
       ~/.cache/breakthrough ~/.local/share/breakthrough
```

`--one-file-system` makes GNU `rm` skip anything still mounted. macOS and
the BSDs may not have that option; leave it out there, and rely on the
check above.

This deletes your settings, saved connections, stored API keys, rename
presets, color labels, message history and saved tabs, and everything
still in the trash. Look through the trash first if you might want
something out of it.

## Troubleshooting

**Colors look wrong or washed out.** Your terminal is probably not in
256-color mode. Check `echo $TERM` — `xterm-256color` or better is what
you want, and inside tmux, `set -g default-terminal "tmux-256color"`.

**Glyphs show as boxes or question marks.** The locale isn't UTF-8, or
the font lacks the box-drawing/geometric ranges. `locale` will tell you
the first; most monospace fonts intended for terminals cover the second.

**Clicking does nothing.** Mouse reporting is off or unsupported. `om`
toggles it; the status bar shows "Mouse on"/"Mouse off". Inside tmux,
`set -g mouse on`.

**`Ctrl`+digit or `Ctrl`+`T` do nothing.** Your terminal can't report
those combinations — see [Terminal requirements](#terminal-requirements).
Use `Alt`+digit for tabs, or the plain `t` key for the tab switcher
itself, instead.

**Nothing happens on a key that should work.** The command line at the
bottom takes priority over global shortcuts while it has focus, since it
needs those same keys for readline-style editing. Press `Escape` or
click the panel to get out of it.

**breakthrough crashed.** It writes a full report to
`~/.local/state/breakthrough/crash.log` — the panic, and every
goroutine's stack — and prints the same thing to the terminal before
exiting. Please attach that file to a bug report; it is the difference
between a fixable crash and an unreproducible one. Adding `--debug`
additionally captures anything else the program writes to stderr for
that run.

**A setting won't stick.** breakthrough writes to
`~/.config/breakthrough/config`; if `$XDG_CONFIG_HOME` points somewhere
unwritable, the save is reported as an error but the value still applies
for the session. Check the Options screen's own info window (`?` on a
setting) — it names which tier the current value came from.
