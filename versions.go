package bibletext

// Bible translations (versions). The reader can switch between translations; the
// active one's text lives in AppState.Bible and is swapped on switch. Most versions
// are the 66-book Protestant canon; the World English Bible (Catholic) adds the
// 73-book deuterocanon (see catholic.go). Navigation, search and the UI are data-driven
// off BibleData.Books, so they need no per-version special-casing either way.
//
// Licensing. The World English Bible and Berean Standard Bible are public domain
// and come from the free, key-less bible.helloao.org (one request each). A
// copyrighted translation requires a distribution
// license (see README → "Bible versions"). Until a license + credentials are
// configured it is NOT user-selectable: the picker shows it as "evaluation
// in progress" and tapping is disabled, so a shipped build never exposes
// placeholder text to end users. The full testing/placeholder path stays in the
// code and can be exercised for internal QA by setting BIBLETEXT_ENABLE_TESTING=1
// (see canSelect + testingVersionsEnabled). The retrieval/cache/UI are fully
// wired — only the licensed provider's HTTP calls remain to be filled in
// (licensedAPISource.fetch), at which point the version becomes selectable
// automatically with real text.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// defaultVersionID is the translation shown on first launch (public domain, so
// it always loads with no license). It also acts as the structural "base" used
// to shape testing placeholders for not-yet-licensed versions.
const defaultVersionID = "web"

// BibleVersion describes one selectable translation.
type BibleVersion struct {
	ID        string // stable id; also the per-version cache filename ("web","lsb","nkjv")
	Name      string // full name, e.g. "World English Bible"
	Abbrev    string // short label, e.g. "WEB"
	Publisher string // one-line rights/copyright note, shown in the picker

	// LicenseNotice is the attribution the rights holder requires displayed
	// with the text — shown in the picker once the version is actually
	// licensed and serving real text (versionRow). Empty for public-domain
	// versions, whose Publisher line already says everything.
	LicenseNotice string

	// PublicDomain marks freely-distributable text (no license required).
	PublicDomain bool

	// PublisherCrossRefs shows the edition's OWN cross-references in the
	// cross-references panel (publisher_xrefs.go, publisher_xrefs_public.go),
	// ahead of the Treasury of Scripture Knowledge. True in every build for
	// the NKJV and the public-domain / CC0 editions (WEB, WEBC, BSB).
	PublisherCrossRefs bool

	// cacheEpoch invalidates this version's on-disk cache when its DECODING
	// changes (not the cache file format — that is cacheSchemaVersion). The cache
	// stores already-decoded text, so a decoder fix would otherwise stay masked by
	// a stale cache. Bumping the epoch versions the cache path
	// (bibletext-<id>-v<epoch>.json), so existing installs re-fetch and re-decode
	// only THIS version; others keep their caches. 0 = legacy unversioned path.
	//
	// A LICENSED version's bump costs more than a public-domain one's. The
	// startup fast path never serves its superseded epoch. In the shipping
	// build nothing does, and the startup sweep deletes it
	// (purgeSupersededLicensedCaches), so a reader whose first launch after
	// the release is offline reads the default translation until the edition
	// can be fetched again. In the next major release (nextRelease,
	// docs/NEXT.md) that copy serves as a bridge (loadLicensedBridge): while
	// no current-epoch copy loads, after the fetch of the current epoch has
	// failed, and while it is inside licensedRecencyWindow measured from its
	// own saved-at stamp. That reader goes on reading the edition from the
	// copy they already hold, marked as a previous edition, and the next load
	// of the translation that can fetch replaces it and deletes it: a launch
	// that restores it, or the reader choosing it or a link to it, which
	// never takes that copy from memory (bridgeInMemory). A superseded copy
	// past its window is never served and the startup sweep deletes it. In
	// both, every re-fetch spends the provider's quota, and a licensed copy is
	// re-fetched within licensedRecencyWindow anyway, so the bump only brings
	// a decoder change forward by up to that window.
	cacheEpoch int

	// source fetches the real, licensed text. When it is unavailable (no
	// license/credentials configured), the app falls back to a clearly-labeled
	// testing placeholder. nil is treated as "never available" (testing only).
	source bibleSource
}

// isTesting reports whether this version currently serves placeholder text
// rather than real scripture (because its licensed source isn't available yet).
func (v BibleVersion) isTesting() bool { return v.source == nil || !v.source.available() }

// canSelect reports whether a user may switch to this version. It is true only
// when real text is available — public domain, or licensed *and* configured.
// Versions still in placeholder mode are deliberately NOT selectable in a normal
// build (the picker shows them as "evaluation in progress"), so no copyrighted
// placeholder text is ever exposed to end users. Setting BIBLETEXT_ENABLE_TESTING=1
// unlocks them for internal QA of the placeholder flow.
func (v BibleVersion) canSelect() bool {
	return !v.isTesting() || testingVersionsEnabled()
}

