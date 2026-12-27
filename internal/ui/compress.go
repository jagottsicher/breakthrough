package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/archive"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
)

// Compress and Extract: real archive creation and unpacking, both
// always through a real external tool (zip/unzip/tar/gzip/bzip2/xz/
// zstd/7z/unrar) — never a reimplementation of any compression
// algorithm, the same "shell out to the real tool" principle already
// used for Rsync and Sed Replace. Deliberately separate from
// internal/archive (which only ever browses/lists/extracts specific
// members of an already-open archive in pure Go): this is "the whole
// archive, in one step", reachable directly from plain browsing without
// ever entering it.

const compressPage = "compress"

// compressState holds the Compress dialog's widgets, in-progress form
// values, the bottom bar's own cancel-segment range, and the
// backgrounded job/queue (see compressjob.go).
type compressState struct {
	Form            *tview.Form
	FormatField     *tview.DropDown
	OutputNameField *tview.InputField
	PreviewView     *tview.TextView
	Spacer          *tview.Box
	CancelBtn       *tview.Button
	ApplyBtn        *tview.Button
	Buttons         *tview.Flex
	TitleBar        *tview.TextView
	ContentLayout   *tview.Flex
	Layout          *tview.Flex
	Targets         []string
	FormatIndex     int
	OutputName      string
	CancelSpan      buttonBarSpan
	Job             *compressJob
	Queue           []compressRequest
}

// archiveFormat is one Compress/Extract format this app offers.
type archiveFormat struct {
	label string // shown in the Format dropdown
	ext   string // appended to the typed output name, e.g. ".tar.gz"

	// compressTools/extractTools are the real binaries each direction
	// needs, checked with checkTools before either ever runs — kept
	// separate (not one merged list) so having zip but not unzip still
	// leaves Compress fully working, and vice versa.
	compressTools []string
	extractTools  []string

	// compress/extract build the real shell command line for each
	// direction. Arguments are passed in already shell-quoted (see
	// shellQuoteArg), so neither function needs to know anything about
	// quoting itself.
	compress func(out string, targets []string) string
	extract  func(archive, destDir string) string

	// matches reports whether lower (an already-lowercased path) is this
	// format's own extension — used by archiveFormatFor to recognize an
	// existing file as extractable.
	matches func(lower string) bool

	// extractOnly marks a format Extract can open but Compress can never
	// create — RAR, specifically: unrar (extraction) is freeware, but
	// creating a real .rar needs the proprietary rar binary, which this
	// app has no business depending on or encouraging. compressibleFormats
	// filters these out of the Compress dialog's own Format dropdown and
	// its Options-screen default picker; archiveFormatFor (Extract's own
	// lookup) sees every format regardless, extractOnly included.
	extractOnly bool
}

// pipedCompress and pipedExtract build "tar | tool" and "tool | tar". A
// pipe's own exit code is only that of its last command, so a file tar
// could not read, or a corrupt archive gzip complained about, would pass
// as a success: both sides therefore report theirs on descriptor 3.
//
// Run by sh explicitly: the user's own shell, which runs the command, may
// not understand any of this (fish, csh).
func pipedCompress(tool, out string, targets []string) string {
	// The archive is created first, since that changes the modification
	// time of a directory tar may be about to read.
	const script = `out=$1 tool=$2; shift 2; : >"$out" || exit 1
codes=$({ { tar -cf - "$@" 3>&-; echo $? >&3; } | "$tool" >"$out" 3>&-; echo $? >&3; } 3>&1)
case $codes in *[1-9]*) exit 1;; esac`
	return "sh -c " + shellQuoteArg(script) + " sh " + out + " " + tool + " " + strings.Join(targets, " ")
}

func pipedExtract(tool, archive, destDir string) string {
	// 141 is SIGPIPE: tar may stop reading at the end-of-archive mark, with
	// some padding still to come.
	const script = `
codes=$({ { "$2" -dc "$1" 3>&-; code=$?; [ $code = 141 ] || echo $code >&3; } | tar -xf - -C "$3" >&2 3>&-; echo $? >&3; } 3>&1)
case $codes in *[1-9]*) exit 1;; esac`
	return "sh -c " + shellQuoteArg(script) + " sh " + archive + " " + tool + " " + destDir
}

