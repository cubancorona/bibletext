package bibletext

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// AppState holds everything the UI renders from, plus hooks the widgets install
// so state-mutating helpers can request a redraw without knowing about widgets.
type AppState struct {
	Bible *BibleData

	// Translation the reader is showing. CurrentVersion is a BibleVersion ID
	// (see versions.go); currentMode says whether Bible is real scripture or a
	// testing placeholder; loadedVersions caches already-loaded translations so
	// switching back is instant (the default/base version is always present).
	CurrentVersion string
	currentMode    dataMode
	loadedVersions map[string]*BibleData

	CurrentBook    string
	CurrentChapter int

	BookFilterQuery string

	SearchQuery              string
	ActiveSearchQuery        string
	SearchResults            []Verse
	SearchTruncated          bool
	IsSearching              bool
	CanReturnToSearchResults bool

	// AI Find (passage search) results, kept in state (like keyword results) so they survive a
	// tab switch and so "back to results" can re-show them. aiSearchActive marks the
	// current results context as AI vs keyword (drives buildSearchResultsView and the
	// back-to-results label).
	aiSearchActive  bool
	aiSearchQuery   string
	aiSearchResults []Verse
	// AI-search progress. Both surfaces draw the in-progress, error and cancelled
	// states from here — the desktop sidebar through buildSearchResultsView, the
	// Search tab through renderFind — so a window rebuild renders them again.
	aiSearchLoading   bool
	aiSearchErr       error
	retryAISearch     func(aiSpeedChoice) // re-runs the last query with the selected speed option
	cancelAISearch    func()              // abandons an in-flight AI query (the searching view's "Cancel")
	aiSearchCancelled bool                // the reader abandoned the last Find — NOT a zero-result answer
	cancelAIAction    func()              // abandons an in-flight study request (Explain / Analyze …)
	// searchScrollY remembers the results list's scroll offset so returning to the
	// Search tab lands where you left off. Reset to 0 when a new search runs.
	searchScrollY float32
	// booksScrollY is the Books grid's scroll offset, for the same reason: the
	// tab is built new by every window rebuild — a tab switch, a rotation, a
	// light/dark change — and the canon is taller than the pane.
	booksScrollY float32
	// findBar is the Search tab's Find progress bar, the one on the canvas —
	// held here, not by the build that drew it, because every build of the
	// tab draws its own from state while a Find is in flight, and the phones'
	// root is a widget (layoutWatcher) that rebuildWindow's walk over the old
	// tree cannot enter. One slot for the whole app: a build that draws a bar
	// stops the one before it, and the landing, Cancel, a mode switch and
	// leaving the tab stop the one there is (stopFindWait).
	findBar *widget.ProgressBarInfinite
	// Keep the reported options and submitted speed choice when a tab is rebuilt
	// or an attempt times out. Only the current caption and speed control
	// receive subsequent reports or accept taps.
	aiSearchModel     aiModelInUse
	aiSearchLastModel aiModelInUse
	aiSearchChoice    aiSpeedChoice
	aiSearchRestarted bool
	findModelLine     *aiModelLine
	findSpeed         *aiSpeedControl
	findWaitCol       *aiWaitColumn
	// repaintFind redraws the Search tab's Find results from state, in the tab
	// that is on the canvas NOW. A Find's completion paints through it rather
	// than into the results host of the build that submitted it, which a
	// window rebuild may have detached. nil whenever no Search tab is built
	// (buildCompactUI clears it with showReading).
	repaintFind func()
	// pageFields are the text fields on the page — not in a sheet — whose caret
	// a light/dark rebuild puts back in their rebuilt twins (appearance.go).
	// Cleared by every buildCompactUI and filled by the tab it builds.
	pageFields map[pageField]fyne.Focusable

	// askSession is the one Find-supersession guard for the whole app, so it
	// must survive window rebuilds. Making it local to
	// each buildSidebar / buildMobileSearchTab, a rebuild mid-flight (rotation,
	// theme variant change, version switch) minted a fresh zeroed session while
	// the old completion closure still held — and passed — the old one, letting
	// a stale response repaint a newer query's results.
	askSession aiSearchSession

	// mark is the highlight: WHICH verses are lit, in WHAT numbering, and — the
	// part that was missing — WHY. See Mark.
	mark Mark

	// The note attached to that highlight, when the reader arrived on a shared
	// link carrying one. Minimized means the reader collapsed it: the note is
	// kept but neither it nor its highlight is shown until they bring it back.
	ActiveNote    string
	NoteMinimized bool
	// NoteVerseLo is the verse the note is attached to. Kept separately from the
	// highlight because minimizing CLEARS the highlight — without this the note
	// would lose its anchor and its marker would jump to the top of the chapter.
	NoteVerseLo int
	// NoteID is the live note's identity in the scrapbook store
	// (StoredNote.ID) — the ONLY handle Hide, Show and Delete address. It is
	// handed to the mirror by the derive and carried whole; no verb ever
	// rebuilds a key from the version, book or chapter the reader happens to
	// be standing on. Rebuilding the address from the reader's position is
	// what deleted the wrong note (X1), made Hide and Show address different
	// objects (X5), and left a cross-chapter note unreachable by any verb
	// (X13). Zero means "no live note", or a note the store could not keep.
	NoteID uint64

	// NoteNotice is the sentence shown in the note's place when a link's
	// payload could NOT be rendered — a newer note format, or damage
	// (noteOutcomeMessage). Session-only and never stored: it is the app
	// reporting on a payload, not a message from a person, so it is attributed
	// to nobody, carries no action and no link, and the next navigation clears
	// it (addRecentChapter). See docs/NOTE_WIRE_FORMAT.md rule 5.
	NoteNotice string

	// noteFocus is which note is expanded THIS SESSION (notes_plan.go):
	// unset (default rule) / none (the reader closed the open note) / a
	// NoteID (the reader opened this one). Session-only, never stored — the
	// at-most-one-expanded cap is a view rule with zero store residue, and
	// suppression by a foreign mark is derived, so neither ever writes.
	noteFocus noteFocus

	// suppressionTookOpen records what the live FOREIGN mark's suppression
	// actually took: true when the note the reader was looking at was OPEN at
	// the moment the mark replaced its state. Session-only, never stored.
	//
	// It exists because release must give back what suppression took, NEVER
	// MORE, refining the earlier "restore when the search clears" rule:
	// clearing the mark re-opens a note the suppression closed under the
	// reader's eyes, and must NOT expand one that was only ever a pill — the
	// defect was a minimized note maximizing on its own when the
	// back-to-results bar was dismissed. The capture CANNOT live in setMark:
	// every arrival verb navigates FIRST and marks SECOND, and the navigation's
	// own derive transiently opens the chapter's note — so at setMark time
	// "the note was open" is true even for a note the reader never saw. Each
	// foreign-mark verb therefore captures at ENTRY (captureSuppressionTake),
	// before its navigation, and clearHighlightAndRederive consumes the answer.
	suppressionTookOpen bool

	RecentChapters []ChapterVisit

	// IsFullScreen is the "distraction-free reading" toggle, honoured on every
	// platform: the shared compact layout (buildCompactUI, ui_compact.go)
	// returns the reading view alone — no app header, no bottom bar or rail —
	// and the desktop's opt-out sidebar layout has the same branch
	// (ui_desktop.go). The way out differs per reading view: on the desktop the
	// chapter toolbar stays and its focus button restores the layout
	// (chapterHeader, reading.go); on iOS/Android the reading view drops the
	// chapter toolbar and draws its own small exit row with the chapter
	// reference (buildReadingViewMobile). The mobile toolbar's full-screen
	// button (chapter_header_mobile.go) and the desktop toolbar's focus button
	// are the ways in. The PRESENTED mode is readingFullScreen
	// (phone_landscape.go): this choice, or the phone-landscape presentation
	// (on by default on phones, Read tab only), which never writes this flag.
	IsFullScreen bool

	// CurrentTab is the selected mobile bottom-bar tab: 0 Read, 1 Books,
	// 2 Search. The mobile UI rebuilds the window on tab change (reliable
	// repaint) rather than swapping a content host in place.
	CurrentTab int

	// Retained former iPad-layout sidebar state. sidebarCollapsed hides the
	// navigation sidebar so the reading pane gets the full width; the header's
	// sidebar-toggle button (iconSidebarLeft) flips it. By DEFAULT it follows
	// orientation — shown in landscape, collapsed in portrait — re-applied
	// whenever the orientation changes (sidebarInit / sidebarLandscape track
	// that), while an explicit toggle sticks until the next rotation. Only
	// meaningful only if the former regular layout is restored; current layouts
	// ignore it.
	sidebarCollapsed bool
	sidebarInit      bool // has the orientation default been applied at least once?
	sidebarLandscape bool // the orientation the current default/choice was set for

	// aiSearchMode is the Search tab's mode: false = keyword search, true = the
	// natural-language "Find" passage search. Kept on state so the chosen mode
	// survives the window rebuilds that tab switches trigger.
	aiSearchMode bool

	// NotesMode is the Search tab's third mode: browsing the notes people have
	// shared. Mutually exclusive with aiSearchMode — searchModeOf is the one
	// place that resolves the pair, so no caller has to remember the rule.
	NotesMode bool

	// forceReposition asks the next render to place the view even when nothing
	// about the chapter changed.
	//
	// The reading panes skip their whole push — HTML rebuild AND the scroll
	// cadence that rides on it — when the render fingerprint is unchanged. That
	// is right for a repaint and WRONG for a navigation: tapping a note (or a
	// search result) for the passage you are already reading produces an
	// identical fingerprint, so the view never moved and the tap looked broken.
	// The fingerprint's job is to avoid re-rendering, not to suppress
	// re-positioning. Set by the explicit arrivals — a shared link, a note, a
	// search result — and cleared by the render that honours it.
	forceReposition bool

	// NotesQuery filters the notes browser. It is deliberately NOT the keyword
	// search query: switching Search → Notes with a scripture term still in the
	// box would greet the reader with "no notes match" for a search they never
	// made of their notes.
	NotesQuery string

	// Annotations is the foundation for note/highlight + research features. It is
	// populated/persisted by future work; the reading view already renders verses
	// as selectable, individually-referenceable blocks.
	Annotations *AnnotationStore

	// Wiring installed by the UI. All are nil during unit tests, so every call
	// site must go through the do* helpers below.
	theme         *bibleTheme
	app           fyne.App
	window        fyne.Window
	showReading   func()       // rebuild only the right-hand reading/results pane
	syncSidebar   func()       // refresh the sidebar book list selection
	focusSearch   func()       // move keyboard focus into the search field
	setSearchText func(string) // set the search field's text (e.g. to clear it)
	// header is the app header the window is showing (buildHeader), nil when
	// it shows none — full-screen reading, the loading screen. A desktop sheet
	// reads where it ends so as to open clear of it (headerClearance).
	header fyne.CanvasObject
	// surfaceReading is called when a result is opened from search (or another
	// off-screen view) so the platform can bring the reading pane back into
	// focus. No-op on desktop (the reading pane is always visible alongside);
	// on mobile it switches the bottom tab bar to Read.
	surfaceReading func()
	// surfaceSearch returns to the real Search tab (mobile only; nil on desktop,
	// where search results live in the reading pane). Used by "back to results".
	surfaceSearch func()
	// hideReadingOverlay / showReadingOverlay let shared code (e.g. the chapter
	// picker popup) temporarily hide a native reading overlay (a text view that
	// floats above the Fyne canvas, so it would otherwise cover any popup). Set
	// by the iOS, Android and macOS panes, which restore through
	// restoreNativeReadingOverlay; on Windows and Linux showReadingOverlay is
	// only the sheet-close consume point (installSheetCloseConsume).
	hideReadingOverlay func()
	showReadingOverlay func()
	// dismissSheet closes the card sheet that is up, if any — set by the sheet
	// while it is showing and cleared when it closes. The desktop Escape
	// handler calls it when an overlay is on top, instead of acting on the
	// reading view beneath the sheet (installShortcuts, ui_desktop.go).
	dismissSheet func()
	// sheetReopens holds, for each sheet showing, how it comes back after a
	// light/dark rebuild drains it (sheet_reopen.go). A registration is dead
	// the moment its popup closes and is pruned on the next touch.
	// UI-goroutine only.
	sheetReopens []sheetReopen
	// sheetRefits holds, for each showing sheet that opts in, how it sizes itself
	// to the window again when the window changes size (sheet_refit.go).
	// Pruned like sheetReopens. UI-goroutine only.
	sheetRefits []sheetRefit
	// keyTests holds, for each key section of Settings, what its Test key has
	// shown so far and how the showing sheet paints it, so the line outlives
	// the sheet a light/dark reopen drains (key_test_progress.go).
	// UI-goroutine only.
	keyTests map[string]*keyTestSlot
	// appearance is the light/dark decision's state: the variant the window
	// was built with, and on mobile whether the app is out of the foreground
	// (appearance.go). UI-goroutine only.
	appearance appearanceGate

	// aiKeys holds the user's AI provider choice + keys (bring-your-own-key),
	// lazily created via keys(); nil-safe so unit tests work without a Fyne app.
	aiKeys *keyStore

	// restore is a pending one-shot scroll target set by applyRestoredState when
	// reopening into the last-read chapter; the native reading overlay consumes it
	// on first layout (see armPendingRestore / reading_state.go). nil in the
	// common case (fresh navigation pins to the chapter top).
	restore *restoreAnchor

	// pendingLink holds a shared link (a tapped bibletext.co.uk verse URL) that
	// arrived before the Bible finished loading — the common case, since the OS
	// delivers the link within milliseconds of launch. StartBackgroundLoad
	// consumes it once the data is in place. See share_link_open.go.
	pendingLink *ShareTarget
	// pendingLinkRaw is the URL that target came from. The browser handoff needs
	// the ORIGINAL link, not a reconstruction: only the original is guaranteed to
	// be byte-identical to what the sender wrote.
	pendingLinkRaw string
	// pendingLinkVersion is the translation a parked link is WAITING for. A
	// shared link opens in the translation it was written against, which can
	// mean a download; the target is parked here until applyLoadedVersion lands
	// that translation. Recording WHICH one guards the park: if some other
	// version arrives first (the reader switched by hand mid-download, or the
	// load fell back to a cached epoch of something else), the stale target is
	// dropped rather than yanking the reader to a passage they no longer asked
	// for.
	pendingLinkVersion string
	// pendingNoteOpenID is the SHOW intent riding on a parked target: the
	// browser's openNote parked behind a translation download, and the arrival
	// must open THAT note — not run the generic link-arrival, whose bare
	// hlLinkSpan is FOREIGN to the note and suppressed it to the pill — tapping
	// a note in the browser often still landed on the minimized pill. Threaded
	// the way pendingLink carries its target: set only by openNote's parked
	// return, consumed by consumePendingLink (which re-runs openNote now that the
	// translation is in memory), and cleared wherever the park itself is
	// displaced or dropped — a NEW link's park is a new intent, and a stale
	// note id applied to it would hijack the reader's later tap. Zero = none.
	pendingNoteOpenID uint64
	// preferredVersion is the translation the READER chose, when the one on
	// screen is a forced fallback (a licensed translation that could not be
	// revalidated — offline, or the shared key's quota spent). It exists because
	// the chosen translation is stored ONLY in the reading-state blob's Version
	// field, which is rewritten from CurrentVersion on the first navigation and
	// on every background/stop flush. Without it, one unlucky launch silently
	// overwrites the reader's choice with the default and the licensed
	// translation is forgotten for good rather than returning when they are next
	// online. Spent by a landing whose load the reader started, by the reader
	// choosing the translation already on screen (acceptCurrentVersion), or by
	// the chosen translation itself landing; never by a load an arrival started
	// (D13, D19: the cause is an argument of the load, not a field). The
	// launch carries it to the live state (adoptLaunch, D18).
	preferredVersion string
	// keyRemovedVersion is the translation the reader gave up by removing the
	// API.Bible key that alone opens it: set by the launch that could not
	// open it for that reason (restoreReadingState), or by emptying the key
	// field while it was remembered (giveUpKeyedTranslation). While it is set
	// it is no record of a choice: nothing saves it and nothing tries the
	// translation again, so the next save names what is on screen. It exists
	// so the picker can say why the default is shown in its place
	// (fullPendingNotice), and any landing or reader choice of the shown
	// translation spends it. A key entered in the
	// field again moves it back to preferredVersion, since the key was the
	// only reason it was given up (takeBackKeyedTranslation). Decision 11 in
	// docs/ROADMAP.md; the launch carries it to the live state (adoptLaunch,
	// D18).
	keyRemovedVersion string
	// notesScroll is the notes browser's scroll position, kept for the WHOLE
	// session — the browser remembers its place — so any
	// return to the list — a rebuild while in Notes, opening a note and coming
	// back, leaving the mode entirely and re-entering — lands the reader in
	// the same neighbourhood rather than at the top of a long list.
	notesScroll float32
	// notesScrollRead reads the LIVE list's scroll offset. The windowed list
	// (widget.List) does not expose a scroll callback the way a raw VScroll
	// does, so instead of saving continuously the browser leaves a way to ask
	// the current view where it is, and the moments that leave or replace it —
	// the next buildNotesBrowseView, openNote leaving for the passage, and
	// setNotesMode(false) on every mode exit — harvest the offset into
	// notesScroll first. The func is dropped when the list is torn down; the
	// offset survives it.
	notesScrollRead func() float32

	// loadPhase drives the startup loading screen. The Bible loads on a
	// background goroutine (so the window appears instantly and the iOS launch
	// watchdog can't SIGKILL us); while loadPhase != loadReady, CreateMainUI
	// renders only a spinner (loadPending) or an error+retry view (loadFailed)
	// and the native reading overlay is NOT attached. See StartBackgroundLoad.
	loadPhase loadPhase
	loadErr   error

	// fullPending is true when the app opened on the embedded Gospels seed (no cache
	// yet) and the complete Bible is still downloading in the background; it flips to
	// false once triggerFullDownload swaps the full text in. Drives the "downloading the
	// full Bible" banner on the book lists (incompleteBibleBanner). It is the DEFAULT
	// translation's half of the refresh's work list; staleVersions is every other
	// translation's (owedUpgrades).
	fullPending bool

	// seedOnly is true only when the displayed text really IS the 4-book
	// embedded Gospels seed. A stale-epoch boot also sets fullPending but
	// serves the reader's COMPLETE previous-epoch canon — the "showing the
	// Gospels for now" banner must never claim otherwise there.
	seedOnly bool

	// staleVersions names the translations known to be serving a SUPERSEDED
	// epoch — the previous decoder's output, complete but not current. The
	// epoch-migration fallback is deliberate and right, but it was only ever
	// announced for the DEFAULT version: fullPending is computed from that
	// one alone and triggerFullDownload re-targets it, so a reader restored
	// onto another translation offline, or switched onto one whose fetch
	// failed, read the old decode with no notice, no banner and no upgrade
	// for the whole session. Recorded per version so the picker can say so.
	// See D3 in docs/VERSION_STATES.md.
	//
	// With fullPending it is also the refresh's WORK LIST: every public-domain
	// translation recorded here is owed its upgrade while the app runs
	// (owedUpgrades, D17), and the mark is cleared when that lands. The launch
	// carries it to the live state (adoptLaunch, D18).
	staleVersions map[string]bool

	// fullRetryDelay is the current auto-retry backoff for triggerFullDownload.
	// It doubles on each consecutive failure (capped), so an offline reader who
	// already holds a complete previous-epoch Bible does not burn radio and
	// metered data all session upgrading text they can already read. Reset when
	// a fetch succeeds, and when nothing is owed, so that while it is above zero
	// a retry is armed (armUpgradeRetry). UI-goroutine only.
	fullRetryDelay time.Duration

	// fullDownloading guards triggerFullDownload to ONE in-flight fetch: the foreground
	// re-trigger and the post-failure auto-retry all funnel through it, so a flaky
	// connection can never stack overlapping full-Bible downloads. UI-goroutine only.
	fullDownloading bool

	// fullRebuildDeferred: a background data swap (applyFullDownload) landed
	// while a sheet owned the canvas, so its window rebuild — which drains
	// every overlay — is parked rather than yanking the sheet out from under
	// the reader. Set only by applyFullDownload; cleared only by rebuildWindow
	// (any full rebuild satisfies it); consumed by consumeDeferredFullRebuild
	// from the overlay-restore closures and refresh(). UI-goroutine only.
	fullRebuildDeferred bool

	// versionLoading guards switchVersionInteractive to ONE in-flight interactive
	// translation load: the loading modal used to be the interaction block, but
	// rebuildWindow (theme-variant flip, tablet rotation) can evict it
	// mid-download, after which the picker could start a second, racing fetch.
	// UI-goroutine only.
	versionLoading bool

	// stopping is set when the app is tearing down (window close / lifecycle stop)
	// so a late background result (e.g. a version download that finishes during
	// shutdown) can drop itself instead of mutating state off the main thread. On
	// desktop, fyne.Do runs its callback INLINE on the caller's goroutine once the
	// main loop has drained, so an unguarded apply would write state/Preferences
	// off-main during exit; this flag lets that callback bail. Read/written across
	// goroutines, hence atomic. See switchVersionInteractive + InstallReadingStateFlush.
	// On Android a stop ends the activity, not always the process, so the next
	// activity's start clears it again (activity_life.go).
	stopping atomic.Bool

	// activity records which activity started last and holds what landed
	// while stopping was set, for the next one (activity_life.go).
	activity activityLife

	// appliedTheme tracks the theme object last handed to app.Settings().SetTheme
	// so CreateMainUI re-applies it only when it actually changes — re-applying on
	// every rebuild forces a full canvas theme-walk + relayout (a real cost on a
	// phone, on every tab tap / navigation).
	appliedTheme fyne.Theme

	// loadingBar is the startup spinner (buildLoadingView). It animates every frame,
	// which pins the canvas dirty and forces full-tree repaints; once the Bible has
	// loaded and the reading view replaces it, the orphaned animation would keep
	// running (and the canvas repainting) until renderer-cache expiry. stopLoadingBar
	// halts it the moment we leave the loading phase.
	loadingBar *widget.ProgressBarInfinite

	// loadingMsg is the loading-screen status line (buildLoadingView). The first-run
	// fetch updates it per book via loadProgressFn so the spinner shows real progress
	// ("Downloading the Bible… John (43 of 66)") instead of a blind indeterminate bar.
	loadingMsg *canvas.Text

	// restoreWaitFocus requests that the next waiting view built on the UI
	// goroutine synchronously restore keyboard focus before spawning its request
	// goroutine. UI-goroutine only.
	restoreWaitFocus bool
}

