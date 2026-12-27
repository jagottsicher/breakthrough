package ui

import (
	"fmt"
	"os"
	"strconv"

	"github.com/gdamore/tcell/v2"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/apikey"
	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/mail"
)

// The Options screen's own catalogue: which settings it offers, how
// they're grouped into categories, and — per setting — how to read the
// value currently in force and how to put a new one into effect.
//
// Deliberately a data table rather than hand-built UI per setting: the
// screen itself (see optionsscreen.go) then knows nothing about any
// individual setting, so adding one is a single entry here rather than
// a new widget, a new click zone and a new persistence call scattered
// across three places.
//
// Every apply below goes through whatever path already existed for that
// setting — setShowHidden, applyColorScheme, and so on — rather than
// writing to r.settings and persisting directly. That's the rule that
// keeps the Options screen and the context menu's own "Globals" toggles
// from drifting into doing subtly different things to the same value.

// optionChoice is one selectable value for a KindEnum setting: the
// literal written to the config file, plus how it reads on screen.
type optionChoice struct {
	value string
	label string
}

// optionSpec is one editable setting as the Options screen sees it.
//
// key ties it back to config.SettingDocs (the canonical list of
// recognized keys) — kind, the default, and the one-line summary all
// come from there rather than being repeated here, so this table only
// carries what's genuinely UI-side: the display label, the longer help
// text, how to read and write the live value, and the enum choices
// where the set isn't fixed at compile time.
type optionSpec struct {
	key   string
	label string

	// help is the full explanation the info popup shows (see
	// Root.showOptionInfo). Longer and more concrete than
	// config.SettingDoc.Summary, which has to stay a single line
	// because it's also a comment in the generated config file.
	help string

	// restartHint marks a setting whose new value can't take effect
	// until the next start. Shown next to the value, because a setting
	// that silently appears to do nothing is worse than one that says
	// when it will.
	restartHint bool

	// value reads what's currently in force, as the literal that would
	// be written to a config file. Read from the live application state
	// (the panel's own flags, r.settings) rather than from disk — those
	// are what the user is actually looking at.
	value func(*Root) string

	// apply puts a new value into effect and persists it. Takes the same
	// literal form value returns.
	apply func(*Root, string)

	// choices lists the selectable values for a KindEnum setting, or is
	// nil for every other kind. A function rather than a fixed slice
	// because color_scheme's own set depends on which scheme files are
	// present right now (see Root.colorSchemes).
	choices func(*Root) []optionChoice

	// section, when non-empty, groups this option under a labeled
	// subsection within its own category, rather than a separate
	// top-level category of its own — per the user's own explicit
	// request that a related cluster of settings (Copy & Move, and
	// later Duplicate) subdivide the category it conceptually belongs
	// under instead of costing its own vertical tab. A subsection header
	// is inserted in the settings table wherever an option's own section
	// differs from the option right before it (see
	// optionCategoryDisplayRows) — so every option belonging to the same
	// subsection must sit contiguously in the category's own options
	// slice, and the *first* option in any category must always have an
	// empty section (see renderOptions' own doc comment on why row 0
	// specifically can never be a header).
	section string

	// labelBackground, when non-nil, tints this row's own label-column
	// cell background — currently only the nine color-label name
	// options (see labelNameOptions), each in its own label's actual
	// color, so the field you'd rename to "Teal" is visibly the teal
	// one rather than requiring a trip to the "zl" picker first just to
	// tell them apart. Nil for every other option, the overwhelming
	// majority, which keep the table's ordinary background.
	labelBackground func(*Root) tcell.Color

	// secretAction, when non-nil, marks this row as a credential entry
	// point rather than an ordinary value: activateOptionRow calls it
	// instead of toggling/cycling/editing in place, and this row is
	// never routed through apply(string)/persistSetting at all —
	// exactly the point, since persistSetting writes straight into the
	// user's own plain-text config file, which is precisely what the
	// encrypted tier (internal/apikey) exists to avoid for a secret
	// typed in here. key still identifies the row (for the "offered
	// more than once" check), but deliberately has no
	// config.SettingDocs entry of its own — see
	// TestOptionCatalogMatchesSettingDocs' own secretAction exemption.
	secretAction func(*Root)

	// action, when non-nil, marks this row as a one-off triggered
	// action rather than an ordinary value — activateOptionRow calls
	// it instead of toggling/cycling/editing in place, the same
	// "dispatch differently, don't route through apply/persistSetting"
	// shape secretAction already establishes, just for a plain action
	// (e.g. Log Holepunch's own "Clear disk cache") rather than a
	// credential entry point specifically. key still identifies the
	// row, but deliberately has no config.SettingDocs entry of its own
	// — see TestOptionCatalogMatchesSettingDocs' own exemption for
	// both this and secretAction. An action expected to actually
	// delete something is responsible for confirming itself (see
	// r.openConfirm) before doing it; this field carries no
	// confirmation of its own the way confirmEnable does for a KindBool
	// row, since not every action needs one.
	action func(*Root)

	// pathCompletion marks a KindString row whose editOptionValue
	// dialog should offer Tab path completion (see
	// completeOptionsInputPath) instead of Tab's own default meaning
	// there, "cancel without applying" — every other row keeps that
	// default; this is scoped to just the rows that opt in, the same
	// way secretAction only changes activateOptionRow's dispatch for
	// the rows that set it. Also gates editOptionValue's own commit-
	// time validation (see validateOptionsInputPath): a non-empty
	// value must resolve to a real, existing regular file.
	pathCompletion bool

	// confirmEnable, when non-empty, marks a KindBool row that must be
	// confirmed before switching it from false to true — currently
	// only Machiavelli Mode (consigliere_hardcore_mode). Turning it
	// back off stays immediate, the same as every other boolean here;
	// only the riskier direction asks first. activateOptionRow shows
	// this text via openScrollAcknowledgeNotice (see scrollacknowledge.go)
	// instead of toggling in place — a warning real enough to need
	// confirming at all is long enough to want scrolled through, not
	// just reflexively accepted the way a short openConfirm question
	// would let it be.
	confirmEnable string

	// emptyMeansDefault marks a KindString row without choices (editOptionValue,
	// not cycleOptionChoice) where "" is itself a meaningful, applicable
	// value — "use the built-in default" — rather than editOptionValue's
	// own ordinary default of treating a cleared field as "nothing
	// typed, leave the old value alone" (right for a path or a
	// required value, wrong here: a real, reported gap left Model/
	// Effort with no way back to "" once something else had been typed
	// in, since clearing the field and pressing Enter silently did
	// nothing at all).
	emptyMeansDefault bool

	// visible, when non-nil, decides whether this row is shown at all in
	// the Options screen's own rendered table — currently only the AI
	// Consigliere rows whose relevance depends on which provider is
	// selected (the base-URL rows, and the two API-key rows, which
	// Ollama needs neither of). Deliberately checked only where rows are
	// listed for RENDERING (optionCategoryDisplayRows) — never at
	// key-based lookup against the config package's own full catalog
	// (settingValueByKey, and the schema-coverage tests that iterate
	// cat.options directly), which must keep resolving every row
	// regardless of which provider happens to be selected right now, or
	// a hidden row's own setting would silently stop being reachable by
	// key even though its value is still very much in force.
	// optionRowByKey (test-only) is a deliberate exception: it returns a
	// row NUMBER, meant to be fed straight into activateOptionRow/
	// optionAtRow, so it has to resolve against the same filtered
	// display those use, not the full catalog. Nil (the default) means
	// always visible, same as every row before this field existed.
	visible func(*Root) bool
}

// doc returns the config-package metadata for this setting — its kind,
// built-in default and one-line summary. The second result is false for
// a key config.SettingDocs doesn't know, which
// TestOptionCatalogMatchesSettingDocs pins as impossible.
func (o optionSpec) doc() (config.SettingDoc, bool) {
	return config.FindSettingDoc(o.key)
}

// optionCategory is one entry in the Options screen's own left-hand
// list, and the group of settings its right-hand pane then shows.
type optionCategory struct {
	name    string
	options []optionSpec
}

// withSection stamps opt with section (see optionSpec.section's own doc
// comment) — a small wrapper rather than a field on boolOption/
// intOption themselves, since only a handful of settings actually
// belong to a subsection and every constructor gaining an extra,
// almost-always-empty parameter would read worse than wrapping the few
// call sites that need it.
func withSection(section string, opt optionSpec) optionSpec {
	opt.section = section
	return opt
}

// withPathCompletion stamps opt with pathCompletion (see optionSpec's
// own doc comment) — the same small wrapper shape withSection already
// establishes for a field only a handful of options ever set.
func withPathCompletion(opt optionSpec) optionSpec {
	opt.pathCompletion = true
	return opt
}

// withConfirmEnable marks a KindBool optionSpec as needing the given
// warning confirmed before it's turned on (see optionSpec.confirmEnable's
// own doc comment) — currently only Machiavelli Mode.
func withConfirmEnable(opt optionSpec, warning string) optionSpec {
	opt.confirmEnable = warning
	return opt
}

// withVisible stamps opt with visible (see optionSpec.visible's own
// doc comment) — the same small wrapper shape withSection/
// withPathCompletion/withConfirmEnable already establish for a field
// only a handful of options ever set.
func withVisible(opt optionSpec, visible func(*Root) bool) optionSpec {
	opt.visible = visible
	return opt
}

// consigliereProviderIs builds a visible func for the common case of a
// row that only applies to one specific Provider value — the base-URL
// rows below.
func consigliereProviderIs(provider string) func(*Root) bool {
	return func(r *Root) bool { return r.settings.ConsigliereProvider == provider }
}

// consigliereModelOptionFor and consigliereEffortOptionFor build one
// provider's own "Model"/"Effort" row — six of each, one per provider,
// every one visible only while Provider is actually set to it (see
// withVisible/consigliereProviderIs), the same shape the Ollama/Custom
// base-URL rows already establish for "only this one provider cares
// about this row" — so exactly one Model row and one Effort row are
// ever shown at a time, even though there are twelve underneath. Twelve
// real, separate config keys (see
// config.ConsigliereAnthropicModel's own doc comment) rather than one
// shared field was a real, reported bug: switching Provider used to
// leave the previous provider's own override showing — confusingly
// live, as if still deliberately chosen — under the new provider too.
//
// noBuiltinDefault is "custom"'s own case: every other provider
// substitutes its own Default*Model constant when this is "" (see
// firstNonEmptyConsigliereModel), but "custom" has none of its own at
// all, so its help text says so instead of naming one.
func consigliereModelOptionFor(provider, providerLabel string, noBuiltinDefault bool) optionSpec {
	help := fmt.Sprintf("Overrides the %s provider's own built-in default model ID.\n\n"+
		"The list is fetched live from the provider's own API — once a key is "+
		"available (see the \"API key\" rows below) — the first time this "+
		"category is opened or Provider changes, then cached for the rest of "+
		"this run. \"(default: ...)\" is always offered too, even before that "+
		"fetch finishes or if it fails.", providerLabel)
	if noBuiltinDefault {
		help = fmt.Sprintf("The model ID the %s provider actually receives — unlike every "+
			"other provider here, %s has no built-in default of its own at all, so "+
			"\"\" is passed through as-is rather than silently substituting some "+
			"other provider's own default.\n\n"+
			"The list is fetched live from the endpoint's own API — once a key is "+
			"available (see the \"API key\" rows below) — the first time this "+
			"category is opened or Provider changes, then cached for the rest of "+
			"this run.", providerLabel, providerLabel)
	}
	return withVisible(optionSpec{
		key:   consigliereModelEffortKeyFor(provider, "model"),
		label: "Model",
		help:  help,
		value: func(r *Root) string { return r.settings.ConsigliereModelFor(provider) },
		apply: func(r *Root, v string) {
			key := consigliereModelEffortKeyFor(provider, "model")
			if v == "" {
				// A real, reported gap: clearing this field used to do
				// nothing at all (editOptionValue's own ordinary "empty
				// means nothing typed" rule — see
				// optionSpec.emptyMeansDefault's own doc comment), with
				// no other way back to "use the built-in default" once
				// something else had been typed in. Goes through
				// resetSetting, not a bare persistSetting(key, ""): that
				// actually removes the override (see UnsetKey's own doc
				// comment on why), rather than pinning an explicit ""
				// that would permanently shadow a system-tier default an
				// administrator set.
				v = r.resetSetting(key)
			} else {
				r.persistSetting(key, v)
			}
			r.settings.SetConsigliereModelFor(provider, v)
			// A typed-in ID (or a reset back to "") may change what the
			// live list itself has to say about it — same reasoning the
			// base-URL rows' own apply already follows.
			r.refreshConsigliereModelCacheIfSelected()
		},
		choices:           func(r *Root) []optionChoice { return r.consigliereModelChoices() },
		emptyMeansDefault: true,
	}, consigliereProviderIs(provider))
}

func consigliereEffortOptionFor(provider, providerLabel string) optionSpec {
	return withVisible(optionSpec{
		key:   consigliereModelEffortKeyFor(provider, "effort"),
		label: "Effort",
		help: fmt.Sprintf("Overrides the selected model's own default reasoning effort for "+
			"the %s provider — \"effort\" for Anthropic, \"reasoning_effort\" for "+
			"every OpenAI-compatible one (OpenAI, DeepSeek, Gemini, Ollama, Custom).\n\n"+
			"For Anthropic and DeepSeek, the available levels come from the same "+
			"live model list as \"Model\" above, specific to whichever model is "+
			"currently selected. OpenAI's own API never reports this per model, so "+
			"its full documented set is always offered there regardless; an "+
			"unsupported level for a specific OpenAI model is rejected by the "+
			"request itself.", providerLabel),
		value: func(r *Root) string { return r.settings.ConsigliereEffortFor(provider) },
		apply: func(r *Root, v string) {
			key := consigliereModelEffortKeyFor(provider, "effort")
			if v == "" {
				// See consigliereModelOptionFor's own identical apply
				// for why this goes through resetSetting rather than a
				// bare persistSetting(key, "").
				v = r.resetSetting(key)
			} else {
				r.persistSetting(key, v)
			}
			r.settings.SetConsigliereEffortFor(provider, v)
			r.refreshConsigliereModelCacheIfSelected()
		},
		choices:           func(r *Root) []optionChoice { return r.consigliereEffortChoices() },
		emptyMeansDefault: true,
	}, consigliereProviderIs(provider))
}