// archiveFormats is every Compress/Extract format, in the order the
// Format dropdown offers them (minus whichever are extractOnly — see
// compressibleArchiveFormats) — every extension internal/archive also
// recognizes for browsing (zip, tar, tar.gz, tar.bz2, tar.xz, 7z, rar),
// plus tar.zst, which that package can't read back at all (no zstd
// decompressor in Go's own standard library, nor any Go support at all
// for creating one): a real zstd binary handles both directions here
// exactly like any of the others.
//
// Every tar-based compressed format pipes a plain tar through the one
// real compressor binary for that extension (see pipedCompress/
// pipedExtract), rather than relying on tar's own bundled "-z"/"-j"/
// "-J"/"--zstd": those vary by which tar is actually installed — GNU tar
// only has "--zstd" since 1.31, OpenBSD's not at all — while the pipe
// works identically everywhere, and lets checkTools name exactly the one
// binary that's missing.
func archiveFormats() []archiveFormat {
	return []archiveFormat{
		{
			label:         "zip (.zip)",
			ext:           ".zip",
			compressTools: []string{"zip"},
			extractTools:  []string{"unzip"},
			compress: func(out string, targets []string) string {
				return "zip -r " + out + " " + strings.Join(targets, " ")
			},
			extract: func(archive, destDir string) string {
				return "unzip -o " + archive + " -d " + destDir
			},
			matches: func(lower string) bool { return strings.HasSuffix(lower, ".zip") },
		},
		{
			label:         "tar (.tar)",
			ext:           ".tar",
			compressTools: []string{"tar"},
			extractTools:  []string{"tar"},
			compress: func(out string, targets []string) string {
				return "tar -cf " + out + " " + strings.Join(targets, " ")
			},
			extract: func(archive, destDir string) string {
				return "tar -xf " + archive + " -C " + destDir
			},
			matches: func(lower string) bool { return strings.HasSuffix(lower, ".tar") },
		},
		{
			label:         "tar.gz (.tar.gz, .tgz)",
			ext:           ".tar.gz",
			compressTools: []string{"tar", "gzip"},
			extractTools:  []string{"gzip", "tar"},
			compress: func(out string, targets []string) string {
				return pipedCompress("gzip", out, targets)
			},
			extract: func(archive, destDir string) string {
				return pipedExtract("gzip", archive, destDir)
			},
			matches: func(lower string) bool {
				return strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz")
			},
		},
		{
			label:         "tar.bz2 (.tar.bz2, .tbz2)",
			ext:           ".tar.bz2",
			compressTools: []string{"tar", "bzip2"},
			extractTools:  []string{"bzip2", "tar"},
			compress: func(out string, targets []string) string {
				return pipedCompress("bzip2", out, targets)
			},
			extract: func(archive, destDir string) string {
				return pipedExtract("bzip2", archive, destDir)
			},
			matches: func(lower string) bool {
				return strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tbz2") || strings.HasSuffix(lower, ".tbz")
			},
		},
		{
			label:         "tar.xz (.tar.xz, .txz)",
			ext:           ".tar.xz",
			compressTools: []string{"tar", "xz"},
			extractTools:  []string{"xz", "tar"},
			compress: func(out string, targets []string) string {
				return pipedCompress("xz", out, targets)
			},
			extract: func(archive, destDir string) string {
				return pipedExtract("xz", archive, destDir)
			},
			matches: func(lower string) bool {
				return strings.HasSuffix(lower, ".tar.xz") || strings.HasSuffix(lower, ".txz")
			},
		},
		{
			label:         "tar.zst (.tar.zst, .tzst)",
			ext:           ".tar.zst",
			compressTools: []string{"tar", "zstd"},
			extractTools:  []string{"zstd", "tar"},
			compress: func(out string, targets []string) string {
				return pipedCompress("zstd", out, targets)
			},
			extract: func(archive, destDir string) string {
				return pipedExtract("zstd", archive, destDir)
			},
			matches: func(lower string) bool {
				return strings.HasSuffix(lower, ".tar.zst") || strings.HasSuffix(lower, ".tzst")
			},
		},
		sevenZipFormat(),
		{
			label: "rar (.rar) — extract only",
			ext:   ".rar",
			// No compressTools, and no compress closure at all (left
			// nil): this format never reaches Compress in the first
			// place (see extractOnly/compressibleArchiveFormats), so
			// there's nothing for checkTools to check, or compress to
			// build a command line for.
			// `-y` auto-confirms the handful of unrar prompts a real
			// archive can otherwise trigger (e.g. its own path already
			// existing) — see extractSevenZip's own `-y` for the same
			// reason. Trailing separator on destDir (unrar's own own
			// syntax for "extract into exactly this directory", the
			// same requirement extractRar in internal/archive already
			// documents) is appended by runExtract's own caller, not
			// here — see its own doc comment.
			extract: func(archivePath, destDir string) string {
				return "unrar x -y " + archivePath + " " + destDir + "/"
			},
			matches:     func(lower string) bool { return strings.HasSuffix(lower, ".rar") },
			extractOnly: true,
		},
	}
}

// sevenZipFormat is archiveFormats' own ".7z" entry, split out since it
// needs to resolve which real binary is actually on $PATH (7z, 7za, or
// 7zr — see archive.SevenZipBinary, shared with internal/archive's own
// browse-into-archive feature rather than a second, possibly drifting
// copy of that same three-name search order) before it can build
// either direction's own command line. Falls back to the plain "7z"
// name when none of the three is found — checkTools then reports that
// exact name as missing, the same clear, actionable error every other
// format's own missing tool already gets.
func sevenZipFormat() archiveFormat {
	bin, err := archive.SevenZipBinary()
	if err != nil {
		bin = "7z"
	}
	return archiveFormat{
		label:         "7z (.7z)",
		ext:           ".7z",
		compressTools: []string{bin},
		extractTools:  []string{bin},
		compress: func(out string, targets []string) string {
			return bin + " a " + out + " " + strings.Join(targets, " ")
		},
		extract: func(archivePath, destDir string) string {
			return bin + " x -y -o" + destDir + " " + archivePath
		},
		matches: func(lower string) bool { return strings.HasSuffix(lower, ".7z") },
	}
}

// compressibleArchiveFormats is archiveFormats filtered down to what
// Compress's own Format dropdown (and the Options screen's matching
// default picker) should actually offer — every format Extract
// recognizes, minus whichever ones are extractOnly (RAR, specifically
// — see its own doc comment in archiveFormats). archiveFormatFor
// (Extract's own lookup, by file extension rather than dropdown index)
// deliberately keeps reading the full, unfiltered archiveFormats
// instead: an extractOnly format is exactly as real an archive to
// Extract as any other, just never one Compress can create.
func compressibleArchiveFormats() []archiveFormat {
	all := archiveFormats()
	out := make([]archiveFormat, 0, len(all))
	for _, f := range all {
		if !f.extractOnly {
			out = append(out, f)
		}
	}
	return out
}