// registeredVersions is the ordered list shown in the version picker.
var registeredVersions = []BibleVersion{
	{
		ID: "web", Name: "World English Bible", Abbrev: "WEB",
		Publisher: "Public Domain", PublicDomain: true, PublisherCrossRefs: true,
		// epoch 5: Psalm superscriptions + their notes. Epoch 4 omitted-verse
		// orphan notes (Luke 17:36 and kin — the WEB carries 5); epoch 3
		// footnote capture; epoch 2 poem-clause line breaks (epoch 1,
		// unreleased, folded in).
		// epoch 8: the indent depth of each poetry line; epoch 7 the
		// publisher's section headings, kept instead of skipped;
		// epoch 6 the publisher's paragraphing, recovered from the edition's
		// own USFM because the feed drops about 92% of it (paragraph_web.go).
		cacheEpoch: 9,
		source:     webSource{},
	},
	{
		ID: "bsb", Name: "Berean Standard Bible", Abbrev: "BSB",
		Publisher: "Public Domain (CC0)", PublicDomain: true, PublisherCrossRefs: true,
		// epoch 6: Psalm superscriptions + their notes (the BSB carries 116
		// titles and 36 title notes). Epoch 5 omitted-verse orphan capture
		// (decoder-version hygiene; zero BSB orphans); epoch 4 footnote
		// capture; epoch 3 poem-clause line breaks; epoch 1 punctuation
		// spacing.
		// epoch 9: the indent depth of each poetry line; epoch 8 the
		// publisher's section headings, kept instead of skipped. After
		// removing one leaked reference line, 3,090 are drawn. Epoch 7 the publisher's paragraphing, read from
		// the feed's own chapter-level break nodes instead of being skipped.
		cacheEpoch: 9,
		source:     bsbSource{},
	},
	{
		ID: "webc", Name: "World English Bible (Catholic)", Abbrev: "WEBC",
		Publisher: "Public Domain", PublicDomain: true, PublisherCrossRefs: true,
		// 73-book Catholic canon (deuterocanon) from bible.helloao.org, decoded by
		// USFM id into traditional Catholic order — see catholic.go.
		// epoch 8: the indent depth of each poetry line; epoch 7 the
		// publisher's section headings, kept instead of skipped;
		// epoch 6 the publisher's paragraphing, from the edition's own USFM;
		// epoch 5 Psalm superscriptions + notes; 4 omitted-verse orphans (29);
		// 3 footnote capture; 2 poem-clause breaks.
		cacheEpoch: 9,
		source:     webCatholicSource{},
	},
	{
		ID: "nkjv", Name: "New King James Version", Abbrev: "NKJV",
		Publisher:          "© Thomas Nelson (HarperCollins Christian) — license required",
		PublisherCrossRefs: true,
		// The notice Thomas Nelson requires with NKJV text, plus the visible
		// API.Bible attribution its terms require. Rendered by the picker
		// only while the version is licensed and serving real text.
		LicenseNotice: "Scripture taken from the New King James Version®. Copyright © 1982 " +
			"by Thomas Nelson. Used by permission. All rights reserved. Text provided via API.Bible (api.bible).",
		// epoch 2: Psalm superscriptions (the "d" paragraph, which the feed
		// only carries with include-titles=true), and no stray line break in
		// front of a verse that opens with a cross-reference;
		// epoch 1: cross-reference note capture (include-notes=true; the feed
		// carries no translator footnotes — probed live 2026-08-26).
		// epoch 7: the small capitals the edition sets the divine name in,
		// kept as offsets instead of being uppercased into the letters — the
		// stored text is the publisher's own characters again, so a reader who
		// copies a verse no longer receives a spelling no edition prints;
		// epoch 6: the indent depth of each poetry line; epoch 5 the
		// translators' supplied words — the italics of the King
		// James tradition — kept as offsets, and a note inside a heading kept
		// with its heading instead of landing on a verse; epoch 4 the
		// publisher's section headings and acrostic letters, kept instead of
		// skipped; epoch 3 the publisher's paragraphing, read from
		// the feed's own paragraph blocks, with the passage walk overlapping one
		// verse so a chunk boundary cannot invent one.
		// epoch 8, in the next major release only (nkjvCacheEpoch): the
		// headings a chapter has after a passage-chunk boundary
		// (mergeChunkHeadings — 155 of them, eighteen of Psalm 119's acrostic
		// letters among them), and the small capitals the edition sets the
		// divine name in inside a heading or a psalm's title
		// (Heading.SmallCaps, Superscription.SmallCaps). Two decoder changes
		// batched into one epoch, because an epoch costs every reader a
		// download of the whole edition. Without it a copy decoded before them
		// serves until its recency window runs out, which is what the shipping
		// build does: there both reach a reader's copy when it is next
		// re-fetched, within licensedRecencyWindow. The epoch also brings
		// forward the tagged citations in each cross-reference note
		// (Footnote.Refs), which shipped without an epoch. Older copies still
		// resolve citations from the note text until their next refresh. The
		// verse text is unchanged, so the red-letter and versification tables
		// carry over as they are.
		cacheEpoch: nkjvCacheEpoch(),
		source:     newBYOKLicensedSource("nkjv", nkjvProviderBibleID),
	},
}

// nkjvCacheEpoch is the NKJV's cacheEpoch: 7 in the shipping build, 8 in the
// next major release (nextRelease, docs/NEXT.md). At 8 the first launch that
// can reach API.Bible fetches every reader's edition again, about 13 MB once,
// rather than serving the copy decoded before the fixes the registry entry
// lists until its recency window runs out.
func nkjvCacheEpoch() int {
	if nextRelease {
		return 8
	}
	return 7
}

func bibleVersions() []BibleVersion { return registeredVersions }

func versionByID(id string) (BibleVersion, bool) {
	for _, v := range registeredVersions {
		if v.ID == id {
			return v, true
		}
	}
	return BibleVersion{}, false
}

// --- Sources ----------------------------------------------------------------

// bibleSource knows how to obtain the full text of one version.
type bibleSource interface {
	// available reports whether this source can return real, licensed text now.
	available() bool
	// fetch returns the complete BibleData (only meaningful when available()).
	fetch() (*BibleData, error)
}

// webSource serves the public-domain World English Bible from bible.helloao.org in a
// SINGLE request (decoded by the same helloao path as the BSB — see fetchWEBFromHelloAO
// in bsb.go). It replaced the original bible-api.com per-chapter fetch (~1189 rate-limited
// requests, FetchBibleFromAPI), which often never completed and left first-run readers
// stuck on the embedded Gospels seed.
type webSource struct{}

func (webSource) available() bool            { return true }
func (webSource) fetch() (*BibleData, error) { return fetchWEBFromHelloAO() }

