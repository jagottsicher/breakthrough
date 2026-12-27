package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jagottsicher/breakthrough/internal/session"
)

// ParseFile reads path as a flat "key = value" file with "#"-prefixed
// comment lines and blank lines ignored (see the package doc for the
// format's own rationale). A missing file is not an error — both the
// system and user config files are optional layers, and Load relies on
// this to treat "not present yet" the same as "present but empty".
//
// Malformed lines (no "=", or an empty key) are skipped rather than
// aborting the whole parse — one typo shouldn't cost every other line —
// but reported back as warnings so a caller can still surface them (see
// cmd/breakthrough).
func ParseFile(path string) (values map[string]string, warnings []string, err error) {
	values = map[string]string{}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return values, nil, nil
		}
		return nil, nil, err
	}
	defer func() {
		// Only overrides err if reading itself succeeded — a failure
		// there (or a malformed line, surfaced as a warning instead) is
		// the more relevant one to report, the same convention
		// appendBashHistory's own deferred Close uses.
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()

	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			warnings = append(warnings, fmt.Sprintf("%s:%d: expected \"key = value\", got %q", path, lineNo, line))
			continue
		}
		values[key] = strings.TrimSpace(value)
	}
	if err := scanner.Err(); err != nil {
		return nil, warnings, err
	}
	return values, warnings, nil
}