// consigliereContextTierChoices is "" (meaning the Max tier — see
// emptyMeansDefault's own doc comment on this file's identical
// Model/Effort rows) plus the four smaller named Machiavelli Mode
// context-size tiers, offered in every provider's own "Context size"
// row — see consigliereContextTierLineCaps/consigliereContextTierDiffCaps
// in consigliere.go for what each one actually resolves to. "max" is
// deliberately not its own separate choice: "" already means exactly
// that, and a second, redundant way to select the identical behavior
// would only invite the Model/Effort rows' own since-fixed confusion
// over which of two values is actually "selected".
func consigliereContextTierChoices() []optionChoice {
	return []optionChoice{
		{value: "", label: "(default: Max)"},
		{value: "tiny", label: "Tiny"},
		{value: "small", label: "Small"},
		{value: "medium", label: "Medium"},
		{value: "large", label: "Large"},
	}
}

// consigliereContextTierOptionFor builds one provider's own "Context
// size" row — six of them, one per provider, every one visible only
// while Provider is actually set to it (see consigliereModelOptionFor's
// own identical reasoning on why this is per-provider, not a single
// shared field): a small local model behind Ollama most likely needs a
// smaller tier than Claude ever would, and switching Provider must
// never carry one provider's own choice over to another's.
func consigliereContextTierOptionFor(provider, providerLabel string) optionSpec {
	return withVisible(optionSpec{
		key:   consigliereModelEffortKeyFor(provider, "context_tier"),
		label: "Context size",
		help: fmt.Sprintf("How much actual content Machiavelli Mode forwards from "+
			"Log Holepunch, Git Breach, Firewall, Action Log, and Undertow while "+
			"talking to the %s provider — Terminal and Toolbox are unaffected "+
			"(see Machiavelli Mode's own help). Five named tiers, smallest to "+
			"largest: Tiny (3 lines/rules/entries, 3 diff lines), Small (10, 20), "+
			"Medium (25, 75), Large (40, 160), Max (50, 250 — the default, "+
			"unchanged from before this setting existed). Lower it if the model "+
			"behind %s has a small context window; a line/entry count, not a "+
			"byte or token count, so a handful of unusually long lines can still "+
			"exceed a small model's own window even at Tiny.", providerLabel, providerLabel),
		value: func(r *Root) string { return r.settings.ConsigliereContextTierFor(provider) },
		apply: func(r *Root, v string) {
			key := consigliereModelEffortKeyFor(provider, "context_tier")
			if v == "" {
				v = r.resetSetting(key)
			} else {
				r.persistSetting(key, v)
			}
			r.settings.SetConsigliereContextTierFor(provider, v)
		},
		choices:           func(r *Root) []optionChoice { return consigliereContextTierChoices() },
		emptyMeansDefault: true,
	}, consigliereProviderIs(provider))
}

// consigliereModelEffortKeyFor mirrors config's own identically named
// helper exactly — see its doc comment — kept in sync by
// TestConsigliereModelEffortKeyForMatchesConfigPackage rather than
// importing config just for a two-line string builder this package's
// own schema-coverage tests already pin against config.SettingDocs
// independently.
func consigliereModelEffortKeyFor(provider, field string) string {
	return "consigliere_" + provider + "_" + field
}

// consigliereAPIKeyFileOptionFor builds one provider's own "API key
// file (plain text)" row — five of them, one per provider that
// actually needs a key at all (no Ollama — see
// consigliereProviderNeedsNoKey's own doc comment), each visible only
// while Provider is set to it. A real, reported bug without this: a
// single shared ConsigliereAPIKeyFile field meant OpenAI and Custom
// (or any two providers) read the exact same plain-text file, so
// configuring it for one silently handed the same key to every other
// provider too — the same shared-field mistake Model/Effort's own doc
// comment already covers, just for the plain-text tier instead.
func consigliereAPIKeyFileOptionFor(provider, providerLabel string) optionSpec {
	return withVisible(withPathCompletion(optionSpec{
		key:   consigliereModelEffortKeyFor(provider, "api_key_file"),
		label: "API key file (plain text)",
		help: fmt.Sprintf("An optional path to a plain-text file holding the %s "+
			"provider's own API key — the deliberately unencrypted, opt-in tier: "+
			"protected only by this file's own permissions, nothing more. \"\" "+
			"(the default) means this tier isn't configured; a well-known "+
			"environment variable (matching the provider above) always takes "+
			"priority over it, and \"API key (encrypted)\" below is the fallback "+
			"beneath it.\n\n"+
			"Tab completes a path while typing. A non-empty value must resolve to "+
			"a real, existing file — stored as an absolute path regardless of what "+
			"was typed, so it keeps meaning the same file on a later run even if "+
			"the panel is somewhere else by then.", providerLabel),
		value: func(r *Root) string { return r.settings.ConsigliereAPIKeyFileFor(provider) },
		apply: func(r *Root, v string) {
			key := consigliereModelEffortKeyFor(provider, "api_key_file")
			if v == "" {
				v = r.resetSetting(key)
			} else {
				r.persistSetting(key, v)
			}
			r.settings.SetConsigliereAPIKeyFileFor(provider, v)
			r.refreshConsigliereModelCacheIfSelected()
		},
	}), consigliereProviderIs(provider))
}

// machiavelliModeWarning is consigliere_hardcore_mode's own
// confirmEnable text — long enough to need actually scrolling through
// in openScrollAcknowledgeNotice's own fixed-size box (see
// scrollacknowledge.go), per the user's own explicit request that a
// warning this real not be reflexively accepted via a single short
// question.
const machiavelliModeWarning = `Machiavelli Mode lets the AI Consigliere forward real content from these screens — not just the counts/metadata each sends by default — to whichever AI provider is configured above:

- Log Holepunch: the actual matched log line content.
- Git Breach: whatever diff is currently shown in Main.
- Firewall: its full ruleset.
- Action Log: the matching entries' own messages.
- Undertow: every operation's own source/target path.
- Terminal: the shell's own current visible screen content.

Real log lines, diffs, firewall rules, action log messages, transfer paths, and a terminal's own screen very often contain things you would not otherwise want to leave this machine: passwords typed into forms, API keys and session tokens, private IP addresses and internal network/VPN layout, real filesystem paths, employee or customer names, email addresses, or other personal data that happened to get written into a line (or added/removed in a diff, or shown on screen) by whatever produced it. That personal data is very often about someone who has nothing to do with you at all — a third party, such as an end user of whatever application wrote the log (a real, reported case: a name and other personal fields of someone using a web portal you merely administer) — not just your own employees, customers, or infrastructure.

Once a question is sent with this mode on, that content has already left breakthrough and gone to a third-party provider over the network. There is no way to recall it afterwards, no matter what you do here next.

Turning this back off (any time, right here in Options) only stops it from happening on the next question — it does not undo anything already sent.

Scroll down to the end of this notice, then confirm below only if you have actually read it and accept that risk yourself.`

// statusBarSegmentOption builds one Status bar toggle: like
// boolOption, but always persists under key and refreshes the status
// bar immediately on top of whatever get/set actually flips — a
// toggle that visibly changes something the moment it's pressed,
// same as every other Options toggle, rather than needing a restart
// or a manual reload to show up. Every one of these seven is a plain
// "show this segment or don't" bool with no side effect beyond the
// status bar's own next render, so this one small wrapper replaces
// what would otherwise be seven near-identical persist+refresh set
// closures.
func statusBarSegmentOption(key, label, help string, get func(*Root) bool, set func(*Root, bool)) optionSpec {
	return boolOption(key, label, help, false, get, func(r *Root, b bool) {
		set(r, b)
		r.persistSetting(key, strconv.FormatBool(b))
		r.refreshStatusBar()
	})
}

// boolOption builds the common case: a true/false setting read from and
// written through a pair of accessors.
func boolOption(key, label, help string, restartHint bool, get func(*Root) bool, set func(*Root, bool)) optionSpec {
	return optionSpec{
		key:         key,
		label:       label,
		help:        help,
		restartHint: restartHint,
		value:       func(r *Root) string { return strconv.FormatBool(get(r)) },
		apply: func(r *Root, v string) {
			// A value that doesn't parse can only come from a
			// hand-edited config file, never from this screen's own
			// toggle — ignore it rather than guessing, and leave the
			// current value alone.
			b, err := strconv.ParseBool(v)
			if err != nil {
				return
			}
			set(r, b)
		},
	}
}

// intSettingRanges is what every whole-number setting is limited to —
// generous, but excluding values that make no sense or break something
// outright: a follow interval of 0 can't drive a ticker at all, and one
// of 1 re-reads whole log files without pause.
var intSettingRanges = map[string]struct{ min, max int }{
	"chord_timeout_ms":             {100, chordTimeoutMaxMS},
	"duplicate_number_padding":     {0, 20},
	"duplicate_count":              {1, 10_000},
	"duplicate_count_max":          {1, 10_000},
	"mail_imap_port":               {0, 65_535},
	"trash_max_age_days":           {0, 36_500},
	"trash_quota_percent":          {0, 100},
	"log_audit_journal_lines":      {10, 1_000_000},
	"log_audit_follow_interval_ms": {250, 3_600_000},
}

// clampIntSetting moves n into key's own range. Clamped rather than
// rejected everywhere: the nearest usable value is closer to what was
// asked for than silently keeping an unrelated old one.
func clampIntSetting(key string, n int) int {
	limits, ok := intSettingRanges[key]
	if !ok {
		return n
	}
	return min(max(n, limits.min), limits.max)
}

// clampIntSettings applies the same ranges to settings read from a
// config file, which can say anything.
func clampIntSettings(s *config.Settings) {
	for key, field := range map[string]*int{
		"chord_timeout_ms":             &s.ChordTimeoutMS,
		"duplicate_number_padding":     &s.DuplicateNumberPadding,
		"duplicate_count":              &s.DuplicateCount,
		"duplicate_count_max":          &s.DuplicateCountMax,
		"mail_imap_port":               &s.MailImapPort,
		"trash_max_age_days":           &s.TrashMaxAgeDays,
		"trash_quota_percent":          &s.TrashQuotaPercent,
		"log_audit_journal_lines":      &s.LogAuditJournalLines,
		"log_audit_follow_interval_ms": &s.LogAuditFollowIntervalMS,
	} {
		*field = clampIntSetting(key, *field)
	}
}

// intOption builds a whole-number setting, limited to its own entry in
// intSettingRanges.
func intOption(key, label, help string, get func(*Root) int, set func(*Root, int)) optionSpec {
	return optionSpec{
		key:   key,
		label: label,
		help:  help + fmt.Sprintf("\n\nAllowed: %d to %d.", intSettingRanges[key].min, intSettingRanges[key].max),
		value: func(r *Root) string { return strconv.Itoa(get(r)) },
		apply: func(r *Root, v string) {
			n, err := strconv.Atoi(v)
			if err != nil {
				return // see boolOption's own equivalent guard
			}
			set(r, clampIntSetting(key, n))
		},
	}
}

// stringOption builds a free-text setting — editOptionValue's own
// default case already accepts arbitrary text for anything that isn't
// KindInt/KindBool/an enum, so this needs no acceptance-func wiring of
// its own the way intOption does; it exists purely so a string setting
// reads the same as every other entry in this file instead of a bare
// struct literal.
func stringOption(key, label, help string, get func(*Root) string, set func(*Root, string)) optionSpec {
	return optionSpec{
		key:   key,
		label: label,
		help:  help,
		value: get,
		apply: set,
	}
}