// licensedAPISource is the structured path for a copyrighted translation served
// by a licensed Bible API (e.g. scripture.api.bible). It activates only when
// BOTH are true: we hold a distribution license for the translation, and the
// provider credentials are configured. This double gate makes it impossible to
// ship copyrighted text by accident. Configuration is via environment so no
// secrets live in the repo:
//
//	BIBLE_API_KEY                  provider API key (shared across versions)
//	BIBLETEXT_LICENSE_<ID>=1      explicit "we are licensed for <ID>" opt-in
//	BIBLETEXT_PROVIDER_ID_<ID>    the provider's bible id for this translation
//
// (<ID> is the upper-cased version id, e.g. NKJV.)
type licensedAPISource struct {
	versionID string
	// defaultProviderBibleID makes the translation BYOK-capable: a reader who
	// stores their OWN free API.Bible key in Settings unlocks it with no env
	// configuration — their API.Bible account carries the licence for their
	// use. Blank = env-only (translations whose provider id we have not
	// verified stay operator-gated).
	defaultProviderBibleID string
}

// nkjvProviderBibleID is the NKJV's id in API.Bible's catalogue (HarperCollins,
// "Standard License"), verified live 2026-08-11.
const nkjvProviderBibleID = "63097d2a0a2f7db3-01"

func newLicensedSource(versionID string) *licensedAPISource {
	return &licensedAPISource{versionID: versionID}
}

func newBYOKLicensedSource(versionID, providerBibleID string) *licensedAPISource {
	return &licensedAPISource{versionID: versionID, defaultProviderBibleID: providerBibleID}
}

// byokCapable reports whether v can be unlocked by the reader's own
// API.Bible key (as opposed to operator/env licensing only).
func byokCapable(v BibleVersion) bool {
	s, ok := v.source.(*licensedAPISource)
	return ok && s.defaultProviderBibleID != ""
}

// isLicensedSource reports whether v's text comes from a licensed provider —
// content the app holds under terms, not in perpetuity. Licensed caches get
// the recency/expiry treatment below; public-domain caches never do.
func isLicensedSource(v BibleVersion) bool {
	_, ok := v.source.(*licensedAPISource)
	return ok
}

// licensedRecencyWindow is how long a licensed translation's on-device copy
// may serve before it must be revalidated against the provider. API.Bible's
// Terms (§11 Content Recency Requirements, 3 Aug 2026) require stored content
// to be checked for updates at least every 30 days; the app enforces exactly
// that window rather than treating the cache as permanent the way it does for
// public-domain text.
const licensedRecencyWindow = 30 * 24 * time.Hour

// licensedCacheStale reports whether the cache at path is past the recency
// window. A missing or unreadable cache is NOT stale — it is simply absent,
// and the normal load path handles that.
func licensedCacheStale(path string) bool {
	savedAt, err := cacheSavedAt(path)
	if err != nil {
		return false
	}
	return currentUTCTime().Sub(savedAt) > licensedRecencyWindow
}

// licensedCopyInsideWindow reports whether the licensed copy at path is
// inside licensedRecencyWindow measured from its OWN saved-at stamp: the one
// age a superseded epoch may be served on (loadLicensedBridge) or kept for
// (purgeSupersededLicensedCaches), both in the next major release only. The
// boundary is licensedCacheStale's: a copy exactly licensedRecencyWindow old
// is inside it, and so is one stamped ahead of the clock, which
// licensedCacheStale holds fresh (clock skew). The default is the opposite
// one. A stamp that cannot be read is NOT inside the window: this answer is
// what allows a copy nothing will revalidate to be served, where
// licensedCacheStale's only decides whether to refetch a current copy that
// the full load path then decodes and validates itself.
func licensedCopyInsideWindow(path string) bool {
	savedAt, err := cacheSavedAt(path)
	if err != nil {
		return false
	}
	return currentUTCTime().Sub(savedAt) <= licensedRecencyWindow
}

// purgeUnavailableLicensedCaches removes on-device copies of licensed
// translations whose licence configuration is GONE — the removal obligation
// that comes with holding content under terms (API.Bible §10: content must be
// removed on termination/deactivation). Public-domain caches are never
// touched. Called once at startup, off the UI goroutine.
func purgeUnavailableLicensedCaches() {
	for _, v := range registeredVersions {
		if !isLicensedSource(v) || v.source.available() {
			continue
		}
		// A DEFINITIVE negative is required, not merely a falsy available().
		// The credential store can fail to answer — before the first unlock
		// after a reboot, or on any error other than item-not-found — and
		// available() reports false either way. Deleting on that answer
		// destroys the reader's only local copy of a translation whose
		// licence is in fact perfectly intact, offline, with nothing to
		// restore it from. The removal obligation attaches to a licence that
		// is GONE, and a store that did not answer has not told us that.
		//
		// Scoped to the version whose unavailability actually turns on the
		// key: a version unavailable because its operator opt-in or provider
		// id is absent is deterministic, and stays purgeable.
		if src, ok := v.source.(*licensedAPISource); ok && src.apiKey() == "" &&
			!sharedKeys().bibleKeyKnownAbsent() {
			continue
		}
		_ = os.Remove(cachePathForVersion(v.ID))
		for _, path := range supersededCachePaths(v) {
			_ = os.Remove(path)
		}
	}
}

// apiKey resolves the provider credential: the operator's environment first
// (development), then the reader's key from Settings, then the compiled Store
// release fallback.
func (s *licensedAPISource) apiKey() string {
	if k := strings.TrimSpace(os.Getenv("BIBLE_API_KEY")); k != "" {
		return k
	}
	return sharedKeys().bibleAPIKey()
}

// licensed reports whether rights to this translation's text are in place:
// the explicit operator env opt-in, or — for default-provider translations —
// an effective API.Bible key from Settings or the compiled Store fallback. A
// key not entitled to the translation fails with the provider's rejection.
func (s *licensedAPISource) licensed() bool {
	if envTruthy(os.Getenv("BIBLETEXT_LICENSE_" + strings.ToUpper(s.versionID))) {
		return true
	}
	return s.defaultProviderBibleID != "" && sharedKeys().bibleAPIKey() != ""
}

// providerVersionID is the licensed provider's id for this translation — the
// env override wins, else the built-in id of a BYOK-capable translation.
func (s *licensedAPISource) providerVersionID() string {
	if id := strings.TrimSpace(os.Getenv("BIBLETEXT_PROVIDER_ID_" + strings.ToUpper(s.versionID))); id != "" {
		return id
	}
	return s.defaultProviderBibleID
}