// Settings is breakthrough's own recognized set of "key = value" keys
// (see ParseFile):
//
//   - color_scheme: the slug (JSON filename stem) of the active color
//     scheme, resolved via LoadColorSchemes/FindColorScheme.
//   - language: a reserved placeholder (see the package doc) — no
//     translated strings exist behind it yet, kept here now so adding
//     real i18n later doesn't need a config schema break.
//   - show_hidden, size_bytes, mtime_unix: the panel's own "Globals"
//     toggles (see internal/ui's Panel.showHidden/sizeBytes/mtimeUnix),
//     persisted so breakthrough starts up remembering the last
//     session's choice instead of always resetting to the built-in
//     default — per the user's own request. Boolean values accept
//     anything strconv.ParseBool does ("true"/"false", "1"/"0", ...) —
//     SetKey itself always writes the canonical "true"/"false" form.
//   - pager: which of Look's two rendering paths internal/ui uses (see
//     its own openLook/showBuiltinLook/runExternalPager) — "builtin"
//     (the default: breakthrough's own dependency-free text viewer) or
//     "external" (bat/less/$PAGER/more, via internal/ui's
//     externalPagerCommand). Any value other than exactly "external" is
//     treated as "builtin" — the same forgiving, unvalidated-at-parse-
//     time handling color_scheme already gets (an unrecognized scheme
//     slug just falls back to Default via FindColorScheme, rather than
//     Load itself rejecting it).
//   - trash_confirm: whether "Move to Trash" ("d") asks for confirmation
//     first, the same way "D" (Remove permanently) always has. false by
//     default, matching this app's own long-standing distinction between
//     the two: "d" is the reversible action by design, precisely the one
//     that's never needed to ask, while "D" is the one that isn't and
//     always has. Turning this on doesn't blur that line, it just adds
//     an extra safety net on top of it for anyone who wants one — "D"'s
//     own confirmation is unconditional either way.
//   - trash_persistent: whether "Move to Trash" (see internal/fsops'
//     MoveToTrash and internal/session's TrashDir) uses the persistent,
//     user-area trash (true, the default) or the session-scoped one
//     under $XDG_RUNTIME_DIR that disappears once breakthrough's
//     session ends (false) — persistent by default specifically so a
//     file trashed today is still there tomorrow even across a login
//     session boundary, kept from growing forever by trash_max_age_days/
//     trash_quota_percent below rather than by disappearing with the
//     session itself.
//   - trash_max_age_days: how many days a trashed item is kept before
//     PruneTrash (see internal/fsops, run once at startup — internal/
//     ui's pruneTrashAtStartup) removes it unconditionally, regardless
//     of free space. 30 by default. 0 disables age-based pruning
//     entirely.
//   - trash_quota_percent: the trash's own on-disk size is kept at or
//     under this percentage of the filesystem it lives on — a backstop
//     PruneTrash applies, oldest item first, only if trash_max_age_days
//     alone didn't already bring it back under quota. 10 by default. 0
//     disables quota-based pruning entirely.
//   - restore_tabs: whether breakthrough reopens the panel tabs that
//     were open when it last exited (see internal/session's SaveTabs/
//     LoadTabs and internal/ui's RestoreSavedTabs). false by default —
//     a bare "breakthrough" with no path should open where you actually
//     typed it from, not silently resurrect wherever a previous session
//     happened to leave off; opt in explicitly if cross-restart tab
//     memory is wanted. Only ever consulted when breakthrough is started
//     with no explicit directory argument: "breakthrough /some/path" is
//     an unambiguous instruction about where to open, and reopening
//     yesterday's tabs on top of it would be the wrong answer to it
//     regardless of this setting.
//   - split_stacked: which way split view divides the window when it's
//     turned on (see internal/ui's split.go) — false, the default, puts
//     the two panes side by side; true stacks them above each other.
//     A stored preference rather than only a live toggle because which
//     one actually works depends on the terminal it's being used in: a
//     wide terminal has room for two full listings beside each other, a
//     short-but-wide one over SSH often doesn't have the rows to spare
//     for stacking, and neither answer is right for everyone.
//   - connection_menu_expanded: whether the "@"/"gc" connection dropdown
//     opens in its full column table (User/@/Host-IP/Identifier) or
//     today's single-label list (see internal/ui's connectionmenu.go).
//     false by default, the same single-label shape this app already
//     had before the column table existed. A stored preference, not
//     just a live toggle, the same reasoning split_stacked's own doc
//     comment gives: whichever one someone settled on last time is
//     almost certainly what they want again next time, not a decision
//     worth re-making every single open.
//   - mouse_enabled: whether tview's own mouse reporting is on at
//     startup (see internal/ui's Root.mouseEnabled/app.EnableMouse) —
//     true by default. Enabling it is what lets clicks/drags work at
//     all, but it also hands every mouse event to breakthrough instead
//     of the terminal emulator, which breaks that terminal's own native
//     text selection/copy for anyone who doesn't already know its own
//     override gesture (Shift-drag, on most xterm-derived emulators).
//     A stored preference, not just a live toggle, per the user's own
//     explicit request: someone who works this way every session
//     shouldn't have to re-disable it by hand every time they start
//     breakthrough.
//   - filter_persistent: whether the panel's own filter menu (glob/
//     regex text, and its size/modified-time toggles — see internal/ui's
//     Panel.filterText/filterGlobActive/filterSizeActive/
//     filterMtimeActive) carries over when you navigate into a
//     different directory, or resets to "nothing filtered" the moment
//     you do. true (persistent) by default, per the user's own explicit
//     request: browsing several directories in a row with the same
//     filter switched on is the whole point of a filter that survives
//     navigation, and the filter-menu button's own "Nx" count (how many
//     of the three are currently active) already exists specifically so
//     a carried-over filter is never silently forgotten while browsing.
//     Set to false to go back to the original behavior instead — every
//     new directory starts unfiltered, which suits someone who filters
//     one listing at a time and finds a lingering filter more confusing
//     than useful once they've moved on to somewhere else.
//   - chord_timeout_ms: how long, in milliseconds, a chord's second key
//     stays live for (see internal/ui's own chordTimeout doc comment —
//     4000 by default, the same value that was a hardcoded constant
//     before this setting existed, chosen there as long enough to
//     actually read the button bar's own legend first but short enough
//     that an abandoned chord doesn't sit waiting indefinitely). In
//     milliseconds rather than seconds since a value that short is
//     exactly where sub-second precision matters — someone who finds
//     4000ms slightly too generous has no way to ask for 2500ms if this
//     only accepted whole seconds.
//   - duplicate_separator, duplicate_strategy, duplicate_suffix_text,
//     duplicate_number_padding, duplicate_datetime_format,
//     duplicate_datetime_strftime, duplicate_datetime_use_unix,
//     duplicate_count, duplicate_count_max: Duplicate's own naming and
//     quantity defaults (see internal/fsops.ComputeDuplicateName for the
//     naming logic itself, and internal/ui's own duplicateSelection for
//     where these are actually read). Deliberately self-adapting, per
//     the user's own explicit request, unlike every other setting in
//     this app: whatever is chosen in the Duplicate dialog itself is
//     written back here as the new default for next time, not just a
//     one-off override for that single run — "so passt sich das den
//     Vorlieben an" were the user's own words for it. duplicate_strategy
//     is "suffix_text", "numbered", or "datetime" (default "numbered" —
//     the one strategy that never needs a word or a format string
//     chosen up front, so it's the least surprising thing to land on
//     before anyone has customized anything). duplicate_separator
//     defaults to "_". duplicate_suffix_text (used only by
//     "suffix_text") defaults to "copy". duplicate_number_padding (used
//     only by "numbered") defaults to 0, meaning no zero-padding at
//     all. duplicate_datetime_format/duplicate_datetime_strftime (used
//     only by "datetime", and only when duplicate_datetime_use_unix is
//     false) are a format string plus a toggle for how it's
//     interpreted — Go's own reference-time layout by default
//     (duplicate_datetime_strftime = false; format defaults to
//     "2006-01-02_15-04-05") or, with the toggle on, a strftime-style
//     format instead (see internal/fsops.StrftimeToGoLayout for exactly
//     which %-specifiers that mode supports) — the same
//     "checkbox picks which syntax the text field means" shape the
//     filter menu's own Glob/Regex toggle already uses, per the user's
//     own explicit request to follow that precedent here too.
//     duplicate_datetime_use_unix, off by default, bypasses the format
//     string entirely in favor of a raw Unix timestamp, for anyone who'd
//     rather not deal with a format string at all. duplicate_count is
//     how many numbered/timestamped/suffixed duplicates one invocation
//     creates at once (default 1, today's exact single-duplicate
//     behavior, unchanged); duplicate_count_max caps how high
//     duplicate_count itself can be set to, default 100, purely to
//     guard against an accidental "ten thousand copies" — raising the
//     cap is itself just another config value, never a hard limit.
//   - copy_preserve_attributes, move_preserve_attributes: whether a Copy
//     or Move job preserves the source's own permissions/ownership/mtime
//     on the destination (see internal/fsops' CopyOptions/MoveOptions'
//     own SkipAttributes field — these settings are its logical negation,
//     phrased the way someone would actually think about turning it off:
//     "stop preserving attributes", not "start skipping them"). true by
//     default for both — matches breakthrough's own unconditional
//     behavior before this setting existed, so nobody's existing workflow
//     changes just because the option now exists.
//   - copy_follow_symlinks, move_follow_symlinks: whether a paste
//     dereferences a symlink by default, writing a real copy of whatever
//     it points to instead of a new symlink pointing at the same place
//     (see internal/fsops' CopyOptions.FollowSymlinks and
//     MoveFollowingSymlinks). false by default for both — a symlink is
//     copied as a symlink unless asked otherwise, since dereferencing can
//     silently pull in far more data than the size shown in the panel (a
//     symlink to a large file or an entire directory tree) and can never
//     be undone back into "just a link" afterward.
//   - copy_auto_merge_directories, move_auto_merge_directories: whether a
//     directory-vs-directory paste conflict is resolved automatically as
//     a merge (recursing in and combining the two trees, the same
//     outcome the paste-conflict dialog's own "Merge" answer already
//     gives) rather than showing that dialog at all. Only ever applies
//     when *both* sides of the conflict are directories — a file-vs-file
//     or file-vs-directory conflict always still shows the dialog,
//     regardless of this setting, since "merge" has no meaning there.
//     false by default for both — an unattended paste job never silently
//     starts combining directory contents unless explicitly told to.
//   - copy_stable_symlinks, move_stable_symlinks: whether a symlink whose
//     target lives inside the tree being copied gets its target rewritten
//     to point at the corresponding new location, instead of keeping the
//     original target verbatim (see internal/fsops' stableSymlinkTarget).
//     Without this, a symlink pointing elsewhere in the very tree being
//     copied can end up pointing back at the original source (an
//     absolute target) or nowhere at all (a relative target that climbed
//     out of the copied root and back in by its old name) once that
//     source is later moved, renamed, or removed. false by default for
//     both, matching MC's own default for the equivalent option —
//     verbatim copying is the simpler, more predictable behavior, and
//     rewriting a symlink's target is itself a change to its meaning that
//     shouldn't happen without asking.
//   - remote_archive_confirm_size: opening a zip/tar/... that lives on a
//     remote SFTP connection has to download it whole first — internal/
//     archive has no notion of a remote Client at all, and a zip's own
//     central directory sits at the end of the file regardless, so
//     there's no way to browse one without the whole thing local anyway
//     (see internal/ui's remotearchive.go). Below this size, that
//     download just happens, the same "proactively transparent" way
//     every other remote operation already does; at or above it, a
//     confirmation names the real size first, since a large archive over
//     a slow link can otherwise turn one Enter keypress into a
//     multi-minute wait with no warning. 10MB by default. The one
//     setting in this whole file that accepts a unit suffix (see
//     ParseByteSize/FormatByteSize in bytesize.go) rather than a bare
//     integer — "10MB" reads far better here than "10485760" ever would,
//     unlike every other numeric setting, which is a plain count/
//     percentage/millisecond figure with no unit ambiguity to begin
//     with.
//   - compress_format: Compress's own last-used archive format (see
//     internal/ui's archiveFormat/archiveFormats) — "zip" (the default),
//     "tar", "tar.gz", "tar.bz2", "tar.xz", or "tar.zst". Self-adapting,
//     the same "whatever gets chosen becomes the new sticky default" as
//     Duplicate's own settings above: confirming Compress with a
//     different format writes it back here, so the dialog opens on
//     whichever one was actually used last, not always "zip".
//   - open_with_command: "Open with…"'s own last-typed command,
//     prefilled the next time it's opened. Empty by default (nothing
//     has been typed yet). Self-adapting: every real "Open with…" run
//     writes its command back here, the same way it already prefilled
//     the next open within a session (see internal/ui's
//     lastOpenWithCommand) — now surviving a restart too.
//   - rsync_copy_contents, rsync_archive, rsync_compress,
//     rsync_dry_run: Rsync's own last-used flag combination (see
//     internal/ui's rsyncFlagOrder). rsync_archive defaults to true
//     (rsync's own conventional "just copy it properly" default); the
//     other three default to false. Self-adapting: running Rsync (in the
//     foreground or in the background) writes every one of these four
//     back here. --delete is deliberately not among them: a flag that can
//     permanently remove files at the destination must never be silently
//     pre-enabled just because a previous run happened to use it.
//   - sed_regex, sed_extended_regex, sed_case_insensitive, sed_global,
//     sed_backup: Sed Replace's own last-used flag combination (see
//     internal/ui's sedFlagOrder). sed_global defaults to true (replace
//     every match per line, today's existing behavior); the other four
//     default to false. Self-adapting: running Preview writes every one
//     of these five back here.
//   - search_engine, search_shell_patterns, search_case_sensitive,
//     search_skip_hidden: four of the Search dialog's own settings that
//     already stayed put for the rest of a session, never resetting
//     between searches (see internal/ui's newSearchDialog/openSearch) —
//     search_engine is "find" (the default) or "locate" (only ever
//     offered where search.LocateAvailable()); search_shell_patterns
//     defaults to true, matching MC's own real "Using shell patterns"
//     default; search_case_sensitive/search_skip_hidden default to
//     false. Self-adapting, the same as everything above: running a
//     real search writes all four back here too, so what used to
//     survive only until breakthrough's own exit now survives a
//     restart as well.
type Settings struct {
	ColorScheme string
	Language    string
	ShowHidden  bool
	SizeBytes   bool
	MtimeUnix   bool

	// FileIcons is the "zi" chord's own setting: whether the listing's
	// type column shows a Nerd Font icon per entry (internal/fileicons)
	// instead of the plain MC-style type character (ui.typeGlyph).
	// False by default — unlike ShowHidden/SizeBytes/MtimeUnix, this
	// isn't just a display preference but depends on whether the user's
	// own terminal font actually renders Nerd Font glyphs, which this
	// application has no way to detect (see internal/fileicons' own
	// package doc comment) — so the safe, always-correct choice is the
	// unconditional ASCII/MC-compatible fallback until the user opts in.
	FileIcons              bool
	Pager                  string
	TrashConfirm           bool
	TrashPersistent        bool
	TrashMaxAgeDays        int
	TrashQuotaPercent      int
	RestoreTabs            bool
	SplitStacked           bool
	ConnectionMenuExpanded bool
	MouseEnabled           bool
	FilterPersistent       bool
	ChordTimeoutMS         int

	StatusBarShowUsername bool
	StatusBarShowMouse    bool
	StatusBarShowDisk     bool
	StatusBarShowInodes   bool
	StatusBarShowKernel   bool
	StatusBarShowUptime   bool
	StatusBarShowLoad     bool
	ShowGitStatus         bool
	// StatusBarShowLabel is whether the cursor row's own color label (see
	// internal/filelabels and the "zl" chord) shows as its own segment
	// in the status bar — a 3-character swatch plus the label's current
	// display name, the same shape buildStatusBar's own git-status
	// segment already has (also tied to the current row/directory, also
	// independently toggle-able here). Quietly shows nothing when the
	// cursor isn't on a labeled, labelable path (see
	// Panel.labelablePath) — the same "just one less segment" behavior
	// every other optional status-bar segment already follows.
	StatusBarShowLabel bool

	DuplicateSeparator        string
	DuplicateStrategy         string
	DuplicateSuffixText       string
	DuplicateNumberPadding    int
	DuplicateDateTimeFormat   string
	DuplicateDateTimeStrftime bool
	DuplicateDateTimeUseUnix  bool
	DuplicateCount            int
	DuplicateCountMax         int

	CopyPreserveAttributes   bool
	MovePreserveAttributes   bool
	CopyFollowSymlinks       bool
	MoveFollowSymlinks       bool
	CopyAutoMergeDirectories bool
	MoveAutoMergeDirectories bool
	CopyStableSymlinks       bool
	MoveStableSymlinks       bool

	RemoteArchiveConfirmSize int64

	// GitBreachDiffWrap and CompareDiffWrap are the two diff screens'
	// own soft-wrap state: whether a line too long for its pane is
	// broken onto further rows instead of only being reachable by
	// scrolling sideways. Both false by default — horizontal scrolling
	// is what these views have always done, and a wrapped diff trades
	// the guarantee that one row is one line (which is how a diff is
	// normally read, and counted) for not having to scroll.
	//
	// Two separate settings rather than one shared one, because the two
	// screens are genuinely separate contexts: Git Breach shows one
	// file's own before/after, Compare Faultline two unrelated files.
	// GitBreachDiffWrap covers both of Git Breach's own diff views at
	// once (the unified pager and the side-by-side one "v" toggles) —
	// those are two presentations of the same content, and having "w"
	// mean something different on either side of "v" would be a trap.
	//
	// Written straight back to the config file whenever "w" or either
	// screen's own button toggles one, the same as the "zi" chord
	// already does for FileIcons rather than leaving the Options screen
	// as the only way to make a display preference stick.
	GitBreachDiffWrap bool
	CompareDiffWrap   bool

	// LogAuditCacheSize caps Log Holepunch's own session-only cache of
	// already-parsed rotated log files (logview.RotatedCache) — an
	// estimated-byte LRU budget, not a file count, since one rotated
	// file alone can be gigabytes. 0 means caching off entirely
	// (always re-read a rotated file on reopen), the explicit choice
	// over "unlimited": unlimited reintroduces the unbounded
	// session-long growth this setting exists to cap.
	LogAuditCacheSize int64

	// LogAuditDiskCacheEnabled turns Log Holepunch's own persistent,
	// on-disk cache (internal/logdiskcache) on or off — remote sources
	// only, see that package's own doc comment for why. Off means
	// every rotated file is re-read over the connection on every
	// reopen, exactly like before this cache existed at all; LRU
	// eviction already bounds LogAuditDiskCacheSize, but disk is still
	// a shared, finite resource unlike RAM reclaimed the moment
	// breakthrough exits, so this stays a separate, explicit switch
	// rather than "on whenever the size is non-zero" the way the RAM
	// cache's own LogAuditCacheSize works.
	LogAuditDiskCacheEnabled bool

	// LogAuditDiskCacheSize caps the disk cache's own total size across
	// every cached connection, the same estimated-byte LRU budget shape
	// LogAuditCacheSize already establishes for the RAM-only cache, just
	// on disk and shared globally across connections rather than
	// per-session. Defaults far larger than the RAM cache (20GB vs.
	// 2GB) since disk is normally much cheaper than RAM and whole
	// multi-gigabyte families are meant to stay cached for months, not
	// just one session.
	LogAuditDiskCacheSize int64

	// LogAuditDiskCachePath overrides where the disk cache above lives
	// on disk; "" (the default) means config.UserCacheDir()'s own
	// "logaudit" subdirectory. Best changed through the Options
	// screen's own "Change disk cache location" action rather than by
	// hand-editing this file directly: that action actually moves the
	// existing cached data from the old path to the new one first
	// (internal/logdiskcache.Cache.Move) — hand-editing this value
	// only changes where *new* data goes from the next start onward,
	// it does not move anything already cached at the old path, which
	// then simply becomes unreachable through this app (not deleted,
	// see internal/logdiskcache's own isSafeRoot — just orphaned,
	// recoverable by hand or by pointing this back at it).
	LogAuditDiskCachePath string

	// LogAuditJournalLines is the window Log Holepunch's own
	// "systemd-journal" row reads at once (journalctl -n) — see
	// logview.ReadJournal's own doc comment for why this is a fixed
	// window rather than a live tail: "-f" streaming is deliberately
	// out of scope, follow mode (LogAuditFollowIntervalMS below)
	// re-runs this same bounded read instead.
	LogAuditJournalLines int

	// LogAuditFollowIntervalMS is how often, in milliseconds, Log
	// Holepunch's own follow mode ("f") re-reads — both a file family
	// (readLogAuditGroup) and the systemd journal (ReadJournal) use the
	// exact same ticker, so this one setting governs both.
	LogAuditFollowIntervalMS int

	// CloudMountBaseDir overrides internal/rclone's own computed default
	// (session.MountsDir: XDG_DATA_HOME or ~/.local/share/breakthrough,
	// plus "mounts/<user>" — the same base trash already uses, see
	// MountsDir's own doc comment) for where a cloud mount's own
	// per-remote subdirectory is created. Empty (the default) means
	// "use that computed default" — the same "blank means fall back to
	// the real default" contract UserDir's own "" already follows, not
	// a literal empty path.
	CloudMountBaseDir string

	CompressFormat string

	OpenWithCommand string

	// MailClient is which terminal mail client the "ge" chord launches
	// (see internal/mail's own doc comment and internal/ui/mail.go) —
	// one of internal/mail.Candidates ("neomutt"/"aerc"/"himalaya"/
	// "mail"/"mailx"), or "" (the default) meaning "no explicit
	// choice, use whichever of those is actually installed, in that
	// same priority order" — never a hardcoded first choice baked in
	// here, since that has to stay in sync with internal/mail's own
	// Candidates list, not duplicated as a literal.
	MailClient string

	// MailMaildirPath is a local Maildir's own root (the directory
	// holding "new"/"cur"/"tmp") the status bar's own mail badge reads
	// an unread count from (see internal/mail.MaildirSource and
	// internal/ui/bottombar.go's own mailBadgeText) — "" (the default)
	// means the badge simply doesn't show, the same "just show one
	// less segment" degradation kernel version/uptime/load already
	// have when their own data isn't available. Never auto-guessed
	// from a common location (~/Mail, ~/Maildir, ...): unlike
	// detecting a real binary on $PATH, guessing at a directory that
	// happens to exist risks reading the wrong mailbox, or one the
	// user never intended this to touch at all — an explicit, opt-in
	// path only.
	MailMaildirPath string

	// MailMboxPath is an explicit override for the mbox mailbox the
	// status bar's own mail badge reads from (see
	// internal/mail.MboxSource) — "" (the default) auto-detects the
	// current user's own system mailbox instead (internal/mail.
	// DefaultMboxPath: /var/mail/<user> or /var/spool/mail/<user>,
	// whichever exists) — unlike Maildir's own several genuinely
	// ambiguous candidate locations, this is a single, well-defined
	// POSIX convention per user, real detection rather than a guess,
	// so auto-detecting it by default (rather than requiring explicit
	// opt-in the way MailMaildirPath does) is the right default here.
	// MailMaildirPath, if also set, wins outright — a mailbox can only
	// be one format or the other.
	MailMboxPath string

	// MailImapHost is an IMAP server the status bar's own mail badge
	// reads an unread count from (see internal/mail.IMAPSource) — ""
	// (the default) disables it, the same "badge just isn't shown"
	// degradation every other mail-badge source already has.
	// MailMaildirPath, then MailImapHost, then MailMboxPath win in
	// that order when more than one is set — IMAP ranks above the mbox
	// override since setting it up (a real server, a netrc entry) is
	// at least as deliberate an opt-in as a bare path override.
	//
	// There is deliberately no MailImapUser setting: the login name
	// comes from the same ~/.netrc entry (keyed by MailImapHost
	// itself) that supplies the password — see internal/mail's own
	// lookupNetrc. breakthrough never stores an IMAP secret of its
	// own, the same invariant SSH (agent/real keys) and cloud mounts
	// (rclone owns its own config) already keep; a second,
	// independent "username" setting here could silently drift from
	// whatever ~/.netrc actually has on file for the same host.
	MailImapHost string

	// MailImapPort overrides IMAPSource's own default port — 0 (the
	// default) means 993 (implicit TLS) or 143 (MailImapStartTLS),
	// whichever matches MailImapStartTLS.
	MailImapPort int

	// MailImapMailbox overrides which mailbox IMAPSource runs STATUS
	// against — "" (the default) means "INBOX", the one mailbox name
	// every IMAP server is required to have (RFC 9051).
	MailImapMailbox string

	// MailImapStartTLS selects plaintext-then-STARTTLS (port 143 by
	// default) instead of implicit TLS (port 993, the default here) —
	// false unless a server specifically needs it; implicit TLS is the
	// more common modern setup.
	MailImapStartTLS bool

	RsyncCopyContents bool
	RsyncArchive      bool
	RsyncCompress     bool
	RsyncDryRun       bool

	SedRegex           bool
	SedExtendedRegex   bool
	SedCaseInsensitive bool
	SedGlobal          bool
	SedBackup          bool

	SearchEngine        string
	SearchShellPatterns bool
	SearchCaseSensitive bool
	SearchSkipHidden    bool

	// LogLevel is the activity log's own single detail dial — "off"
	// (the default; see internal/activitylog's own doc comment for why
	// this stays opt-in), "errors", "actions", "detailed", or "debug",
	// each a strict superset of the one before it. Stored and parsed as
	// a plain string, the same "no enum validation at this layer"
	// convention Pager already follows — internal/activitylog.ParseLevel
	// is what actually interprets it, defaulting to "off" for anything
	// this doesn't recognize (an empty value, a typo, or a config file
	// predating this feature).
	LogLevel string

	// LogCategory* are independent on/off switches within whatever
	// LogLevel is otherwise configured — the user's own explicit
	// request to be able to turn "the individual things" off inside a
	// level, not just move the level's own single dial. Each mirrors
	// one of internal/activitylog's own Category values (see its own
	// doc comment for what each actually covers); all default to true,
	// so turning LogLevel up from "off" starts by logging everything at
	// that level, not nothing.
	LogCategoryFileOps     bool
	LogCategoryPermissions bool
	LogCategoryArchive     bool
	LogCategoryTextOps     bool
	LogCategoryRsync       bool
	LogCategoryRemote      bool
	LogCategoryShell       bool
	LogCategoryFirewall    bool

	// HideActivityLogFallbackNotice silences the one-time startup
	// notice that fires when the activity log falls back to a per-user
	// directory because /var/log/breakthrough isn't writable (not
	// running as root, no pre-prepared shared group directory — see
	// activitylog.ResolvePath's own doc comment). Root's own
	// activityLogFallbackWarned field already keeps that notice from
	// repeating within one run; this is the same idea persisted across
	// runs, set by checking "Don't show this again" on the notice
	// itself rather than hunting for a matching Options toggle first.
	// False by default — logging to the wrong-looking directory is
	// worth surfacing at least once. Only gates the benign fallback
	// case: a real failure to resolve/open the log at all (logging
	// stays off) is a different, always-shown error, never silenced by
	// this.
	HideActivityLogFallbackNotice bool

	// FirewallDefaultDirection/FirewallDefaultAction/
	// FirewallDefaultProtocol are the Firewall screen's own "Add rule"
	// form's starting Direction/Action/Protocol — "in" (the default),
	// "allow" (the default), and "" (the default, meaning "any
	// protocol"). Deliberately NOT self-adapting, unlike every other
	// dialog-facing setting in this file: internal/ui's own
	// openFirewallAddRule already documents, in its own doc comment,
	// why this form resets to a harmless default on every open rather
	// than staying sticky from a previous fill-in — an accidentally
	// reused Deny-any-port from a previous, unrelated rule would be
	// exactly the kind of quiet, surprising default this app's own
	// "keine stillen Fehler" principle rules out. These three exist so
	// an admin whose own workflow genuinely starts from something other
	// than "Incoming/Allow/any protocol" every time (say, mostly adding
	// Outgoing Deny rules) can say so once, here — never written back
	// from the dialog itself, only ever read by it.
	FirewallDefaultDirection string
	FirewallDefaultAction    string
	FirewallDefaultProtocol  string

	// Label1Name..Label9Name are the nine color labels' own display
	// names, behind the "zl" chord (see internal/filelabels and
	// internal/ui's own labelMenuRows) — nine flat keys, not a
	// structured list, per this project's own flat-config rule. Label 0
	// ("no label") is fixed and not renamable, so there is no
	// Label0Name. Default "Red Alert".."Lime Disease" (see
	// DefaultSettings) — each one's own hue plus a pun, until the user
	// renames them.
	Label1Name string
	Label2Name string
	Label3Name string
	Label4Name string
	Label5Name string
	Label6Name string
	Label7Name string
	Label8Name string
	Label9Name string

	// ConsigliereProvider is which AI backend the "gC" sidebar's own
	// future real provider call uses (see internal/consigliere) —
	// "anthropic" (the default), "openai", or "deepseek". Only selects
	// which provider's API key is actually looked up; the key itself
	// is never stored here (see internal/apikey's own doc comment for
	// the three-tier env var/file/encrypted-store chain that is).
	ConsigliereProvider string

	// ConsigliereAPIKeyFile is deprecated — kept only as the one-time
	// migration source for ConsigliereAnthropicAPIKeyFile and its four
	// per-provider siblings below (folded into
	// MigrateLegacyConsigliereModelEffort, same as ConsigliereModel/
	// ConsigliereEffort's own identical deprecation). A single shared
	// field for every provider was a real, reported bug: OpenAI and
	// Custom (or any two providers) read the exact same plain-text
	// file, so configuring it for one silently handed the same key to
	// every other provider too. Never read directly by
	// buildConsigliereProvider/consiglieremodels.go any more — only by
	// the migration itself, right after Load.
	ConsigliereAPIKeyFile string

	// ConsigliereAnthropicAPIKeyFile through ConsigliereCustomAPIKeyFile
	// are ConsigliereAPIKeyFile's own per-provider replacement — an
	// optional path to a plain-text file holding that one provider's
	// own API key, the deliberately unencrypted, opt-in tier of
	// internal/apikey's chain, below the environment variable and
	// above the encrypted store. "" (the default) means this tier
	// isn't configured at all, not an error. No Ollama field: it needs
	// no key at all (see consigliereProviderNeedsNoKey's own doc
	// comment).
	ConsigliereAnthropicAPIKeyFile string
	ConsigliereOpenAIAPIKeyFile    string
	ConsigliereDeepSeekAPIKeyFile  string
	ConsigliereGeminiAPIKeyFile    string
	ConsigliereCustomAPIKeyFile    string

	// ConsigliereOllamaBaseURL overrides
	// consigliere.OllamaDefaultBaseURL ("http://localhost:11434/v1")
	// — the one escape hatch for a real, reported gap: a local-only
	// constant assumed Ollama always runs on the same machine as
	// breakthrough itself, with no way to point it at a server
	// running Ollama elsewhere on the network. "" (the default) means
	// "use that built-in default", exactly the same "empty means
	// fall back" contract ConsigliereModel/ConsigliereEffort already
	// have. Only ever read while ConsigliereProvider is "ollama" —
	// every other provider's own base URL is a fixed, documented API
	// endpoint, never something a user would point elsewhere.
	ConsigliereOllamaBaseURL string

	// ConsigliereCustomBaseURL is the server address Provider "custom"
	// talks to — unlike every other provider, which has its own fixed,
	// documented endpoint (or Ollama's own locally-assumed default),
	// "custom" has no default of its own at all: it exists specifically
	// for an OpenAI-compatible API this app doesn't know about ahead of
	// time (a self-hosted gateway, an aggregator like
	// platform.publicai.co, ...) — a real, reported gap Provider's own
	// fixed set otherwise had no way to cover. Read the exact same way
	// ConsigliereOllamaBaseURL is, just with no built-in fallback to
	// fall back to.
	ConsigliereCustomBaseURL string

	// ConsigliereModel and ConsigliereEffort are deprecated — kept only
	// as the one-time migration source for ConsigliereAnthropicModel/
	// ConsigliereAnthropicEffort and their five per-provider siblings
	// below (see MigrateLegacyConsigliereModelEffort). A single shared
	// field for every provider was a real, reported bug: switching
	// Provider never cleared or swapped it, so e.g. a model ID typed in
	// for "custom" kept showing up, as if deliberately selected, after
	// switching to "anthropic" too. Never read directly by
	// buildConsigliereProvider/consiglieremodels.go any more — only by
	// the migration itself, right after Load.
	ConsigliereModel  string
	ConsigliereEffort string

	// ConsigliereAnthropicModel through ConsigliereCustomModel each
	// override that one provider's own built-in default model ID
	// (internal/consigliere's Default*Model consts; "custom" has none
	// of its own — see ConsigliereCustomBaseURL's own doc comment) —
	// "" (the default) means "use that default". One field per
	// provider, not a single shared one (see ConsigliereModel's own
	// doc comment on the bug that was), so switching Provider in
	// Options shows exactly the override that provider actually has,
	// never another provider's.
	ConsigliereAnthropicModel string
	ConsigliereOpenAIModel    string
	ConsigliereDeepSeekModel  string
	ConsigliereGeminiModel    string
	ConsigliereOllamaModel    string
	ConsigliereCustomModel    string

	// ConsigliereAnthropicEffort through ConsigliereCustomEffort are
	// ConsigliereAnthropicModel through ConsigliereCustomModel's own
	// counterpart for reasoning effort ("effort" for Anthropic,
	// "reasoning_effort" for OpenAI/DeepSeek — see internal/consigliere's
	// own doc comments on each provider's request shape). "" (the
	// default) omits the field entirely, which is each provider's own
	// documented default behavior, not a value this package picks on
	// its own.
	ConsigliereAnthropicEffort string
	ConsigliereOpenAIEffort    string
	ConsigliereDeepSeekEffort  string
	ConsigliereGeminiEffort    string
	ConsigliereOllamaEffort    string
	ConsigliereCustomEffort    string

	// ConsigliereAnthropicContextTier through ConsigliereCustomContextTier
	// each pick one provider's own named size tier for Machiavelli
	// Mode's per-screen context caps ("tiny"/"small"/"medium"/"large"/
	// "max" — see consigliereContextTierLineCaps/
	// consigliereContextTierDiffCaps in internal/ui/consigliere.go for
	// the actual numbers each tier resolves to). "" (the default)
	// behaves exactly like "max" — the previous unconditional 50/300
	// line caps — so an existing config needs no migration. One field
	// per provider, not a single shared one, for the same reason
	// ConsigliereAnthropicModel's own doc comment gives: a local model
	// with a small context window needs a smaller tier than, say,
	// Claude, and switching Provider must never carry one provider's
	// own choice over to another's.
	ConsigliereAnthropicContextTier string
	ConsigliereOpenAIContextTier    string
	ConsigliereDeepSeekContextTier  string
	ConsigliereGeminiContextTier    string
	ConsigliereOllamaContextTier    string
	ConsigliereCustomContextTier    string

	// ConsigliereHardcoreMode ("Machiavelli Mode" in the Options
	// screen's own label — see optioncatalog.go) lets a per-view
	// context snapshot forward actual log line content — not just
	// filter metadata — to the "gC" sidebar's own provider, when that
	// view's own snapshot builder opts into checking it (currently
	// only logAuditContextSnapshot). False by default; turning it on
	// requires confirming a dedicated warning first (see
	// optioncatalog.go's own confirmEnable wiring) since real
	// credentials or personal data in a log line could otherwise reach
	// a third-party provider. Turning it back off needs no such
	// confirmation.
	ConsigliereHardcoreMode bool
}

