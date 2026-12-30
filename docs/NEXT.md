# The next major release

There is one branch, `main`. Minor releases are cut from it whenever they are
ready. Work meant for the next major version lands on it too, behind a switch
that stays off in every release build until the day that version ships. So a
minor release never waits for the major one, the major one never sits on a
branch that drifts from `main`, and every push builds and tests both.

**This page is the plan for the next major version and the rule for every
release before it.** It holds what the switch is, how to put work behind it
and try it, what keeps it out of every minor release, the few changes that
cannot go behind it, the register of what is behind it now with every open
decision, and the steps that turn it into a release. The detail of each
piece's data lives where that data is documented (`TEXTUAL-DATA.md`,
`VERSION_STATES.md`); where this page and one of those disagree about the
data, that document is right and this one needs fixing.

---

## Why one switch and not a branch

The three pieces numbered in the register below (one of them since
graduated) were built on branches of their own while 1.2.19 was prepared, and
parked there. By the time they were wanted,
`main` had moved under them. It held earlier work from the same lines as
copies under other commits, so none of them could be merged; and 1.2.19's
cross-reference fixes had changed the code the Gospel parallels were built on
(`treasuryRowsFor`'s signature, the depth measurement, the test of the
kingdom woe). Each was ported by hand, change by change.

On `main` behind a switch, that cost is paid as it arises instead of all at
once. A change to shared code is compiled and tested against the gated work
on the push that makes it, a fix both states need is written once, and the
conflict a branch would have hidden until its merge shows the day it is made.

## The switch

One build tag, `next`, declared by one pair of files:

| File | Builds when | Declares |
|---|---|---|
| `next_off.go` | the tag is absent: every release build | `const nextRelease = false` |
| `next_on.go` | `-tags next` | `const nextRelease = true` |

Each file also exports the same value as `NextRelease`, for the commands built
beside the package (`cmd/websitegen` reads `bibletext.NextRelease`), which
cannot see an unexported name.

A build tag rather than a setting, for the reason the NRSV and LSB
builds give (`versions_nrsv.go`): a setting, even one that is off,
ships the code it switches. Without the tag the gated code is not in the binary
at all.

**Without the tag the app is exactly the current release.** That is the
contract every gated change is held to, and it is what makes the switch safe
to leave in place for months.

## Minor releases never carry it

Every minor release, 1.2.20 and each one after it until the major version,
is built from `main` without the tag. It ships the last release's behaviour
plus its own fixes, and none of the work behind the switch. Nobody has to
remember that: no release path passes the tag, and two checks, each tested
against a planted control, stop one that would. The one exception is a fix
released during the major release's run-up, after a branch has merged into
`main`; it is built from the last release's tag instead (*A fix during the
run-up*, below).

- **The release paths' text.** `next_release_guard_test.go`, which runs in
  both states, reads `release-ios.sh`, `release-mac-store.sh`,
  `build-android.sh`, `build-windows-exe.sh`, `build-appimage.sh`,
  `go-release-wrapper.sh`, `publish-site.sh` and the `release`, `msstore` and
  `linux-stores` workflows. Any tag list that names `next`, directly, through
  a variable it expands, or behind quoting the shell removes (`ne""xt`),
  fails, and so does one it cannot resolve. It reads text for mistakes, not
  against someone set on hiding the tag; the second check reads the binary.
  `BT_ANDROID_TAGS` is tolerated only while `build-android.sh --release`
  refuses it.
- **What each path built.** `scripts/verify-not-next.sh` reads the build tags
  Go records inside a binary, so it also sees the tag arriving through
  `GOFLAGS` in the environment or saved with `go env -w`, which no script
  shows. A universal Mac binary is two builds joined, and Go reads only the
  first, so the verifier cuts out each architecture and reads it on its own.
  `verify-release-package.sh` runs it on every desktop package (GitHub,
  Mac App Store, Microsoft Store, Snap Store); `release-ios.sh` on the App
  Store binary; `build-android.sh --release` on the Play bundle's libraries;
  `publish-site.sh` on the site generator. The guard test asserts each of
  those calls is in place, in each workflow job that compiles the app and
  after its last compile, and builds probe binaries to show the verifier
  refuses the tag each way it can arrive: on the command line, from `GOFLAGS`
  or a saved `go env -w`, inside an Android bundle, and in either slice of a
  universal binary.

`RELEASING.md` runs the first in stage 0's suite and says, in stage 3, what a
refusal from the second means: a `GOFLAGS` saved with `go env -w` carries
build tags.

The major release is never built by setting the tag either. On its day the
gated work is made unconditional (*The major release*, below), and it goes
out through the same paths and the same two checks.

## Putting work behind it