// optionCategories is the whole catalogue, in the order the Options
// screen lists them.
//
// A function rather than a package-level var because several entries
// close over per-Root state, and because color_scheme's own choices
// have to be re-derived whenever the available schemes change (see
// Root.reloadColorSchemes).
//
// "language" is deliberately absent: the parser accepts it, but nothing
// reads it (see config.SettingDocs, which marks it unimplemented) — a
// control that visibly does nothing is worse than no control at all. It
// still appears, clearly marked, in the generated config file, which
// documents the file format rather than what's wired up.
func optionCategories() []optionCategory {
	return []optionCategory{
		{
			name: "Appearance",
			options: []optionSpec{
				{
					key:   "color_scheme",
					label: "Color scheme",
					help: "Which color scheme the whole application uses.\n\n" +
						"Schemes are JSON files in colorschemes/ under either config directory — " +
						"your own (~/.config/breakthrough) or the system-wide one (/etc/breakthrough). " +
						"A scheme only needs to set the colors it wants to change; anything it leaves " +
						"out falls back to the built-in default.\n\n" +
						"Use \"New color scheme\" below to copy the current one and open it in your editor.",
					value: func(r *Root) string { return r.settings.ColorScheme },
					apply: func(r *Root, v string) { r.applyColorScheme(v) },
					choices: func(r *Root) []optionChoice {
						out := make([]optionChoice, 0, len(r.colorSchemes))
						for _, s := range r.colorSchemes {
							out = append(out, optionChoice{value: s.Slug, label: s.Theme.Name})
						}
						return out
					},
				},
				boolOption("show_hidden", "Show hidden files",
					"Whether dotfiles and dot-directories appear in the listing.\n\n"+
						"The same thing \".\" and the button bar's own Hide/Unhide toggle do.",
					false,
					func(r *Root) bool { return r.panel.showHidden },
					func(r *Root, b bool) { r.setShowHidden(b) },
				),
				boolOption("size_bytes", "Size as exact bytes",
					"How the Size column is written.\n\n"+
						"Off shows a rounded, human-readable shorthand (\"4.0K\", \"1.2M\"). "+
						"On shows the exact byte count, which is what you want when comparing "+
						"two files of nearly the same size.",
					false,
					func(r *Root) bool { return r.panel.sizeBytes },
					func(r *Root, b bool) { r.setSizeBytes(b) },
				),
				boolOption("mtime_unix", "Time as Unix timestamp",
					"How the time column is written.\n\n"+
						"Off shows a formatted date and time. On shows the raw Unix timestamp, "+
						"which sorts and compares unambiguously across time zones.\n\n"+
						"Applies to the modification time in a normal listing and to the deletion "+
						"time while browsing the trash.",
					false,
					func(r *Root) bool { return r.panel.mtimeUnix },
					func(r *Root, b bool) { r.setMtimeUnix(b) },
				),
				boolOption("file_icons", "Nerd Font icons",
					"Whether the type column shows a Nerd Font icon per entry "+
						"(folder, symlink, archive, a handful of languages) instead "+
						"of the plain MC-style type character.\n\n"+
						"Only shows real glyphs if your terminal is actually using a "+
						"Nerd Font — this application has no way to detect that, so "+
						"it's off by default. The \"zi\" chord and the header row's "+
						"own \"░\" button are quicker ways to try it and switch back.",
					false,
					func(r *Root) bool { return r.panel.fileIcons },
					func(r *Root, b bool) { r.setFileIcons(b) },
				),
			},
		},
		{
			name: "Status bar",
			options: []optionSpec{
				statusBarSegmentOption("status_bar_show_username", "Username",
					"Whether the current username shows in the status bar — colored "+
						"green normally, red while running as root.",
					func(r *Root) bool { return r.settings.StatusBarShowUsername },
					func(r *Root, b bool) { r.settings.StatusBarShowUsername = b },
				),
				statusBarSegmentOption("status_bar_show_mouse", "Mouse status",
					"Whether \"Mouse on\"/\"Mouse off\" shows in the status bar. This is "+
						"purely display — it doesn't affect mouse reporting itself, see the "+
						"\"om\" chord or mouse_enabled above for that.",
					func(r *Root) bool { return r.settings.StatusBarShowMouse },
					func(r *Root, b bool) { r.settings.StatusBarShowMouse = b },
				),
				statusBarSegmentOption("status_bar_show_disk", "Disk space",
					"Whether free/total disk space for the current directory's own "+
						"filesystem shows in the status bar, with the percentage used "+
						"colored green/orange/red below 80% / 80-89% / 90%+.",
					func(r *Root) bool { return r.settings.StatusBarShowDisk },
					func(r *Root, b bool) { r.settings.StatusBarShowDisk = b },
				),
				statusBarSegmentOption("status_bar_show_inodes", "Inode usage",
					"Whether used/total inode count for the current directory's own "+
						"filesystem shows in the status bar, with the same green/orange/red "+
						"scale as disk space.",
					func(r *Root) bool { return r.settings.StatusBarShowInodes },
					func(r *Root, b bool) { r.settings.StatusBarShowInodes = b },
				),
				statusBarSegmentOption("status_bar_show_kernel", "Kernel version",
					"Whether the running kernel version (\"uname -r\") shows in the status bar.",
					func(r *Root) bool { return r.settings.StatusBarShowKernel },
					func(r *Root, b bool) { r.settings.StatusBarShowKernel = b },
				),
				statusBarSegmentOption("status_bar_show_uptime", "Uptime",
					"Whether system uptime shows in the status bar, where the platform "+
						"exposes it (Linux's own /proc/uptime; quietly omitted elsewhere).",
					func(r *Root) bool { return r.settings.StatusBarShowUptime },
					func(r *Root, b bool) { r.settings.StatusBarShowUptime = b },
				),
				statusBarSegmentOption("status_bar_show_load", "Load average",
					"Whether the 1/5/15-minute load average shows in the status bar, "+
						"where the platform exposes it (Linux's own /proc/loadavg). Each "+
						"number is colored against this machine's own core count: green "+
						"below 70% of a core-worth of load per core, orange from 70%, red "+
						"at or above one core's worth of load per core.",
					func(r *Root) bool { return r.settings.StatusBarShowLoad },
					func(r *Root, b bool) { r.settings.StatusBarShowLoad = b },
				),
				statusBarSegmentOption("show_git_status", "Git status",
					"Whether the current directory's own git branch and working-tree "+
						"state show up — both in the status bar, and as its own section "+
						"in the Details sidebar (\"I\") when a directory that's part of a "+
						"git repository is selected there. Colored green when clean, "+
						"orange with anything uncommitted (staged, unstaged, or "+
						"untracked), red the moment there's a real merge conflict. "+
						"Quietly shows nothing outside a git repository.",
					func(r *Root) bool { return r.settings.ShowGitStatus },
					func(r *Root, b bool) { r.settings.ShowGitStatus = b },
				),
				statusBarSegmentOption("status_bar_show_label", "Color label",
					"Whether the cursor row's own color label shows in the status bar "+
						"— a small colored swatch plus its current display name (see the "+
						"\"zl\" chord). Quietly shows nothing while the cursor isn't on a "+
						"labeled, labelable path.",
					func(r *Root) bool { return r.settings.StatusBarShowLabel },
					func(r *Root, b bool) { r.settings.StatusBarShowLabel = b },
				),
			},
		},
		{
			name: "Behavior",
			options: []optionSpec{
				// "General" — per the user's own explicit request, this
				// first group gets a section header of its own too, the
				// same as every group after it, rather than being the one
				// unlabeled exception at the top.
				withSection("General", boolOption("restore_tabs", "Restore tabs on start",
					"Whether the tabs that were open when you last quit are reopened on the next start.\n\n"+
						"The layout is saved on a clean exit only. Starting breakthrough with an "+
						"explicit directory (\"breakthrough /some/path\") opens just that instead, "+
						"regardless of this setting.",
					true,
					func(r *Root) bool { return r.settings.RestoreTabs },
					func(r *Root, b bool) {
						r.settings.RestoreTabs = b
						r.persistSetting("restore_tabs", strconv.FormatBool(b))
					},
				)),
				withSection("General", boolOption("split_stacked", "Split view stacked",
					"How split view (\"s\") divides the window between its two panes.\n\n"+
						"Off puts them side by side, which suits a wide terminal and keeps every "+
						"row of both listings visible. On stacks them above each other, which "+
						"keeps the full column width — worth it for long filenames, or on a "+
						"terminal too narrow to halve.\n\n"+
						"\"z\" then \"o\" flips this too, without coming here.",
					false,
					func(r *Root) bool { return r.settings.SplitStacked },
					func(r *Root, b bool) { r.setSplitStacked(b) },
				)),
				withSection("General", boolOption("connection_menu_expanded", "Connection menu expanded",
					"How the \"@\"/\"gc\" connection dropdown opens.\n\n"+
						"Off (the default) shows today's compact single-label list. On opens it "+
						"as a full column table (User/@/Host-IP/Identifier) spanning the whole "+
						"terminal width instead of just the active panel.\n\n"+
						"\"<\"/\">\" on the dropdown's own title bar flips this too, without "+
						"coming here.",
					false,
					func(r *Root) bool { return r.settings.ConnectionMenuExpanded },
					func(r *Root, b bool) { r.setConnectionMenuExpanded(b) },
				)),
				withSection("General", boolOption("mouse_enabled", "Mouse reporting",
					"Whether clicks and drags work in breakthrough at all.\n\n"+
						"On (the default) lets you click, drag, and scroll — but it also hands "+
						"every mouse event to breakthrough instead of your terminal emulator, "+
						"which breaks that terminal's own native text selection/copy (e.g. to "+
						"grab a filename) unless you already know its own override gesture "+
						"(Shift-drag, on most xterm-derived emulators).\n\n"+
						"\"o\" then \"m\" flips this too, without coming here.",
					false,
					func(r *Root) bool { return r.mouseEnabled },
					func(r *Root, b bool) { r.setMouseEnabled(b) },
				)),
				withSection("General", boolOption("filter_persistent", "Filter carries over between directories",
					"Whether the filter menu's own text/glob/regex pattern and its size/"+
						"modified-time toggles stay active when you move to a different directory.\n\n"+
						"On (the default) keeps browsing with the same filter switched on until "+
						"you change or clear it yourself — the filter-menu button's own \"Nx\" "+
						"count stays visible the whole time, so a filter that's still narrowing "+
						"what you see is never silently forgotten. Off goes back to the original "+
						"behavior: every new directory starts unfiltered, and you filter it again "+
						"from scratch if you want to.",
					false,
					func(r *Root) bool { return r.settings.FilterPersistent },
					func(r *Root, b bool) { r.setFilterPersistent(b) },
				)),
				// "Miscellaneous" subsection — per the user's own explicit
				// request, for settings that don't belong to a larger
				// cluster of their own.
				withSection("Miscellaneous", intOption("chord_timeout_ms", "Chord timeout (ms)",
					"How long, in milliseconds, a chord's second key (gg, oo, po, zr, ...) "+
						"stays live for once the first key is pressed.\n\n"+
						"4000 (four seconds) by default — long enough to actually read the "+
						"button bar's own legend for the chord's members first, short enough "+
						"that an abandoned chord doesn't sit waiting indefinitely for a "+
						"keystroke that might arrive minutes later and mean something "+
						"completely different by then.\n\n"+
						"Capped at 10000 (ten seconds) — a value entered above that is clamped "+
						"down to it instead of being rejected.",
					func(r *Root) int { return r.settings.ChordTimeoutMS },
					func(r *Root, n int) {
						r.settings.ChordTimeoutMS = n
						r.persistSetting("chord_timeout_ms", strconv.Itoa(n))
					},
				)),
			},
		},
		{
			name: "Copy & Move",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — these
				// eight settings used to live as a "Copy & Move" subsection
				// under "Behavior"; eight subsections sharing one scrolling
				// category made it too large to read at a glance (see
				// feature_ideas.txt's own Options-cleanup section), so each
				// cohesive group of settings became its own category instead.
				boolOption("copy_preserve_attributes", "Copy preserves attributes",
					"Whether a Copy job carries the source's own permissions, ownership and "+
						"modification time over to the destination.\n\n"+
						"On (the default) matches what you almost always want. Off leaves the "+
						"destination at whatever creating it just produced — its own default "+
						"permissions (narrowed by your umask, same as any new file) and its own "+
						"real creation time.",
					false,
					func(r *Root) bool { return r.settings.CopyPreserveAttributes },
					func(r *Root, b bool) {
						r.settings.CopyPreserveAttributes = b
						r.persistSetting("copy_preserve_attributes", strconv.FormatBool(b))
					},
				),
				// Grouped Copy-then-Move (all four Copy settings, then
				// all four Move ones) rather than alternating pairs —
				// per the user's own explicit request.
				boolOption("copy_follow_symlinks", "Copy follows symlinks",
					"The default a Copy paste (\"v\") uses when the selection includes a "+
						"symlink: dereference it, writing a real copy of whatever it points to, "+
						"instead of a new symlink pointing at the same place.\n\n"+
						"Off (the default) copies the link itself. Pressing \"V\" instead of \"v\" "+
						"flips this once, for that one paste only, without changing this setting.\n\n"+
						"Worth leaving off: dereferencing can silently pull in far more data than "+
						"the size shown in the panel (a link to a large file or an entire "+
						"directory tree), and it can't be undone back into \"just a link\" "+
						"afterward.",
					false,
					func(r *Root) bool { return r.settings.CopyFollowSymlinks },
					func(r *Root, b bool) {
						r.settings.CopyFollowSymlinks = b
						r.persistSetting("copy_follow_symlinks", strconv.FormatBool(b))
					},
				),
				boolOption("copy_auto_merge_directories", "Copy auto-merges directories",
					"Whether a Copy paste that runs into a directory already existing at the "+
						"destination combines the two automatically, without asking.\n\n"+
						"Only ever applies when both sides are directories — a conflict between two "+
						"files, or a file and a directory, always still asks, since \"merge\" has no "+
						"meaning there. Off (the default) shows the usual conflict dialog every "+
						"time, so a paste job never silently starts combining directory contents.",
					false,
					func(r *Root) bool { return r.settings.CopyAutoMergeDirectories },
					func(r *Root, b bool) {
						r.settings.CopyAutoMergeDirectories = b
						r.persistSetting("copy_auto_merge_directories", strconv.FormatBool(b))
					},
				),
				boolOption("copy_stable_symlinks", "Copy keeps symlinks stable",
					"Whether a symlink whose target lives inside the tree being copied gets "+
						"that target rewritten to point at the corresponding new location, instead "+
						"of keeping the original target verbatim.\n\n"+
						"Off (the default) copies the link's target exactly as it was. Left as is, "+
						"a link pointing elsewhere in the very tree being copied can end up "+
						"pointing back at the original source (an absolute target) or resolving "+
						"nowhere at all (a relative target that climbed out of the copied root and "+
						"back in by its old name) once that source is later moved, renamed or "+
						"removed.",
					false,
					func(r *Root) bool { return r.settings.CopyStableSymlinks },
					func(r *Root, b bool) {
						r.settings.CopyStableSymlinks = b
						r.persistSetting("copy_stable_symlinks", strconv.FormatBool(b))
					},
				),
				boolOption("move_preserve_attributes", "Move preserves attributes",
					"Move's own counterpart to \"Copy preserves attributes\".\n\n"+
						"Has no effect on a same-filesystem move: that's a single atomic rename, "+
						"the same inode throughout, so its attributes never change regardless of "+
						"this setting. It only matters once a move falls back to a real copy — "+
						"across filesystems, or merging into an existing directory.",
					false,
					func(r *Root) bool { return r.settings.MovePreserveAttributes },
					func(r *Root, b bool) {
						r.settings.MovePreserveAttributes = b
						r.persistSetting("move_preserve_attributes", strconv.FormatBool(b))
					},
				),
				boolOption("move_follow_symlinks", "Move follows symlinks",
					"Move's own counterpart to \"Copy follows symlinks\" — the default a Cut "+
						"paste (\"v\" after \"x\") uses, with \"V\" flipping it once for that one "+
						"paste the same way.",
					false,
					func(r *Root) bool { return r.settings.MoveFollowSymlinks },
					func(r *Root, b bool) {
						r.settings.MoveFollowSymlinks = b
						r.persistSetting("move_follow_symlinks", strconv.FormatBool(b))
					},
				),
				boolOption("move_auto_merge_directories", "Move auto-merges directories",
					"Move's own counterpart to \"Copy auto-merges directories\", for a Cut paste.",
					false,
					func(r *Root) bool { return r.settings.MoveAutoMergeDirectories },
					func(r *Root, b bool) {
						r.settings.MoveAutoMergeDirectories = b
						r.persistSetting("move_auto_merge_directories", strconv.FormatBool(b))
					},
				),
				boolOption("move_stable_symlinks", "Move keeps symlinks stable",
					"Move's own counterpart to \"Copy keeps symlinks stable\". Has no effect on a "+
						"same-filesystem move (the fast path never touches an individual symlink at "+
						"all) or on a move with \"Follow symlinks\" on (nothing survives as a link "+
						"to rewrite) — it only matters once a move falls back to a real, "+
						"link-preserving copy.",
					false,
					func(r *Root) bool { return r.settings.MoveStableSymlinks },
					func(r *Root, b bool) {
						r.settings.MoveStableSymlinks = b
						r.persistSetting("move_stable_symlinks", strconv.FormatBool(b))
					},
				),
			},
		},
		{
			name: "Duplicate",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — see
				// the "Copy & Move" category's own doc comment above for why.
				// Unlike every other setting in this app, eight
				stringOption("duplicate_separator", "Separator",
					"Sits between the original name — its extension included, untouched — and "+
						"Duplicate's own suffix — free-form: \"_\", \"-\", \".\" are the obvious "+
						"choices, but nothing here requires any particular one.\n\n"+
						"\"_\" by default: \"report.txt\" duplicates to \"report.txt_1\" (with the "+
						"default \"Numbered\" strategy below) — always after the *entire* original "+
						"name, never before an extension: \"archive.tar.gz\" duplicates to "+
						"\"archive.tar.gz_1\", not \"archive.tar_1.gz\" or \"archive_1.tar.gz\". "+
						"Nothing about a basename is treated as somehow more \"real\" than the "+
						"rest of it just because it follows a dot.",
					func(r *Root) string { return r.settings.DuplicateSeparator },
					func(r *Root, v string) {
						r.settings.DuplicateSeparator = v
						r.persistSetting("duplicate_separator", v)
					},
				),
				{
					key:   "duplicate_strategy",
					label: "Naming strategy",
					help: "How Duplicate names a copy — always appended after the original " +
						"name's own entire text, extension included (see \"Separator\" above).\n\n" +
						"\"Numbered\" (the default) appends an incrementing number, scanning " +
						"upward from 1 until a free name is found — \"report.txt_1\", then " +
						"\"report.txt_2\", and so on, however many duplicates already exist.\n\n" +
						"\"Fixed suffix text\" appends the same literal text every time (see " +
						"\"Suffix text\" below) — \"report.txt_copy\". If that already exists, this " +
						"does not count up: duplicating \"report.txt_copy\" itself produces " +
						"\"report.txt_copy_copy\", the same rule applied again to the new name — " +
						"not an automatic retry within one Duplicate.\n\n" +
						"\"Date/time\" appends a timestamp (see the three settings below) — " +
						"computed once, not retried if it happens to collide.",
					value: func(r *Root) string { return r.settings.DuplicateStrategy },
					apply: func(r *Root, v string) {
						r.settings.DuplicateStrategy = v
						r.persistSetting("duplicate_strategy", v)
					},
					choices: func(*Root) []optionChoice {
						return []optionChoice{
							{value: "numbered", label: "Numbered"},
							{value: "suffix_text", label: "Fixed suffix text"},
							{value: "datetime", label: "Date/time"},
						}
					},
				},
				stringOption("duplicate_suffix_text", "Suffix text",
					"The literal text \"Fixed suffix text\" (see the strategy above) appends — "+
						"only relevant while that strategy is selected.\n\n"+
						"\"copy\" by default: \"report.txt\" duplicates to \"report.txt_copy\".",
					func(r *Root) string { return r.settings.DuplicateSuffixText },
					func(r *Root, v string) {
						r.settings.DuplicateSuffixText = v
						r.persistSetting("duplicate_suffix_text", v)
					},
				),
				intOption("duplicate_number_padding", "Number padding (digits)",
					"How many digits the \"Numbered\" strategy (see above) pads its own number "+
						"to with leading zeros — only relevant while that strategy is selected.\n\n"+
						"0 (the default) disables padding entirely: \"report.txt_1\", "+
						"\"report.txt_2\", ... \"report.txt_10\". Set to, say, 3 for "+
						"\"report.txt_001\", \"report.txt_002\", ... \"report.txt_010\" instead — "+
						"keeps a directory's own listing sorted in numeric order by name even "+
						"once there are 10 or more duplicates.",
					func(r *Root) int { return r.settings.DuplicateNumberPadding },
					func(r *Root, n int) {
						r.settings.DuplicateNumberPadding = n
						r.persistSetting("duplicate_number_padding", strconv.Itoa(n))
					},
				),
				stringOption("duplicate_datetime_format", "Date/time format",
					"The format string the \"Date/time\" strategy (see above) renders its own "+
						"timestamp with — only relevant while that strategy is selected, and "+
						"ignored entirely once \"Use Unix timestamp\" below is on.\n\n"+
						"Interpreted as Go's own reference-time layout by default, or as a "+
						"strftime-style format instead once \"Strftime-style format\" below is "+
						"on — see that setting's own explanation for the exact format string "+
						"each mode expects to render the same example date and time.",
					func(r *Root) string { return r.settings.DuplicateDateTimeFormat },
					func(r *Root, v string) {
						r.settings.DuplicateDateTimeFormat = v
						r.persistSetting("duplicate_datetime_format", v)
					},
				),
				boolOption("duplicate_datetime_strftime", "Strftime-style format",
					"How \"Date/time format\" above is interpreted — in the Multiply dialog "+
						"itself, its own \"Date/time format type\" dropdown picks this (and "+
						"\"Use Unix timestamp\" below) directly instead of a pair of separate "+
						"toggles.\n\n"+
						"Off (the default): Go's own reference-time layout, the format Go's code "+
						"itself uses internally — e.g. \"2006-1-2 15:04:05\" renders as "+
						"\"2026-11-9 23:59:59\".\n\n"+
						"On: a strftime-style format instead, more familiar from date(1)/cron — "+
						"e.g. \"%Y-%-m-%-d %H:%M:%S\" renders that exact same \"2026-11-9 "+
						"23:59:59\". Supports %Y %y %m %d %H %I %M %S %p %B %b %A %a %j %Z %z, "+
						"plus GNU's \"%-\" no-padding variant (%-m, %-d, %-I) for the fields "+
						"where a leading zero is usually unwanted in a filename — %-H falls back "+
						"to the padded form regardless, since Go's own layout has no unpadded "+
						"24-hour token to translate it to.",
					false,
					func(r *Root) bool { return r.settings.DuplicateDateTimeStrftime },
					func(r *Root, b bool) {
						r.settings.DuplicateDateTimeStrftime = b
						r.persistSetting("duplicate_datetime_strftime", strconv.FormatBool(b))
					},
				),
				boolOption("duplicate_datetime_use_unix", "Use Unix timestamp",
					"Bypasses \"Date/time format\" above entirely in favor of a raw Unix "+
						"timestamp (seconds since 1970-01-01 UTC) — for anyone who'd rather not "+
						"deal with a format string at all. Off by default.",
					false,
					func(r *Root) bool { return r.settings.DuplicateDateTimeUseUnix },
					func(r *Root, b bool) {
						r.settings.DuplicateDateTimeUseUnix = b
						r.persistSetting("duplicate_datetime_use_unix", strconv.FormatBool(b))
					},
				),
				intOption("duplicate_count", "Number of duplicates",
					"How many duplicates one Duplicate invocation creates at once — each named "+
						"in sequence by the strategy above (three \"Numbered\" duplicates of "+
						"\"report.txt\" become \"report.txt_1\", \"report.txt_2\", "+
						"\"report.txt_3\" in one go).\n\n"+
						"1 by default — today's exact single-duplicate behavior, unchanged. "+
						"Capped by \"Maximum number of duplicates\" below.",
					func(r *Root) int { return r.settings.DuplicateCount },
					func(r *Root, n int) {
						r.settings.DuplicateCount = n
						r.persistSetting("duplicate_count", strconv.Itoa(n))
					},
				),
				intOption("duplicate_count_max", "Maximum number of duplicates",
					"The upper bound \"Number of duplicates\" above can be set to — purely a "+
						"safety net against an accidental \"ten thousand copies\", not a hard "+
						"limit: raising this is itself just another config value.\n\n"+
						"100 by default.",
					func(r *Root) int { return r.settings.DuplicateCountMax },
					func(r *Root, n int) {
						r.settings.DuplicateCountMax = n
						r.persistSetting("duplicate_count_max", strconv.Itoa(n))
					},
				),
			},
		},
		{
			name: "Compress & Extract",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — see
				// the "Copy & Move" category's own doc comment above for why.
				// Self-adapting, the same "whatever gets chosen becomes the
				// new sticky default" shape Duplicate's own settings already
				// have: confirming Compress with a given Format writes
				// it back here (see openCompress/runCompress in
				// compress.go), so the dialog opens on whichever one was
				// actually used last instead of always "zip".
				{
					key:   "compress_format",
					label: "Default archive format",
					help: "Which format Compress's own \"Format\" dropdown starts on.\n\n" +
						"Self-adapting: whichever format you actually pick and confirm Compress " +
						"with becomes the new value here — this only ever sets the starting " +
						"point the dialog opens with, never overrides a format you then pick " +
						"differently for one particular archive.\n\n" +
						"\"zip\" by default.",
					value: func(r *Root) string { return r.settings.CompressFormat },
					apply: func(r *Root, v string) {
						r.settings.CompressFormat = v
						r.persistSetting("compress_format", v)
					},
					choices: func(*Root) []optionChoice {
						formats := compressibleArchiveFormats()
						out := make([]optionChoice, 0, len(formats))
						for _, f := range formats {
							out = append(out, optionChoice{value: archiveFormatID(f), label: f.label})
						}
						return out
					},
				},
			},
		},
		{
			name: "Rsync",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — see
				// the "Copy & Move" category's own doc comment above for why.
				// Self-adapting, the same shape as "Compress & Extract" above:
				// running Rsync (Run or Run in background) writes its own five
				// flags back here (see runRsync/runRsyncBackground in
				// rsync.go), so the dialog opens on whichever combination was
				// actually used last.
				boolOption("rsync_copy_contents", "Copy the folder's contents in",
					"Rsync's own last-used \"Copy the folder's contents in (not the folder "+
						"itself)\" flag — see internal/rsync's own CopyContents doc comment for "+
						"what it actually changes. Off by default.",
					false,
					func(r *Root) bool { return r.settings.RsyncCopyContents },
					func(r *Root, b bool) {
						r.settings.RsyncCopyContents = b
						r.persistSetting("rsync_copy_contents", strconv.FormatBool(b))
					},
				),
				boolOption("rsync_archive", "Archive mode (-a)",
					"Rsync's own last-used \"Archive mode\" flag — preserves permissions, "+
						"times, and symlinks. On by default, rsync's own conventional "+
						"\"just copy it properly\" starting point.",
					false,
					func(r *Root) bool { return r.settings.RsyncArchive },
					func(r *Root, b bool) {
						r.settings.RsyncArchive = b
						r.persistSetting("rsync_archive", strconv.FormatBool(b))
					},
				),
				boolOption("rsync_compress", "Compress data in transit (-z)",
					"Rsync's own last-used compression flag — mainly useful over a slow "+
						"link. Off by default.",
					false,
					func(r *Root) bool { return r.settings.RsyncCompress },
					func(r *Root, b bool) {
						r.settings.RsyncCompress = b
						r.persistSetting("rsync_compress", strconv.FormatBool(b))
					},
				),
				boolOption("rsync_dry_run", "Dry run (-n)",
					"Rsync's own last-used \"report what would happen, change nothing\" "+
						"flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.RsyncDryRun },
					func(r *Root, b bool) {
						r.settings.RsyncDryRun = b
						r.persistSetting("rsync_dry_run", strconv.FormatBool(b))
					},
				),
			},
		},
		{
			name: "Sed Replace",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — see
				// the "Copy & Move" category's own doc comment above for why.
				// Self-adapting, the same shape as above: running Preview
				// writes its own five flags back here (see runSedPreview in
				// sedreplace.go).
				boolOption("sed_regex", "Regex",
					"Sed Replace's own last-used \"Find is a pattern, not literal text\" "+
						"flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SedRegex },
					func(r *Root, b bool) {
						r.settings.SedRegex = b
						r.persistSetting("sed_regex", strconv.FormatBool(b))
					},
				),
				boolOption("sed_extended_regex", "Extended regex (-E)",
					"Sed Replace's own last-used extended-regex flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SedExtendedRegex },
					func(r *Root, b bool) {
						r.settings.SedExtendedRegex = b
						r.persistSetting("sed_extended_regex", strconv.FormatBool(b))
					},
				),
				boolOption("sed_case_insensitive", "Case-insensitive",
					"Sed Replace's own last-used case-insensitive flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SedCaseInsensitive },
					func(r *Root, b bool) {
						r.settings.SedCaseInsensitive = b
						r.persistSetting("sed_case_insensitive", strconv.FormatBool(b))
					},
				),
				boolOption("sed_global", "Replace all matches per line",
					"Sed Replace's own last-used \"replace every match, not just the "+
						"first\" flag. On by default, today's existing behavior.",
					false,
					func(r *Root) bool { return r.settings.SedGlobal },
					func(r *Root, b bool) {
						r.settings.SedGlobal = b
						r.persistSetting("sed_global", strconv.FormatBool(b))
					},
				),
				boolOption("sed_backup", "Keep a .bak backup",
					"Sed Replace's own last-used \"keep a .bak backup before overwriting\" "+
						"flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SedBackup },
					func(r *Root, b bool) {
						r.settings.SedBackup = b
						r.persistSetting("sed_backup", strconv.FormatBool(b))
					},
				),
			},
		},
		{
			name: "Search",
			options: []optionSpec{
				// Promoted to its own top-level category (2026-11-08) — see
				// the "Copy & Move" category's own doc comment above for why.
				// Self-adapting, the same shape as above: running a real
				// search writes these four back here (see runSearch in
				// search.go) — the same four that already stayed put for the
				// rest of a session, never resetting between searches (see
				// openSearch's own doc comment), now surviving a restart too.
				{
					key:   "search_engine",
					label: "Default engine",
					help: "Which Engine the Search dialog starts on: \"find\" or \"locate\" " +
						"(only ever offered where locate's own database is actually usable — " +
						"see search.LocateAvailable).\n\n" +
						"Self-adapting: running a search with a given Engine selected becomes " +
						"the new value here. \"find\" by default.",
					value: func(r *Root) string { return r.settings.SearchEngine },
					apply: func(r *Root, v string) {
						r.settings.SearchEngine = v
						r.persistSetting("search_engine", v)
					},
					choices: func(*Root) []optionChoice {
						return []optionChoice{
							{value: "find", label: "find"},
							{value: "locate", label: "locate"},
						}
					},
				},
				boolOption("search_shell_patterns", "Using shell patterns",
					"Search's own last-used Filename match mode: on for a shell-glob "+
						"pattern, off for a regex. On by default, matching MC's own real "+
						"default for this same checkbox.",
					false,
					func(r *Root) bool { return r.settings.SearchShellPatterns },
					func(r *Root, b bool) {
						r.settings.SearchShellPatterns = b
						r.persistSetting("search_shell_patterns", strconv.FormatBool(b))
					},
				),
				boolOption("search_case_sensitive", "Case sensitive",
					"Search's own last-used \"Case sensitive\" flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SearchCaseSensitive },
					func(r *Root, b bool) {
						r.settings.SearchCaseSensitive = b
						r.persistSetting("search_case_sensitive", strconv.FormatBool(b))
					},
				),
				boolOption("search_skip_hidden", "Skip hidden",
					"Search's own last-used \"Skip hidden\" flag. Off by default.",
					false,
					func(r *Root) bool { return r.settings.SearchSkipHidden },
					func(r *Root, b bool) {
						r.settings.SearchSkipHidden = b
						r.persistSetting("search_skip_hidden", strconv.FormatBool(b))
					},
				),
			},
		},
		{
			name: "Programs",
			options: []optionSpec{
				{
					key:   "pager",
					label: "Pager for Look",
					help: "Which viewer \"Look\" (\"l\") opens a file in.\n\n" +
						"\"Built-in\" uses breakthrough's own viewer, which needs nothing installed " +
						"and can also show images and PDF pages.\n\n" +
						"\"External\" hands the file to bat, less, $PAGER or more — whichever is " +
						"available first — which is worth it mainly for syntax highlighting.",
					value: func(r *Root) string { return r.settings.Pager },
					apply: func(r *Root, v string) {
						r.settings.Pager = v
						r.persistSetting("pager", v)
					},
					choices: func(*Root) []optionChoice {
						return []optionChoice{
							{value: "builtin", label: "Built-in viewer"},
							{value: "external", label: "External (bat/less/$PAGER/more)"},
						}
					},
				},
				stringOption("open_with_command", "Last \"Open with…\" command",
					"The command \"Open with…\" last ran, prefilled the next time it's opened.\n\n"+
						"Self-adapting: whatever you actually type into \"Open with…\" and run "+
						"becomes the new value here, the same way it already prefilled the next "+
						"open within a session — this just makes that survive a restart too.\n\n"+
						"Empty by default (nothing has been typed yet).",
					func(r *Root) string { return r.settings.OpenWithCommand },
					func(r *Root, v string) {
						r.settings.OpenWithCommand = v
						r.persistSetting("open_with_command", v)
					},
				),
			},
		},
		{
			name: "Mail",
			options: []optionSpec{
				{
					key:   "mail_client",
					label: "Mail client",
					help: "Which terminal mail client the \"ge\" chord (\"go email\") launches.\n\n" +
						"\"Automatic\" uses whichever of neomutt, aerc, himalaya, mail, or mailx is " +
						"actually installed, in that priority order — no need to pick one by hand unless " +
						"more than one is present and you want a specific one. A client chosen " +
						"here that's since been uninstalled falls back to \"Automatic\" too, " +
						"rather than failing outright.",
					value: func(r *Root) string { return r.settings.MailClient },
					apply: func(r *Root, v string) {
						r.settings.MailClient = v
						r.persistSetting("mail_client", v)
					},
					choices: func(*Root) []optionChoice {
						out := []optionChoice{{value: "", label: "Automatic"}}
						for _, c := range mail.Detect() {
							out = append(out, optionChoice{value: c, label: c})
						}
						return out
					},
				},
				stringOption("mail_maildir_path", "Maildir path",
					"A local Maildir's own root (the directory holding \"new\"/\"cur\"/\"tmp\") "+
						"the status bar's own mail badge (✉) reads an unread count from.\n\n"+
						"Empty (the default) hides the badge entirely — never auto-guessed from a "+
						"common location: unlike detecting a real binary on $PATH, guessing at a "+
						"directory that happens to exist risks reading the wrong mailbox, or one "+
						"you never intended this to touch at all.",
					func(r *Root) string { return r.settings.MailMaildirPath },
					func(r *Root, v string) {
						r.settings.MailMaildirPath = v
						r.persistSetting("mail_maildir_path", v)
					},
				),
				stringOption("mail_mbox_path", "Mbox path (override)",
					"An explicit mbox mailbox for the mail badge, overriding auto-detection.\n\n"+
						"Empty (the default) auto-detects the current user's own system mailbox — "+
						"/var/mail/<user> or /var/spool/mail/<user>, whichever exists. Unlike "+
						"Maildir's own several genuinely ambiguous candidate locations, this is a "+
						"single, well-defined convention per user, so it's detected automatically "+
						"rather than requiring an explicit path.\n\n"+
						"If \"Maildir path\" above is also set, it wins outright — a mailbox can "+
						"only be one format or the other.",
					func(r *Root) string { return r.settings.MailMboxPath },
					func(r *Root, v string) {
						r.settings.MailMboxPath = v
						r.persistSetting("mail_mbox_path", v)
					},
				),
				stringOption("mail_imap_host", "IMAP host",
					"An IMAP server for the mail badge's unread count — empty (the default) "+
						"disables it.\n\n"+
						"breakthrough never stores the password itself: it's read fresh from "+
						"~/.netrc on every check, keyed by this same host as the \"machine\" "+
						"name — the same file curl/git/etc. already read for exactly this "+
						"purpose. Add an entry there first (machine <host> login <you> "+
						"password <app password>) or this stays disabled.\n\n"+
						"If \"Maildir path\" above is also set, it wins outright; otherwise this "+
						"wins over \"Mbox path\" below.",
					func(r *Root) string { return r.settings.MailImapHost },
					func(r *Root, v string) {
						r.settings.MailImapHost = v
						r.persistSetting("mail_imap_host", v)
					},
				),
				intOption("mail_imap_port", "IMAP port",
					"Overrides the IMAP server's own port. 0 (the default) means 993 "+
						"(implicit TLS) or 143 (if \"IMAP via STARTTLS\" below is on).",
					func(r *Root) int { return r.settings.MailImapPort },
					func(r *Root, n int) {
						r.settings.MailImapPort = n
						r.persistSetting("mail_imap_port", strconv.Itoa(n))
					},
				),
				stringOption("mail_imap_mailbox", "IMAP mailbox",
					"Which mailbox the unread count is for. Empty (the default) means "+
						"\"INBOX\" — the one mailbox name every IMAP server is required to have.",
					func(r *Root) string { return r.settings.MailImapMailbox },
					func(r *Root, v string) {
						r.settings.MailImapMailbox = v
						r.persistSetting("mail_imap_mailbox", v)
					},
				),
				boolOption("mail_imap_starttls", "IMAP via STARTTLS",
					"Off (the default) connects with implicit TLS (port 993) — the connection "+
						"itself is TLS from the first byte. On connects in plaintext and then "+
						"upgrades via STARTTLS (port 143) — only needed for a server that "+
						"specifically requires that mode.",
					false,
					func(r *Root) bool { return r.settings.MailImapStartTLS },
					func(r *Root, b bool) {
						r.settings.MailImapStartTLS = b
						r.persistSetting("mail_imap_starttls", strconv.FormatBool(b))
					},
				),
			},
		},
		{
			name: "Trash",
			options: []optionSpec{
				boolOption("trash_confirm", "Confirm before moving to Trash",
					"Whether \"d\" (Move to Trash) asks for confirmation first, the same way "+
						"\"D\" (Remove permanently) always has.\n\n"+
						"Off (the default) moves straight to the trash without asking — the "+
						"reversible action here has never needed to ask, unlike Remove. Turning "+
						"this on adds an extra safety net on top of that for anyone who wants "+
						"one; \"D\"'s own confirmation is unconditional either way, regardless of "+
						"this setting.",
					false,
					func(r *Root) bool { return r.settings.TrashConfirm },
					func(r *Root, b bool) {
						r.settings.TrashConfirm = b
						r.persistSetting("trash_confirm", strconv.FormatBool(b))
					},
				),
				boolOption("trash_persistent", "Keep trash across sessions",
					"Where deleted files go.\n\n"+
						"On (the default) uses a lasting trash under your data directory, so a file "+
						"deleted today is still there tomorrow. Off uses a session-scoped location "+
						"that the system clears when your login session ends — which can be sooner "+
						"than you'd expect, and makes a poor safety net.\n\n"+
						"Changing this only affects what you delete from now on. Anything already "+
						"in the old location stays there.",
					false,
					func(r *Root) bool { return r.settings.TrashPersistent },
					func(r *Root, b bool) {
						r.settings.TrashPersistent = b
						r.persistSetting("trash_persistent", strconv.FormatBool(b))
					},
				),
				intOption("trash_max_age_days", "Maximum age (days)",
					"How long a trashed item is kept before it's removed automatically.\n\n"+
						"Pruning runs once at startup, never while you're working. Set to 0 to "+
						"disable age-based pruning entirely and keep everything until you empty "+
						"the trash yourself.",
					func(r *Root) int { return r.settings.TrashMaxAgeDays },
					func(r *Root, n int) {
						r.settings.TrashMaxAgeDays = n
						r.persistSetting("trash_max_age_days", strconv.Itoa(n))
					},
				),
				intOption("trash_quota_percent", "Size limit (% of filesystem)",
					"An upper bound on how much space the trash may occupy, as a percentage of the "+
						"filesystem it lives on.\n\n"+
						"A backstop, applied at startup only after the age limit above has already "+
						"run: if the trash is still over quota, the oldest items go first until it "+
						"fits. Set to 0 to disable this entirely.",
					func(r *Root) int { return r.settings.TrashQuotaPercent },
					func(r *Root, n int) {
						r.settings.TrashQuotaPercent = n
						r.persistSetting("trash_quota_percent", strconv.Itoa(n))
					},
				),
			},
		},
		{
			name: "Remote connections",
			options: []optionSpec{
				stringOption("remote_archive_confirm_size", "Confirm before downloading archives over",
					"Opening a zip/tar/... that lives on a remote SFTP connection has to download "+
						"it whole first — there's no way to browse one without the whole thing "+
						"local, the same as a zip's own central directory always sitting at the "+
						"end of the file regardless of where it lives.\n\n"+
						"Below this size, that download just happens on its own, the same "+
						"proactively-transparent way every other remote operation already works. "+
						"At or above it, a confirmation names the real size first, so a large "+
						"archive over a slow link can't turn one keypress into an unexpected, "+
						"unwarned multi-minute wait.\n\n"+
						`Type a size with a unit — "10MB", "500KB", "1GB" — or a bare number of `+
						"bytes. 10MB by default.",
					func(r *Root) string { return config.FormatByteSize(r.settings.RemoteArchiveConfirmSize) },
					func(r *Root, v string) {
						n, err := config.ParseByteSize(v)
						if err != nil {
							return // see boolOption's own equivalent guard: ignore, don't guess
						}
						r.settings.RemoteArchiveConfirmSize = n
						r.persistSetting("remote_archive_confirm_size", config.FormatByteSize(n))
					},
				),
				stringOption("cloud_mount_base_dir", "Cloud mount base directory",
					"Base directory a cloud-storage mount's own subdirectory is created under "+
						"(one subdirectory per remote, named after it) — see internal/rclone's own "+
						"package doc comment for why this is a plain user-owned directory by "+
						"default, never /mnt or /media automatically.\n\n"+
						"Leave empty to use the built-in default: $XDG_DATA_HOME/breakthrough/"+
						"mounts/<user>, or ~/.local/share/breakthrough/mounts/<user> if that "+
						"variable isn't set — the same directory trash's own deleted files live "+
						"under, just a different subfolder. Only point this at /mnt or /media if "+
						"the exact target directory already exists and is writable — this never "+
						"creates one there itself.",
					func(r *Root) string { return r.settings.CloudMountBaseDir },
					func(r *Root, v string) {
						r.settings.CloudMountBaseDir = v
						r.persistSetting("cloud_mount_base_dir", v)
					},
				),
			},
		},
		{
			name: "Diff views",
			options: []optionSpec{
				boolOption("git_breach_diff_wrap", "Wrap long lines in Git Breach",
					"Whether a diff line too long for the Main box is broken onto further "+
						"rows instead of running off the right edge, reachable only by "+
						"scrolling sideways.\n\n"+
						"Covers both of Git Breach's own diff views at once — the unified "+
						"pager and the side-by-side one \"v\" switches to — since those are "+
						"two presentations of the same content.\n\n"+
						"Off by default: one row per diff line is how a diff is normally read "+
						"and counted, and the horizontal scrollbar is still there either way. "+
						"\"w\" inside the diff, or the \"w\" button in the hint bar, is the "+
						"quicker way to switch it and switch back.",
					false,
					func(r *Root) bool { return r.settings.GitBreachDiffWrap },
					func(r *Root, b bool) { r.setGitBreachDiffWrap(b) },
				),
				boolOption("compare_diff_wrap", "Wrap long lines in Compare Faultline",
					"The same for Compare Faultline's own two side-by-side panes: a line "+
						"too long for its pane is broken onto further rows rather than needing "+
						"a sideways scroll.\n\n"+
						"Both panes always agree — a wrapped line and its counterpart stay on "+
						"the same row as each other, so the two sides never drift apart, "+
						"whether their scrolling is currently linked or not.\n\n"+
						"Off by default. \"w\", the \"w\" button in the hint bar, or the "+
						"wrap glyph in the title bar all switch it.",
					false,
					func(r *Root) bool { return r.settings.CompareDiffWrap },
					func(r *Root, b bool) { r.setCompareDiffWrap(b) },
				),
			},
		},
		{
			name: "Log Holepunch",
			options: []optionSpec{
				stringOption("log_audit_cache_size", "Rotated-file cache size",
					"Log Holepunch's own session-only cache of already-read rotated log "+
						"files, so re-opening a family you already viewed this session doesn't "+
						"mean re-reading and re-parsing every rotated file from disk again — "+
						"capped by estimated size, not file count, since one rotated file alone "+
						"can be gigabytes.\n\n"+
						`Type size unit — "2GB", "500MB", "1GB" — or bare number for bytes. `+
						"2GB by default. A single file bigger than this is never cached at all, "+
						"just re-read on every reopen instead of evicting everything else to fit "+
						"it. 0 turns caching off entirely.\n\n"+
						"This only bounds what stays cached after you leave a log — the family "+
						"you currently have open stays fully in memory regardless of this "+
						"setting, since showing it at all needs that.",
					func(r *Root) string { return config.FormatByteSize(r.settings.LogAuditCacheSize) },
					func(r *Root, v string) {
						n, err := config.ParseByteSize(v)
						if err != nil {
							return // see boolOption's own equivalent guard: ignore, don't guess
						}
						r.settings.LogAuditCacheSize = n
						r.persistSetting("log_audit_cache_size", config.FormatByteSize(n))
					},
				),
				boolOption("log_audit_disk_cache_enabled", "Persistent disk cache",
					"Keeps already-read rotated files from remote log families cached on "+
						"disk, so re-opening one later — even in a future run of breakthrough "+
						"— skips the network round trip entirely instead of just the "+
						"session-only rotated-file cache above. Off re-reads every rotated "+
						"file over the connection on every reopen, same as before this "+
						"existed. On by default.",
					false,
					func(r *Root) bool { return r.settings.LogAuditDiskCacheEnabled },
					func(r *Root, b bool) {
						r.settings.LogAuditDiskCacheEnabled = b
						r.persistSetting("log_audit_disk_cache_enabled", strconv.FormatBool(b))
					},
				),
				stringOption("log_audit_disk_cache_size", "Disk cache max size",
					"Caps the disk cache's own total size across every cached remote "+
						"connection, shared globally rather than per-session — unlike the "+
						"rotated-file cache above, this survives this process exiting: once a "+
						"remote family has been read once, re-opening it later (even in a "+
						"future run) is a local decode instead of another trip over the "+
						"connection. Remote sources only — a live measurement found no "+
						"win caching an already-local file.\n\n"+
						`Type a size unit — "20GB", "5GB", "500MB" — or a bare number for `+
						"bytes. 20GB by default. A single family bigger than this is never "+
						"cached at all, just re-read on every reopen instead of evicting "+
						"everything else to fit it.",
					func(r *Root) string { return config.FormatByteSize(r.settings.LogAuditDiskCacheSize) },
					func(r *Root, v string) {
						n, err := config.ParseByteSize(v)
						if err != nil {
							return
						}
						r.settings.LogAuditDiskCacheSize = n
						r.persistSetting("log_audit_disk_cache_size", config.FormatByteSize(n))
					},
				),
				{
					key:   "log_audit_disk_cache_path",
					label: "Disk cache location",
					help: "Where the disk cache above actually lives on disk. Changing " +
						"this moves whatever is already cached there to the new location " +
						"first — in the background, so this screen stays usable while it " +
						"runs — rather than starting over with an empty cache at the new " +
						"path. Refuses a path that already contains files that don't look " +
						"like this cache's own data, so a typo can never wipe something " +
						"real. Blocked while a Log Holepunch family is still progressively " +
						"loading, since that load may be writing into the cache right now.\n\n" +
						"Re-activating this row while a move is running cancels it instead " +
						"— cancelling leaves everything exactly as it was before, nothing " +
						"partially moved.\n\n" +
						"The prompt starts pre-filled with the current location, including " +
						"the default one — clearing the field cancels (the same as Escape) " +
						"rather than resetting it, so to go back to the default after " +
						"setting a custom one, type that default path back in explicitly.",
					value: func(r *Root) string {
						if r.log.DiskCacheMoveCancel != nil {
							return fmt.Sprintf("Moving to %s… (Enter to cancel)", r.log.DiskCacheMoveTarget)
						}
						if r.settings.LogAuditDiskCachePath == "" {
							return r.logAuditDiskCacheRoot() + " (default)"
						}
						return r.settings.LogAuditDiskCachePath
					},
					action: func(r *Root) { r.activateLogAuditDiskCacheLocationRow() },
				},
				{
					key:   "log_audit_disk_cache_clear_connection",
					label: "Clear disk cache for the active panel's connection",
					help: "Removes only whichever connection the active panel has right " +
						"now, at the moment this is activated — not necessarily the " +
						"connection a Log Holepunch family was last read from, if you've " +
						"since switched tabs or panels. Every other cached connection's " +
						"own data is left alone. A no-op if the active panel is local " +
						"right now, or if that connection has nothing cached.\n\n" +
						"With several tabs each connected to a different host, there is " +
						"currently no way to target one specific cached connection that " +
						"isn't the active one — only this one or \"every connection\" " +
						"below.",
					value: func(*Root) string { return "" },
					action: func(r *Root) {
						r.openConfirm(
							"Clear the disk cache for the active panel's own connection?",
							"Yes, clear",
							func() { r.clearLogAuditDiskCacheForCurrentConnection() },
						)
					},
				},
				{
					key:   "log_audit_disk_cache_clear_all",
					label: "Clear disk cache (every connection)",
					help: "Empties the whole disk cache at once — every connection it has " +
						"ever cached anything for, not just the one currently active. The " +
						"next open of any remote log family is a cold read again.",
					value: func(*Root) string { return "" },
					action: func(r *Root) {
						r.openConfirm(
							"Clear the entire Log Holepunch disk cache, for every connection?",
							"Yes, clear everything",
							func() { r.clearLogAuditDiskCache() },
						)
					},
				},
				intOption("log_audit_journal_lines", "Journal window (lines)",
					"How many of the systemd journal's own most recent entries the "+
						"\"systemd-journal\" row reads at once (journalctl -n) — Linux "+
						"only, since journald doesn't exist elsewhere. Applies the next "+
						"time that row is opened or \"r\"/follow re-reads it, not "+
						"retroactively to an already-open view.\n\n"+
						"2000 by default.",
					func(r *Root) int { return r.settings.LogAuditJournalLines },
					func(r *Root, n int) {
						r.settings.LogAuditJournalLines = n
						r.persistSetting("log_audit_journal_lines", strconv.Itoa(n))
					},
				),
				intOption("log_audit_follow_interval_ms", "Follow interval (ms)",
					"How often, in milliseconds, follow mode (\"f\" in the viewer) "+
						"re-reads — a file family and the systemd journal both use this "+
						"same interval. A shorter one feels closer to live; a longer one "+
						"re-reads less often on a heavily loaded host.\n\n"+
						"2000 (two seconds) by default. Only takes effect the next time "+
						"follow is started, not on an already-running one.",
					func(r *Root) int { return r.settings.LogAuditFollowIntervalMS },
					func(r *Root, n int) {
						r.settings.LogAuditFollowIntervalMS = n
						r.persistSetting("log_audit_follow_interval_ms", strconv.Itoa(n))
					},
				),
			},
		},
		{
			// Off by default (see internal/activitylog's own doc
			// comment on why this stays opt-in) — a plain-text, one-
			// line-per-entry activity log of what breakthrough itself
			// did, kept for two reasons the user's own explicit request
			// named: making what happened with breakthrough traceable
			// after the fact, and giving a future Undo feature a real,
			// structured record to work from. Written to
			// /var/log/breakthrough if that's writable (root or a
			// pre-prepared shared group directory), or the same
			// per-user directory the crash log already uses otherwise
			// — see activitylog.ResolvePath's own doc comment.
			name: "Activity log",
			options: []optionSpec{
				{
					key:   "log_level",
					label: "Detail level",
					help: "How much the activity log records — each step a superset of the one " +
						"before it. Off by default.\n\n" +
						"\"Errors\" records only a failed action. \"Actions\" additionally records " +
						"every successful, state-changing action (Copy, Move, Rename, Trash/Remove, " +
						"Compress/Extract, chmod/chown, a Rsync run, ...) — the level a future Undo " +
						"feature, and simply reviewing what you did with breakthrough, actually " +
						"needs. \"Detailed\" additionally records an action's own sub-steps (each " +
						"file within a batch Copy/Paste, each conflict resolution, each file Rsync " +
						"itself reports transferring). \"Debug\" additionally records internal " +
						"diagnostic detail (the exact command line an external tool was handed, " +
						"connection handshake steps, timing) — for troubleshooting breakthrough " +
						"itself, not for reviewing what you did with it.\n\n" +
						"The categories below are independent of this level: turning one off means " +
						"nothing in that category is ever recorded, at any level.",
					value: func(r *Root) string { return r.settings.LogLevel },
					apply: func(r *Root, v string) {
						r.settings.LogLevel = v
						r.persistSetting("log_level", v)
						r.reopenActivityLog()
					},
					choices: func(*Root) []optionChoice {
						var choices []optionChoice
						for _, level := range activitylog.Levels() {
							choices = append(choices, optionChoice{value: level.String(), label: level.Label()})
						}
						return choices
					},
				},
				activityLogCategoryOption("log_category_fileops", "File operations",
					"Copy, Cut/Paste, Rename, Trash/Remove/Restore, Multiply, and New file/New dir.",
					func(r *Root) bool { return r.settings.LogCategoryFileOps },
					func(r *Root, b bool) { r.settings.LogCategoryFileOps = b }),
				activityLogCategoryOption("log_category_permissions", "Permission changes",
					"chmod and chown.",
					func(r *Root) bool { return r.settings.LogCategoryPermissions },
					func(r *Root, b bool) { r.settings.LogCategoryPermissions = b }),
				activityLogCategoryOption("log_category_archive", "Archives",
					"Compress and Extract.",
					func(r *Root) bool { return r.settings.LogCategoryArchive },
					func(r *Root, b bool) { r.settings.LogCategoryArchive = b }),
				activityLogCategoryOption("log_category_textops", "Sed Replace / Batch Rename",
					"Sed Replace and Batch Rename.",
					func(r *Root) bool { return r.settings.LogCategoryTextOps },
					func(r *Root, b bool) { r.settings.LogCategoryTextOps = b }),
				activityLogCategoryOption("log_category_rsync", "Rsync",
					"A Rsync run, foreground or backgrounded.",
					func(r *Root) bool { return r.settings.LogCategoryRsync },
					func(r *Root, b bool) { r.settings.LogCategoryRsync = b }),
				activityLogCategoryOption("log_category_remote", "Remote connections",
					"Connecting/disconnecting an SFTP connection, and any remote file transfer.",
					func(r *Root) bool { return r.settings.LogCategoryRemote },
					func(r *Root, b bool) { r.settings.LogCategoryRemote = b }),
				activityLogCategoryOption("log_category_shell", "Shell",
					"The bash line, \"Open with…\", and Edit.",
					func(r *Root) bool { return r.settings.LogCategoryShell },
					func(r *Root, b bool) { r.settings.LogCategoryShell = b }),
				activityLogCategoryOption("log_category_firewall", "Firewall rules",
					"Adding a firewall rule via the Firewall screen's own Add-rule form, and its own self-lockout rollback.",
					func(r *Root) bool { return r.settings.LogCategoryFirewall },
					func(r *Root, b bool) { r.settings.LogCategoryFirewall = b }),
				boolOption("hide_activity_log_fallback_notice", "Hide fallback notice",
					"The one-time startup notice that fires when /var/log/breakthrough isn't "+
						"writable (not running as root, no pre-prepared shared group directory) "+
						"and the activity log falls back to a per-user directory instead. Off by "+
						"default, so the fallback is surfaced at least once; checking the box on "+
						"the notice itself turns this on, the same as turning it on here directly. "+
						"Only covers that one benign case — a real failure to open the log at all "+
						"(logging stays off) is always shown, never silenced by this.",
					false,
					func(r *Root) bool { return r.settings.HideActivityLogFallbackNotice },
					func(r *Root, b bool) {
						r.settings.HideActivityLogFallbackNotice = b
						r.persistSetting("hide_activity_log_fallback_notice", strconv.FormatBool(b))
					}),
			},
		},
		{
			// Deliberately NOT self-adapting, unlike every other
			// category above — see FirewallDefaultDirection's own doc
			// comment in config/settings.go for why: the "Add rule"
			// form itself never writes back through these three, only
			// ever reads them, so an accidentally reused Deny-any-port
			// from one rule can never silently become the starting
			// point for the next, unrelated one.
			name: "Firewall",
			options: []optionSpec{
				{
					key:   "firewall_default_direction",
					label: "Default direction",
					help: "Which Direction the Firewall screen's own \"Add rule\" form starts " +
						"on.\n\n" +
						"Not self-adapting: submitting a rule with a different Direction " +
						"selected never changes this — the form always resets to this value on " +
						"every open, exactly the same as before this setting existed. \"Incoming\" " +
						"by default.",
					value: func(r *Root) string { return r.settings.FirewallDefaultDirection },
					apply: func(r *Root, v string) {
						r.settings.FirewallDefaultDirection = v
						r.persistSetting("firewall_default_direction", v)
					},
					choices: func(*Root) []optionChoice {
						out := make([]optionChoice, 0, len(firewallDirectionChoices))
						for _, c := range firewallDirectionChoices {
							out = append(out, optionChoice{value: firewallDirectionConfigValue(c.value), label: c.label})
						}
						return out
					},
				},
				{
					key:   "firewall_default_action",
					label: "Default action",
					help: "Which Action the Firewall screen's own \"Add rule\" form starts on.\n\n" +
						"Not self-adapting, the same as \"Default direction\" above. \"Allow\" by " +
						"default — deliberately never \"Deny\" or \"Reject\", regardless of what " +
						"this is set to changing that: raising the ceiling here is a config edit " +
						"the same as any other, not a silent behavior change.",
					value: func(r *Root) string { return r.settings.FirewallDefaultAction },
					apply: func(r *Root, v string) {
						r.settings.FirewallDefaultAction = v
						r.persistSetting("firewall_default_action", v)
					},
					choices: func(*Root) []optionChoice {
						out := make([]optionChoice, 0, len(firewallActionChoices))
						for _, c := range firewallActionChoices {
							out = append(out, optionChoice{value: firewallActionConfigValue(c.value), label: c.label})
						}
						return out
					},
				},
				{
					key:   "firewall_default_protocol",
					label: "Default protocol",
					help: "Which Protocol the Firewall screen's own \"Add rule\" form starts " +
						"on.\n\n" +
						"Not self-adapting, the same as the two settings above. \"any\" by " +
						"default.",
					value: func(r *Root) string { return r.settings.FirewallDefaultProtocol },
					apply: func(r *Root, v string) {
						r.settings.FirewallDefaultProtocol = v
						r.persistSetting("firewall_default_protocol", v)
					},
					choices: func(*Root) []optionChoice {
						out := make([]optionChoice, 0, len(firewallProtocolChoices))
						for _, c := range firewallProtocolChoices {
							out = append(out, optionChoice{value: c.value, label: c.label})
						}
						return out
					},
				},
			},
		},
		{
			// Color label names — the "zl" chord's own nine display
			// names (see labelmenu.go's own labelMenuRows and
			// internal/filelabels). Just the names for now: Label 0
			// ("no label") is fixed and has no entry here, and the
			// "remove orphaned labels" cleanup button the feature spec's
			// own Phase 2 describes isn't built yet — this category
			// exists at all, ahead of the rest of Phase 2, only because
			// every Implemented config key must be editable somewhere
			// (see TestOptionCatalogMatchesSettingDocs) — renaming a
			// label was the one part of that already fully specified
			// and trivial to wire through the exact same stringOption
			// helper every other free-text setting already uses.
			name:    "Label",
			options: labelNameOptions(),
		},
		{
			// The "gC" sidebar's own provider setup (see
			// internal/consigliere and internal/apikey's three-tier
			// doc comment). Provider/key-file are ordinary, persisted
			// settings; "API key (encrypted)" deliberately isn't one
			// — see optionSpec.secretAction's own doc comment on why
			// a credential never goes through persistSetting.
			name: "AI Consigliere",
			options: []optionSpec{
				{
					key:   "consigliere_provider",
					label: "Provider",
					help: "Which AI backend the sidebar's own real provider call uses, and " +
						"which provider's own API key is looked up (see \"API key\" below).\n\n" +
						"Ollama needs no key at all — it talks to a local server " +
						"(http://localhost:11434 by default) instead of a real API, so \"API " +
						"key file\"/\"API key (encrypted)\" below are simply unused while it's " +
						"selected.",
					value: func(r *Root) string { return r.settings.ConsigliereProvider },
					apply: func(r *Root, v string) {
						r.settings.ConsigliereProvider = v
						r.persistSetting("consigliere_provider", v)
						// The Model/Effort rows' own choices are
						// cached per provider (see consiglieremodels.go)
						// — switching providers needs its own fetch,
						// not whatever the previous one already
						// cached.
						r.refreshConsigliereModelCache()
					},
					choices: func(r *Root) []optionChoice {
						return []optionChoice{
							{value: "anthropic", label: "Anthropic (Claude)"},
							{value: "openai", label: "OpenAI (ChatGPT)"},
							{value: "deepseek", label: "DeepSeek"},
							{value: "gemini", label: "Google (Gemini)"},
							// "Ollama", not "Ollama (local)" — per the
							// user's own explicit report, that reads as if
							// only a server on this exact machine could
							// ever work, when "Ollama base URL" below
							// already lets it point anywhere reachable.
							{value: "ollama", label: "Ollama"},
							{value: "custom", label: "Custom (OpenAI-compatible)"},
						}
					},
				},
				consigliereModelOptionFor("anthropic", "Anthropic", false),
				consigliereEffortOptionFor("anthropic", "Anthropic"),
				consigliereContextTierOptionFor("anthropic", "Anthropic"),
				consigliereModelOptionFor("openai", "OpenAI", false),
				consigliereEffortOptionFor("openai", "OpenAI"),
				consigliereContextTierOptionFor("openai", "OpenAI"),
				consigliereModelOptionFor("deepseek", "DeepSeek", false),
				consigliereEffortOptionFor("deepseek", "DeepSeek"),
				consigliereContextTierOptionFor("deepseek", "DeepSeek"),
				consigliereModelOptionFor("gemini", "Gemini", false),
				consigliereEffortOptionFor("gemini", "Gemini"),
				consigliereContextTierOptionFor("gemini", "Gemini"),
				consigliereModelOptionFor("ollama", "Ollama", false),
				consigliereEffortOptionFor("ollama", "Ollama"),
				consigliereContextTierOptionFor("ollama", "Ollama"),
				consigliereModelOptionFor("custom", "Custom", true),
				consigliereEffortOptionFor("custom", "Custom"),
				consigliereContextTierOptionFor("custom", "Custom"),
				consigliereAPIKeyFileOptionFor("anthropic", "Anthropic"),
				consigliereAPIKeyFileOptionFor("openai", "OpenAI"),
				consigliereAPIKeyFileOptionFor("deepseek", "DeepSeek"),
				consigliereAPIKeyFileOptionFor("gemini", "Gemini"),
				consigliereAPIKeyFileOptionFor("custom", "Custom"),
				withVisible(stringOption("consigliere_ollama_base_url", "Ollama base URL",
					"Overrides Ollama's own built-in default server address "+
						"(\"http://localhost:11434/v1\") — only read while Provider "+
						"above is \"ollama\". A real, reported gap: the built-in "+
						"default assumed Ollama always runs on the same machine as "+
						"breakthrough itself, with no way to point it at a server "+
						"running Ollama elsewhere on the network (e.g. "+
						"\"http://192.168.1.50:11434/v1\" — keep the trailing "+
						"\"/v1\", the same OpenAI-compatible path segment the "+
						"built-in default already has). \"\" (the default) means "+
						"use that built-in default.",
					func(r *Root) string { return r.settings.ConsigliereOllamaBaseURL },
					func(r *Root, v string) {
						r.settings.ConsigliereOllamaBaseURL = v
						r.persistSetting("consigliere_ollama_base_url", v)
						// Changing where the model list itself has to come
						// from is exactly the same "a fetch that needs
						// retrying" case consigliere_api_key_file's own
						// apply just above already covers — see
						// refreshConsigliereModelCacheIfSelected's own doc
						// comment.
						r.refreshConsigliereModelCacheIfSelected()
					}), consigliereProviderIs("ollama")),
				withVisible(stringOption("consigliere_custom_base_url", "Custom base URL",
					"The OpenAI-compatible server address Provider \"Custom\" talks to — "+
						"only read while Provider above is \"custom\". Unlike every other "+
						"provider here, \"custom\" has no built-in default of its own at "+
						"all: it exists specifically for an endpoint this app doesn't know "+
						"about ahead of time, such as a self-hosted gateway or a hosted "+
						"aggregator (e.g. \"https://api.publicai.co/v1\"). \"\" (the "+
						"default) means no server is configured yet.",
					func(r *Root) string { return r.settings.ConsigliereCustomBaseURL },
					func(r *Root, v string) {
						r.settings.ConsigliereCustomBaseURL = v
						r.persistSetting("consigliere_custom_base_url", v)
						r.refreshConsigliereModelCacheIfSelected()
					}), consigliereProviderIs("custom")),
				{
					key:   "consigliere_api_key_secret",
					label: "API key (encrypted)",
					help: "Type the selected provider's API key here to store it encrypted in " +
						"breakthrough's own config directory, under a passphrase you choose — " +
						"the lowest-priority tier, only used when neither the environment " +
						"variable nor \"API key file\" above supplies one.\n\n" +
						"The passphrase is asked for once per run, then kept in memory only " +
						"(never written to disk) for the rest of this session — the same " +
						"ssh-agent/gpg-agent convention. A wrong passphrase is rejected " +
						"immediately rather than failing later. There is no way to read a " +
						"stored key back out through this screen — only replace it.",
					value:        func(r *Root) string { return r.consigliereAPIKeyStatus() },
					secretAction: func(r *Root) { r.openAPIKeyDialog(r.settings.ConsigliereProvider) },
					visible: func(r *Root) bool {
						return !consigliereProviderNeedsNoKey(r.settings.ConsigliereProvider)
					},
				},
				withConfirmEnable(boolOption("consigliere_hardcore_mode", "Machiavelli Mode",
					"Lets Log Holepunch's own context snapshot forward the actual "+
						"matched log line content, Git Breach's own forward whatever diff "+
						"is currently shown in Main, Firewall's own forward its full "+
						"ruleset, Action Log's own forward the matching entries' own "+
						"messages, Undertow's own forward every operation's own "+
						"source/target path, and Terminal's own forward the shell's own "+
						"current visible screen content, to the configured AI provider — "+
						"not just the metadata/count each sends by default. A real log "+
						"line, diff, firewall rule, action log message, transfer path, or "+
						"terminal screen can contain credentials, IP addresses, internal "+
						"network layout, real filesystem paths, or other data — this is "+
						"what makes that reachable by a third-party provider rather than "+
						"withheld. Off by default; turning it off again is immediate, no "+
						"confirmation needed.",
					false,
					func(r *Root) bool { return r.settings.ConsigliereHardcoreMode },
					func(r *Root, b bool) {
						r.settings.ConsigliereHardcoreMode = b
						r.persistSetting("consigliere_hardcore_mode", strconv.FormatBool(b))
						r.restartConsiglierePromptForModeChange()
					}),
					machiavelliModeWarning),
			},
		},
	}
}