// stopFindWait retires the controls of the old Find view. A detached bar keeps
// repainting, and a menu opened from a detached view must not restart a search.
func (s *AppState) stopFindWait() {
	if s.findSpeed != nil {
		s.findSpeed.close()
		s.findSpeed = nil
	}
	s.findModelLine = nil
	s.findWaitCol = nil
	if s.findBar != nil {
		s.findBar.Stop()
		s.findBar = nil
	}
}

// stopLoadingBar halts the startup spinner's animation (safe to call repeatedly /
// when absent) so it stops pinning the canvas dirty once loading is done.
func (s *AppState) stopLoadingBar() {
	if s.loadingBar != nil {
		s.loadingBar.Stop()
		s.loadingBar = nil
	}
	s.loadingMsg = nil
}

// loadPhase is the startup state machine for the background Bible load.
type loadPhase int

const (
	loadReady   loadPhase = iota // data is in; render the normal UI (the zero value, so a bare AppState — tests, helpers — is "ready" and renders the real UI)
	loadPending                  // loading; show the spinner
	loadFailed                   // first-run fetch failed (offline); show retry
)

// ChapterVisit is one entry in the reading history. The scroll anchor (top
// verse + within-verse delta, with a whole-chapter Frac fallback) records where
// the reader was when they left this chapter, so tapping it in the history bar
// returns them there instead of to the top. A zero anchor means top-of-chapter.
// The anchor fields are omitempty so plain (top-of-chapter) entries and pre-anchor
// saved blobs stay compact and backward-compatible.
type ChapterVisit struct {
	Book    string
	Chapter int
	Verse   int     `json:"v,omitempty"`
	Delta   float64 `json:"d,omitempty"`
	Frac    float64 `json:"f,omitempty"`
}