// archiveFormatID is one archiveFormat's own stable identifier for
// config.Settings.CompressFormat — ext with its leading "." stripped
// ("zip", "tar.gz", ...), rather than label (which also carries every
// recognized extension in parentheses, not a stable machine-readable
// value) or the slice index itself (not stable across a reorder of
// archiveFormats).
func archiveFormatID(f archiveFormat) string {
	return strings.TrimPrefix(f.ext, ".")
}

// archiveFormatIndexByID returns formats' own index whose
// archiveFormatID matches id, or 0 (zip, archiveFormats' own first
// entry) if id is empty, stale (a format this build no longer offers),
// or otherwise unrecognized — the same forgiving, unvalidated-at-load-
// time handling every other enum setting already gets (see e.g.
// FindColorScheme's own fallback).
func archiveFormatIndexByID(formats []archiveFormat, id string) int {
	for i, f := range formats {
		if archiveFormatID(f) == id {
			return i
		}
	}
	return 0
}

// archiveFormatFor reports which archiveFormats entry path's own
// extension matches (case-insensitively), if any — Extract's own way
// of recognizing a file as an archive at all, independent of
// internal/archive's own, narrower Classify (see this file's own
// package doc comment on why the two are separate).
func archiveFormatFor(path string) (archiveFormat, bool) {
	lower := strings.ToLower(path)
	for _, f := range archiveFormats() {
		if f.matches(lower) {
			return f, true
		}
	}
	return archiveFormat{}, false
}

// shellQuoteArg wraps s in single quotes for safe use inside a real
// shell command line — the same POSIX sh idiom (and the same escaping)
// internal/rsync's own shellQuote already uses for exactly this reason;
// duplicated here rather than exported and shared, since it's a
// three-line, fully self-contained utility and internal/rsync has no
// other reason to be a dependency of internal/ui.
func shellQuoteArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// checkTools reports a clear, actionable error naming every one of
// names that isn't on $PATH, or nil if all of them are — checked
// before either Compress or Extract ever runs a real command, so a
// format whose tool isn't installed (zstd and xz especially, absent by
// default on plenty of systems, macOS included) fails with "install
// this" rather than a shell's own, less legible "command not found"
// buried in whatever output already scrolled past.
func checkTools(names []string) error {
	var missing []string
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%s not found on $PATH — install it first (e.g. via apt/dnf/pacman on Linux, or Homebrew on macOS)", strings.Join(missing, ", "))
}

// openCompress is the context menu's "Compress…", and (through the "j"
// chord's own "jc" — see keymap.go) the keyboard's action: archives the
// current selection (one file, several files, or a whole directory —
// selectedOrCurrentPaths, the same target set Copy/Cut/Multiply already
// use) into a new file right beside it, via a real external tool
// chosen from the Format dropdown, or — once a split is active — into
// the other pane's own directory instead (see runCompress), the same
// default Extract already uses (see splitPartner).
//
// The active panel itself (where the selection actually lives) has to
// be local: there is no remote source path yet — compressing a
// selection that lives on a remote connection would first need to
// download all of it, the same larger, separate scope
// enterRemoteArchive's own "browse into a remote archive" already
// carved out for itself rather than folding into this feature. The
// *destination* may be remote, though — see runCompressToRemote.
func (r *Root) openCompress() {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	if r.panel.remote != nil {
		r.showError(fmt.Errorf("compress: this panel must be local (the destination pane may be remote, once a split is active)"))
		return
	}
	targets := r.selectedOrCurrentPaths()
	if len(targets) == 0 {
		return
	}

	r.compress.Targets = targets
	r.compress.FormatIndex = archiveFormatIndexByID(compressibleArchiveFormats(), r.settings.CompressFormat)
	r.compress.OutputName = defaultCompressOutputName(targets, r.panel.path)
	r.renderCompressForm()
	r.renderCompressPreview()

	// 11 rows: Target/Format/Output name (3, all height 1) + 2 rows of
	// itemPadding between them + 2 rows of the Form's own top/bottom
	// border padding (7) + Preview (1) + Spacer (1) + Buttons (1) + the
	// title bar's own row (1) — the same derivation newDuplicateForm's
	// own doc comment spells out in full for its own, larger form.
	width, height := 70, 11
	_, _, screenWidth, screenHeight := r.GetRect()
	if width > screenWidth-4 {
		width = screenWidth - 4
	}
	if height > screenHeight-4 {
		height = screenHeight - 4
	}
	x := (screenWidth - width) / 2
	y := (screenHeight - height) / 2
	r.compress.Layout.SetRect(x, y, width, height)
	r.showOverlay(compressPage, r.compress.Layout)
}

// defaultCompressOutputName picks Compress's own starting "Output name"
// — the single target's own base name for exactly one target (the
// common case: "compress this one folder"), or the current directory's
// own name for several at once (the same "name it after where they
// live" convention a real GUI file manager's own "compress N items"
// already follows), falling back to the generic "archive" only once
// currentDir itself has no meaningful name of its own (the filesystem
// root).
func defaultCompressOutputName(targets []string, currentDir string) string {
	if len(targets) == 1 {
		return filepath.Base(targets[0])
	}
	if base := filepath.Base(currentDir); base != "" && base != "." && base != string(filepath.Separator) {
		return base
	}
	return "archive"
}