Behaviour, wording, data tables and cache epochs go behind the switch: anything
one build can hold in both states. Use the smallest seam that keeps both
states readable:

1. **A decision in code.** `if nextRelease { … } else { … }`. The constant is
   known when compiling, so the branch not taken is dropped from the binary,
   and both branches are still type-checked in both builds.
2. **A value.** A cache epoch or a limit: one expression chooses it,
   `if nextRelease { epoch = 8 }`, or a pair of constants in split files.
3. **A pair of files.** When the states differ by whole declarations,
   `<name>_next.go` carries `//go:build next` and `<name>_current.go` carries
   `//go:build !next`, with the same identifiers in each. Older files that
   use the word in another sense, the note sticker's next-note control
   (`notes_next_test.go`, `dev_notes_next_*.go`), are not gated.
4. **Data.** A table that differs (versification, the Gospel parallels, red
   letter) is chosen by the switch, never edited by hand into one state. The
   generator that owns the data writes both, through an option for the next
   state (`--next`). The current state's file stays byte for byte what the
   last release shipped: `git diff <last release tag> -- <file>` is empty.
   The next state's is a generated `<name>_next.go` with `//go:build next`
   that declares its own table and installs it in place of the current one
   in an `init` function, so every reader of the table reads it and nothing
   else changes (the Greek Esther's two tables did this until they left the
   switch for 1.2.23). An embedded asset no
   generator owns gets a second asset beside the first, embedded by a
   `//go:build next` file whose `init` puts it in place the same way
   (`parallels_next.go`). A test reads both files and fails if they differ
   anywhere the piece does not say they should (`parallels_states_test.go`),
   so a fix made to one and not the other fails.
5. **Tests.** A test that holds in both states stays untagged. One that pins
   current behaviour the next release changes gets `//go:build !next`, and its
   counterpart for the next release goes in a `_next_test.go` file with
   `//go:build next`. Never `t.Skip` on the switch: a skipped test reads as a
   pass.

A fix that both states need is written once, outside the switch, and reaches
readers in the next minor release.

Each piece gets an entry in the register below when it lands: what readers
will see, where the switch is read, its tests, what a build with the switch on
leaves on a device, and its open decisions.

## What needs a branch instead

Three kinds of change cannot be held off inside one build. Only these keep a
branch of their own:

| Change | Why the switch cannot hold it | Now |
|---|---|---|
| A toolkit upgrade | `go.mod` names one version of each module, and the release scripts swap in the patched Fyne for the build (`patches/README.md`); no build tag chooses a module version | [Fyne v2.8.3 final](FYNE_28_PORT.md), under assessment on `fu/fyne-2.8` |
| Raising the minimum iOS or macOS version | the floor is one value in `config/product.json`, the one every Apple build and store listing derives from (`check-min-os-versions.py`); no build tag changes it | none |
| A change to how stored data is laid out | on an iPhone or iPad a build with the switch on shares the store build's data, and on a computer the build without it (*Trying it on a device*), so data written the new way would be read the old way the moment the other build runs, and a move between layouts is one-way | none |

Such a branch is kept current so that it never becomes the parked kind:

1. **After every minor release ships**, it is brought up to date with `main`,
   and its suite passes again with and without the tag. A catch-up is then one
   release's worth of change, never several.
2. **At the start of the major release's run-up**, it is merged into `main`.
   From that merge on, `main` is the major release, so the run-up is kept
   short; a fix readers need before it ships goes out from the last
   release's tag (*A fix during the run-up*, below).

For Fyne, [roadmap decision 30](ROADMAP.md) determines whether the port
merges at the start of the run-up. Its [assessment](FYNE_28_PORT.md) uses
the final upstream tag and compares the packages with the shipping toolkit.

## Building and testing both states

```bash
go vet ./... && go vet -tags next ./...
go test ./...                     # the shipping build
go test -tags next ./...          # the next major release
scripts/check-ios-pane.sh --next  # and check-android-pane.sh --next
```

CI runs all of these on every push (`.github/workflows/ci.yml`): `go vet` with
`next` alone and beside `bibletextdev`, `gles`, and `nrsv,lsb`; the suite with
`next` under the race detector and once more with `next,bibletextdev`; the
suite with `next` on macOS for the darwin-only files; `go vet -tags next` on
Windows; and the iOS and Android pane compiles with `--next`.
`next_release_guard_test.go` holds each job to its own list, the shipping
runs beside the next ones, and fails if a cleanup drops any of them: a run
kept in one job does not stand in for the same run dropped from another,
since each job alone compiles its platform's files. It also fails a Windows
step that runs more than one command, because PowerShell answers only for a
step's last command.

An editor sees the shipping state by default and greys out `//go:build next`
files. To work in them, give gopls `"buildFlags": ["-tags=next"]` in your own
editor settings, not the committed ones.