// LabelName returns the display name for color-label id (1-9) — the
// one accessor internal/ui's labelMenuRows calls, rather than its own
// 9-way switch over Settings' individual Label1Name..Label9Name
// fields. Returns "" for id 0 or anything outside 1-9.
func (s Settings) LabelName(id int) string {
	switch id {
	case 1:
		return s.Label1Name
	case 2:
		return s.Label2Name
	case 3:
		return s.Label3Name
	case 4:
		return s.Label4Name
	case 5:
		return s.Label5Name
	case 6:
		return s.Label6Name
	case 7:
		return s.Label7Name
	case 8:
		return s.Label8Name
	case 9:
		return s.Label9Name
	default:
		return ""
	}
}

// DefaultSettings is what a brand-new install has with neither config
// file present — ShowHidden true (dotfiles shown), SizeBytes/MtimeUnix
// false (human-readable size, formatted date), matching Panel's own
// prior hardcoded defaults exactly, so a fresh install behaves
// identically to before this existed.
func DefaultSettings() Settings {
	return Settings{
		ColorScheme:            "default",
		Language:               "en",
		ShowHidden:             true,
		SizeBytes:              false,
		MtimeUnix:              false,
		FileIcons:              false,
		Pager:                  "builtin",
		TrashConfirm:           false,
		TrashPersistent:        true,
		TrashMaxAgeDays:        30,
		TrashQuotaPercent:      10,
		RestoreTabs:            false,
		SplitStacked:           false,
		ConnectionMenuExpanded: false,
		MouseEnabled:           true,
		FilterPersistent:       true,
		ChordTimeoutMS:         4000,

		StatusBarShowUsername: true,
		StatusBarShowMouse:    true,
		StatusBarShowDisk:     true,
		StatusBarShowInodes:   true,
		StatusBarShowKernel:   true,
		StatusBarShowUptime:   true,
		StatusBarShowLoad:     true,
		ShowGitStatus:         true,
		StatusBarShowLabel:    true,

		DuplicateSeparator:        "_",
		DuplicateStrategy:         "numbered",
		DuplicateSuffixText:       "copy",
		DuplicateNumberPadding:    0,
		DuplicateDateTimeFormat:   "2006-01-02_15-04-05",
		DuplicateDateTimeStrftime: false,
		DuplicateDateTimeUseUnix:  false,
		DuplicateCount:            1,
		DuplicateCountMax:         100,

		CopyPreserveAttributes:   true,
		MovePreserveAttributes:   true,
		CopyFollowSymlinks:       false,
		MoveFollowSymlinks:       false,
		CopyAutoMergeDirectories: false,
		MoveAutoMergeDirectories: false,
		CopyStableSymlinks:       false,
		MoveStableSymlinks:       false,

		RemoteArchiveConfirmSize: 10 << 20, // 10MB

		GitBreachDiffWrap: false,
		CompareDiffWrap:   false,

		LogAuditCacheSize: 2 << 30, // 2GB

		LogAuditDiskCacheEnabled: true,
		LogAuditDiskCacheSize:    20 << 30, // 20GB — 10x the RAM cache's own default

		LogAuditJournalLines:     2000,
		LogAuditFollowIntervalMS: 2000, // 2 seconds

		CloudMountBaseDir: "",

		CompressFormat: "zip",

		OpenWithCommand: "",

		MailClient:      "",
		MailMaildirPath: "",
		MailMboxPath:    "",

		MailImapHost:     "",
		MailImapPort:     0,
		MailImapMailbox:  "",
		MailImapStartTLS: false,

		RsyncCopyContents: false,
		RsyncArchive:      true,
		RsyncCompress:     false,
		RsyncDryRun:       false,

		SedRegex:           false,
		SedExtendedRegex:   false,
		SedCaseInsensitive: false,
		SedGlobal:          true,
		SedBackup:          false,

		SearchEngine:        "find",
		SearchShellPatterns: true,
		SearchCaseSensitive: false,
		SearchSkipHidden:    false,

		LogLevel:                      "off",
		LogCategoryFileOps:            true,
		LogCategoryPermissions:        true,
		LogCategoryArchive:            true,
		LogCategoryTextOps:            true,
		LogCategoryRsync:              true,
		LogCategoryRemote:             true,
		LogCategoryShell:              true,
		LogCategoryFirewall:           true,
		HideActivityLogFallbackNotice: false,

		FirewallDefaultDirection: "in",
		FirewallDefaultAction:    "allow",
		FirewallDefaultProtocol:  "",

		// The same nine hues and the same order as
		// theme.labelFallbackColors, each paired with a second word
		// that turns it into a recognizable name or pun — a fresh
		// install's default names already match the color actually
		// shown for each id, rather than the generic "Label 3" that
		// told you nothing until you'd looked it up, and are more fun
		// to read than the bare hue alone.
		Label1Name: "Red Alert",
		Label2Name: "Green Day",
		Label3Name: "Yellow Stone",
		Label4Name: "Blue Moon",
		Label5Name: "Orange Crush",
		Label6Name: "Purple Rain",
		Label7Name: "Teal Deer",
		Label8Name: "Pink Panther",
		Label9Name: "Lime Disease",

		ConsigliereProvider:     "anthropic",
		ConsigliereAPIKeyFile:   "",
		ConsigliereModel:        "",
		ConsigliereEffort:       "",
		ConsigliereHardcoreMode: false,
	}
}