// newCompressForm builds the (initially empty) Compress form — called
// once from NewRoot; renderCompressForm populates it fresh on every
// open, the same reasoning newDuplicateForm's own doc comment gives.
func (r *Root) newCompressForm() *tview.Form {
	f := tview.NewForm()
	f.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			r.hideOverlay()
			return nil
		}
		return event
	})
	return f
}

// renderCompressForm (re)builds compress.Form's own items: Target
// (read-only, the same duplicateTargetsLabel wording Multiply's own
// identical field already uses — nothing about naming a target set is
// specific to either dialog), Format, and Output name.
func (r *Root) renderCompressForm() {
	r.compress.Form.Clear(true)

	r.compress.Form.AddTextView("Target", duplicateTargetsLabel(r.compress.Targets), 0, 1, true, false)

	formats := compressibleArchiveFormats()
	labels := make([]string, len(formats))
	for i, f := range formats {
		labels[i] = f.label
	}
	dd := tview.NewDropDown().SetLabel("Format").SetOptions(labels, func(_ string, index int) {
		if index < 0 || index >= len(formats) || index == r.compress.FormatIndex {
			return
		}
		r.compress.FormatIndex = index
		r.renderCompressPreview()
	})
	dd.SetCurrentOption(r.compress.FormatIndex)
	styleDropDown(dd, r.theme)
	r.compress.FormatField = dd
	r.compress.Form.AddFormItem(dd)

	nameField := tview.NewInputField().SetLabel("Output name").SetText(r.compress.OutputName)
	nameField.SetChangedFunc(func(v string) {
		r.compress.OutputName = v
		r.renderCompressPreview()
	})
	// Tab on the form's own last field would otherwise just wrap back
	// to Format instead of ever reaching compress.CancelBtn/
	// compress.ApplyBtn — the identical, real, previously-unfixed gap
	// newConnectForm's own doc comment already found and fixed for the
	// Connect dialog: without this, the whole button row was reachable
	// only by mouse (feature_upgrades.txt Befund 8's own "compress.go/
	// duplicate.go" follow-up note). Set fresh here, in
	// renderCompressForm, rather than once in newCompressForm: this
	// field is itself rebuilt fresh on every open.
	nameField.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyTab {
			r.app.SetFocus(r.compress.CancelBtn)
			return nil
		}
		return event
	})
	r.compress.OutputNameField = nameField
	r.compress.Form.AddFormItem(nameField)
}

// newCompressPreviewView builds compress.PreviewView once, from NewRoot
// — the same "plain, read-only TextView sibling of the Form, never one
// of its own items" shape newDuplicatePreviewView's own doc comment
// explains in full (a TextView added as a Form item needs an explicit
// height or tview substitutes a 5-row default).
func (r *Root) newCompressPreviewView() *tview.TextView {
	v := tview.NewTextView()
	v.SetBorderPadding(0, 0, 1, 0)
	return v
}

// renderCompressPreview shows the exact file name Compress would
// create right now — the typed Output name plus the selected Format's
// own extension, recomputed on every keystroke and every Format change
// so neither one can silently disagree with what "Compress" is about
// to do.
func (r *Root) renderCompressPreview() {
	if r.compress.PreviewView == nil {
		return
	}
	format := compressibleArchiveFormats()[r.compress.FormatIndex]
	name := strings.TrimSpace(r.compress.OutputName)
	if name == "" {
		r.compress.PreviewView.SetText("Preview: (enter an output name)")
		return
	}
	r.compress.PreviewView.SetText("Preview: " + name + format.ext)
}

// newCompressButtons builds compress.Form's own action row once, from
// NewRoot — the same Cancel/action button pair newDuplicateButtons
// already establishes.
func (r *Root) newCompressButtons() *tview.Flex {
	r.compress.CancelBtn = tview.NewButton("Cancel").SetSelectedFunc(r.hideOverlay)
	r.compress.ApplyBtn = tview.NewButton("Compress").SetSelectedFunc(r.runCompress)
	r.compress.CancelBtn.SetInputCapture(spaceAlsoActivates(r.hideOverlay))
	r.compress.ApplyBtn.SetInputCapture(spaceAlsoActivates(r.runCompress))

	// Tab/Backtab cycle between the two buttons and back into the form
	// (nameField's own forward Tab is the other half of this — see
	// renderCompressForm's own doc comment); Escape always cancels.
	// Wrapping forward goes through compress.Form.SetFocus(0) then
	// r.app.SetFocus(r.compress.Form), not a direct
	// r.app.SetFocus(r.compress.FormatField) — naming the field
	// directly would leave compress.Form's own internal focusedElement
	// counter stale, the same real bug connectdialog.go's own
	// connect.ConnectBtn.SetExitFunc found and fixed first (see its own
	// doc comment for the full tview.Form internals).
	r.compress.CancelBtn.SetExitFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyTab:
			r.app.SetFocus(r.compress.ApplyBtn)
		case tcell.KeyBacktab:
			r.app.SetFocus(r.compress.OutputNameField)
		case tcell.KeyEscape:
			r.hideOverlay()
		}
	})
	r.compress.ApplyBtn.SetExitFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyTab:
			r.compress.Form.SetFocus(0)
			r.app.SetFocus(r.compress.Form)
		case tcell.KeyBacktab:
			r.app.SetFocus(r.compress.CancelBtn)
		case tcell.KeyEscape:
			r.hideOverlay()
		}
	})

	return tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.compress.CancelBtn, 0, 1, false).
		AddItem(r.compress.ApplyBtn, 0, 1, false)
}