func (s *AppState) pal() palette {
	if s.theme != nil {
		return s.theme.palette()
	}
	return lightPalette
}

// keys returns the AI key store, binding it to the app's Preferences on first
// use. Always returns a usable (possibly inert) store.
func (s *AppState) keys() *keyStore {
	if s.aiKeys == nil {
		s.aiKeys = newKeyStore()
	}
	return s.aiKeys
}

// currentVersion returns the active translation's metadata (falls back to the
// default if CurrentVersion is unset, e.g. in unit tests).
func (s *AppState) currentVersion() BibleVersion {
	if v, ok := versionByID(s.CurrentVersion); ok {
		return v
	}
	v, _ := versionByID(defaultVersionID)
	return v
}

// baseBible is the default (public-domain) translation, used as the structural
// template for testing placeholders. nil only before the first load.
func (s *AppState) baseBible() *BibleData {
	if s.loadedVersions != nil {
		if b := s.loadedVersions[defaultVersionID]; b != nil {
			return b
		}
	}
	return s.Bible
}

func (s *AppState) refresh() {
	// The catch-all consume for a deferred background rebuild
	// (applyFullDownload): the sheet-close consume points (the overlay-restore
	// closures, including the Windows/Linux stand-in installSheetCloseConsume
	// hands out) normally get there first; this is the backstop for any close
	// path that never runs one, upgrading the first navigation after it to the
	// full rebuild — which repaints everything this refresh would have, plus
	// the chrome the swap changed (the downloading banner).
	if consumeDeferredFullRebuild(s) {
		return
	}
	if s.showReading != nil {
		s.showReading()
	}
	if s.syncSidebar != nil {
		s.syncSidebar()
	}
}