// apply sets the one field key names to value, returning an error
// (without applying anything) if key isn't recognized at all, or if a
// boolean/integer key's value isn't one strconv.ParseBool/Atoi
// understands — Load turns either into a warning rather than silently
// ignoring a typo'd key or a malformed value.
func (s *Settings) apply(key, value string) error {
	parseBool := func(dst *bool) error {
		// "yes"/"no" are what the shipped config file's own header offers.
		switch strings.ToLower(value) {
		case "yes":
			*dst = true
			return nil
		case "no":
			*dst = false
			return nil
		}
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("invalid boolean for %q: %q", key, value)
		}
		*dst = b
		return nil
	}
	parseInt := func(dst *int) error {
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid integer for %q: %q", key, value)
		}
		*dst = n
		return nil
	}
	switch key {
	case "color_scheme":
		s.ColorScheme = value
	case "language":
		s.Language = value
	case "show_hidden":
		return parseBool(&s.ShowHidden)
	case "size_bytes":
		return parseBool(&s.SizeBytes)
	case "mtime_unix":
		return parseBool(&s.MtimeUnix)
	case "file_icons":
		return parseBool(&s.FileIcons)
	case "pager":
		s.Pager = value
	case "trash_confirm":
		return parseBool(&s.TrashConfirm)
	case "trash_persistent":
		return parseBool(&s.TrashPersistent)
	case "trash_max_age_days":
		return parseInt(&s.TrashMaxAgeDays)
	case "trash_quota_percent":
		return parseInt(&s.TrashQuotaPercent)
	case "restore_tabs":
		return parseBool(&s.RestoreTabs)
	case "split_stacked":
		return parseBool(&s.SplitStacked)
	case "connection_menu_expanded":
		return parseBool(&s.ConnectionMenuExpanded)
	case "mouse_enabled":
		return parseBool(&s.MouseEnabled)
	case "filter_persistent":
		return parseBool(&s.FilterPersistent)
	case "chord_timeout_ms":
		return parseInt(&s.ChordTimeoutMS)
	case "status_bar_show_username":
		return parseBool(&s.StatusBarShowUsername)
	case "status_bar_show_mouse":
		return parseBool(&s.StatusBarShowMouse)
	case "status_bar_show_disk":
		return parseBool(&s.StatusBarShowDisk)
	case "status_bar_show_inodes":
		return parseBool(&s.StatusBarShowInodes)
	case "status_bar_show_kernel":
		return parseBool(&s.StatusBarShowKernel)
	case "status_bar_show_uptime":
		return parseBool(&s.StatusBarShowUptime)
	case "status_bar_show_load":
		return parseBool(&s.StatusBarShowLoad)
	case "show_git_status":
		return parseBool(&s.ShowGitStatus)
	case "status_bar_show_label":
		return parseBool(&s.StatusBarShowLabel)
	case "duplicate_separator":
		s.DuplicateSeparator = value
	case "duplicate_strategy":
		s.DuplicateStrategy = value
	case "duplicate_suffix_text":
		s.DuplicateSuffixText = value
	case "duplicate_number_padding":
		return parseInt(&s.DuplicateNumberPadding)
	case "duplicate_datetime_format":
		s.DuplicateDateTimeFormat = value
	case "duplicate_datetime_strftime":
		return parseBool(&s.DuplicateDateTimeStrftime)
	case "duplicate_datetime_use_unix":
		return parseBool(&s.DuplicateDateTimeUseUnix)
	case "duplicate_count":
		return parseInt(&s.DuplicateCount)
	case "duplicate_count_max":
		return parseInt(&s.DuplicateCountMax)
	case "copy_preserve_attributes":
		return parseBool(&s.CopyPreserveAttributes)
	case "move_preserve_attributes":
		return parseBool(&s.MovePreserveAttributes)
	case "copy_follow_symlinks":
		return parseBool(&s.CopyFollowSymlinks)
	case "move_follow_symlinks":
		return parseBool(&s.MoveFollowSymlinks)
	case "copy_auto_merge_directories":
		return parseBool(&s.CopyAutoMergeDirectories)
	case "move_auto_merge_directories":
		return parseBool(&s.MoveAutoMergeDirectories)
	case "copy_stable_symlinks":
		return parseBool(&s.CopyStableSymlinks)
	case "move_stable_symlinks":
		return parseBool(&s.MoveStableSymlinks)
	case "remote_archive_confirm_size":
		n, err := ParseByteSize(value)
		if err != nil {
			return fmt.Errorf("invalid size for %q: %w", key, err)
		}
		s.RemoteArchiveConfirmSize = n
	case "git_breach_diff_wrap":
		return parseBool(&s.GitBreachDiffWrap)
	case "compare_diff_wrap":
		return parseBool(&s.CompareDiffWrap)
	case "log_audit_cache_size":
		n, err := ParseByteSize(value)
		if err != nil {
			return fmt.Errorf("invalid size for %q: %w", key, err)
		}
		s.LogAuditCacheSize = n
	case "log_audit_disk_cache_enabled":
		return parseBool(&s.LogAuditDiskCacheEnabled)
	case "log_audit_disk_cache_size":
		n, err := ParseByteSize(value)
		if err != nil {
			return fmt.Errorf("invalid size for %q: %w", key, err)
		}
		s.LogAuditDiskCacheSize = n
	case "log_audit_disk_cache_path":
		s.LogAuditDiskCachePath = value
	case "log_audit_journal_lines":
		return parseInt(&s.LogAuditJournalLines)
	case "log_audit_follow_interval_ms":
		return parseInt(&s.LogAuditFollowIntervalMS)
	case "cloud_mount_base_dir":
		s.CloudMountBaseDir = value
	case "compress_format":
		s.CompressFormat = value
	case "open_with_command":
		s.OpenWithCommand = value
	case "mail_client":
		s.MailClient = value
	case "mail_maildir_path":
		s.MailMaildirPath = value
	case "mail_mbox_path":
		s.MailMboxPath = value
	case "mail_imap_host":
		s.MailImapHost = value
	case "mail_imap_port":
		return parseInt(&s.MailImapPort)
	case "mail_imap_mailbox":
		s.MailImapMailbox = value
	case "mail_imap_starttls":
		return parseBool(&s.MailImapStartTLS)
	case "rsync_copy_contents":
		return parseBool(&s.RsyncCopyContents)
	case "rsync_archive":
		return parseBool(&s.RsyncArchive)
	case "rsync_compress":
		return parseBool(&s.RsyncCompress)
	case "rsync_delete":
		return nil // earlier versions wrote it; --delete is never remembered any more
	case "rsync_dry_run":
		return parseBool(&s.RsyncDryRun)
	case "sed_regex":
		return parseBool(&s.SedRegex)
	case "sed_extended_regex":
		return parseBool(&s.SedExtendedRegex)
	case "sed_case_insensitive":
		return parseBool(&s.SedCaseInsensitive)
	case "sed_global":
		return parseBool(&s.SedGlobal)
	case "sed_backup":
		return parseBool(&s.SedBackup)
	case "search_engine":
		s.SearchEngine = value
	case "search_shell_patterns":
		return parseBool(&s.SearchShellPatterns)
	case "search_case_sensitive":
		return parseBool(&s.SearchCaseSensitive)
	case "search_skip_hidden":
		return parseBool(&s.SearchSkipHidden)
	case "log_level":
		s.LogLevel = value
	case "log_category_fileops":
		return parseBool(&s.LogCategoryFileOps)
	case "log_category_permissions":
		return parseBool(&s.LogCategoryPermissions)
	case "log_category_archive":
		return parseBool(&s.LogCategoryArchive)
	case "log_category_textops":
		return parseBool(&s.LogCategoryTextOps)
	case "log_category_rsync":
		return parseBool(&s.LogCategoryRsync)
	case "log_category_remote":
		return parseBool(&s.LogCategoryRemote)
	case "log_category_shell":
		return parseBool(&s.LogCategoryShell)
	case "log_category_firewall":
		return parseBool(&s.LogCategoryFirewall)
	case "hide_activity_log_fallback_notice":
		return parseBool(&s.HideActivityLogFallbackNotice)
	case "firewall_default_direction":
		s.FirewallDefaultDirection = value
	case "firewall_default_action":
		s.FirewallDefaultAction = value
	case "firewall_default_protocol":
		s.FirewallDefaultProtocol = value
	case "label_1_name":
		s.Label1Name = value
	case "label_2_name":
		s.Label2Name = value
	case "label_3_name":
		s.Label3Name = value
	case "label_4_name":
		s.Label4Name = value
	case "label_5_name":
		s.Label5Name = value
	case "label_6_name":
		s.Label6Name = value
	case "label_7_name":
		s.Label7Name = value
	case "label_8_name":
		s.Label8Name = value
	case "label_9_name":
		s.Label9Name = value
	case "consigliere_provider":
		s.ConsigliereProvider = value
	case "consigliere_api_key_file":
		s.ConsigliereAPIKeyFile = value
	case "consigliere_anthropic_api_key_file":
		s.ConsigliereAnthropicAPIKeyFile = value
	case "consigliere_openai_api_key_file":
		s.ConsigliereOpenAIAPIKeyFile = value
	case "consigliere_deepseek_api_key_file":
		s.ConsigliereDeepSeekAPIKeyFile = value
	case "consigliere_gemini_api_key_file":
		s.ConsigliereGeminiAPIKeyFile = value
	case "consigliere_custom_api_key_file":
		s.ConsigliereCustomAPIKeyFile = value
	case "consigliere_ollama_base_url":
		s.ConsigliereOllamaBaseURL = value
	case "consigliere_custom_base_url":
		s.ConsigliereCustomBaseURL = value
	case "consigliere_model":
		s.ConsigliereModel = value
	case "consigliere_effort":
		s.ConsigliereEffort = value
	case "consigliere_anthropic_model":
		s.ConsigliereAnthropicModel = value
	case "consigliere_openai_model":
		s.ConsigliereOpenAIModel = value
	case "consigliere_deepseek_model":
		s.ConsigliereDeepSeekModel = value
	case "consigliere_gemini_model":
		s.ConsigliereGeminiModel = value
	case "consigliere_ollama_model":
		s.ConsigliereOllamaModel = value
	case "consigliere_custom_model":
		s.ConsigliereCustomModel = value
	case "consigliere_anthropic_effort":
		s.ConsigliereAnthropicEffort = value
	case "consigliere_openai_effort":
		s.ConsigliereOpenAIEffort = value
	case "consigliere_deepseek_effort":
		s.ConsigliereDeepSeekEffort = value
	case "consigliere_gemini_effort":
		s.ConsigliereGeminiEffort = value
	case "consigliere_ollama_effort":
		s.ConsigliereOllamaEffort = value
	case "consigliere_custom_effort":
		s.ConsigliereCustomEffort = value
	case "consigliere_anthropic_context_tier":
		s.ConsigliereAnthropicContextTier = value
	case "consigliere_openai_context_tier":
		s.ConsigliereOpenAIContextTier = value
	case "consigliere_deepseek_context_tier":
		s.ConsigliereDeepSeekContextTier = value
	case "consigliere_gemini_context_tier":
		s.ConsigliereGeminiContextTier = value
	case "consigliere_ollama_context_tier":
		s.ConsigliereOllamaContextTier = value
	case "consigliere_custom_context_tier":
		s.ConsigliereCustomContextTier = value
	case "consigliere_hardcore_mode":
		return parseBool(&s.ConsigliereHardcoreMode)
	default:
		return fmt.Errorf("unknown key %q", key)
	}
	return nil
}