// newCompressLayout wraps compress.TitleBar above compress.ContentLayout
// — the same widget/layout split newDuplicateLayout already establishes.
func (r *Root) newCompressLayout() *tview.Flex {
	r.compress.TitleBar = newPlainTitleBar("Compress")
	r.compress.ContentLayout = r.newCompressContentLayout()
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.compress.TitleBar, 1, 0, false).
		AddItem(r.compress.ContentLayout, 0, 1, true)
}

// newCompressContentLayout stacks compress.Form (7 rows: 3 items, 2 rows
// of itemPadding between them, 2 rows of the Form's own border padding
// — the same derivation newDuplicateContentLayout's own doc comment
// spells out in full), compress.PreviewView, compress.Spacer, and
// compress.Buttons.
func (r *Root) newCompressContentLayout() *tview.Flex {
	layout := tview.NewFlex().SetDirection(tview.FlexRow)
	layout.AddItem(r.compress.Form, 7, 0, true)
	layout.AddItem(r.compress.PreviewView, 1, 0, false)
	layout.AddItem(r.compress.Spacer, 1, 0, false)
	layout.AddItem(r.compress.Buttons, 1, 0, false)
	return layout
}

// compressTargetName is one compress target's own name, as it should
// appear in the shell command line run with cmd.Dir already set to
// destDir (see runCompress) — target's own base name for an ordinary
// file or subdirectory, or "." for the one case that base name would be
// wrong: target *is* destDir itself, reached by selecting the current
// directory as a whole via the cursor sitting on ".." (see
// Panel.CurrentRowPath's own doc comment on why that row's path is the
// current directory, not its parent). "bt-verify-dir" (the directory's
// own name) doesn't exist as an entry *inside* "bt-verify-dir" itself —
// a real, live-tested failure ("zip warning: name not matched") this
// case needs "." for instead, the same relative name a real shell
// prompt would use to mean "everything right here".
//
// A name starting with "-" would be read as an option — for tar that
// includes "--checkpoint-action=exec=…", so merely compressing somebody
// else's folder could run a command — and one starting with "@" as a file
// list (7z, bsdtar). "./" in front keeps either a plain name for every
// tool.
func compressTargetName(target, destDir string) string {
	if target == destDir {
		return "."
	}
	name := filepath.Base(target)
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "@") {
		return "./" + name
	}
	return name
}

// compressTargetArgs is every target as format's own compress takes it,
// shell-quoted. If the archive is being written somewhere inside one of
// the targets, tar is told to leave it out: it would otherwise read its
// own growing output and fail with "file changed as we read it" (zip and
// 7z notice by themselves).
func compressTargetArgs(format archiveFormat, targets []string, sourceDir, outPath string) []string {
	var args []string
	for _, t := range targets {
		rel, err := filepath.Rel(t, outPath)
		if format.compressTools[0] == "tar" && err == nil && filepath.IsLocal(rel) {
			pattern := compressTargetName(t, sourceDir) + "/" + rel
			args = append(args, shellQuoteArg("--exclude="+tarPatternEscaper.Replace(pattern)))
		}
	}
	for _, t := range targets {
		args = append(args, shellQuoteArg(compressTargetName(t, sourceDir)))
	}
	return args
}

// tarPatternEscaper keeps a real file name literal in tar's --exclude.
var tarPatternEscaper = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// runCompress is compress.Buttons' own "Compress": refuses an empty
// name, checks the chosen format's own required tools, then either
// hands the real command line straight to compressjob.go's own
// background engine (see startCompressJob) — the same "runs behind the
// scenes, the tab re-renders once it's done" shape Copy/Cut/Paste
// already have — or, once a split is active and the other pane is a
// remote connection, routes through runCompressToRemote instead (see
// its own doc comment).
//
// destPanel is the split partner's own panel once a split is active
// (the same default extractCurrentArchive already uses — see
// splitPartner), or r.panel itself otherwise: "compress into the other
// pane" only where there's a genuine "other pane" to mean, exactly the
// existing "no split, no guessing" reasoning defaultRsyncDestination's
// own doc comment already gives.
func (r *Root) runCompress() {
	format := compressibleArchiveFormats()[r.compress.FormatIndex]
	name := strings.TrimSpace(r.compress.OutputName)
	if name == "" {
		r.showError(fmt.Errorf("compress: an output name is required"))
		return
	}

	// Self-adapting, per the user's own explicit request that this
	// follow the same shape Duplicate's own settings already have (see
	// applyDuplicateSelection's own doc comment): whichever format is
	// actually used becomes the new sticky default, through the exact
	// same optionSpec.apply the Options screen itself uses.
	id := archiveFormatID(format)
	if opt, ok := optionSpecByKey("compress_format"); ok {
		opt.apply(r, id)
	}

	sourceDir := r.panel.path
	destPanel := r.panel
	if partnerIdx, ok := r.splitPartner(); ok {
		destPanel = r.tabs[partnerIdx]
	}
	outputName := name + format.ext

	if err := checkTools(format.compressTools); err != nil {
		r.showError(fmt.Errorf("compress: %w", err))
		return
	}

	if destPanel.remote != nil {
		r.runCompressToRemote(format, outputName, sourceDir, destPanel)
		return
	}

	destDir := destPanel.path
	outPath := filepath.Join(destDir, outputName)
	if _, err := os.Stat(outPath); err == nil {
		r.showError(fmt.Errorf("compress: %s already exists — pick a different name", filepath.Base(outPath)))
		return
	}

	names := compressTargetArgs(format, r.compress.Targets, sourceDir, outPath)
	// outPath, not just outputName: cmd.Dir (set to sourceDir — see
	// reallyStartCompressJob) has to stay the *source* directory so the
	// target names above resolve correctly, so the archive's own
	// destination — sourceDir itself, or a different local pane's own
	// directory once a split is active — needs its full path spelled
	// out instead of relying on cmd.Dir to supply it.
	command := format.compress(shellQuoteArg(outPath), names)

	r.hideOverlay()
	r.startCompressJob(compressRequest{
		command:    command,
		errContext: "compress",
		verb:       "Compressing",
		label:      filepath.Base(outPath),
		destDir:    destDir,
		workDir:    sourceDir,
	})
}