func (s *AppState) refreshReadingOnly() {
	if s.showReading != nil {
		s.showReading()
	}
}

func filterBooks(books []string, query string) []string {
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if trimmed == "" {
		return append([]string(nil), books...)
	}
	filtered := make([]string, 0, len(books))
	for _, book := range books {
		if strings.Contains(strings.ToLower(book), trimmed) {
			filtered = append(filtered, book)
		}
	}
	return filtered
}

func indexOfBook(books []string, target string) int {
	for i, book := range books {
		if book == target {
			return i
		}
	}
	return -1
}

func selectBook(state *AppState, book string, resetChapter bool) {
	state.CurrentBook = book
	if resetChapter {
		chapters := state.Bible.GetChapterNumbersForBook(book)
		if len(chapters) > 0 {
			state.CurrentChapter = chapters[0]
		} else {
			state.CurrentChapter = 1
		}
		addRecentChapter(state, state.CurrentBook, state.CurrentChapter)
	}
	state.IsSearching = false
	state.CanReturnToSearchResults = false
	clearHighlightedVerse(state)
}

func normalizeCurrentChapter(state *AppState, chapters []int) {
	if len(chapters) == 0 {
		state.CurrentChapter = 1
		return
	}
	for _, chapter := range chapters {
		if chapter == state.CurrentChapter {
			return
		}
	}
	state.CurrentChapter = chapters[0]
}