## Trying it on a device

| Where | Command |
|---|---|
| iPhone or iPad | `scripts/run-ios-device.sh --next` (add `--dev` for the Links tab) |
| Simulator | `scripts/run-ios-sim.sh --next` (add `--dev`) |
| Android, debug APK | `BT_ANDROID_TAGS=next scripts/build-android.sh` (or `bibletextdev,next`) |
| Desktop | `go run -tags next ./cmd/bibletext`; in VS Code, "Run Desktop NEXT release" |
| Web reader, the pages it changes | `go test -tags next ./cmd/websitegen`, which checks them against fixtures with no network |
| Web reader, the whole site | see below; never published |

The whole site needs the NKJV. While the site publishes the NKJV's text
(`nkjvSiteText`, `cmd/websitegen/nkjv_text.go`), the generator reads the key
before anything else and fetches the whole edition fresh, and refuses
`-offline` outright. So a whole site with the switch on is built as
`publish-site.sh` builds one, with the key from the login Keychain:

```bash
. scripts/release-bible-key.sh
run_with_site_bible_key go run -tags next ./cmd/websitegen -out <empty directory>
```

That spends about 200 requests of API.Bible's monthly quota, as a dry run
does, and leaves the NKJV's pages in the directory: delete it when done
(`API_KEY_HANDLING.md`, *The web reader's NKJV text*).

What a device build shares with the store build differs by platform:

- **iPhone or iPad.** A device build installs over the App Store build under
  the same bundle id and keeps its data. Whatever the next build writes, a
  cache at a new epoch or a note, is what the store build finds when it is
  put back over it without deleting the app.
- **Android.** The debug APK is signed with the upload key and Play installs
  carry Google's app-signing key (`ANDROID.md`, *Signing key*), so neither
  installs over the other: the one there is uninstalled first, with its data.
  The next build starts empty, and so does the store build after it.
- **A computer.** `go run ./cmd/bibletext` with and without the tag share one
  data folder, so the build without it finds what the next build wrote.

A gated change that writes something the current release would read
differently says so in its entry below, and running the build without the
switch over it (the store build put back on an iPhone or iPad, or
`go run ./cmd/bibletext`) is part of trying it.

---

## What is behind the switch now

Three pieces were reviewed and parked while 1.2.19 was prepared, then ported
onto `main` as changes, not merged (*Why one switch and not a branch*). Two
are behind the switch; neither has been tried on a device yet. The second,
the Greek Esther, left the switch for 1.2.23 (*Work graduated for 1.2.23*,
below), and keeps its number here so that references to piece 3 still hold.

| Piece | What readers will see | Status | Tests | Open decisions |
|---|---|---|---|---|
| 1. The NKJV refreshed at cache epoch 8, with an offline bridge | One fresh download of the NKJV (about 13 MB) on the first launch that can reach API.Bible, bringing corrected headings after a 200-verse passage boundary and the divine name in small capitals inside headings and psalm titles; a reader offline at that launch keeps the previous copy for up to 30 days instead of falling back to the WEB | Ported; both states pass; not tried on a device | `licensed_epoch_bridge_test.go` (both states), `licensed_epoch_bridge_next_test.go`, `licensed_epoch_bridge_current_test.go`, `nkjv_epoch_next_test.go`, `nkjv_epoch_current_test.go`; switch-aware checks in `version_launch_flow_test.go` and `red_letter_epoch_test.go` | N1 |
| 3. "Same saying, another occasion" among the Gospel parallels | The cross-references panel lists, after the synopsis groups, the passages that carry the same saying on another occasion, grouped by the actual source relationship and labelled once per group; and the twenty-two Gospel verses that belonged to no synopsis set each find one | Ported; source-origin grouping is shared by both builds; native acceptance of the gated content remains separate | `parallels_occasions_test.go` and `parallels_states_test.go` (both states), `parallels_next_test.go`, `parallels_current_test.go`, the kingdom woe in `crossrefs_versification_test.go`, source-group tests | P1 to P5 |
| 4. macOS reading-pane optical pinch-zoom and reset gestures | On macOS, pinching on a trackpad or touchscreen optically magnifies the reading pane (`1.0×`–`3.0×`) without reflowing verse lines, with two-finger double-tap (`1.0× ↔ 1.5×`), pinch-out snap to `1.0×`, `⌘0`/`⌘+`/`⌘-`, and `View` menu `Actual Size` / `Zoom In` / `Zoom Out` items | Implemented behind `nextRelease` (`macOpticalZoomEnabled`, `reading_macos.go`); both states pass | `reading_zoom_macos_test.go`, `reading_reflow_macos_test.go`, `reading_native_scroll_contract_test.go` | Whether iOS/iPadOS and Windows/Linux join it before the major |
| 5. Verse of the day opt-in daily notification | On iPhone, iPad and packaged macOS `.app` builds, Settings → `VERSE OF THE DAY` offers an opt-in `Daily verse notification` toggle and `Delivery time` picker (`8:00 AM` default), scheduling a rolling 14-day window of local `UNCalendarNotificationTrigger` deliveries by civil date; tapping a delivered notification opens that day's Verse of the day card | Implemented for Apple platforms (`UserNotifications.framework`) behind `nextRelease` (`votd_notify.go`, `votd_notify_apple.go`); Android awaits manifest receiver strategy | `votd_notify_test.go` (both states), `bible_key_caption_test.go`, `settings_footer_test.go`, `sheet_fit_test.go` | Android manifest `<receiver>` + `RECEIVE_BOOT_COMPLETED` strategy (`ROADMAP.md`, Next major row 10); Windows/Linux divergence |

### Open decisions

Every one is settled before the major release's run-up ends. Each is written
as the proposal to accept or change, with what the tree does now with the
switch on.

**1. The NKJV refresh**

- **N1. The picker's promise.** While a bridged copy is on screen nothing
  asks for the update, but the picker's sentence, "showing a previous edition
  until the update can be downloaded", promises an update within the session.
  Either the words change, or a tap on its checked row fetches
  (`VERSION_STATES.md`, *Open decisions*). The tree keeps the sentence and
  does not fetch.

**3. Same saying, another occasion**

- **P1. The label.** Drafted as "Same saying, another occasion"; the
  alternatives are "Said on another occasion" and "Repeated on another
  occasion". Two groups (S33, R01) are a charge made by Jesus's opponents,
  not his own saying, so the label must not say "Jesus said". It is one
  constant, `otherOccasionLabel` (`crossref_panel.go`).
- **P2. Robertson's group.** Leave out R01, the one group taken from
  Robertson's harmony alone. The tree has it in the file.
- **P3. Where the twenty-two verses go.** Place them as new sets instead of
  changing sets 39, 49 and 71. The tree has them as reviewed: those three
  sets extended and four new ones added.
- **P4. The "Cf." pairings.** Keep out the five pairings the harmony marks
  only "Cf.": the pounds and the talents, John 17:2, Luke 12:46, Luke
  19:41-44, and Mark 11:19 beside Luke 21:37-38 (`TEXTUAL-DATA.md` §9.5). The
  tree leaves them out.
- **P5. The credit and the README.** The panel's footer still reads "Gospel
  parallels: synopsis". The harmonies, both public domain, are credited in
  `NOTICE` and `TEXTUAL-DATA.md` §9; whether the footer names them too, and
  how the README describes the second kind, waits on P1.

The former P6 hiding-policy question is resolved by the shared source-origin
model: synopsis, other-occasion, publisher and Treasury relationships remain
visible independently, including repeated destinations. Neither Gospel kind
suppresses Treasury rows. Only repeated lookup hits within the same Gospel
origin group are removed.

### 1. Every reader's NKJV refreshed at cache epoch 8, with an offline bridge

**Ported, behind the switch.** The NKJV's cache epoch rises from 7 to 8, so
the first launch of the release that can reach API.Bible fetches the edition
again (about 13 MB once). Two decoder fixes that the shipping decoder already
has change what a reader holds: the headings after a 200-verse passage
boundary, and the divine name in small capitals inside headings and psalm
titles. Without the epoch each copy takes them at its next fetch, within its
30-day window, which is what the shipping build does. A reader offline at
that first launch keeps reading the previous epoch's copy while it is inside
its own 30-day window, instead of the WEB: the **Licensed bridge** in
`VERSION_STATES.md`, where its states and transitions are written out.

Where the switch is read, all in `versions.go`:

- `nkjvCacheEpoch`: 7 off, 8 on.
- `loadLicensedBridge`, `bridgeInMemory`, and the rule in
  `purgeSupersededLicensedCaches` that keeps a copy the bridge may serve.
  Off, the bridge serves nothing, no copy in memory is the bridge's, and the
  sweep deletes every licensed superseded epoch, as 1.2.19 does.

The rest of the change is shared and, off, does what 1.2.19 does:
`loadVersionFallback` (the cache-only read, off), `sweepLicensedCachesAtLaunch`
(the two startup purges in their old order), the call sites in
`reading_state.go`, `versions_ui.go` and `share_link_open.go`, and
`currentUTCTime`, now a var so the tests can hold the clock still.

The tests: `licensed_epoch_bridge_test.go` holds the device the others launch
and what holds in both states. `licensed_epoch_bridge_next_test.go` and
`nkjv_epoch_next_test.go` hold the next release's behaviour, and
`licensed_epoch_bridge_current_test.go` and `nkjv_epoch_current_test.go` the
shipping build's, so a bridge or an epoch that reaches it fails there. The
launch enumeration asks for a licensed previous edition on screen with the
switch on and for none with it off. The red-letter table's recorded epoch is 7
or 8 to match: regenerated against an epoch-8 download, the table came out
byte for byte the same, because the epoch changes headings and titles and no
verse's text.

Trying it: a build with the switch on, at its first launch that can reach
API.Bible with the NKJV chosen, fetches `bibletext-nkjv-v8.json` and deletes
the epoch-7 copy, which spends the provider's quota once. A build
without it on the same data afterwards (the store build put back over it on
an iPhone or iPad, or `go run ./cmd/bibletext` after
`go run -tags next ./cmd/bibletext`, which share one cache folder) finds no
epoch-7 copy and fetches the NKJV again, and
neither reads nor removes the epoch-8 file. That file stays until a build with
the switch on runs again, the system clears the cache folder, or it is
deleted from that folder by hand.

The verse-of-the-day snapshot (`testdata/verse_of_day_snapshot.json`) holds in
both states: regenerated from an epoch-8 download when this was built, all 329
entries in all four editions came out as they were. Its `sources` block, which
names the cache files the last generation read, is left as it is; it already
names older public-domain epochs than the shipping build's, and is rewritten
when the snapshot is next regenerated.

Open decision: N1.

### 3. "Same saying, another occasion" among the Gospel parallels

**Ported, behind the switch.** The synopsis answers one question: where do
the other Gospels tell this event? It deliberately keeps apart passages that
share words but, by the harmonies, not an occasion: Luke's Lord's Prayer,
lost sheep, faithful servant and lament over Jerusalem, and six Lukan sets
beside Matthew's Beelzebul controversy, sign of Jonah and teaching on anxiety.
A reader on either side is offered nothing. In the next release the
cross-references panel lists, after the synopsis rows and before the
Treasury, the passages that carry the same saying on another occasion, each
under its own label and the saying's title; and the twenty-two Gospel verses
that belong to no synopsis set are placed. The sources are Stevens and
Burton's *Harmony of the Gospels for Historical Study* (1904), checked
against Robertson's harmony (1922), both public domain; only verse pairings
are taken (`TEXTUAL-DATA.md` §9).

The data, both chosen by the switch (seam 4):

- `assets/parallels/gospel_occasions.json`: 102 groups, one saying each,
  with 297 passages and 274 pairs, each pair two passages placed on
  different occasions. Only the next release embeds it.
- `assets/parallels/gospel_parallels_next.json`: the synopsis with the
  twenty-two verses placed. Matthew 4:23 joins the preaching tour of
  Galilee; Matthew 4:24-25 and Luke 6:17-19 join the healing of the
  multitudes by the sea; Luke 6:43-45 joins a tree and its fruit. Luke
  6:24-26, 21:37-38, John 11:55-57 and 13:31-35, which have no parallel in
  the harmony, become four sets of one Gospel each, which show no rows but
  place the verses.
- `gospel_parallels.json` is byte for byte 1.2.19's. `parallels_next.go`
  embeds the two next files and puts them in place in its `init`.
  `parallels_states_test.go` fails unless the two synopses differ in exactly
  those three sets and four new ones.

Where the switch is read:

- `localCrossRefParts` (`crossrefs.go`) looks up the other-occasion rows only
  `if nextRelease`. Without the tag there is no occasions data to look up.
- `crossRef.otherOccasion()` identifies the gated relation. Group composition
  uses it to add `otherOccasionLabel` once to the group's origin caption;
  ordinary synopsis groups do not receive that caption.

The source-origin grouping code is shared by both builds
(`crossref_origin_list.go`, `crossref_source_group.go`). A Gospel group keeps
its actual event identity, episode title and source span in the displayed
edition's numbering. A split source passage stays split. Repeated destination
hits within that group are removed, but the same destination remains in a
different event or source group. A one-destination group is displayed directly;
a group with several destinations opens independently into its cards and
retains its full citation summary when folded. Fold state follows the origin
identity through a panel rebuild or Treasury load.

Neither synopsis nor other-occasion groups suppress publisher or Treasury
references. Each selected verse keeps its own vote-ranked Treasury allowance
of 16 source rows, with no selection-wide 40-row cap; one source row that maps
to two disjoint destination spans still consumes one place. The index retains
32 rows per verse to allow for targets absent from an edition. Adding gated
Gospel relationships therefore does not change which Treasury relationships
are shown. Historical depth measurements of the earlier cross-source hiding
path do not describe the current source-group selection path.

The gated data contracts remain in `parallels_occasions_test.go`,
`parallels_states_test.go`, `parallels_next_test.go` and
`parallels_current_test.go`: valid spans, the two synopses' exact differences,
the named same-saying pairs, versification and absence of occasions data from
ordinary builds. Source-group tests additionally cover independent origins,
retained duplicate destinations, lazy cards and fold restoration. The kingdom
woe test in `crossrefs_versification_test.go` must retain the correctly mapped
Treasury relationship in both builds, even when a gated Gospel group also
contains it. Dataset row-accounting and width checks remain required; old
whole-panel counts from the flattened list are not acceptance evidence for
grouped results.

Trying it: a build with the switch on writes nothing new. The verse a
reader selects and the rows shown are not stored. It has been seen only in
`TestRenderCrossRefPanel`'s phone-sized renders (Matthew 12:25, Luke 11:2):
`scripts/run-ios-device.sh --next` is the next look.

`NOTICE` already credits the two harmonies, because the occasions file is in
the repository whichever build reads it, and a `NOTICE` that called all of
`assets/parallels/` the app's own work would be wrong about the repository.
The AppImage carries a copy of `NOTICE` (`build-appimage.sh`), so the next
minor release's AppImage carries the credit too, for data its binary does not
hold. It is the only shipped text that differs from 1.2.19's without the tag,
and it changes no behaviour. On the day the major version ships,
its sentence about `gospel_parallels_next.json` moves to
`gospel_parallels.json`, which that file becomes, and `TEXTUAL-DATA.md` §9
loses its note that it is the next major release's (step 7, below).

Open decisions: P1 to P5.

## Work graduated for 1.2.20

Ask a question and the shared passage-preview layout are available in ordinary
builds from 1.2.20. They no longer read `nextRelease`. The independent
`askQuestionEnabled` constant in `ai_ask_gate.go` controls Ask in the shared
and native selection menus without enabling the remaining major-release work.

Ask captures its selected passage, translation and question for the request,
answer, retry, cache and Report. Its iOS composer uses the native multiline
editor shared with Share with note. The previews indent the quotation on both
sides and place its citation below at the surrounding body margin. Short
composers and all AI answers collapse supporting text into expandable details
while retaining the editor, answer and actions. In-place resizing preserves
disclosure choices and reading offsets. Full navigation rebuilds, including
appearance or orientation changes, preserve drafts and cached answers but can
reset disclosure choices and reading offsets.

The ordinary and `next` suites now exercise the same Ask and preview behavior.
`ai_ask_native_test.go`, `ai_ask_passage_test.go`, `passage_excerpt_test.go`,
`ai_panel_context_test.go` and the keyboard viewport tests cover their shared
contracts. [VISUAL_TESTS.md](VISUAL_TESTS.md) holds the native checks, including
physical-device dictation/accessibility and actual iPad multitasking windows.
The request flow and prompts are documented in [README.md](../README.md).

## Work graduated for 1.2.23

### The Greek Esther mapped verse for verse, like Daniel 3 (piece 2)

Taken out of the switch on 15 October 2026 for 1.2.23, rather than left for
the major release as approved on 6 October 2026: every release through 1.2.22
tells WEB Catholic readers that its Esther's verses do not correspond to the
other editions', which is untrue, and nothing in the piece needs the major
release. It reads `nextRelease` nowhere. It passed its device checks on 15
and 16 October 2026 against `rel/1.2.23`: the Mac, the iPhone and iPad
simulators, the emulator at API 35, the Linux and Windows virtual machines
and the site built offline (`ROADMAP.md`, 1.2.23, row 10; Next major
version, row 3 until it was merged into `rel/1.2.23` on 21 October 2026).
The emulator at API 30 and the NKJV on a device were not run.

WEB Catholic's Greek Esther is translated from a different text from the
Hebrew Esther the other editions print, and until 1.2.23 the table recorded
the whole book as incommensurable: no reference, note, highlight or
cross-reference crossed between them. Measured on the downloaded texts, it
keeps the Hebrew book's verse numbers: 164 of the WEB's 167 verses are there
under their own numbers, it has nothing at 4:6, 9:5 and 9:30, and its
additions are numbered 4:18-47 and 10:4-14 or sit inside 1:1, 3:13, 5:1-2 and
8:13 (`TEXTUAL-DATA.md` §2.2). It now maps verse for verse, and everything
that follows the table follows it: notes and highlights carried between
translations, shared links, the gap marks, the cross-references' rows, and
the web reader's notice pages, version switcher and completeness check.
Read-along narration stays off for WEB Catholic's Esther: its words are not
the recording's.

The decisions, taken 15 October 2026 (`ROADMAP.md`, decision 9):

- **E-A. The gap marks stay**: [6] in Esther 4, [5] and [30] in Esther 9, the
  three verses the Greek Esther does not have.
- **E-B. One line for every uncovered addition.** The cross-references panel
  names, by one rule (`crossRefCoverage`), every verse a translation prints
  that the reference does not have, which the Treasury, keyed by the
  reference's numbering, has no rows for: the Greek Esther's additions, the
  Song of the Three (Daniel 3:24-90), Susanna and Bel (Daniel 13 and 14), and
  the NKJV's Acts 8:37, 15:34 and 24:7 and Luke 17:36. The line is "Nothing is
  listed for …, which the cross-references don't cover." A selection none of
  whose verses can be covered, these or a deuterocanonical book's, is answered
  before the Treasury loads, so a reader who is offline is not told to check
  the connection for it. A deuterocanonical book's second line, "The
  cross-references don't cover the deuterocanonical books.", came with the
  piece, and its wording was approved on 21 October 2026. A selection with
  publisher references is answered by its own run without the network.
  Without them, every edition retains the normal coverage line for uncovered
  verses and the early answer when none can be covered (`panelCoverage`).
- **E-C. The two sentences for a book whose numbering does not correspond**,
  approved as drafted: under a note that cannot be placed, "The translation
  being read numbers the whole of this book differently."
  (`placementCopyIncommensurable`, `notes_anchor.go`); and on the web reader,
  "{Translation} numbers the whole of {Book} differently, so that link opens
  {Book} {chapter} rather than the verse." (`incommensurableCaveat`,
  `cmd/websitegen/notice.go`). No book of the shipped translations reaches
  them now; they replace the sentences that said the Greek Esther's verses do
  not correspond.