// runCompressToRemote is runCompress' own remote-destination path:
// compresses locally into a throwaway temp file (no real shell command
// can write directly to an SFTP path), then, once that succeeds,
// uploads it to destPanel's own remote directory (see
// compressRequest.onSuccess) — its own separate background stage, with
// its own "Uploading" status-bar entry, rather than one job silently
// doing two unrelated things. Refuses up front, before compressing
// anything, if a file already exists at the remote destination — the
// same "never silently overwrite" refusal the local path already
// makes, just checked with transferSide.exists instead of os.Stat.
func (r *Root) runCompressToRemote(format archiveFormat, outputName, sourceDir string, destPanel *Panel) {
	remote := destPanel.remote
	destSide := transferSide{client: remote}
	destPath := destSide.join(destPanel.path, outputName)
	if destSide.exists(destPath) {
		r.showError(fmt.Errorf("compress: %s already exists on %s — pick a different name", outputName, destPanel.remoteConn.Label()))
		return
	}

	tempPath, err := newCompressTempFile(format.ext)
	if err != nil {
		r.showError(fmt.Errorf("compress: %w", err))
		return
	}

	names := compressTargetArgs(format, r.compress.Targets, sourceDir, tempPath)
	command := format.compress(shellQuoteArg(tempPath), names)

	r.hideOverlay()
	r.startCompressJob(compressRequest{
		command:    command,
		errContext: "compress",
		verb:       "Compressing",
		label:      outputName,
		workDir:    sourceDir,
		onSuccess: func(r *Root) {
			r.startCompressUpload(tempPath, destPanel, destPath, outputName)
		},
	})
}

// newCompressTempFile reserves a real, unique temporary path for a
// compress-to-remote stage's own local staging copy, then removes it
// again immediately — this only ever needs the *name*, never the
// (empty) file os.CreateTemp itself creates: zip in particular treats
// an already-existing target as an archive to update rather than
// create fresh, which an empty, invalid placeholder file would only
// confuse. The same real, unique-name-then-remove idiom
// downloadRemoteToTemp's own os.CreateTemp call establishes, just
// without that one's own subsequent write.
func newCompressTempFile(ext string) (string, error) {
	f, err := os.CreateTemp("", "breakthrough-compress-*"+ext)
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return name, nil
}

// startCompressUpload is runCompressToRemote's own follow-on stage,
// started only once the local compress itself has actually succeeded
// (see its own onSuccess) — runs uploadCompressedFile in the
// background, then reloads whichever tab shows destPanel's own
// directory once the upload succeeds.
func (r *Root) startCompressUpload(localPath string, destPanel *Panel, destPath, label string) {
	remote := destPanel.remote
	r.startCompressJob(compressRequest{
		errContext: "compress",
		verb:       "Uploading",
		label:      label,
		goFunc:     func(context.Context) error { return uploadCompressedFile(localPath, remote, destPath) },
		onSuccess: func(r *Root) {
			r.forEachTab(func(p *Panel) {
				if p.remote == remote && p.path == destPanel.path {
					r.showError(p.load(p.path))
				}
			})
		},
	})
}

// uploadCompressedFile is startCompressUpload's own synchronous core —
// split out so a test can call it directly against a fake
// remotefs.Client, without needing to run the enclosing background job
// machinery at all (the same reasoning watchAndWaitRsync's own doc
// comment in rsyncjob.go gives for its identical split — this project's
// own tests never run a real Application event loop, and
// reallyStartCompressGoFunc's own r.app.QueueUpdateDraw call needs one
// to mean anything for a job that's actually still in flight).
//
// Uploads localPath to destPath via copyTransferItem (the same
// recursive local↔remote transfer primitive Copy/Cut/Paste's own
// remote engine already uses — see remotepaste.go's own package doc
// comment), and removes the local staging copy regardless of outcome —
// its only reason to exist was to get uploaded.
func uploadCompressedFile(localPath string, remote remotefs.Client, destPath string) error {
	defer func() { _ = os.Remove(localPath) }()
	var skipped []transferSkip
	_, err := copyTransferItem(transferSide{}, transferSide{client: remote}, localPath, destPath, &skipped)
	return err
}