func moveChapter(state *AppState, step int) bool {
	chapters := state.Bible.GetChapterNumbersForBook(state.CurrentBook)
	if len(chapters) == 0 {
		return false
	}
	normalizeCurrentChapter(state, chapters)
	currentIdx := -1
	for i, chapter := range chapters {
		if chapter == state.CurrentChapter {
			currentIdx = i
			break
		}
	}
	if currentIdx == -1 {
		return false
	}
	nextIdx := currentIdx + step
	if nextIdx < 0 || nextIdx >= len(chapters) {
		return false
	}
	state.CurrentChapter = chapters[nextIdx]
	clearHighlightedVerse(state)
	addRecentChapter(state, state.CurrentBook, state.CurrentChapter)
	return true
}

// advanceToNextChapter moves to the next chapter in reading order, crossing into
// the first chapter of the next book at a book boundary. Returns false at the very
// end of the Bible (nothing after Revelation 22). Used by continuous audio
// playback to roll onto the next chapter when one finishes.
func advanceToNextChapter(state *AppState) bool {
	if state == nil || state.Bible == nil {
		return false
	}
	if moveChapter(state, 1) {
		return true // next chapter within the current book
	}
	// At the last chapter of the book → first chapter of the next book.
	books := state.Bible.Books
	idx := indexOfBook(books, state.CurrentBook)
	if idx < 0 || idx+1 >= len(books) {
		return false // end of the Bible
	}
	// Mirror moveChapter, NOT selectBook: selectBook also resets IsSearching /
	// CanReturnToSearchResults, and this runs from a background audio event —
	// it must never yank away results the reader is browsing. Within-book
	// advances already leave them alone.
	state.CurrentBook = books[idx+1]
	state.CurrentChapter = clampChapter(state.Bible, state.CurrentBook, 1)
	clearHighlightedVerse(state)
	addRecentChapter(state, state.CurrentBook, state.CurrentChapter)
	return true
}

// maxRecent caps the reading history. The slim history bar shows all but the
// current chapter, so this bounds how far back you can jump. The bar scrolls
// horizontally (it never wraps or truncates), so the cap is about keeping the
// history a jump-back tool rather than an archive — not about layout.
const maxRecent = 13

func addRecentChapter(state *AppState, book string, chapter int) {
	if chapter < 1 || book == "" {
		return
	}
	// Chapter audio is bound to the displayed text, so stop it when the reader moves
	// off the chapter that's playing. This single hook covers every navigation path
	// (arrows, picker, reference, search-jump, book select, history, VOTD/cross-ref),
	// since they all funnel through here; the fingerprint guard leaves a same-chapter
	// re-add (e.g. a history tap restoring a scroll anchor) playing.
	stopAudioForNav(state)
	// Plain navigation (arrows, picker, reference, search-jump) lands at the top of
	// the new chapter, so drop any pending restore target. navigateToVisit re-arms
	// one *after* calling us when the reader taps a history entry. (The launch
	// restore is set directly on AppState and never routes through here.)
	state.restore = nil
	updated := make([]ChapterVisit, 0, maxRecent)
	updated = append(updated, ChapterVisit{Book: book, Chapter: chapter})
	for _, v := range state.RecentChapters {
		if v.Book == book && v.Chapter == chapter {
			continue
		}
		updated = append(updated, v)
		if len(updated) == maxRecent {
			break
		}
	}
	state.RecentChapters = updated
	// A could-not-read-the-note notice belongs to the arrival that raised it,
	// and every navigation funnels through here — so this is the single place
	// it expires. (applyShareTarget sets it AFTER calling us, so the arrival's
	// own pass through here does not eat it.)
	state.NoteNotice = ""
	// Navigation resets focus to the default: every chapter arrival starts
	// from the default rule, and an explicit Show or Hide lasts until the
	// reader moves. (A version SWITCH deliberately does not come through here
	// and keeps focus — hard case 12: the note the reader opened survives the
	// switch.) applyShareTarget sets the arriving note's focus AFTER calling
	// us, so an arrival's own pass does not eat it.
	state.resetNoteFocus()
	// Every book/chapter navigation funnels through here, so this is also the
	// single place to pick up whatever note belongs to where the reader has just
	// landed — that is what makes a note reappear on a later visit rather than
	// living only as long as the link that brought it.
	applyNoteForCurrentChapter(state)
	// Every book/chapter navigation funnels through here, so this is the single
	// place to persist the current location + history (no-op without a Fyne app).
	persistReadingPosition(state)
}