// consigliereEnvVarForProvider is the well-known environment variable
// each provider's own official SDK/CLI already reads — the first,
// highest-priority tier of internal/apikey's chain, never itself a
// user-configurable setting (see optionCategories' own "AI
// Consigliere" category, which only lets the provider and the
// plain-text-file tier be chosen).
func consigliereEnvVarForProvider(provider string) string {
	switch provider {
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	case "deepseek":
		return "DEEPSEEK_API_KEY"
	case "gemini":
		return "GEMINI_API_KEY"
	case "custom":
		return "BREAKTHROUGH_CUSTOM_API_KEY"
	default:
		// "ollama" falls through here too — it needs no key at all
		// (see OllamaDefaultBaseURL's own doc comment), so there's no
		// environment variable to name.
		return ""
	}
}

// consigliereAPIKeyStatus is the "API key (encrypted)" row's own live
// value: which tier (see apikey.Tier) currently supplies the selected
// provider's key, or that none does — never the key itself.
// consigliereProviderNeedsNoKey reports whether provider's own
// server never checks a key at all — currently only Ollama's local
// server (see OllamaDefaultBaseURL's own doc comment). The one place
// this app's usual three-tier key chain (environment variable, file,
// encrypted) doesn't apply: a locally running server with nothing to
// authenticate against.
func consigliereProviderNeedsNoKey(provider string) bool {
	return provider == "ollama"
}