// extractCurrentArchive is the context menu's "Extract"/"Extract,
// delete original", and (through the "j" chord's own "je"/"jE" — see
// keymap.go) the keyboard's action: unpacks the archive currently under
// the cursor with a real external tool (see archiveFormatFor), into
// either the archive's own directory or, if a split is currently
// active, the other pane's own current directory — the same "the other
// pane is the destination once a split exists" default Rsync/Compare
// already use (see splitPartner), rather than asking every time. Runs
// in the background (see startCompressJob) exactly like Compress —
// finishCompressJob reloads whichever tab(s) show destDir once it's
// actually done, so there is no "toOtherPane" branch to reload one
// place or another synchronously here any more.
//
// The archive itself has to sit on a local panel: there is no remote
// source path yet, the same scope limit openCompress' own doc comment
// explains in full. The *destination* may be remote, once a split is
// active and the other pane is a connected tab — see
// extractCurrentArchiveToRemote.
//
// deleteOriginal, once extraction has actually succeeded, moves the
// original archive to the Trash (never a hard delete outright — see
// deleteExtractedArchive for what happens if that fails).
func (r *Root) extractCurrentArchive(deleteOriginal bool) {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	if r.panel.remote != nil {
		r.showError(fmt.Errorf("extract: this panel must be local (the destination pane may be remote, once a split is active)"))
		return
	}
	_, archivePath, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}
	format, ok := archiveFormatFor(archivePath)
	if !ok {
		r.showError(fmt.Errorf("extract: %s is not a recognized archive format", filepath.Base(archivePath)))
		return
	}

	destPanel := r.panel
	if partnerIdx, ok := r.splitPartner(); ok {
		destPanel = r.tabs[partnerIdx]
	}

	if err := checkTools(format.extractTools); err != nil {
		r.showError(fmt.Errorf("extract: %w", err))
		return
	}

	if destPanel.remote != nil {
		r.extractCurrentArchiveToRemote(format, archivePath, destPanel, deleteOriginal)
		return
	}

	destDir := destPanel.path
	command := format.extract(shellQuoteArg(archivePath), shellQuoteArg(destDir))
	req := compressRequest{
		command:    command,
		errContext: fmt.Sprintf("extract %s", filepath.Base(archivePath)),
		verb:       "Extracting",
		label:      filepath.Base(archivePath),
		destDir:    destDir,
	}
	if deleteOriginal {
		req.deleteOriginal = archivePath
	}
	r.checkThenExtract(req, archivePath)
}

// checkThenExtract starts req, but asks first if that would overwrite
// anything: every extract command here replaces existing files silently.
// Finding out means listing the archive, which for a compressed tar reads
// all of it, so that runs as a job of its own ahead of the real one.
func (r *Root) checkThenExtract(req compressRequest, archivePath string) {
	var existing []string
	var listErr error
	r.startCompressJob(compressRequest{
		errContext: req.errContext,
		verb:       "Checking",
		label:      req.label,
		goFunc: func(context.Context) error {
			existing, listErr = existingExtractTargets(archivePath, req.destDir)
			return nil // a listing that fails is a question below, not a failed job
		},
		onSuccess: func(r *Root) {
			if listErr == nil && len(existing) == 0 {
				r.startCompressJob(req)
				return
			}
			question := extractOverwriteMessage(req, existing, listErr)
			if r.confirmPending() {
				// There is only one such dialog, and the user may be about
				// to answer what it is asking right now.
				r.showBackgroundError(fmt.Errorf("%s: not started, another question was still open. %s Start it again to answer", req.errContext, question))
				return
			}
			r.openConfirm(question, "Yes, extract", func() { r.startCompressJob(req) })
		},
	})
}

// existingExtractTargets returns the top-level names in the archive that
// already exist in destDir.
func existingExtractTargets(archivePath, destDir string) ([]string, error) {
	entries, err := archive.List(archivePath)
	if err != nil {
		return nil, err
	}
	var existing []string
	seen := make(map[string]bool)
	for _, e := range entries {
		name, _, _ := strings.Cut(strings.TrimPrefix(path.Clean("/"+e.Path), "/"), "/")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if _, err := os.Lstat(filepath.Join(destDir, name)); err == nil {
			existing = append(existing, name)
		}
	}
	return existing, nil
}

func extractOverwriteMessage(req compressRequest, existing []string, listErr error) string {
	switch {
	case listErr != nil:
		return fmt.Sprintf("Can't tell whether %s would overwrite files in %s. Extract anyway?", req.label, filepath.Base(req.destDir))
	case len(existing) == 1:
		return fmt.Sprintf("%q already exists in %s. Extract and overwrite?", existing[0], filepath.Base(req.destDir))
	default:
		return fmt.Sprintf("%d items (%q, …) already exist in %s. Extract and overwrite?", len(existing), existing[0], filepath.Base(req.destDir))
	}
}

// extractCurrentArchiveToRemote is extractCurrentArchive's own remote-
// destination path: extracts locally into a throwaway temp directory
// (no real shell command can write directly to an SFTP path), then,
// once that succeeds, uploads what it produced into destPanel's own
// remote directory (see startExtractUpload) — its own separate
// background stage, with its own "Uploading" status-bar entry, rather
// than one job silently doing two unrelated things.
func (r *Root) extractCurrentArchiveToRemote(format archiveFormat, archivePath string, destPanel *Panel, deleteOriginal bool) {
	tempDir, err := os.MkdirTemp("", "breakthrough-extract-*")
	if err != nil {
		r.showError(fmt.Errorf("extract: %w", err))
		return
	}

	command := format.extract(shellQuoteArg(archivePath), shellQuoteArg(tempDir))
	r.startCompressJob(compressRequest{
		command:    command,
		errContext: fmt.Sprintf("extract %s", filepath.Base(archivePath)),
		verb:       "Extracting",
		label:      filepath.Base(archivePath),
		onSuccess: func(r *Root) {
			r.startExtractUpload(tempDir, destPanel, archivePath, deleteOriginal)
		},
	})
}