// recentJumpTargets returns previously visited chapters (newest first),
// excluding the current one, for the history bar.
func recentJumpTargets(state *AppState, limit int) []ChapterVisit {
	if len(state.RecentChapters) <= 1 {
		return nil
	}
	out := make([]ChapterVisit, 0, limit)
	for i := 1; i < len(state.RecentChapters) && len(out) < limit; i++ {
		v := state.RecentChapters[i]
		// A TRAIL OUTLIVES THE TRANSLATION IT WAS MADE IN, and the reader's
		// trail is a mix: an evening in the WEBC leaves Tobit, Sirach and
		// 1 Maccabees in it, and none of them exists in the WEB. Offering
		// those after a switch put live buttons under a header naming a
		// translation without the book — tapping one painted a blank chapter
		// with both arrows dead and wrote the dead reference into the reading
		// position. The entries are KEPT (restoreRecent no longer deletes
		// them; they come back the moment the reader returns to a canon that
		// has them) and simply not offered here, which is the single place
		// every renderer of the bar reads. See D16 in docs/VERSION_STATES.md.
		if state.Bible != nil && !chapterExists(state.Bible, v.Book, v.Chapter) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// bookChapters groups recently visited chapters of one book. Chapters are the full
// visits (not bare numbers) so a history tap can restore the saved within-chapter
// scroll anchor, not just land at the top.
type bookChapters struct {
	Book     string
	Chapters []ChapterVisit
}

// groupVisitsByBook consolidates visits so each book appears once with its
// chapters, de-duplicated and in most-recently-read-first order (visits arrive
// newest-first, so append order already is). Books stay in most-recent-first
// order too. e.g. visits John 5, Genesis 1, John 1, John 3 -> "John 5,1,3" then
// "Genesis 1".
func groupVisitsByBook(visits []ChapterVisit) []bookChapters {
	index := make(map[string]int)
	seen := make(map[string]map[int]bool)
	groups := make([]bookChapters, 0, len(visits))
	for _, v := range visits {
		gi, ok := index[v.Book]
		if !ok {
			gi = len(groups)
			index[v.Book] = gi
			groups = append(groups, bookChapters{Book: v.Book})
			seen[v.Book] = make(map[int]bool)
		}
		if !seen[v.Book][v.Chapter] {
			seen[v.Book][v.Chapter] = true
			groups[gi].Chapters = append(groups[gi].Chapters, v)
		}
	}
	return groups
}

func clearHistory(state *AppState) {
	if len(state.RecentChapters) > 1 {
		state.RecentChapters = state.RecentChapters[:1]
	}
	persistReadingPosition(state)
}

func navigateToVisit(state *AppState, visit ChapterVisit) {
	// Belt-and-braces for D16: the bar no longer offers a visit this canon
	// cannot resolve, but a stale reference reaching here would navigate to a
	// blank chapter and then persist it as the reader's position.
	if state.Bible != nil && !chapterExists(state.Bible, visit.Book, visit.Chapter) {
		return
	}
	selectBook(state, visit.Book, false)
	state.CurrentChapter = visit.Chapter
	addRecentChapter(state, visit.Book, visit.Chapter) // clears state.restore
	// Return the reader to where they left off in this chapter, not the top, when
	// the visit carries a scroll anchor. Gated to this exact chapter; the native
	// overlay applies it on the next push (armPendingRestore) and the first user
	// scroll drops it (bibleTextReadingScrolled).
	if visit.Verse > 0 || visit.Frac > 0 {
		state.restore = &restoreAnchor{
			Book:    visit.Book,
			Chapter: visit.Chapter,
			Verse:   visit.Verse,
			Delta:   visit.Delta,
			Frac:    visit.Frac,
		}
		// addRecentChapter has just filed this chapter at the head of the
		// history pinned to its top, and the head is stamped again only when
		// the reader scrolls (captureSnapshot). Left there, a reader who taps
		// a second history entry before scrolling leaves this one with no
		// place, and the tap back opens the chapter at its top; and a kill
		// before the first scroll reopens the app there. So the head keeps the
		// place this tap restores until a scroll replaces it, and that place
		// is what is saved. restoreRecent carries the anchor onto the head at
		// launch for the same reason.
		updateCurrentVisitAnchor(state, visit.Verse, visit.Delta, visit.Frac)
		persistReadingAnchor(state, visit.Verse, visit.Delta, visit.Frac)
	}
	state.refresh()
}

// goToReference parses a free-form citation ("John 3:16", "Ps 23", "1 cor 13:4",
// "jn 3") and navigates to it: highlighting the verse when one is given, otherwise
// opening the chapter at the top. Returns false when the text is not a resolvable
// reference, so a caller (the Goto box) can show a gentle hint instead of jumping.
func goToReference(state *AppState, rawQuery string) bool {
	if state.Bible == nil {
		return false
	}
	book, chapter, verse, hasVerse, ok := state.Bible.parseReferenceQuery(rawQuery)
	if !ok {
		return false
	}
	if hasVerse {
		if match := state.Bible.GetVerse(book, chapter, verse); match != nil {
			goToVerse(state, *match)
			return true
		}
		// Verse out of range — fall back to opening the chapter rather than failing.
	}
	navigateToReference(state, book, chapter)
	return true
}

// executeSearch runs a full search (used on Enter). An exact single-verse
// reference like "John 3:16" jumps straight to the verse in context.
func executeSearch(state *AppState, rawQuery string) {
	trimmed := strings.TrimSpace(rawQuery)
	state.SearchQuery = trimmed

	if trimmed == "" {
		clearSearchState(state)
		state.refreshReadingOnly()
		return
	}

	// A PASTED SHARE LINK opens like a tapped one. This is how a link clicked
	// INSIDE a browser reaches every desktop build (browsers never hand an
	// https link to an app from their own address bar or page, on any
	// platform), and the only way in for the unsigned direct-download macOS
	// build. The OS does deliver links to the desktops otherwise: the Mac App
	// Store build through its delegate (share_link_macos.go), Windows and
	// Linux on the command line and through the single-instance handoff
	// (share_link_argv.go, single_instance.go). A reader pastes the link into
	// the box they already think of as "where I type things" — and it routes
	// through the very same HandleShareLink the OS entry points use, notes
	// gate, offer dialog and all. Mobile gets the same trick for free.
	if _, isLink := ParseShareLink(trimmed); isLink {
		if HandleShareLink(state, trimmed) {
			// The UI half ONLY. The link has just set its own mark on the verse
			// it names, and clearSearchState would put that out on its way past
			// — the passage opened with nothing lit, which reads as the link
			// half-working. What wants clearing here is the box and the results
			// the reader typed into, not the wash the link arrived to draw.
			clearSearchUI(state)
			if state.setSearchText != nil {
				state.setSearchText("")
			}
			return
		}
	}

	if book, chapter, verse, hasVerse, ok := state.Bible.parseReferenceQuery(trimmed); ok && hasVerse {
		if match := state.Bible.GetVerse(book, chapter, verse); match != nil {
			openSearchResult(state, *match)
			return
		}
	}

	runSearch(state, trimmed)
}

// searchResultsOnly powers live, as-you-type search. It only lists matches; it
// never navigates away, so typing a reference doesn't jump around mid-keystroke.
// It runs synchronously on the UI goroutine (no background timer), so it is
// race-free.
func searchResultsOnly(state *AppState, rawQuery string) {
	trimmed := strings.TrimSpace(rawQuery)
	state.SearchQuery = trimmed
	if trimmed == "" {
		clearSearchState(state)
		state.refreshReadingOnly()
		return
	}
	runSearch(state, trimmed)
}

// searchDebounceDelay is how long a search field waits for typing to settle
// before running the (synchronous, whole-corpus) search. Short enough to feel
// live, long enough that a fast typist doesn't queue a scan + results rebuild on
// every keystroke.
const searchDebounceDelay = 150 * time.Millisecond

// newSearchDebouncer returns an OnChanged handler that defers the search until
// typing pauses, plus a stop() to cancel a pending run. The trailing timer fires
// on its own goroutine, so the search (which mutates state + repaints widgets) is
// marshaled back to the UI goroutine. Call stop() from OnSubmitted, which
// searches immediately.
func newSearchDebouncer(state *AppState) (onChanged func(string), stop func()) {
	return newTrailingDebouncer(searchDebounceDelay, fyne.Do, func(s string) {
		searchResultsOnly(state, s)
	})
}

// newTrailingDebouncer is the mechanism behind newSearchDebouncer, split out so
// its STALE-FIRE guard is testable: timer.Stop() cannot cancel a timer whose
// callback has already fired and queued its marshalled run — without the
// generation check, a debounced search for an OLDER prefix could land AFTER an
// Enter-submitted search and silently overwrite its results. Every keystroke
// and every stop() bumps the generation; a queued run re-checks it inside the
// marshalled closure (the UI goroutine) and drops itself if superseded.
// onChanged/stop run on the UI goroutine (Entry callbacks) and gen is only read
// back inside the marshalled closure, so the counter needs no lock.
func newTrailingDebouncer(delay time.Duration, marshal func(func()), fire func(string)) (onChanged func(string), stop func()) {
	var timer *time.Timer
	gen := 0
	stop = func() {
		gen++
		if timer != nil {
			timer.Stop()
			timer = nil
		}
	}
	onChanged = func(s string) {
		gen++
		g := gen
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(delay, func() {
			marshal(func() {
				if g != gen {
					return // superseded by a newer keystroke or a submit
				}
				fire(s)
			})
		})
	}
	return onChanged, stop
}

func runSearch(state *AppState, trimmed string) {
	state.ActiveSearchQuery = trimmed
	state.aiSearchActive = false // a keyword search switches the results context
	state.searchScrollY = 0      // new results start at the top
	state.IsSearching = true
	state.CanReturnToSearchResults = false
	clearHighlightedVerse(state)

	if len([]rune(trimmed)) < 2 {
		state.SearchResults = nil
		state.SearchTruncated = false
		state.refreshReadingOnly()
		return
	}

	results, truncated := state.Bible.SearchSmartLimited(trimmed, 120)
	state.SearchResults = results
	state.SearchTruncated = truncated
	state.refreshReadingOnly()
}

// openSearchResult opens a single verse. openSearchResultRange is the same act
// for a passage that spans several — a note's range, say — kept as one function
// so the two arrivals cannot drift apart.
func openSearchResult(state *AppState, verse Verse) {
	openSearchResultRange(state, verse, 0)
}

func openSearchResultRange(state *AppState, verse Verse, endVerse int) {
	// Drop the search field's focus (and the soft keyboard) BEFORE rebuilding. When a
	// result is tapped the Search-tab field is usually still focused; jumping to the
	// Read tab then dismissing the keyboard can leave the field's pixels ghosting over
	// the reading header (Fyne doesn't always fully repaint the strip above the native
	// text overlay). Unfocusing first removes the field cleanly.
	if state.window != nil {
		if c := state.window.Canvas(); c != nil {
			c.Unfocus()
		}
	}

	// ONE RULER (D15). A Verse is a reference in SOME translation's numbering,
	// and this function is handed one by more than one producer — the keyword
	// list, the AI list, and anything added later. The keyword list is now
	// re-derived when the translation changes, but the guard belongs here too:
	// navigating to a book the loaded canon does not contain paints a blank
	// chapter with both arrows dead, and — the durable half — writes that dead
	// reference into the reading position and the recent-chapters history,
	// where it outlives the session. Refuse, and say so rather than appearing
	// to ignore the tap.
	if state.Bible != nil && state.Bible.GetChaptersForBook(verse.BookName) == 0 {
		showLinkNotice(state, "Not in this translation",
			verse.BookName+" "+strconv.Itoa(verse.Chapter),
			searchResultOutsideCanonMessage(state, verse.BookName))
		return
	}

	// BEFORE the navigation: what would this arrival's mark suppress? (The
	// navigation's own derive transiently opens the chapter's note, so a later
	// capture would lie — see AppState.suppressionTookOpen.)
	state.captureSuppressionTake(verse.BookName, verse.Chapter)
	selectBook(state, verse.BookName, false)
	state.CurrentChapter = verse.Chapter
	addRecentChapter(state, verse.BookName, verse.Chapter)
	// The reader asked to go here. Place the view even if this is the chapter
	// already on screen with the very same verse already lit — otherwise the tap
	// does nothing visible (see AppState.forceReposition).
	state.forceReposition = true
	// And drop any pending "reopen where you left off" target: it now outranks the
	// highlight in the reading panes, so leaving it armed would send an explicit
	// arrival to the saved position instead of the verse just asked for.
	state.restore = nil
	if verse.Verse > 0 {
		state.setMark(hlSearch, VerseSpan{
			VersionID: state.currentVersion().ID,
			Book:      verse.BookName,
			Chapter:   verse.Chapter,
			Lo:        verse.Verse,
			Hi:        endVerse,
		})
	} else {
		state.clearMark()
	}
	state.IsSearching = false
	state.CanReturnToSearchResults = true
	state.refresh()
	if state.surfaceReading != nil {
		state.surfaceReading()
	}

	// Belt-and-braces: force one full repaint a beat after the rebuild so any stale
	// paint of the now-removed search field is cleared from the header strip.
	if state.window != nil {
		arrivalRepaintAfter(arrivalRepaintDelay, func() {
			if state.window == nil {
				return
			}
			if c := state.window.Canvas(); c != nil && c.Content() != nil {
				c.Content().Refresh()
			}
		})
	}
}

// arrivalRepaintDelay is the beat after a search arrival's rebuild at which
// the whole window is repainted once more.
const arrivalRepaintDelay = 160 * time.Millisecond

// arrivalRepaintAfter runs f on the UI goroutine after d: the one door the
// search arrival's repaint goes through. The suite shuts it in TestMain.
// Under the test driver fyne.Do runs its closure on the timer's own
// goroutine, so the repaint laid out a test's whole window 160ms after that
// test had ended, while a later one was laying out its own. Fyne keeps the
// theme a ThemeOverride lays out in on one global stack with no lock
// (internal/theme's PushRenderingTheme and PopRenderingTheme), and a pop on
// the timer's goroutine, between its two writes, handed the other goroutine a
// nil theme: the verse-of-the-day card test, the first heavy layout after
// the full-UI test's arrival, failed now and then with a nil dereference in
// Fyne's padding or button sizing. In the app fyne.Do marshals to the one UI
// goroutine, so the two layouts never overlap there.
var arrivalRepaintAfter = func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }

func clearHighlightedVerse(state *AppState) {
	state.clearMark()
}

// captureSuppressionTake records, at a foreign-mark verb's ENTRY, whether the
// suppression the mark is about to cause takes an OPEN note off the page. book
// and chapter are the arrival's target: only a mark landing on the chapter the
// reader is already standing on can take the note in front of their eyes —
// a cross-chapter arrival suppresses a note the reader never had open, and the
// release must not open it for them.
//
// Called BEFORE the verb navigates, because the navigation's own derive
// transiently opens the chapter's note and would make a later capture lie
// (see AppState.suppressionTookOpen). When an earlier foreign mark already
// owns the page, a new mark on the SAME chapter merely replaces it — what the
// FIRST suppression took is still the truth, so the record is kept; a new
// chapter restarts the question.
func (s *AppState) captureSuppressionTake(book string, chapter int) {
	if s == nil {
		return
	}
	if s.mark.live() && !s.mark.fromNote() {
		if book == s.CurrentBook && chapter == s.CurrentChapter {
			return // the same page's jailer changes; the debt does not
		}
		s.suppressionTookOpen = false
		return
	}
	s.suppressionTookOpen = s.ActiveNote != "" && !s.NoteMinimized &&
		book == s.CurrentBook && chapter == s.CurrentChapter
}

// clearHighlightAndRederive is the clear verb the highlight's own controls end
// on — the native "Clear highlight" tap (bibleTextHighlightCleared) and the
// back-to-results bar's X and Back. Clearing a foreign mark releases the
// suppression it caused (the plan derives Open again at the next render), but
// only the projection re-raises the note's own hlNote mark — setMark REPLACED
// the note's mark when the foreign one went up — so a bare clear re-opened the
// bubble with its verse unwashed until the next navigation re-derived. The
// navigation paths keep calling clearHighlightedVerse bare: they all funnel
// through addRecentChapter, whose own tail ends on this same projection.
//
// RELEASE GIVES BACK WHAT SUPPRESSION TOOK, NEVER MORE. The earlier rule said
// a suppressed note RESTORES when the search clears; the honest synthesis with
// the observed defect — a minimized note maximizing by itself on release — is:
// if the note was OPEN when the foreign mark arrived, clearing re-opens it
// whole (the earlier rule, unchanged); if it was only ever a pill here —
// stored-minimized, or it arrived DURING the suppression and the reader never
// saw it open — clearing leaves it a pill, and the reader's own tap is what
// opens it.
// The record is the verbs' entry-time capture (captureSuppressionTake);
// nothing here is stored, and the next navigation restarts the question.
func clearHighlightAndRederive(state *AppState) {
	if state == nil {
		return
	}
	releaseToPill := state.mark.live() && !state.mark.fromNote() && !state.suppressionTookOpen
	state.suppressionTookOpen = false // the suppression ends with its mark
	clearHighlightedVerse(state)
	if !releaseToPill {
		applyNoteForCurrentChapter(state)
		return
	}
	// The suppression took nothing open, so the release opens nothing: focus
	// falls to NONE (the plan keeps every note a chip — N3's spelling of "do
	// not open on release") and the Apple mirror is collapsed SESSION-ONLY —
	// no store write, exactly like the derived suppression it replaces. The
	// pill carries no wash, matching Hide's "bubble and highlight come down
	// together"; the reader's tap (the pill press / a chip tap) is the Show
	// verb and opens the note whole.
	state.focusNone()
	applyNoteForCurrentChapter(state)
	if state.ActiveNote != "" {
		state.NoteMinimized = true
		state.clearMarkFromNote()
	}
}

// clearSearchState empties the search UI AND puts out the wash that search put
// on the page. clearSearchUI is the first half on its own, for the one caller
// that must not take the second.
func clearSearchState(state *AppState) {
	clearSearchUI(state)
	clearHighlightedVerse(state)
}

func clearSearchUI(state *AppState) {
	abandonAISearch(state) // never leave a Find running behind a torn-down view
	state.SearchQuery = ""
	state.ActiveSearchQuery = ""
	state.SearchResults = nil
	state.SearchTruncated = false
	state.IsSearching = false
	state.CanReturnToSearchResults = false
	state.aiSearchActive = false
	state.aiSearchQuery = ""
	state.aiSearchResults = nil
	state.aiSearchErr = nil
	state.aiSearchLoading = false
	state.aiSearchCancelled = false
}

// isVerseHighlighted USED TO LIVE HERE. It is deleted, not shimmed.
//
// It answered a bool, and every one of its five callers was a renderer deciding
// what to paint. That is now chapterTint(state).of(verse) — one answer per
// chapter, a VALUE rather than a bool, in tint.go. Keeping this as a thin
// wrapper would have left a second way to ask the same question, spelled as the
// bool the notes rework has to stop it being; the next person adding a surface
// would have found the easier one.