What was made unconditional, as *Release day* below does for every piece:

- **The tables.** `scripts/gen-versification.py` and
  `scripts/gen-omitted-verses.py` have no `--next`: asking whether a different
  text's numbers line up (`TEXTUAL-DATA.md` §2.3, rule 4) is the first one's
  only rule. `versification_data.go` and `omitted_verses_data.go` are the
  tables `versification_data_next.go` and `omitted_verses_data_next.go` held,
  and each script, run on the caches, writes them again
  (`TestTheVersificationGeneratorReproducesTheShippedTables_LocalOnly`, the
  NKJV's rows aside, since its cache is licensed). The two `_next.go` files and
  `versification_states_test.go` are gone.
- **The panel's coverage line and its answer before loading**
  (`buildCrossRefList`, `showCrossRefs`), and **the two sentences**.
- **The tests.** `greek_esther_test.go`, here and in `cmd/websitegen/`, and
  `crossref_coverage_test.go` hold the piece and run in both states of the
  switch; the `_current` files are gone. `selection_chapter_book_test.go`,
  which was `selection_chapter_next_test.go`, runs in both states too: it
  holds the panel to the selection's book after narration turns into the
  next book. The web reader's two pinned fixture trees
  (`nkjv_off_site.sha256`, `nkjv_off_site_next.sha256`) are the same again,
  and `nextReleaseSitePages` is empty.
- **The deepest cross-reference row measured before source-origin grouping** (`crossRefDeepestRead`):
  without the tag the eighteenth, first at the WEB's Matthew 10:1, where it was
  the twentieth, WEB Catholic's Genesis 41:42, whose rows into the Greek Esther
  it could not show; with the tag the twenty-first, as before. Measured on 15
  October 2026 over the WEB, the BSB and the WEB Catholic, and on 16 October
  2026 with the NKJV, fetched through the app's own path, as well. Those
  measurements describe the earlier cross-source suppression path, not the
  current independent-origin groups.

The site changes with it. Built offline from the public-domain feeds with the
NKJV's text off, the generator writes the forty Esther chapter pages, ten in
each of the four editions, differently, and no other file: the version
switcher carries the verse between the Greek Esther and the Hebrew, and the
NKJV's Esther pages lose the caveat in all ten chapters but 4 and 9, where it
now says that the WEB Catholic does not carry every verse. The published site
changes at its next publish (`scripts/publish-site.sh`).

Trying it: nothing this writes is read differently by an earlier build. A
note or highlight carried into or out of the Greek Esther is stored as any
other is, and an earlier build shows it wherever its own table can place it.

---

## The major release

### The run-up

1. **Branches merge first.** Every branch from *What needs a branch instead*
   is merged into `main`, after the minor release before it has shipped. From
   here a fix readers need goes out from the last release's tag (*A fix
   during the run-up*, below).