// ConsigliereModelFor and ConsigliereEffortFor return the override
// actually in force for provider — the one ConsigliereAnthropicModel/
// ConsigliereAnthropicEffort-style field matching it, never the
// deprecated shared ConsigliereModel/ConsigliereEffort (see their own
// doc comment). "" (the provider's own built-in default) for a
// provider name none of these recognize.
func (s Settings) ConsigliereModelFor(provider string) string {
	switch provider {
	case "anthropic":
		return s.ConsigliereAnthropicModel
	case "openai":
		return s.ConsigliereOpenAIModel
	case "deepseek":
		return s.ConsigliereDeepSeekModel
	case "gemini":
		return s.ConsigliereGeminiModel
	case "ollama":
		return s.ConsigliereOllamaModel
	case "custom":
		return s.ConsigliereCustomModel
	default:
		return ""
	}
}

func (s Settings) ConsigliereEffortFor(provider string) string {
	switch provider {
	case "anthropic":
		return s.ConsigliereAnthropicEffort
	case "openai":
		return s.ConsigliereOpenAIEffort
	case "deepseek":
		return s.ConsigliereDeepSeekEffort
	case "gemini":
		return s.ConsigliereGeminiEffort
	case "ollama":
		return s.ConsigliereOllamaEffort
	case "custom":
		return s.ConsigliereCustomEffort
	default:
		return ""
	}
}