func (r *Root) consigliereAPIKeyStatus() string {
	provider := r.settings.ConsigliereProvider
	if consigliereProviderNeedsNoKey(provider) {
		return "not required (local server)"
	}
	key, tier, err := apikey.Resolve(
		consigliereEnvVarForProvider(provider),
		r.settings.ConsigliereAPIKeyFileFor(provider),
		provider,
		r.apiKeySession,
	)
	if err != nil {
		return "error: " + err.Error()
	}
	switch tier {
	case apikey.TierEnv:
		return "set via " + consigliereEnvVarForProvider(provider)
	case apikey.TierFile:
		return "set via file" + consigliereFilePermissionWarning(r.settings.ConsigliereAPIKeyFileFor(provider))
	case apikey.TierEncrypted:
		return "stored (encrypted)" + consigliereKeySuffixHint(key)
	default:
		// TierNone doesn't by itself mean nothing is configured: the
		// encrypted tier may hold an entry that's simply still locked
		// this run (see errConsigliereLocked's own doc comment) —
		// "not set" would wrongly suggest the user has to type the key
		// in again, when really just the passphrase is missing.
		if r.apiKeySession != nil && r.apiKeySession.HasProvider(provider) {
			return "stored, locked — enter the passphrase to use it"
		}
		return "not set"
	}
}