2. **Decisions settle.** Every open decision above is answered, and each
   answer is made behind the switch with its test, so the register's last
   state is the one reviewed.
3. **Each piece is tried on a device** with the switch on (*Trying it on a
   device*), with the store build reinstalled over it where the piece's entry
   says so.

### A fix during the run-up

Once a branch has merged, `main` holds work no switch can hold off, so a
minor release can no longer be cut from it. A fix readers need before the
major release ships goes out by `RELEASING.md`, with these differences:

- **Where.** On a branch cut at the last release's tag
  (`git switch -c fix/<version> v<last version>`), not on `main`. The fix is
  made there, the ledgers are bumped there (stage 1), and the branch is
  pushed instead of `main` (stage 2). CI runs on every branch.
- **The Microsoft Store package.** `msstore.yml` starts by itself only on a
  push of `main`, so it is dispatched at the branch while the branch is the
  release commit, `gh workflow run msstore.yml --ref fix/<version>`, and its
  run's `headSha` checked as stage 3 says. `linux-stores.yml`, which checks
  the Linux store packages, is dispatched the same way.
- **The rest.** The local release scripts build the checkout they run in,
  and `release.yml` builds whatever commit the tag names, so neither needs
  more than the branch checked out and the tag on its commit (stage 5).
  Stage 11 publishes the site from the branch,
  `ALLOW_BRANCH=1 scripts/publish-site.sh`: `main` is no longer the tree the
  tag names.