// SetConsigliereModelFor and SetConsigliereEffortFor are
// ConsigliereModelFor/ConsigliereEffortFor's own write side — a no-op
// for a provider name neither recognizes.
func (s *Settings) SetConsigliereModelFor(provider, value string) {
	switch provider {
	case "anthropic":
		s.ConsigliereAnthropicModel = value
	case "openai":
		s.ConsigliereOpenAIModel = value
	case "deepseek":
		s.ConsigliereDeepSeekModel = value
	case "gemini":
		s.ConsigliereGeminiModel = value
	case "ollama":
		s.ConsigliereOllamaModel = value
	case "custom":
		s.ConsigliereCustomModel = value
	}
}

func (s *Settings) SetConsigliereEffortFor(provider, value string) {
	switch provider {
	case "anthropic":
		s.ConsigliereAnthropicEffort = value
	case "openai":
		s.ConsigliereOpenAIEffort = value
	case "deepseek":
		s.ConsigliereDeepSeekEffort = value
	case "gemini":
		s.ConsigliereGeminiEffort = value
	case "ollama":
		s.ConsigliereOllamaEffort = value
	case "custom":
		s.ConsigliereCustomEffort = value
	}
}

// ConsigliereAPIKeyFileFor and SetConsigliereAPIKeyFileFor are
// ConsigliereModelFor/SetConsigliereModelFor's own counterpart for the
// plain-text API key file tier — no "ollama" case at all (it needs no
// key, see consigliereProviderNeedsNoKey's own doc comment), so both
// simply return/ignore "" for it, the same as any other provider name
// neither recognizes.
func (s Settings) ConsigliereAPIKeyFileFor(provider string) string {
	switch provider {
	case "anthropic":
		return s.ConsigliereAnthropicAPIKeyFile
	case "openai":
		return s.ConsigliereOpenAIAPIKeyFile
	case "deepseek":
		return s.ConsigliereDeepSeekAPIKeyFile
	case "gemini":
		return s.ConsigliereGeminiAPIKeyFile
	case "custom":
		return s.ConsigliereCustomAPIKeyFile
	default:
		return ""
	}
}