// consigliereFilePermissionWarning reports, for the status row only,
// when the plain-text key file's own permissions are looser than
// 0600 — deliberately a report, not an enforced rule: the encrypted
// store *enforces* 0600 via Store.save (there's no legitimate reason
// for it to ever be anything else), but this is the deliberately
// unencrypted, opt-in tier — its whole point is "protected only by
// this file's own permissions, nothing more" (see the row's own help
// text), so refusing to use a looser file outright would be enforcing
// a security property on a tier whose entire premise is that the
// user is already managing that themselves. Surfaced here instead,
// where the user is already looking at this tier's own live status.
// "" (no warning) covers a missing/unreadable file too — Resolve's
// own error, surfaced elsewhere, already covers that case; this
// doesn't duplicate it.
func consigliereFilePermissionWarning(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		return fmt.Sprintf(" (⚠ permissions %04o, want 0600)", mode)
	}
	return ""
}

// consigliereKeySuffixHint renders a last-resort, non-reversible
// glance-check against the stored key — never the key itself — the
// same reasoning a credit card's own "ending in 1234" display
// follows: enough to tell two configured keys apart, or confirm
// pasting the right one, without the status row ever showing anything
// that'd be a real problem to glance over someone's shoulder at.
func consigliereKeySuffixHint(key string) string {
	if len(key) < 4 {
		return ""
	}
	return " (…" + key[len(key)-4:] + ")"
}