func (s *licensedAPISource) available() bool {
	return s.apiKey() != "" && s.licensed() && s.providerVersionID() != ""
}

func (s *licensedAPISource) fetch() (*BibleData, error) {
	if !s.available() {
		return nil, fmt.Errorf("version %q: licensed source not configured "+
			"(need a distribution license, BIBLE_API_KEY, BIBLETEXT_LICENSE_%s=1 and BIBLETEXT_PROVIDER_ID_%s)",
			s.versionID, strings.ToUpper(s.versionID), strings.ToUpper(s.versionID))
	}
	return fetchAPIBible(strings.ToUpper(s.versionID), s.providerVersionID(), s.apiKey())
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// testingVersionsEnabled unlocks the not-yet-licensed versions for internal QA,
// making them selectable so the placeholder flow can be exercised end to end.
// It is off by default, so shipped builds never expose placeholder text to users
// (they see the versions as "evaluation in progress", not selectable).
func testingVersionsEnabled() bool {
	return envTruthy(os.Getenv("BIBLETEXT_ENABLE_TESTING"))
}

// --- Loading + placeholders -------------------------------------------------

// dataMode distinguishes real scripture from a testing placeholder.
type dataMode int

const (
	modeReal dataMode = iota
	modeTesting
)

// loadVersionData returns the data for a version. Versions whose source is
// available load real text (per-version cache, else fetch + cache). Versions
// without an available source get a clearly-labeled testing placeholder that
// mirrors base's book/chapter/verse structure so navigation and search behave
// realistically.
// loadVersionFromCacheOnly returns a version's data from the on-disk cache WITHOUT any
// network fetch — used for the instant first paint before deciding whether to seed the
// Gospels. It returns an error (never a fetch) on a cache miss.
func loadVersionFromCacheOnly(v BibleVersion) (*BibleData, dataMode, error) {
	// EVERY miss reports the same mode. The four miss branches used to
	// disagree — this one said modeTesting and the other three modeReal —
	// which is harmless only for as long as every caller checks the error
	// first and ignores the mode. One of them already assigns the returned
	// mode on its success path, so the accident is one reader away from
	// being load-bearing. See D8 in docs/VERSION_STATES.md.
	if v.source == nil || !v.source.available() {
		return nil, modeReal, errCacheNotFound
	}
	// A LICENSED cache past its recency window must not be served from the
	// fast path: report a miss so startup takes the full load path, which
	// revalidates (refetches) it. Public-domain versions keep their
	// serve-forever behaviour — this gate exists because API.Bible's terms
	// require it, not because the text goes stale.
	if isLicensedSource(v) && licensedCacheStale(cachePathForVersion(v.ID)) {
		return nil, modeReal, errCacheNotFound
	}
	noFetch := func() (*BibleData, error) { return nil, errCacheNotFound }
	data, _, err := loadBibleData(noFetch, cachePathForVersion(v.ID), currentUTCTime)
	if err == nil {
		applyPublisherCrossRefs(v.ID, data)
		return data, modeReal, nil
	}
	// The superseded-epoch walk below serves a previous decode with no
	// further question — right for public-domain texts, wrong for licensed
	// ones on THIS path, which runs before any fetch has been tried. In the
	// next major release a licensed superseded epoch is served only by
	// loadVersionFallback, after the fetch has failed, and only inside that
	// copy's own recency window (loadLicensedBridge); in the shipping build
	// it is never served.
	if isLicensedSource(v) {
		return nil, modeReal, errCacheNotFound
	}
	// EPOCH-MIGRATION FALLBACK (incident-hardening): a cacheEpoch bump moves the
	// cache to a new filename, so the first post-update launch misses here even
	// though a complete, valid old-epoch cache sits on disk. Read the superseded
	// paths rather than pretending the reader has no Bible — an offline upgrader
	// keeps their full canon (old decoder output) and their reading history,
	// and the background refetch upgrades the text when the network returns.
	// This is the data-layer root of the history-erasure incident: the miss
	// used to drop startup to the Gospels seed, whose 4-book canon made every
	// saved non-Gospel position look invalid.
	for _, path := range supersededCachePaths(v) {
		if data, _, err := loadBibleData(noFetch, path, currentUTCTime); err == nil {
			applyPublisherCrossRefs(v.ID, data)
			return data, modeReal, nil
		}
	}
	return nil, modeReal, errCacheNotFound
}

// loadVersionFallback is what a translation can still serve once
// loadVersionData has failed to give it — offline, the provider refusing the
// key, or the quota spent — and it is called only from there: the launch's
// restore of the saved translation and the end of an interactive load. It is
// the cache-only read, and for a licensed translation in the next major
// release the bridge besides (loadLicensedBridge). In the shipping build it is
// the cache-only read and nothing else.
//
// It is kept apart from loadVersionFromCacheOnly, the startup fast path that
// runs before any fetch, so that the only way to a licensed superseded epoch
// is through a fetch that has failed: a licensed edition whose current epoch
// loads, or whose fetch succeeds, is never served from a previous epoch.
func loadVersionFallback(v BibleVersion) (*BibleData, dataMode, error) {
	data, mode, err := loadVersionFromCacheOnly(v)
	if err == nil || !isLicensedSource(v) {
		return data, mode, err
	}
	if bridged, berr := loadLicensedBridge(v); berr == nil {
		return bridged, modeReal, nil
	}
	return nil, mode, err
}

// loadLicensedBridge serves a licensed translation's SUPERSEDED epoch — the
// copy a reader already holds when a cacheEpoch bump renames the cache — in
// the next major release (nextRelease, docs/NEXT.md). The shipping build has
// no bridge: it refuses every copy, and a licensed superseded epoch is never
// served. In the next release it serves one only when all three hold:
//
//   - no current-epoch copy loads. versionCacheIsCurrent loads rather than
//     stats, for V1's reason, so a torn file at the current path is no copy;
//   - the fetch of the current epoch has failed. This is reached only through
//     loadVersionFallback, whose callers come to it from a loadVersionData
//     that tried the current cache and then the provider;
//   - the copy is inside licensedRecencyWindow measured from its own
//     saved-at stamp (licensedCopyInsideWindow).
//
// A copy that meets them is the edition the reader held before the release,
// inside the window it could have served in under its old name, so serving
// it is what the app would have done had the epoch not moved. Newest first,
// as in the public-domain walk.
//
// It reads and never writes. The copy keeps its own stamp, so its window
// ends when it would have ended; nothing here deletes it either. The purge in
// loadVersionData removes it the moment the current epoch is on disk, and the
// startup sweep once its window is over (purgeSupersededLicensedCaches).
//
// The callers mark the translation as showing a previous edition (D3), so the
// picker says so. The refresh never fetches it, because the app never spends
// the provider's quota on its own initiative (owedUpgrades). What asks for the
// current epoch is what asks for any licensed translation: a load of it,
// which tries the provider before it falls back here. A launch makes one when
// it restores the translation, and in a session the reader's choice of it, or
// a link to it, makes one: the copy served here is never taken from memory
// instead (bridgeInMemory). While it stays on screen, nothing asks.
func loadLicensedBridge(v BibleVersion) (*BibleData, error) {
	if !nextRelease || !isLicensedSource(v) || v.source == nil || !v.source.available() || versionCacheIsCurrent(v) {
		return nil, errCacheNotFound
	}
	noFetch := func() (*BibleData, error) { return nil, errCacheNotFound }
	for _, path := range supersededCachePaths(v) {
		if !licensedCopyInsideWindow(path) {
			continue
		}
		if data, _, err := loadBibleData(noFetch, path, currentUTCTime); err == nil {
			return data, nil
		}
	}
	return nil, errCacheNotFound
}

// bridgeInMemory reports whether the copy of v held in memory is the bridge's:
// a licensed translation recorded as showing a previous edition, which only
// loadLicensedBridge serves, and so only in the next major release. Always
// false in the shipping build, which has no bridge, so there every switch
// treats a licensed copy in memory as it treats any other. In the next release
// a switch never takes that copy from memory the way it takes any other
// translation already loaded. It loads the translation, which asks the
// provider for the current epoch first and comes back to the bridge only when
// that fails and the copy is still inside its window. Taken from memory, the
// copy was the translation's text for the rest of the session: a reader back
// online who chose it again was handed it again, and handed it after its
// window had ended.
func bridgeInMemory(state *AppState, v BibleVersion) bool {
	if !nextRelease || state == nil || !isLicensedSource(v) || !state.staleVersions[v.ID] {
		return false
	}
	_, held := state.loadedVersions[v.ID]
	return held
}

func loadVersionData(v BibleVersion, base *BibleData) (*BibleData, dataMode, error) {
	if v.source != nil && v.source.available() {
		// Licensed content past the recency window is revalidated, not served:
		// dropping the stale cache first makes loadBibleData refetch, and a
		// failed refetch is an ERROR rather than a quiet fall-back to the old
		// copy. This is the §11 compliance line in API.Bible's terms —
		// enforced from day one, so a granted licence never inherits a
		// laxer behaviour that would then have to be walked back.
		if isLicensedSource(v) {
			path := cachePathForVersion(v.ID)
			if licensedCacheStale(path) {
				_ = os.Remove(path)
			}
		}
		data, source, err := loadBibleData(v.source.fetch, cachePathForVersion(v.ID), currentUTCTime)
		if err != nil {
			return nil, modeReal, err
		}
		applyPublisherCrossRefs(v.ID, data)
		// Purge pre-epoch cache files only AFTER the current-epoch cache exists
		// (incident-hardening): purging first destroyed the reader's only local
		// copy of the translation and only then discovered the network was down.
		// A fetch that landed and could not be written (D6) has not put the
		// current epoch on disk either: the reader has the text for this
		// session, and the previous epoch is still the only copy the next
		// launch can read. The refresh reaches here in session for a
		// translation showing that very epoch (D17), so it stays. See D23 in
		// docs/VERSION_STATES.md.
		if source != "api-uncached" {
			purgeSupersededCaches(v)
		}
		return data, modeReal, nil
	}
	if base == nil {
		return nil, modeTesting, fmt.Errorf("cannot build %q placeholder: base text not loaded", v.ID)
	}
	return makePlaceholderBible(v, base), modeTesting, nil
}

// makePlaceholderBible clones base's structure with placeholder text so an
// unlicensed version is navigable/searchable without shipping copyrighted text.
func makePlaceholderBible(v BibleVersion, base *BibleData) *BibleData {
	out := &BibleData{
		Verses: make(map[string]map[int][]Verse, len(base.Verses)),
		Books:  append([]string(nil), base.Books...),
	}
	for _, book := range base.Books {
		chapters := base.Verses[book]
		out.Verses[book] = make(map[int][]Verse, len(chapters))
		for chapter, verses := range chapters {
			placeheld := make([]Verse, len(verses))
			for i, src := range verses {
				placeheld[i] = Verse{
					BookName: src.BookName,
					Book:     src.Book,
					Chapter:  src.Chapter,
					Verse:    src.Verse,
					Text:     placeholderVerseText(v.Abbrev, src.BookName, src.Chapter, src.Verse),
				}
			}
			out.Verses[book][chapter] = placeheld
		}
	}
	out.PrepareSearchIndex()
	return out
}

func placeholderVerseText(abbrev, book string, chapter, verse int) string {
	return fmt.Sprintf("[%s sample — licensed text not available in this testing build] %s %d:%d",
		abbrev, book, chapter, verse)
}

// cachePathForVersion is the on-disk cache for a version. An unversioned default
// (web) uses the legacy path (honoring BIBLETEXT_CACHE_PATH); other unversioned
// translations live beside it as bibletext-<id>.json. A version with a non-zero
// cacheEpoch gets bibletext-<id>-v<epoch>.json, including the default translation,
// so a stale cache produced by an older decoder is bypassed.
// VersionCacheEpoch is the decoder epoch a version's cache is keyed by — the
// number the app bumps whenever its decode of that edition changes. The site
// generator keys its own raw-feed cache by it, so a decoder change on this side
// refetches the feed rather than decoding a copy taken under an older
// understanding of it. 0 for an unknown id or an unversioned cache.
func VersionCacheEpoch(id string) int {
	v, ok := versionByID(id)
	if !ok {
		return 0
	}
	return v.cacheEpoch
}

func cachePathForVersion(id string) string {
	base := defaultCachePath()
	v, known := versionByID(id)
	if id == defaultVersionID && (!known || v.cacheEpoch == 0) {
		return base
	}
	name := "bibletext-" + id
	if known && v.cacheEpoch > 0 {
		name += fmt.Sprintf("-v%d", v.cacheEpoch)
	}
	return filepath.Join(filepath.Dir(base), name+".json")
}

// versionCacheIsCurrent reports whether v's CURRENT-epoch cache can actually
// be SERVED. False right after a cacheEpoch bump, when startup was served by
// the superseded-cache fallback (loadVersionFromCacheOnly) — the caller then
// schedules the background refetch that upgrades the stored text to the
// current decoder (triggerFullDownload). Every other load path goes through
// loadVersionData, which is cache-current-or-fetch and self-heals.
//
// IT LOADS RATHER THAN STATS, and that is the whole point. This question and
// the serve path's question must have the same answer, or the reader is
// pinned on the previous epoch with the refresh switched off and the picker
// silent: an existing-but-unloadable file (a write interrupted after the
// rename, a wrong-schema file, a directory) statted true while the serve path
// fell through to the superseded epoch, and nothing in the session or in any
// later launch repaired it. That is V1 in docs/VERSION_STATES.md, and it
// breaks the standing rule that a stale-serving state is never silent.
//
// Measured cost of the honest answer: ~50 ms for the 6.3 MB WEB cache on an
// M3 Max, once per launch, on the background load goroutine that has just
// done the same parse — against a defect the reader cannot see, diagnose or
// escape. saveBibleToCache's fsync (cache.go) makes the corrupt input rare;
// this makes it harmless.
func versionCacheIsCurrent(v BibleVersion) bool {
	_, err := loadBibleFromCache(cachePathForVersion(v.ID))
	return err == nil
}

// sweepLicensedCachesAtLaunch is the startup's licensed-cache sweep, run on
// the load goroutine before anything is read: the copies of a translation
// whose licence configuration is gone (purgeUnavailableLicensedCaches), then
// the superseded epochs (purgeSupersededLicensedCaches). Named so the tests
// run the launch's own order rather than a copy of it.
func sweepLicensedCachesAtLaunch() {
	purgeUnavailableLicensedCaches()
	purgeSupersededLicensedCaches()
}

// purgeSupersededLicensedCaches removes, at startup, the SUPERSEDED epochs of
// every licensed translation: in the shipping build every one,
// unconditionally; in the next major release (nextRelease, docs/NEXT.md)
// every one except those the bridge (loadLicensedBridge) may still serve.
//
// In the shipping build a licensed superseded epoch can never legitimately be
// served: loadVersionFromCacheOnly returns on the licensed branch before it
// reaches the superseded-epoch walk, precisely because a licensed copy past
// its recency window must be revalidated rather than served, and there is no
// bridge. So these files are unreadable by the app AND unreachable by the §11
// recency machinery, which age-checks a copy only when it loads it — licensed
// text sitting on the reader's device with an unbounded lifetime and nothing
// that will ever look at it again. The only two things that removed them were
// a successful load of that version (which a reader who stopped opening it
// never performs) and the licence going away. Deleting them costs the reader
// nothing — they cannot be read — and discharges the retention half of the
// obligation. See D2 in docs/VERSION_STATES.md.
//
// The next release keeps a copy whose saved-at stamp puts it inside
// licensedRecencyWindow, while no current-epoch copy of the translation
// loads. Such a copy is the edition an offline reader goes on reading after a
// cacheEpoch bump. The sweep reads the stamp, not the text, so it also keeps
// a copy whose stamp reads and whose text the bridge then cannot decode, and
// an older epoch inside its own window beside the newest, which the bridge
// serves only when no newer one decodes. None of them stays past its window:
// the sweep at every launch measures each again. Every other superseded epoch
// is removed as in the shipping build, for the same reason: past its window
// by the §11 rule, or beside a current epoch that loads because the current
// one is what serves, it can never be served. The current epoch is asked
// about only once a superseded file is found, so a launch with nothing to
// sweep does not decode the current cache to learn that.
func purgeSupersededLicensedCaches() {
	for _, v := range registeredVersions {
		if !isLicensedSource(v) {
			continue
		}
		asked, current := false, false
		for _, path := range supersededCachePaths(v) {
			if nextRelease {
				if _, err := os.Stat(path); os.IsNotExist(err) {
					continue
				}
				if !asked {
					asked, current = true, versionCacheIsCurrent(v)
				}
				if !current && licensedCopyInsideWindow(path) {
					continue // the bridge
				}
			}
			_ = os.Remove(path)
		}
	}
}

// purgeSupersededCaches best-effort removes cache files written by older
// cacheEpochs of v, so a bumped decoder doesn't strand a stale (multi-MB) cache.
// It only ever targets THIS version's own earlier epochs — never the current
// epoch's file, never another version's — so it cannot drop live data. iOS may
// evict Library/Caches on its own; this just keeps the directory tidy.
func purgeSupersededCaches(v BibleVersion) {
	for _, path := range supersededCachePaths(v) {
		_ = os.Remove(path)
	}
}

// supersededCachePaths lists v's earlier-epoch cache files, NEWEST first (the
// migration fallback prefers the most recent decode; the purge removes all).
// The default translation's epoch-0 file is the legacy defaultCachePath()
// itself — included so an epoch bump can both read it on migration and clean
// it up afterwards (it was previously never purged: ~6 MB stranded per user).
func supersededCachePaths(v BibleVersion) []string {
	if v.cacheEpoch <= 0 {
		return nil
	}
	dir := filepath.Dir(defaultCachePath())
	var paths []string
	for k := v.cacheEpoch - 1; k >= 0; k-- {
		if k == 0 && v.ID == defaultVersionID {
			paths = append(paths, defaultCachePath())
			continue
		}
		name := "bibletext-" + v.ID
		if k > 0 {
			name += fmt.Sprintf("-v%d", k)
		}
		paths = append(paths, filepath.Join(dir, name+".json"))
	}
	return paths
}

// --- Switching --------------------------------------------------------------

// switchCause is who asked for a translation to land. It travels WITH the
// load, as an argument, from the call that starts it to the
// applyLoadedVersion that ends it; never through a field, which outlives the
// load it was set for (D19).
type switchCause int

const (
	byReader  switchCause = iota
	byArrival             // a shared link, or a note opened from the browser (both via switchToLinkVersion)
)

// switchVersion loads (or reuses) a translation, swaps it into the reader, and
// rebuilds the window so the header, reading pane and sidebar reflect it. The
// canonical 66-book structure is shared across versions, so the open book and
// chapter stay valid. Cached versions and testing placeholders switch instantly;
// a first real licensed fetch would block here — a loading affordance for that
// case is a future refinement (see README → "Bible versions"). cause is who
// asked, and is handed to the landing, which spends the remembered
// translation only for the reader's own choice or its own return (D13, D19).
func switchVersion(state *AppState, id string, cause switchCause) {
	if state == nil || id == state.CurrentVersion {
		acceptCurrentVersion(state, id, cause)
		return
	}
	v, ok := versionByID(id)
	if !ok || !v.canSelect() {
		// Unknown id, or a not-yet-licensed version while internal testing mode is
		// off: refuse the switch so placeholder text is never shown to users. The
		// picker already renders these as non-tappable "evaluation in progress"
		// rows; this is the matching backstop.
		return
	}

	data, cached := state.loadedVersions[id]
	// A copy already in memory is normally the right answer — it is the same
	// text, without the decode. The exception is a version RECORDED as showing
	// a previous edition (D3): its in-memory copy is known to be the old
	// decode, so if the current epoch has since arrived on disk, serving
	// memory does two wrong things at once. The reader stays on the old text
	// with no way to leave it this session, and applyLoadedVersion — which
	// asks the DISK whether the version is current — quietly retires the very
	// notice that says they are on it. Reloading repairs the state instead of
	// describing it wrongly. See D11 in docs/VERSION_STATES.md. While a stale
	// decode is in memory, only the refresh writes its current epoch (D17), so
	// this is a switch made between that write and the refresh's own tail.
	if cached && state.staleVersions[id] && versionCacheIsCurrent(v) {
		cached = false
	}
	// The licensed bridge's copy is never served from memory, whatever the
	// disk holds (bridgeInMemory, next major release only). This is the
	// synchronous core's backstop: the picker and a link send that load off
	// the UI goroutine themselves.
	if cached && bridgeInMemory(state, v) {
		cached = false
	}
	mode := modeReal
	if cached {
		if v.isTesting() {
			mode = modeTesting
		}
	} else {
		d, m, err := loadVersionData(v, state.baseBible())
		if err != nil {
			// Keep the current version rather than blanking the reader.
			fmt.Fprintf(os.Stderr, "BibleText: could not load %s: %v\n", v.Name, err)
			return
		}
		data, mode = d, m
	}

	applyLoadedVersion(state, v, data, mode, cause)
}

// applyLoadedVersion swaps an already-loaded translation into the reader: it
// caches the data in memory, points AppState.Bible at it, records the data mode,
// keeps the open book/chapter valid, persists the choice, and rebuilds the
// window. Shared by switchVersion (synchronous) and the picker's async path
// (switchVersionInteractive), so both apply identically once the data is in hand.
// markVersionStale records that v is being served from a superseded epoch, so
// the surfaces can say so. Idempotent and nil-safe.
func markVersionStale(state *AppState, id string) {
	if state == nil || id == "" {
		return
	}
	if state.staleVersions == nil {
		state.staleVersions = map[string]bool{}
	}
	state.staleVersions[id] = true
}

// clearVersionStale forgets that record — called when a version loads for
// real, which is the only thing that repairs the condition.
func clearVersionStale(state *AppState, id string) {
	if state == nil || state.staleVersions == nil {
		return
	}
	delete(state.staleVersions, id)
}

// acceptCurrentVersion spends a launch's substitution record when the reader
// explicitly chooses the translation already on screen. While a fallback (or a
// translation an arrival later brought) is shown in place of preferredVersion
// — or while keyRemovedVersion explains why the default replaced a cleared-key
// translation — tapping its checked row in the picker accepts what is shown as
// the reader's own choice and saves it immediately (preserving any scroll
// anchor on the open chapter via flushReadingState), without reloading or
// rebuilding the page. An arrival naming the translation already on screen
// (byArrival) is not the reader's choice and leaves the record intact (D13); a
// tap when no substitution or key-removed notice is in force does nothing.
func acceptCurrentVersion(state *AppState, id string, cause switchCause) {
	if state == nil || cause != byReader || id == "" || id != state.CurrentVersion {
		return
	}
	if v, ok := versionByID(id); !ok || !v.canSelect() {
		return
	}
	if state.preferredVersion == "" && state.keyRemovedVersion == "" {
		return
	}
	state.preferredVersion = ""
	state.keyRemovedVersion = ""
	if state.loadPhase == loadReady && state.CurrentBook != "" {
		flushReadingState(state)
	} else {
		persistReadingPosition(state)
	}
}

func applyLoadedVersion(state *AppState, v BibleVersion, data *BibleData, mode dataMode, cause switchCause) {
	// A new translation's text (and recordings) no longer match what's playing, and
	// a version switch doesn't route through addRecentChapter, so stop here.
	gAudio.stop()
	if state.loadedVersions == nil {
		state.loadedVersions = map[string]*BibleData{}
	}
	state.loadedVersions[v.ID] = data

	state.Bible = data
	state.CurrentVersion = v.ID
	state.currentMode = mode
	// A version that just loaded from its CURRENT epoch is no longer stale.
	// Cleared here, where the fact is known, rather than by any caller.
	if versionCacheIsCurrent(v) {
		clearVersionStale(state, v.ID)
	}
	// A translation actually loaded, so any remembered "we had to fall back"
	// preference is spent: this is now the reader's translation, whether they
	// picked it or the licensed one finally came back.
	//
	// THOSE TWO ARE THE ONLY WAYS TO SPEND IT, and a tapped link is neither.
	// This used to clear unconditionally, and then persistReadingPosition at
	// the foot of this function wrote the new id into the reading blob — the
	// single place the reader's choice is recorded. So a reader in the
	// fallback state, holding the picker's promise that their translation is
	// remembered, lost that record the moment a friend sent them a link in
	// some other translation. Not their doing, not announced, and not
	// recoverable: the notice reads off preferredVersion, so it went silent
	// in the same breath. The exception keeps the other half honest — a link
	// TO the chosen translation is exactly it coming back. See D13 in
	// docs/VERSION_STATES.md.
	// Who asked is this load's own cause, never a mark another load left (D19).
	if cause == byReader || v.ID == state.preferredVersion {
		state.preferredVersion = ""
	}
	// A translation given up with its key records no choice to keep: any
	// landing ends the default's being shown in its place, which is all the
	// picker's sentence says (keyRemovedVersion).
	state.keyRemovedVersion = ""

	// SEARCH RESULTS ARE THE TRANSLATION'S, NOT THE READER'S. Every row in the
	// list is a Verse carrying the OLD translation's wording, and the list
	// stays on screen across a switch under a header that now names the new
	// one — so the reader reads WEB text beneath "Berean Standard Bible", and
	// tapping a row navigates by the old numbering into a canon that need not
	// contain the book at all (a WEBC Tobit hit tapped on the WEB lands on a
	// blank page and writes Tobit into the durable history). The mark beside
	// them is already renumbered through the anchor machinery below for
	// exactly this reason; the results were the half nothing re-derived.
	// Re-run the query against the translation now in hand: same limit as
	// runSearch, and the answer is true of what is on screen. See D15 in
	// docs/VERSION_STATES.md.
	if q := strings.TrimSpace(state.ActiveSearchQuery); q != "" && len(state.SearchResults) > 0 {
		state.SearchResults, state.SearchTruncated = data.SearchSmartLimited(q, 120)
		state.searchScrollY = 0 // a different list starts at the top
	}

	clampToCurrentVersion(state)
	// One ruler (N7): the highlight's span is numbered in the translation the
	// reader just left — the frame VerseSpan.VersionID records. Renumber it
	// into the new translation through the notes' own anchor machinery, or
	// take it down where the mapping is not clean, so the switch can never
	// leave the wrong verse lit (X11/HL_FRAME). A mark the live note owns is
	// left alone here: applyNoteForCurrentChapter below re-derives the note
	// and re-places or clears its mark from the note itself. A consumed parked
	// link (next block) overwrites the mark with its own fresh span either way.
	renumberMarkForVersion(state, v.ID, data)
	// A shared link that asked for THIS translation was parked waiting for it —
	// apply it now, BEFORE the rebuild below, so the rebuild paints the shared
	// passage directly instead of flashing the old chapter first (the same
	// ordering the startup path uses). A target waiting on some OTHER translation
	// is stale: drop it rather than yank the reader somewhere they no longer
	// asked for.
	consumed := false
	if state.pendingLinkVersion != "" {
		if state.pendingLinkVersion == v.ID {
			state.pendingLinkVersion = ""
			consumePendingLink(state)
			consumed = true
		} else {
			// A TARGET WAITING ON ANOTHER TRANSLATION IS STALE, BUT THE READER
			// IS NOT OWED SILENCE FOR IT. This park was made by a link tapped
			// while some other load already owned the spinner; when that other
			// load lands it takes the screen, and dropping the park here used
			// to end the whole arrival without a word — no passage, no
			// message, and the OS was already told the link was handled, so no
			// browser fallback either. Two taps on shared scripture and
			// nothing at all happens. The drop is right; the silence was the
			// defect. See D14 in docs/VERSION_STATES.md.
			// Guarded: the version slot and the target slot are set together
			// by switchToLinkVersion, but they are separate fields and a
			// dereference here would be a crash rather than a missing card.
			var displaced ShareTarget
			if state.pendingLink != nil {
				displaced = *state.pendingLink
			}
			wanted := state.pendingLinkVersion
			state.pendingLinkVersion = ""
			state.pendingLink = nil
			state.pendingLinkRaw = ""
			state.pendingNoteOpenID = 0 // the Show intent dies with its park
			if msg := linkDisplacedMessage(state, displaced, wanted); msg != "" {
				defer showLinkNotice(state, "Shared with you", shareTargetReference(displaced), msg)
			}
		}
	}
	// Notes are keyed version|book|chapter, so the live mirror
	// (ActiveNote/NoteMinimized/NoteVerseLo) belongs to the translation we just
	// left. Re-derive it for the new one, or the old translation's note keeps
	// rendering over different text — anchored to a verse number that need not
	// even mean the same passage (the Romans 14/16 divergence applyShareTarget
	// documents). The inverse failed too: a note stored under the translation
	// being switched TO stayed invisible until the reader navigated.
	//
	// Skipped when a parked link was just consumed — that path went through
	// addRecentChapter, which has already done this, and the arriving note is
	// the one that should win.
	if !consumed {
		applyNoteForCurrentChapter(state)
	}
	// Remember the chosen translation (and current location) across launches.
	persistReadingPosition(state)
	rebuildWindow(state)
	syncVOTDNotifications(state)
}

// clampToCurrentVersion keeps the open book/chapter valid for the active version
// (all versions share the canonical structure, so this is just belt-and-braces).
func clampToCurrentVersion(state *AppState) {
	if state.Bible.GetChaptersForBook(state.CurrentBook) == 0 {
		state.CurrentBook = defaultStartBook(state.Bible)
	}
	normalizeCurrentChapter(state, state.Bible.GetChapterNumbersForBook(state.CurrentBook))
}