func (s *Settings) SetConsigliereAPIKeyFileFor(provider, value string) {
	switch provider {
	case "anthropic":
		s.ConsigliereAnthropicAPIKeyFile = value
	case "openai":
		s.ConsigliereOpenAIAPIKeyFile = value
	case "deepseek":
		s.ConsigliereDeepSeekAPIKeyFile = value
	case "gemini":
		s.ConsigliereGeminiAPIKeyFile = value
	case "custom":
		s.ConsigliereCustomAPIKeyFile = value
	}
}

// ConsigliereContextTierFor and SetConsigliereContextTierFor are
// ConsigliereModelFor/SetConsigliereModelFor's own counterpart for the
// Machiavelli Mode context-size tier — "" for a provider name none of
// these recognize, same as the raw stored value for any provider that
// has never had a tier chosen (meaning "max", see
// ConsigliereAnthropicContextTier's own doc comment).
func (s Settings) ConsigliereContextTierFor(provider string) string {
	switch provider {
	case "anthropic":
		return s.ConsigliereAnthropicContextTier
	case "openai":
		return s.ConsigliereOpenAIContextTier
	case "deepseek":
		return s.ConsigliereDeepSeekContextTier
	case "gemini":
		return s.ConsigliereGeminiContextTier
	case "ollama":
		return s.ConsigliereOllamaContextTier
	case "custom":
		return s.ConsigliereCustomContextTier
	default:
		return ""
	}
}