// labelNameOptions builds the Options screen's own nine "label_N_name"
// entries — one stringOption per color label (see optionCategories'
// own "Label" category above), generated rather than typed out nine
// times over: each one only differs from the next in its id.
func labelNameOptions() []optionSpec {
	opts := make([]optionSpec, 0, config.MaxLabelID)
	for id := 1; id <= config.MaxLabelID; id++ {
		id := id // captured per-iteration, not the shared loop variable
		key := fmt.Sprintf("label_%d_name", id)
		opt := stringOption(key, fmt.Sprintf("Label %d name", id),
			fmt.Sprintf("The display name for color label %d, shown in the \"zl\" chord's own "+
				"quick picker (\"%d  <name>\") and, once built, the context menu's \"Color "+
				"label\" submenu.\n\n%q by default, starting with the same hue this "+
				"label's own color already is.", id, id, config.DefaultSettings().LabelName(id)),
			func(r *Root) string { return r.settings.LabelName(id) },
			func(r *Root, v string) {
				switch id {
				case 1:
					r.settings.Label1Name = v
				case 2:
					r.settings.Label2Name = v
				case 3:
					r.settings.Label3Name = v
				case 4:
					r.settings.Label4Name = v
				case 5:
					r.settings.Label5Name = v
				case 6:
					r.settings.Label6Name = v
				case 7:
					r.settings.Label7Name = v
				case 8:
					r.settings.Label8Name = v
				case 9:
					r.settings.Label9Name = v
				}
				r.persistSetting(key, v)
			},
		)
		opt.labelBackground = func(r *Root) tcell.Color { return r.theme.LabelBackground(id) }
		opts = append(opts, opt)
	}
	return opts
}