- **Afterwards.** The branch is merged into `main`, so the fix is in the
  major release too, and deleted.

### Release day

4. **Remove the switch from each piece; never flip it.** Setting `next_off.go`
   to `true` would ship the next release beside dead code for the old one,
   two copies of every gated table and tests of a state no build has, and
   `next_release_guard_test.go` refuses it. Each gated change is made
   unconditional instead:
   - the shipping arm of each `if nextRelease` (or `if bibletext.NextRelease`)
     is deleted, and the condition with it;
   - each `_current.go` file is deleted and its `_next.go` partner loses its
     constraint;
   - each generator's next rule becomes its only rule and its `--next` option
     goes; its shipping file is regenerated from it and its `_next.go` file
     deleted (none is behind the switch now: the two the Greek Esther had
     went this way for 1.2.23);
   - each next asset replaces the shipping one under its name
     (`gospel_parallels_next.json` becomes `gospel_parallels.json`), an asset
     the shipping build lacks is embedded where the rest are
     (`gospel_occasions.json`, in `parallels.go`), and the file that put them
     in place is deleted (`parallels_next.go`);
   - each file pinned per state (`nkjv_off_site_next.sha256`) replaces the
     shipping one and stays as its copy, and the register of pages it may
     differ on (`nextReleaseSitePages`) empties.