func (s *Settings) SetConsigliereContextTierFor(provider, value string) {
	switch provider {
	case "anthropic":
		s.ConsigliereAnthropicContextTier = value
	case "openai":
		s.ConsigliereOpenAIContextTier = value
	case "deepseek":
		s.ConsigliereDeepSeekContextTier = value
	case "gemini":
		s.ConsigliereGeminiContextTier = value
	case "ollama":
		s.ConsigliereOllamaContextTier = value
	case "custom":
		s.ConsigliereCustomContextTier = value
	}
}

// consigliereModelEffortKeyFor builds the "consigliere_<provider>_model"/
// "..._effort" config key for provider — field, not model, covers both
// ("model" or "effort") — shared by the Options screen's own
// optionSpec.key values and MigrateLegacyConsigliereModelEffort below,
// so the two can't drift into naming the same setting two different
// ways.
func consigliereModelEffortKeyFor(provider, field string) string {
	return "consigliere_" + provider + "_" + field
}

// MigrateLegacyConsigliereModelEffort moves a still-present
// consigliere_model/consigliere_effort value (see ConsigliereModel's
// own doc comment on why those two are deprecated) into whichever
// provider was selected when the file holding them was last saved —
// the one meaningful interpretation of a value that used to apply to
// "whatever provider is selected" before each provider got its own
// field — then removes both legacy lines from userPath so this is a
// true one-time migration, not a value that keeps reasserting itself
// over a since-chosen per-provider override on every later run. A
// legacy value is only ever copied into the new field when that field
// is still unset — never overwrites a per-provider override the user
// already made since.
//
// No-op (and no disk write) when neither legacy field actually holds a
// value — overwhelmingly the common case once migrated once, or for
// anyone who started on a version that never had the old shared
// fields at all.
func MigrateLegacyConsigliereModelEffort(s *Settings, userPath string) {
	if s.ConsigliereModel == "" && s.ConsigliereEffort == "" && s.ConsigliereAPIKeyFile == "" {
		return
	}

	provider := s.ConsigliereProvider
	if s.ConsigliereModel != "" && s.ConsigliereModelFor(provider) == "" {
		s.SetConsigliereModelFor(provider, s.ConsigliereModel)
		if userPath != "" {
			_ = SetKey(userPath, consigliereModelEffortKeyFor(provider, "model"), s.ConsigliereModel)
		}
	}
	if s.ConsigliereEffort != "" && s.ConsigliereEffortFor(provider) == "" {
		s.SetConsigliereEffortFor(provider, s.ConsigliereEffort)
		if userPath != "" {
			_ = SetKey(userPath, consigliereModelEffortKeyFor(provider, "effort"), s.ConsigliereEffort)
		}
	}
	// ConsigliereAPIKeyFile is the exact same deprecated-shared-field
	// shape as ConsigliereModel/ConsigliereEffort above, just for the
	// plain-text key tier instead — folded into this same migration
	// rather than a second exported function and call site, see this
	// func's own name (left as-is: renaming it now would just be
	// churn for every call site, and "Model/Effort" is still the main
	// case this exists for).
	if s.ConsigliereAPIKeyFile != "" && s.ConsigliereAPIKeyFileFor(provider) == "" {
		s.SetConsigliereAPIKeyFileFor(provider, s.ConsigliereAPIKeyFile)
		if userPath != "" {
			_ = SetKey(userPath, consigliereModelEffortKeyFor(provider, "api_key_file"), s.ConsigliereAPIKeyFile)
		}
	}

	s.ConsigliereModel = ""
	s.ConsigliereEffort = ""
	s.ConsigliereAPIKeyFile = ""
	if userPath != "" {
		_ = UnsetKey(userPath, "consigliere_model")
		_ = UnsetKey(userPath, "consigliere_effort")
		_ = UnsetKey(userPath, "consigliere_api_key_file")
	}
}

// Load reads systemPath then userPath (see ParseFile — either may not
// exist) and merges them onto DefaultSettings key-by-key: user values
// override system values, which override the built-in defaults — the
// two-tier merge the package doc describes. Every parse warning from
// either file, plus one for each key/value apply rejects, is returned
// for the caller to surface (see cmd/breakthrough); none of them stop
// the merge — an unreadable or malformed config should degrade to
// defaults, not prevent the program from starting.
// Delegates to LoadWithOrigins (see origin.go) and discards the origin
// map — the merge itself is identical either way, and keeping one
// implementation means the two can't drift into disagreeing about which
// tier won.
func Load(systemPath, userPath string) (Settings, []string) {
	s, _, warnings := LoadWithOrigins(systemPath, userPath)
	return s, warnings
}

// sortedKeys returns values' own keys in sorted order — used to give
// the merge (and therefore the warnings it produces) a deterministic
// order, since ranging a map directly wouldn't have one.
func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SetKey updates key's value in path's own "key = value" file,
// preserving every other line — comments, ordering, blank lines —
// exactly as it was: an existing assignment line for key is replaced in
// place; if none exists, "key = value" is appended. Where a hand-edited
// file sets key more than once, the last line is the one that counts
// (see UnsetKey), so that one is replaced and the others go. The file and its
// parent directory are created if they don't exist yet (e.g. the user's
// config directory on a first run — see UserDir). Written via a temp
// file plus rename in the same directory, so a crash mid-write can't
// leave a half-written config behind.
func SetKey(path, key, value string) error {
	lines, err := readConfigLines(path)
	if err != nil {
		return err
	}

	assignment := key + " = " + value
	kept := make([]string, 0, len(lines)+1)
	at := -1 // where in kept the assignment goes
	for _, line := range lines {
		if assignsKey(line, key) {
			if at >= 0 {
				kept = slices.Delete(kept, at, at+1)
			}
			at = len(kept)
			line = assignment
		}
		kept = append(kept, line)
	}
	if at < 0 {
		kept = append(kept, assignment)
	}

	return writeConfigLines(path, kept)
}

// assignsKey reports whether line is an active (not commented-out)
// assignment to key.
func assignsKey(line, key string) bool {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "#") {
		return false
	}
	k, _, ok := strings.Cut(line, "=")
	return ok && strings.TrimSpace(k) == key
}

// UnsetKey removes key's own assignment line from path, preserving
// every other line exactly as it was — SetKey's counterpart, and what
// the Options screen's own "reset to default" runs.
//
// Removing the line rather than writing the built-in default back is
// the whole point: this file is only the *user* tier, so deleting the
// key lets the value fall back through the tiers to a system-wide
// setting where an administrator provided one, and only to the built-in
// default where nobody did (see Origin's own doc comment). Writing the
// built-in default as an active line instead would silently pin it,
// overriding a system default that "reset" should have restored.
//
// Removes every assignment for key, not just the first: a hand-edited
// file can legitimately contain the same key twice (the last one wins
// during the merge — see ParseFile, which builds a map), and leaving a
// stale earlier one behind would make the reset look like it silently
// failed. Commented-out lines are left untouched — they set nothing, and
// they're exactly the documentation DefaultFileTemplate put there.
//
// A missing file, or a key that isn't in it, is success with nothing to
// do — "make sure this key isn't set here" is already true.
func UnsetKey(path, key string) error {
	lines, err := readConfigLines(path)
	if err != nil {
		return err
	}

	kept := make([]string, 0, len(lines))
	removed := false
	for _, line := range lines {
		if assignsKey(line, key) {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	if !removed {
		return nil // nothing set here to begin with — don't rewrite the file for no reason
	}
	return writeConfigLines(path, kept)
}

// EnsureUserFile creates path with DefaultFileTemplate's own
// commented-out listing of every setting if it doesn't exist yet, and
// does nothing at all if it does.
//
// Called before handing the file to an external editor (see
// internal/ui's Options screen), so someone opening their config for
// the first time gets the full set of available settings to read and
// uncomment rather than an empty buffer with no clue what's valid.
// Never touches an existing file: whatever is in there is the user's,
// including deliberate deletions.
func EnsureUserFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return writeConfigLines(path, strings.Split(strings.TrimRight(DefaultFileTemplate(), "\n"), "\n"))
}

// readConfigLines reads path into individual lines, treating a missing
// file as an empty one — the shared front half of SetKey/UnsetKey.
//
// Drops the trailing empty element Split produces from the file's own
// final newline, so callers can append without landing after a blank
// line and writeConfigLines can re-add exactly one terminator.
func readConfigLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
	case os.IsNotExist(err):
		return nil, nil
	default:
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

// writeConfigLines writes lines to path as a newline-terminated file,
// creating the parent directory if needed — the shared back half of
// SetKey/UnsetKey/EnsureUserFile.
//
// Atomic, and keeping a symlinked config a symlink, see
// session.WriteFileAtomic. An existing file keeps its permissions.
func writeConfigLines(path string, lines []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return session.WriteFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), perm)
}