// activityLogCategoryOption builds one Activity log category toggle —
// like boolOption, but also reopens the activity log afterward (see
// reopenActivityLog's own doc comment for why a category change needs
// that and a level change already gets it inline above): the Logger
// itself holds a snapshot of which categories are enabled, taken once
// when it was last (re)built, so a toggle here has no visible effect
// at all until that snapshot is refreshed.
func activityLogCategoryOption(key, label, help string, get func(*Root) bool, set func(*Root, bool)) optionSpec {
	return boolOption(key, label, help, false, get, func(r *Root, b bool) {
		set(r, b)
		r.persistSetting(key, strconv.FormatBool(b))
		r.reopenActivityLog()
	})
}

// optionSpecByKey finds one setting's own optionSpec by its config key,
// searching every category — used by callers outside optionsscreen.go
// itself that still want to read/apply/enumerate-choices-for a setting
// through the exact same path the Options screen uses, rather than
// duplicating that logic against r.settings directly. The Duplicate
// dialog (see duplicate.go) is the first such caller: its own
// "self-adapting defaults" behavior — whatever gets chosen there
// becomes the new sticky default — reuses these optionSpecs' own apply
// functions verbatim, so the two persistence paths can never drift
// apart the way two independent copies of the same switch statement
// eventually would.
func optionSpecByKey(key string) (optionSpec, bool) {
	for _, cat := range optionCategories() {
		for _, opt := range cat.options {
			if opt.key == key {
				return opt, true
			}
		}
	}
	return optionSpec{}, false
}

// settingValueByKey reads one setting out of a config.Settings by its
// config key, in the same literal form a config file would hold.
//
// Used by resetSetting to find out what a key's value became once the
// user tier stopped overriding it — that answer has to come from a
// freshly merged config.Settings, which the optionSpec.value accessors
// (deliberately reading live application state instead) can't provide.
func settingValueByKey(s config.Settings, key string) (string, bool) {
	switch key {
	case "color_scheme":
		return s.ColorScheme, true
	case "language":
		return s.Language, true
	case "show_hidden":
		return strconv.FormatBool(s.ShowHidden), true
	case "size_bytes":
		return strconv.FormatBool(s.SizeBytes), true
	case "mtime_unix":
		return strconv.FormatBool(s.MtimeUnix), true
	case "file_icons":
		return strconv.FormatBool(s.FileIcons), true
	case "pager":
		return s.Pager, true
	case "trash_confirm":
		return strconv.FormatBool(s.TrashConfirm), true
	case "trash_persistent":
		return strconv.FormatBool(s.TrashPersistent), true
	case "trash_max_age_days":
		return strconv.Itoa(s.TrashMaxAgeDays), true
	case "trash_quota_percent":
		return strconv.Itoa(s.TrashQuotaPercent), true
	case "restore_tabs":
		return strconv.FormatBool(s.RestoreTabs), true
	case "split_stacked":
		return strconv.FormatBool(s.SplitStacked), true
	case "connection_menu_expanded":
		return strconv.FormatBool(s.ConnectionMenuExpanded), true
	case "mouse_enabled":
		return strconv.FormatBool(s.MouseEnabled), true
	case "filter_persistent":
		return strconv.FormatBool(s.FilterPersistent), true
	case "chord_timeout_ms":
		return strconv.Itoa(s.ChordTimeoutMS), true
	case "status_bar_show_username":
		return strconv.FormatBool(s.StatusBarShowUsername), true
	case "status_bar_show_mouse":
		return strconv.FormatBool(s.StatusBarShowMouse), true
	case "status_bar_show_disk":
		return strconv.FormatBool(s.StatusBarShowDisk), true
	case "status_bar_show_inodes":
		return strconv.FormatBool(s.StatusBarShowInodes), true
	case "status_bar_show_kernel":
		return strconv.FormatBool(s.StatusBarShowKernel), true
	case "status_bar_show_uptime":
		return strconv.FormatBool(s.StatusBarShowUptime), true
	case "status_bar_show_load":
		return strconv.FormatBool(s.StatusBarShowLoad), true
	case "show_git_status":
		return strconv.FormatBool(s.ShowGitStatus), true
	case "status_bar_show_label":
		return strconv.FormatBool(s.StatusBarShowLabel), true
	case "duplicate_separator":
		return s.DuplicateSeparator, true
	case "duplicate_strategy":
		return s.DuplicateStrategy, true
	case "duplicate_suffix_text":
		return s.DuplicateSuffixText, true
	case "duplicate_number_padding":
		return strconv.Itoa(s.DuplicateNumberPadding), true
	case "duplicate_datetime_format":
		return s.DuplicateDateTimeFormat, true
	case "duplicate_datetime_strftime":
		return strconv.FormatBool(s.DuplicateDateTimeStrftime), true
	case "duplicate_datetime_use_unix":
		return strconv.FormatBool(s.DuplicateDateTimeUseUnix), true
	case "duplicate_count":
		return strconv.Itoa(s.DuplicateCount), true
	case "duplicate_count_max":
		return strconv.Itoa(s.DuplicateCountMax), true
	case "copy_preserve_attributes":
		return strconv.FormatBool(s.CopyPreserveAttributes), true
	case "move_preserve_attributes":
		return strconv.FormatBool(s.MovePreserveAttributes), true
	case "copy_follow_symlinks":
		return strconv.FormatBool(s.CopyFollowSymlinks), true
	case "move_follow_symlinks":
		return strconv.FormatBool(s.MoveFollowSymlinks), true
	case "copy_auto_merge_directories":
		return strconv.FormatBool(s.CopyAutoMergeDirectories), true
	case "move_auto_merge_directories":
		return strconv.FormatBool(s.MoveAutoMergeDirectories), true
	case "copy_stable_symlinks":
		return strconv.FormatBool(s.CopyStableSymlinks), true
	case "move_stable_symlinks":
		return strconv.FormatBool(s.MoveStableSymlinks), true
	case "remote_archive_confirm_size":
		return config.FormatByteSize(s.RemoteArchiveConfirmSize), true
	case "git_breach_diff_wrap":
		return strconv.FormatBool(s.GitBreachDiffWrap), true
	case "compare_diff_wrap":
		return strconv.FormatBool(s.CompareDiffWrap), true
	case "log_audit_cache_size":
		return config.FormatByteSize(s.LogAuditCacheSize), true
	case "log_audit_disk_cache_enabled":
		return strconv.FormatBool(s.LogAuditDiskCacheEnabled), true
	case "log_audit_disk_cache_size":
		return config.FormatByteSize(s.LogAuditDiskCacheSize), true
	case "log_audit_disk_cache_path":
		return s.LogAuditDiskCachePath, true
	case "log_audit_journal_lines":
		return strconv.Itoa(s.LogAuditJournalLines), true
	case "log_audit_follow_interval_ms":
		return strconv.Itoa(s.LogAuditFollowIntervalMS), true
	case "cloud_mount_base_dir":
		return s.CloudMountBaseDir, true
	case "compress_format":
		return s.CompressFormat, true
	case "open_with_command":
		return s.OpenWithCommand, true
	case "mail_client":
		return s.MailClient, true
	case "mail_maildir_path":
		return s.MailMaildirPath, true
	case "mail_mbox_path":
		return s.MailMboxPath, true
	case "mail_imap_host":
		return s.MailImapHost, true
	case "mail_imap_port":
		return strconv.Itoa(s.MailImapPort), true
	case "mail_imap_mailbox":
		return s.MailImapMailbox, true
	case "mail_imap_starttls":
		return strconv.FormatBool(s.MailImapStartTLS), true
	case "rsync_copy_contents":
		return strconv.FormatBool(s.RsyncCopyContents), true
	case "rsync_archive":
		return strconv.FormatBool(s.RsyncArchive), true
	case "rsync_compress":
		return strconv.FormatBool(s.RsyncCompress), true
	case "rsync_dry_run":
		return strconv.FormatBool(s.RsyncDryRun), true
	case "sed_regex":
		return strconv.FormatBool(s.SedRegex), true
	case "sed_extended_regex":
		return strconv.FormatBool(s.SedExtendedRegex), true
	case "sed_case_insensitive":
		return strconv.FormatBool(s.SedCaseInsensitive), true
	case "sed_global":
		return strconv.FormatBool(s.SedGlobal), true
	case "sed_backup":
		return strconv.FormatBool(s.SedBackup), true
	case "search_engine":
		return s.SearchEngine, true
	case "search_shell_patterns":
		return strconv.FormatBool(s.SearchShellPatterns), true
	case "search_case_sensitive":
		return strconv.FormatBool(s.SearchCaseSensitive), true
	case "search_skip_hidden":
		return strconv.FormatBool(s.SearchSkipHidden), true
	case "log_level":
		return s.LogLevel, true
	case "log_category_fileops":
		return strconv.FormatBool(s.LogCategoryFileOps), true
	case "log_category_permissions":
		return strconv.FormatBool(s.LogCategoryPermissions), true
	case "log_category_archive":
		return strconv.FormatBool(s.LogCategoryArchive), true
	case "log_category_textops":
		return strconv.FormatBool(s.LogCategoryTextOps), true
	case "log_category_rsync":
		return strconv.FormatBool(s.LogCategoryRsync), true
	case "log_category_remote":
		return strconv.FormatBool(s.LogCategoryRemote), true
	case "log_category_shell":
		return strconv.FormatBool(s.LogCategoryShell), true
	case "log_category_firewall":
		return strconv.FormatBool(s.LogCategoryFirewall), true
	case "hide_activity_log_fallback_notice":
		return strconv.FormatBool(s.HideActivityLogFallbackNotice), true
	case "firewall_default_direction":
		return s.FirewallDefaultDirection, true
	case "firewall_default_action":
		return s.FirewallDefaultAction, true
	case "firewall_default_protocol":
		return s.FirewallDefaultProtocol, true
	case "label_1_name":
		return s.Label1Name, true
	case "label_2_name":
		return s.Label2Name, true
	case "label_3_name":
		return s.Label3Name, true
	case "label_4_name":
		return s.Label4Name, true
	case "label_5_name":
		return s.Label5Name, true
	case "label_6_name":
		return s.Label6Name, true
	case "label_7_name":
		return s.Label7Name, true
	case "label_8_name":
		return s.Label8Name, true
	case "label_9_name":
		return s.Label9Name, true
	case "consigliere_provider":
		return s.ConsigliereProvider, true
	case "consigliere_anthropic_api_key_file":
		return s.ConsigliereAnthropicAPIKeyFile, true
	case "consigliere_openai_api_key_file":
		return s.ConsigliereOpenAIAPIKeyFile, true
	case "consigliere_deepseek_api_key_file":
		return s.ConsigliereDeepSeekAPIKeyFile, true
	case "consigliere_gemini_api_key_file":
		return s.ConsigliereGeminiAPIKeyFile, true
	case "consigliere_custom_api_key_file":
		return s.ConsigliereCustomAPIKeyFile, true
	case "consigliere_ollama_base_url":
		return s.ConsigliereOllamaBaseURL, true
	case "consigliere_custom_base_url":
		return s.ConsigliereCustomBaseURL, true
	case "consigliere_anthropic_model":
		return s.ConsigliereAnthropicModel, true
	case "consigliere_anthropic_effort":
		return s.ConsigliereAnthropicEffort, true
	case "consigliere_openai_model":
		return s.ConsigliereOpenAIModel, true
	case "consigliere_openai_effort":
		return s.ConsigliereOpenAIEffort, true
	case "consigliere_deepseek_model":
		return s.ConsigliereDeepSeekModel, true
	case "consigliere_deepseek_effort":
		return s.ConsigliereDeepSeekEffort, true
	case "consigliere_gemini_model":
		return s.ConsigliereGeminiModel, true
	case "consigliere_gemini_effort":
		return s.ConsigliereGeminiEffort, true
	case "consigliere_ollama_model":
		return s.ConsigliereOllamaModel, true
	case "consigliere_ollama_effort":
		return s.ConsigliereOllamaEffort, true
	case "consigliere_custom_model":
		return s.ConsigliereCustomModel, true
	case "consigliere_custom_effort":
		return s.ConsigliereCustomEffort, true
	case "consigliere_anthropic_context_tier":
		return s.ConsigliereAnthropicContextTier, true
	case "consigliere_openai_context_tier":
		return s.ConsigliereOpenAIContextTier, true
	case "consigliere_deepseek_context_tier":
		return s.ConsigliereDeepSeekContextTier, true
	case "consigliere_gemini_context_tier":
		return s.ConsigliereGeminiContextTier, true
	case "consigliere_ollama_context_tier":
		return s.ConsigliereOllamaContextTier, true
	case "consigliere_custom_context_tier":
		return s.ConsigliereCustomContextTier, true
	case "consigliere_hardcore_mode":
		return strconv.FormatBool(s.ConsigliereHardcoreMode), true
	}
	return "", false
}