5. **Tests collapse to one state.** `!next` tests are deleted and `next` tests
   lose their constraint; a value a test chooses by the switch
   (`crossRefDeepestRead`) keeps its next one; the tests that compare two
   states' data (`parallels_states_test.go`) go with the second copy.
6. **Nothing is left behind.**
   `grep -rli 'nextrelease\|go:build.*next' --include='*.go' .` finds the two
   switch files, the release guard (`next_release_guard_test.go`) and the site
   guard with its empty register (`cmd/websitegen/site_off_golden_test.go`),
   and nothing else; `grep -l -e '--next' scripts/gen-*.py` finds nothing; and
   the suite passes with and without the tag, which now build the same app.
7. **The prose follows.** Comments and documents describe both states in
   words no build check reads: "in the next major release", "the shipping
   build keeps 1.2.19's", "with the next tag". Every file with such words in
   a line added since the switch arrived (`v1.2.19` is the last release
   before it) is listed by

   ```bash
   P='major release|major version|next release|next switch|next tag|nextrelease|tags[ =]next|go:build.*next|next-release|--next|_next[._]|NEXT\.md|shipping build|both states'
   git diff -U0 v1.2.19 -- . |
     awk '/^\+\+\+ /{f=substr($0,7); next} /^\+/{print f "\t" substr($0,2)}' |
     grep -iE -- "$P" | cut -f1 | sort -u
   ```

   Each is read where it matches, and the sentences around. Words about the
   switch itself stay: this page, the two switch files, the two guards,
   `verify-not-next.sh` and the release paths that call it, the `--next`
   options of the device scripts and pane checks, CI's next steps, the editor
   tasks, and the rules in `AGENTS.md`, `CONTRIBUTING.md` and `RELEASING.md`.
   Words about what one state or the other does are rewritten to say what the
   app now does. `NOTICE` and `TEXTUAL-DATA.md` §9 are among them, and change
   with step 4's asset moves, since they name the files.
8. **The version number is chosen then, not before**: 2.0 or 1.3, by what the
   release turns out to hold. The ledgers take it as any release's do
   (`RELEASING.md`, stage 1), under `VERSIONING.md`'s rules.
9. **It ships like any other release**, by `RELEASING.md`, built without the
   tag, which by now changes nothing.

The switch, the CI steps and both guards stay. The register empties, and the
next major version starts filling it.