// startExtractUpload is extractCurrentArchiveToRemote's own follow-on
// stage: runs uploadExtractedTree in the background, then, once it
// succeeds, reloads whichever tab shows destPanel's own directory and
// runs deleteOriginal's own Trash step — only now that the whole
// extraction has actually landed on the real remote destination, the
// same "only after a real success" guarantee the local path already
// gives.
func (r *Root) startExtractUpload(tempDir string, destPanel *Panel, archivePath string, deleteOriginal bool) {
	remote := destPanel.remote
	var skipped []transferSkip
	r.startCompressJob(compressRequest{
		errContext: fmt.Sprintf("extract %s", filepath.Base(archivePath)),
		verb:       "Uploading",
		label:      filepath.Base(archivePath),
		goFunc: func(context.Context) (err error) {
			skipped, err = uploadExtractedTree(tempDir, destPanel)
			return err
		},
		onSuccess: func(r *Root) {
			r.forEachTab(func(p *Panel) {
				if p.remote == remote && p.path == destPanel.path {
					r.showError(p.load(p.path))
				}
			})
			if len(skipped) > 0 {
				// The archive is the only place those links still exist.
				msg := fmt.Sprintf("extract %s: %d symlink(s) could not be transferred", filepath.Base(archivePath), len(skipped))
				if deleteOriginal {
					msg += ", the archive was kept"
				}
				r.showError(errors.New(msg))
				return
			}
			if deleteOriginal {
				r.deleteExtractedArchive(archivePath)
			}
		},
	})
}

// uploadExtractedTree is startExtractUpload's own synchronous core —
// split out so a test can call it directly against a fake
// remotefs.Client, the same reasoning uploadCompressedFile's own doc
// comment gives.
//
// Uploads every entry directly inside tempDir into destPanel's own
// remote directory via copyTransferItem — one call per top-level
// entry, never the temp directory itself, which would try to create
// destPanel's own already-existing directory anew and fail outright.
// Every entry is checked for a remote conflict before any of them are
// actually uploaded, so a name collision partway through never leaves
// the remote destination half-extracted. tempDir is removed afterward
// regardless of outcome — its only reason to exist was to get
// uploaded. Returns the symlinks copyTransferItem left out.
func uploadExtractedTree(tempDir string, destPanel *Panel) (skipped []transferSkip, err error) {
	defer func() { _ = os.RemoveAll(tempDir) }()
	local := transferSide{}
	dest := transferSide{client: destPanel.remote}
	children, err := local.list(tempDir)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if dest.exists(dest.join(destPanel.path, child.Name)) {
			return nil, fmt.Errorf("%s already exists on %s", child.Name, destPanel.remoteConn.Label())
		}
	}
	for _, child := range children {
		srcPath := local.join(tempDir, child.Name)
		destPath := dest.join(destPanel.path, child.Name)
		if _, err := copyTransferItem(local, dest, srcPath, destPath, &skipped); err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}

// deleteExtractedArchive is extractCurrentArchive's own "delete
// original" half, split out so it only ever runs after extraction has
// already succeeded — moves archivePath to the Trash, the same
// reversible-by-default choice moveSelectionToTrash already makes for
// "d" elsewhere in this app. If that fails outright (trash
// unavailable, or the move itself errors), this does not just silently
// leave the archive behind: it asks, explicitly naming that the
// fallback is a real, permanent delete, before ever doing one — the
// same "irreversible actions must be clearly flagged and confirmed"
// principle openRemoveConfirm's own confirmation already follows.
//
// Reloads whichever open tab shows archivePath's own directory by path
// (see forEachTab) rather than blindly reloading r.panel — this now
// always runs well after a backgrounded Extract has finished (see
// finishCompressJob), by which point the user is free to have switched
// to a different tab, so "the current panel" and "the archive's own
// former directory" are no longer guaranteed to be the same thing.
func (r *Root) deleteExtractedArchive(archivePath string) {
	sourceDir := filepath.Dir(archivePath)
	reloadSource := func() {
		r.forEachTab(func(p *Panel) {
			if p.path == sourceDir {
				r.showError(p.load(p.path))
			}
		})
	}

	dir, err := r.trashDir()
	if err == nil {
		var target string
		target, err = fsops.MoveToTrash(archivePath, dir)
		if err == nil {
			_ = r.labels.Rehome(archivePath, target) // best-effort — see reallyMoveToTrash's own doc comment
			r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("moved extracted archive %q to trash", archivePath))
			reloadSource()
			return
		}
	}
	r.openPurgeConfirm(
		fmt.Sprintf("Moving %q to Trash failed (%v) — delete it completely instead?", filepath.Base(archivePath), err),
		func() {
			if err := fsops.PurgeCompletely(archivePath); err != nil {
				r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("delete extracted archive %q: %v", archivePath, err))
				r.showError(err)
				return
			}
			_ = r.labels.Delete(archivePath)
			r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("permanently deleted extracted archive %q", archivePath))
			reloadSource()
		},
	)
}
