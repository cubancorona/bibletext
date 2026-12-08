# BibleText on Android — build, sign, distribute

Companion to the iOS notes. Android has a **native reading overlay** (a
selectable `TextView` in a `Dialog` floated over the Fyne GL surface —
`android/BtBridge.java` + `reading_android.go`), the twin of the iOS
`UITextView`, so readers get real long-press selection with drag handles, the
floating toolbar, and BibleText's study menu — the same Go dispatch as iOS.
**"Study with AI" sits INLINE on the floating toolbar** (a plain item that
opens a popup with Explain / Analyze context / Analyze translation / Compare
perspectives, anchored at the selection — Android's floating toolbar can't
show a SubMenu inline and
flattens SubMenus in its overflow, so a real submenu would bury the AI verbs
while hoisting Cross-references above them). Cross-references also gets an
inline slot when there's room (and takes Study with AI's pinned inline slot when
Assistant is None); Share with citation / Share as image live in
the ⋮ overflow. Android now has **full audio parity** (`android/BtAudio.java`
+ `audio_android.go`): a `MediaPlayer` streams recorded chapters (±15s skip) and
`TextToSpeech` reads aloud, with read-along verse highlight + the floating
"Follow narration" pill painted on the reading overlay — the twin of the iOS
AVFoundation engine, driven by the SAME cross-platform `audio_controller.go` —
**including background playback and lock-screen transport** (a `mediaPlayback`
foreground service + framework `MediaSession` + MediaStyle notification; see
the Audio section). Everything else (reading, search, Find/Ask AI, navigation,
versions, history, text size) is data-driven off the same code.

**Android 7.0 / API 24 or later is required from 1.2.21.** Earlier releases
supported Android 5.0 / API 21. Google Play's installer check remains enabled;
both the native build and the packaged minimum SDK must match the supported
floor.

**Build with [`scripts/build-android.sh`](../scripts/build-android.sh), NOT a
bare `fyne package`** — the overlay's Java half ships as `classes2.dex`, which
that script compiles and injects. A plain `fyne package` build still runs, but
silently falls back to the old Fyne-widget reading pane (no native selection).

**Verified 2026-08-24** on an Android 16 / API-36 arm64 emulator: wiped-data
and warm App Links preserve their verse target; portrait → landscape → portrait
keeps the native reading pane visible and anchored; the landscape rail switches
between Read, Books and Search (since 2026-09-04 the Read tab reads full-screen
in landscape instead, `phone_landscape.go`, and the rail carries Books and
Search); the compiled release fallback performs a keyed
NKJV fetch; and background narration retains its foreground service, media
session, notification and wake lock. Packaging targets API 36 in both debug and
release modes. The API-35 AVD remains useful for backward-compatibility testing.

**Text metrics and justification (2026-09-03).** The reading text is pushed in
**dp** and converted with the display density in Java, not pre-multiplied by
the Fyne canvas scale (which is bucketed by dpi, so the same "Normal" size drew
differently on every phone): 21 dp em on a 28 dp pitch, the twin of the iOS
21 pt / 27.7 pt. Inter-word **justification is Android 15+ only**. A selectable
`TextView` uses a `DynamicLayout`, and before Android 15 that layout breaks
lines in justified mode without ever drawing them justified — the breaker lets
a line exceed the width by what its spaces could shrink, nothing shrinks them,
and on API 33 every such line ran past the right edge while the rest stayed
ragged (stock emulator; see `docs/BACKLOG.md`). Supported versions before
Android 15 (API 24 to 34) therefore read ragged but whole; Android 15 justifies.
The Study with AI popup is a palette-coloured Material list placed below the
selection's line, or above it when the tab bar leaves no room (a `PopupMenu` on
an anchor view shrank and scrolled against the bottom instead).

**Every reading paragraph is set left to right.** The reading `TextView` gives
each paragraph the direction of its first strong character, and set the NKJV's
Psalm 119 stanza headings, which open on a Hebrew letter, right to left against
the right edge. `setTextDirection` cannot change that here: a `View` resolves
any text direction to `FIRST_STRONG` unless the application declares
`supportsRtl`, which this one does not (declaring it would also mirror the
native views on a right-to-left system language). So the dialect opens a
heading or a Psalm title whose first letter is right to left with a
LEFT-TO-RIGHT MARK (`androidDirectionMark`, `android_chapter_html.go`), and
`BtBridge.readerText` drops it from the text a selection hands on and from
Copy. Hebrew inside a line is still drawn right to left within it.

**A heading and the Psalm title are set ragged from Android 15.** The
`INTER_WORD` justification belongs to the whole view, so the bridge sets their
word gaps as four-per-em spaces, which the layout neither spreads nor shrinks
(`keepHeadingsRagged`, `isRaggedParagraph`; docs/READING_TYPOGRAPHY.md,
"Justified prose"). The same pass sets the title's paragraph unhyphenated
(`keepTitleUnhyphenated`): the view hyphenates its whole text, and the
no-hyphenation span API 35 brought turns that off for the title alone. Earlier
releases lack the span, so from API 23, where the view starts hyphenating, to
API 34 a title that wraps can still break a word (docs/PLATFORM_MATRIX.md,
divergence 31).

**Copy takes the text as read, with its formatting.** The gap, the mark and the
title's no-hyphenation span are there for layout alone, so the reading view
hands Copy to `copyAsRead`, and when the selection holds any of them it sets
the clip itself: the selection with its
spans, each helper put back in place and the no-hyphenation span dropped
(`readerText`; it is a framework span that would otherwise travel), under
`ClipData.newPlainText`, as the platform's own Copy sets the view's text. A
heading still pastes bold and the title italic in an app that keeps
formatting. Any other selection is left to the platform's Copy, untouched.

**The chapter wash is a line background (2026-09-03).** `Html.fromHtml` turns
the tint table's `background-color` into an opaque `BackgroundColorSpan`, which
`TextLine` fills in the text pass — above the selection path `Layout.draw`
painted just before. Inside a washed verse the reader's selection was
therefore invisible (only the handles showed; measured on API 33 and 35
against an unwashed control). `BtBridge.setHtml` now lifts every imported
background span into a `WashSpan` (`LineBackgroundSpan`), drawn in the
line-background pass BENEATH the selection, glyph-tight per line and merged
across a verse's number/body/join-space pieces so no hairline seams appear.
The narration span stays a translucent `BackgroundColorSpan` and composites
over it. iOS has the twin fix for the twin reason (UIKit 17+ draws the
selection below the text content): `BTWashView` in `reading_ios.go`.

## Native overlay (BtBridge)

The overlay MUST be a **Dialog** at **TYPE_APPLICATION**, not a
`WindowManager.addView` root or a sub-window, for two hard Android reasons:
1. NativeActivity's `Window.takeSurface()` means the activity's Java view
   hierarchy never draws — a separate window is required to show anything over
   the GL. (A `WindowManager.addView` window draws, but…)
2. Text selection's floating toolbar is created by
   `DecorView.startActionModeForChild`; a bare `WindowManager` root has no
   DecorView, so `ViewRootImpl` returns null and no toolbar appears. A Dialog
   has a real decor. And the Editor **force-disables selection handles** for
   sub-windows (types 1000–1999, `windowSupportsHandles`), so TYPE_APPLICATION
   (2) it is.

Other essentials: a **NO_OP `TextClassifier`** keeps selection synchronous (the
async smart-selection round-trip fails to raise the toolbar in the overlay
window); `FLAG_NOT_TOUCH_MODAL` + non-dim lets Fyne header/tab taps fall
through; BACK is forwarded to the activity. Go drives the bridge over JNI via
`fyne driver.RunNative`, resolving `org.bibletext.BtBridge` through the
activity's classloader (a `FindClass` on the RunNative background thread can't
see app dex classes). Selection actions call back via
`reading_jni_android.c` → `reading_android_export.go` into the shared
`dispatchAIAction` / `dispatchSelectionAction` — the SAME action strings and
downstream code as iOS. "Share as image" publishes the rendered card through
**MediaStore** (no FileProvider/androidx needed — that would require a custom
manifest we don't ship), which also drops the card into the user's Pictures.

**Menu-parity limits vs iOS (platform, not fixable):** iOS nests the actions
under labeled *Study with AI* / *Share* submenus. Android's floating-selection
toolbar **flattens submenus** — `menu.addSubMenu` collapses into one flat,
scrollable overflow list — so grouping doesn't render; and the toolbar only
shows ~3 items inline (we promote Cross-references), pushing the rest behind ⋮.
The dark pill styling and system items (Copy / Select all / OEM extras) are the
OS's. This is native Android behaviour and matching iOS exactly isn't possible.
(Note for testing: `adb input tap` hits the floating toolbar's popup window
unreliably — verify menu taps with a real finger, not synthetic input.)

## Audio (BtAudio + read-along)

The Android audio engine (`android/BtAudio.java`, driven from `audio_android.go`
over JNI) is the twin of the iOS `BTAudioController` and implements the SAME
interface the cross-platform `audio_controller.go` calls
(`nativeAudioStartURL/StartTTS/Toggle/Stop/Skip/SetArtwork`), so recorded ↔
read-aloud, ±15s skip, continuous playback and the source menu are all shared Go:

- **Recorded MP3** → `android.media.MediaPlayer`, streamed from the same
  self-hosted audio releases as iOS. **No MIME override needed** (unlike
  AVPlayer): MediaPlayer's extractor sniffs MP3 by content, so the CDN's
  extension-less `application/octet-stream` and its 302 redirect are handled
  natively. `seekTo(long, SEEK_CLOSEST)` on API 26+ for the ±15s. Buffering →
  `OnInfoListener` `BUFFERING_START/END`; a stream error posts FAILED, and Go
  restarts the chapter as read-aloud (the iOS fallback).
- **Read-aloud** → `android.speech.tts.TextToSpeech`. TextToSpeech can't pause,
  so toggle re-speaks from the current verse's offset on resume. Long chapters
  exceed `getMaxSpeechInputLength()` (~4000), so the text is split at spaces into
  `QUEUE_ADD` utterances; each carries a global base offset so
  `onRangeStart` (API 26+) maps to a whole-chapter offset (word-level read-along
  needs API 26+; below that, no per-word highlight). A generation counter drops
  late callbacks from a stopped utterance (the Android twin of the iOS mode guard).
- **Audio focus** (`AudioFocusRequest`, API 26+) gives phone-call parity: a
  transient loss pauses, GAIN resumes unless the reader paused first.

**Read-along highlight + "Follow narration" pill** live on the reading overlay
(`BtBridge.java`), driven via `reading_android.go`'s `readAlong*` wrappers. The
verse index is built in `setHtml` by scanning the verse-number `SuperscriptSpan`s
(`Html.fromHtml` makes one per `<sup>`) and parsing the digits — so a verse maps
to its char range with no HTML changes. Highlighting applies a
`BackgroundColorSpan` (kept as a reference so it's removed cleanly, never the
search highlight's own span); follow-scroll uses the `Layout` line geometry into
a comfortable band, exactly like iOS. The pill is a `Button` child of the overlay
window (only a view in that window can float over the GL-drawn verses), and a
hand scroll during narration suspends follow (fires `nativeReadAlongUserScrolled`,
gated once per suspension by `raFollowing` — the iOS `gReadAlongUserLatch` twin).

**Background + lock screen (Phase 2 — DONE, emulator-verified 2026-08-24).**
Narration keeps playing with the screen off / app backgrounded, with the full
Now Playing card (title · "World English Bible · David Williams", the rendered
chapter artwork, a scrubber, play/pause + ±15) on the lock screen and in the
quick-settings media carousel, and phone-parity continuous playback: chapters
roll over while the device sleeps (verified 117→118→119 asleep; `fyne.Do` runs
while backgrounded — the mobile driver's func queue is drained by the always-on
run loop — so the SAME Go `advanceAndContinue` drives it). The pieces:

- **`android/BtAudioService.java`** — a `mediaPlayback` foreground service; its
  MediaStyle notification anchors the process (no cached-app freeze) and hosts
  pre-13 transport actions. Swiping the app from recents (`onTaskRemoved`)
  stops playback outright, matching iOS.
- **`BtAudio`** owns a framework `android.media.session.MediaSession` (no
  androidx): PlaybackState (Android 13+ renders lock-screen buttons from its
  actions — REWIND/FAST_FORWARD are the ±15s, SEEK_TO the scrubber; TTS omits
  them), MediaMetadata (duration only for recorded → no TTS scrubber, like
  iOS), a partial wake lock while audible, and the `POST_NOTIFICATIONS` runtime
  prompt at first play (33+; safe — `GoNativeActivity` overrides no
  `onRequestPermissionsResult`).
- **`cmd/mobile/AndroidManifest.xml`** — a CUSTOM manifest (fyne uses it
  verbatim), which required flipping fyne onto its **aapt2** resource path:
  fyne's legacy binres AXML encoder can't encode `foregroundServiceType` (an
  API-29 attribute vs its baked-in API-21 table — the same limit that forced
  MediaStore over FileProvider). The flip is triggered by
  **`cmd/mobile/Icon-foreground.png`/`Icon-background.png`** (the adaptive-icon
  layers, generated from Icon.png). Rules for editing the manifest: do NOT add
  versionCode/versionName/`<uses-sdk>` (fyne passes them as aapt2 link flags —
  hardcoding freezes them); keep `org.golang.app.GoNativeActivity` + the
  `android.app.lib_name` meta-data (fyne validates both); the icon must be
  `@mipmap/ic_launcher` (what fyne compiles the layers into).
- The build script asserts the aapt2 path was taken (adaptive-icon resources in
  the output) in BOTH the debug and release branches.

## Shared-note sticker

Both reading modes, full-screen and compact, draw the shared note NATIVELY on
the overlay, matching the iOS interaction model: the bubble with the WHO line
("Note from Friend · 2 of 3 in this chapter ›"), Hide ("–") / Delete ("✕") on
the bubble, the count region as the next-tap selector when the chapter holds
more than one note, and the collapsed pill (tap = Restore) when the note is
minimized or a foreign mark (search/link highlight) suppresses it.
`pushNoteToOverlay` (reading_android.go) pushes it in either mode. The Fyne
banner (`notes_banner.go`) stands down on Android in both, because
`nativeNoteSticker` is true there (`notes_sticker_native_on.go`), so the
reader never sees the note twice. Compact reading used to keep the banner,
with the sticker gated to full screen; the two were unified so that Android
draws one card anchored to its verse, as iOS does.

The pushed tuple is composed by `androidStickerPush` (notes_plan.go) — a thin
alias of `appleStickerPush`, so WHO lines, counts, pill labels and derived
suppression are byte-identical to iOS (pinned by
`notes_verb_screen_test.go`). It rides EVERY chapter push, before the
fingerprint skip gate; `BtBridge.setNote` compares the tuple and re-derives
the views only on change (the iOS `bibleTextSetNote` pattern), so
presentation-only flips render without a Spanned re-push. Verbs call back over
`nativeNoteNextTapped/Hidden/Deleted/Restored` → `reading_jni_android.c` →
`reading_android_export.go` into the SAME Go verbs iOS uses, each ending on
the projection + repaint.

**Geometry, honestly:** iOS reserves the band with `paragraphSpacingBefore` on
the anchor paragraph; a TextView has no per-paragraph spacing, so the band is
a one-character `LineHeightSpan` (`NoteBandSpan`, implements `UpdateLayout` so
DynamicLayout reflows) on the character before the anchor's paragraph,
growing that line's descent by the measured sticker height + gap (a paragraph
that opens the text takes it in its first line's ascent). The paragraph is
the page's `<p>` block, read from the verse that opens it, which Go pushes
with the band specs (`androidParagraphOpeners`, `paragraphStartOf`): once
imported, a poem line's `<br>` and a paragraph's end are the same `'\n'`, and
walking back from the anchor verse to the last one opened the band between
two lines of a stanza. The sticker view lives INSIDE
the scroll content (a `FrameLayout` sibling of the TextView), positioned into
the reserved gap from the Layout's line geometry — so it scrolls with its
verse natively, no per-scroll tracking. Recorded simplifications vs iOS: no
speech tail under the bubble; the WHOLE WHO line (accent + "›") is the
next-tap control rather than just the counts span (one TextView cannot split
the tap); an unplaced-only pill parks at the top of the text with no band.

## Known quirks

- Debug and release packages both declare **minSdkVersion 24** and
  **targetSdkVersion 36**. The wrapper verifies those values from each final
  APK/AAB rather than trusting the packaging command. This keeps notification
  permission and foreground-service behavior representative in debug builds.
- **Debug APKs are not JDWP-debuggable**: the custom AndroidManifest.xml omits
  `android:debuggable` (fyne's template set it per build type; ours is used
  verbatim for both). Diagnosis is logcat-based anyway; if a debugger is ever
  needed, temporarily add `android:debuggable="true"` to the `<application>`.

- **Landscape / rotation (native overlay geometry).** The reading overlay is a
  separate window positioned to the Fyne reading pane's rect
  (`setFrameFromObject` → `BtBridge.setFrame`, offset by the decor view's
  on-screen origin). Android phones rebuild with the leading rail in landscape
  on Books and Search, and full-screen on the Read tab (`phone_landscape.go`).
  One window setting rides with that: `BtBridge.extendIntoTheCutout` asks for
  `LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES` on API 28 to 34, so the window
  manager stops letterboxing the window away from the cutout in landscape
  and painting that strip black (from Android 15 the platform forces "always"
  for apps targeting 35 or later; this app targets 36). Painting the window
  or the system bars does nothing here — a NativeActivity window's view
  hierarchy never draws. While the overlay stands evenly in the window less
  its system insets, as a phone's does, the reporter column is centred on
  the window from the overlay's frame, not on the cutout-inset overlay
  itself; beside a rail, or wherever the overlay is uneven, it is centred on
  the overlay, as the iPad centres it on its pane (`BtReadingColumn.sides`).
  Live width reflow carries a semantic text character and signed fraction
  through its line. `BtReadingReflow` maps presentation whitespace and
  paragraph-start direction marks without changing words or UTF-16 boundaries;
  intermediate wraps and scroll clamps retain the original target. The active,
  visible TextView captures before `super.onMeasure` can replace the old layout
  at a changed nonzero width; that measure callback skips unchanged widths and
  hidden or stale views. An eligible live import uses one Go carry flag for
  both position and selection, including when the book/phone grammar stays the
  same. The native importer still validates the actual chapter, text and
  nonempty UTF-16 range. Before modal suppression, the visible pane captures
  its position. Repeated hide/suppress calls, hidden width or keyboard clamps
  and activity replacement retain it while live and parked selections are
  dismissed. Hidden scroll notifications leave cached reading anchors untouched.
  On return, a held point is applied once at the first ready visible pre-draw.
  This also handles a same-width return whose hidden keyboard layout changed
  the text height. Resume-induced scroll notifications cannot replace the
  held point before that placement; subsequent reader input is independent.
  An ordinary unsuppressed hide clears the target; fresh navigation, saved/history
  requests, changed Scripture and genuine reader scroll keep their existing
  priority. The persisted format
  is unchanged: verse, fraction through its band and scroll-range fallback
  (`getScrollAnchor`, `armRestore`, `setHtml`). In the earlier verse-band
  implementation, the scroll-range fraction alone moved the top verse on a
  rotation in 32 to 49% of positions and on a text-size change in 58 to 68%.
  Those are historical measurements, not acceptance results for semantic carry.
- **Repeated saved requests and scroll ownership.** A first saved/history
  request owns placement until an attached TextView has current measured
  geometry and the required verse index. `pendingPlace` survives an unavailable
  or stale layout; `onLayout` retries even when the outer bounds are unchanged.
  A repeat of the exact successfully dispatched restore pointer, AppState,
  version and chapter may carry the live semantic point and selection while
  keeping the original saved arguments as fallback. It does not eagerly scroll
  back before capturing the live point. A new history request at the same
  coordinates is still a new request, and an explicit arrival revokes repeat
  permission. A failed later repeat retains the earlier successful request's
  carry; it does not make the failed page's scroll events current.
  Each actual HTML dispatch gets a fresh event generation, installed with its
  style, chapter and HTML. The idle callback reports the generation of the page
  that scheduled it. Only a matching generation and exact current Go request
  on the Fyne goroutine may clear a restore or persist a scroll. Pending
  placement suppresses idle reports, and programmatic scroll targets are
  clamped before their resulting position is recorded. Activity recovery keeps
  a matching pending saved request instead of reading back an unplaced zero
  anchor. The configuration callback separately restores a selection only in
  the same active, visible, unsuppressed view and unchanged chapter/text.
  These are implemented contracts. BACKLOG.md records the bounded API 35 cold
  saved-position and live-reflow observations; [VISUAL_TESTS.md](VISUAL_TESTS.md)
  keeps the broader native timing and device checks separate.
- **First-run arrival gesture arbitration.** An explicit verse arrival is carried
  across the one-time seed-to-full-Bible data replacement. A reader scroll
  cancels that carry through the 200 ms scroll-idle callback. A gesture during
  that narrow first-load transition can therefore be superseded by the carried
  target and snap back to the requested verse. The state is recoverable and does
  not affect cached launches. The native ScrollView now cancels its local
  reflow target for a real drag, wheel or accessibility scroll; that local
  cancellation does not synchronously retire Go's seed-to-full arrival carry.
  Immediate cross-layer arbitration at this boundary and an Android
  instrumentation check remain follow-up work.

- **Bible cache**: `os.UserCacheDir()` has no writable target on Android, so
  `defaultCachePath()` asks `appStorageDir()` for one (`cache_path_android.go`
  → `/data/data/uk.co.bibletext/no_backup/bibletext/`, reached by walking up
  from Fyne's `files/fyne` storage root). Without it the app re-downloaded the
  Bible every launch and couldn't work offline; the caches sit outside `files/`
  so Android's Auto Backup cannot carry them off the device — see "Where the
  Bible caches live, and why it is not files/".
- **Hardware-key doubling (upstream Fyne)**: characters typed through the
  HARDWARE key path arrive doubled in Fyne entries ("sheep" → "sshheeeepp") —
  Fyne processes both the raw key event and the IME echo. On-glass touch typing
  (GBoard taps) is unaffected — verified. Affects `adb shell input text/keyevent`
  (test automation) and likely Bluetooth keyboards; not worth blocking testers
  over, but know it when driving the emulator: tap the on-screen keys by
  coordinate instead of using `input text`.
- **The soft keyboard and the insets.** NativeActivity makes its window
  adjust-resize, and the system-window insets Fyne's driver reads
  (`GoNativeActivity.updateLayout`, from a layout-change listener on the
  decor) then count a raised keyboard as the bottom inset — on the Android
  15 emulator, 883 px with the keyboard up against 63 without — so the
  canvas's interactive area ends at the keyboard's top while it is up. The
  canvas's size never changes, so the tablet test (`device_android.go`)
  never sees the keyboard. The driver reads the insets only on a decor
  layout pass, and on Android 15, where a window targeting API 35 or later
  is drawn edge-to-edge and the decor keeps its full height under the
  keyboard, the keyboard's departure brings no pass of its own; so
  `BtBridge.installKeyboardWatcher` — API 30 and later, where the `ime()`
  inset type it reads exists; it also feeds the keyboard's overlap to Go
  (`btaKeyboardChanged`) for the Go to picker's lift and for
  `noteSoftKeyboard` — asks the decor for a layout pass on every change.
  Without that the app could stay laid out at keyboard height after a sheet
  closed under the keyboard (`docs/BACKLOG.md`, 30 September 2026). Older
  releases were not measured; where one lays the decor out for the
  keyboard's departure by itself, the request coalesces into that pass.

## Note and question entry

Share with note and Ask a question use the same native multiline `EditText`
(`note_entry_android.go`, `android/BtNoteEntry.java`). The shared Fyne card
still owns the excerpt, citation, counter and actions. Decided 3 November
2026: keep the shared 112-unit native field height, which fits about five and
a half Android lines at the existing 14pt text size, rather than shortening
it to four Android lines. Android shares the slot and passage sizing with
iPhone and iPad (`share_note_ui.go`, `compose_viewport.go`): the counter and
actions stand 78.64 units lower than beside the toolkit field's one line;
no control changes size. An expanded passage caps the editor at 60 units,
without exceeding its slot's normal height, giving way to a 44-unit floor
and then to the available room.

Decided 3 November 2026: on a dense Android composer, Show passage dismisses
the keyboard so the quotation has readable room; Hide passage resumes
editing, and tapping the native field can bring the keyboard back. The
field and draft remain in the same Dialog. iPhone and iPad retain their
existing keyboard behavior (PLATFORM_MATRIX.md, divergence 40). The owner
travels with the keyboard request through Go, JNI and Java, so a former
card's disclosure cannot change a newer editor's keyboard.

Android uses up to 10 units of vertical padding and 6 units at each side.
The iOS `textContainerInset` has the same values, but `UITextView` also has
5 points of line-fragment padding: its text and placeholder start 11 points
from the side, while Android's start 6 units in. These existing horizontal
insets remain different; neither platform's padding changes here. A longer
draft scrolls inside the field. Where a dense composer leaves less than one
font line inside the vertical padding, the padding gives way and the line
is centred. Its top is not clipped while the frame holds a full line; a
frame shorter than that cannot guarantee the whole line is visible.
Return inserts a newline. Only the existing Share or Ask action submits.

The editor requests `IME_FLAG_NO_PERSONALIZED_LEARNING` while retaining
ordinary suggestions and autocorrection. This is an Android input-method
request, not a guarantee about a keyboard's retention or synchronization;
keyboard compliance has not been verified. The iOS bridge applies no matching
request (PLATFORM_MATRIX.md, divergence 41). The request is separate from the
editor's autofill and content-capture exclusions.

The editor lives in a focusable, non-touch-modal Dialog above the GL canvas.
Taps outside its frame continue to reach the card's actions. Back first hides
its keyboard, then dismisses the owning card. Two handlers are installed for
it. The Dialog's key listener serves every release that still dispatches
`KEYCODE_BACK`, Android 13 to 15 included: the manifest does not opt in to
the back-invoked callback, and without that those releases refuse the
registration, with a warning in the log for each editor created, and
dispatch the key instead. From API 33 the editor also registers with its
window's back dispatcher, which takes over on Android 16 and later, where
the target SDK of 36 enables it by default and `KEYCODE_BACK` is no longer
dispatched. Opting in through the manifest would also move the reading
overlay's Back (`BtBridge`) to the dispatcher on Android 13 to 15, so it is
not done here. No activity/canvas resize is used for the editor.

A rotation or a light/dark change rebuilds the window and reopens the card
with the draft, and the reopened card takes over the editor's Dialog rather
than removing it and adding another. While the keyboard is up the Dialog is
the input method's target, and the window manager layers the keyboard's
container relative to it. When the Dialog was removed and a new one added
in its place during a rotation, the container stayed layered to the removed
window and the new window was layered to the container, both outside the
composited hierarchy (SurfaceFlinger's offscreen layers): the field went
undrawn while the window manager reported its window shown and drawn, the
input dispatcher never focused it, and the next key raised the
input-dispatch ANR for an application with no focused window. The kept
Dialog is restyled for the reopened card, which a light/dark change gives
other colours; its text is set again only when the card brings other words;
and the field's callbacks act for the card that owns the editor when they
run. A Dialog whose activity has gone is still let go and made again for the
new activity.

Keyboard overlap comes from the full activity window, rather than the small
Dialog's window-relative insets, which can be zero with the keyboard visible.
API 30 and later use the activity's IME insets; older releases observe its
visible display frame. The Go fit intersects that overlap with the driver's
interactive area so an already-accounted-for keyboard is not subtracted twice.

The field is labelled by its hint alone: TalkBack reads the hint for an empty
field and the draft once there is text, on the API 30, API 33 and API 35
images followed by the field's role and the hint. The draft is declared
unimportant for autofill (API 26 and later) and content capture (API 29 and
later), and the view has no id, so no instance state carries it; the field
keeps the system keyboard's autocorrect and sentence capitals, as the
iPhone's editor does.

Historical accessibility observation, 2–3 November 2026: saved TalkBack
captions show chapter text behind an open Note card after rotation on API 35
phone and tablet images. Retained captions do not establish fresh speech.
A calibrated API 35 phone comparison on 3 November covered Note and Ask in
both released 1.2.24 and the native-editor candidate, with full public WEB
text and cards opened through ordinary controls while TalkBack was off, then
TalkBack enabled for portrait/landscape rotation. Fresh speech requests and
semantic focus named only rotation, the editor and its hint; no underlying
chapter-word request was observed in any of the four intervals. The
released control also did not reproduce the earlier observation, so this
is a qualified nonreproduction, not proof of a fix or globally clean
accessibility. Candidate drafts survived with the keyboard visible, while
the native owner token changed. TalkBack-only card opening, broader modal
navigation, physical devices, numeric accessibility window IDs and audible
output remain unverified; no deferral is accepted.

Native text crosses JNI as counted UTF-8 bytes in both directions. A synchronized
mirror makes the latest edit available before an action tap is handled, without
blocking Android's UI thread on Fyne. Owner tokens guard the queued show, frame,
hide and keyboard reports, and on the Go side the text, dismissal and counter
work, so a card a rebuild superseded cannot move or close its successor's
editor. Activity replacement detaches the old window; the draft remains
available for the shared card's reopen path. The iOS native editor and desktop
Fyne editor keep their existing platform behavior.

## Toolchain (installed under $HOME, no Homebrew/sudo)

- **JDK 21** (Temurin): `~/Library/Java/jdk-21.0.11+10/Contents/Home`
- **Android SDK**: `~/Library/Android/sdk` — cmdline-tools, platform-tools,
  `platforms;android-36`, `build-tools;36.1.0`,
  **`ndk;27.2.12479018`** (r27 LTS — do NOT use r28+, its 16 KB page alignment
  fights gomobile), `emulator`, `system-images;android-36;google_apis;arm64-v8a`.
  The API-35 image is optional backward-compatibility coverage.
- **bundletool 1.18.3**: `~/bin/bundletool` (a JAR + wrapper; **required on PATH**
  for `fyne release` to emit the `.aab`)
- Env is in `~/Library/Android/env.sh` and appended to `~/.zshrc`:
  `JAVA_HOME`, `ANDROID_HOME`, `ANDROID_SDK_ROOT`, `ANDROID_NDK_HOME`, PATH.

`source ~/Library/Android/env.sh` (or open a new shell) before any Android command.

## Build

Use **`scripts/build-android.sh`** — it compiles `android/BtBridge.java` to
`classes2.dex`, builds a locally patched copy of the pinned Fyne CLI
(`fyne-io/tools` v1.7.2), and **builds against the patched Fyne library**. The
CLI patch sets minimum API 24 and target API 36 for debug and release, and
honors the wrapper's explicit API-36 platform/build-tools paths; the library
patches provide the Android caret-blink, current emoji, warm-App-Link, and
atomic-preferences fixes. The script injects the dex and re-signs the result.
Before publishing, it checks the
final package ID, version, compile/min/target SDKs, both dex entries and warm-link
bridge, signature schemes, and upload-certificate fingerprint independently on
the AAB and universal APK.

It also **replaces `classes.dex`**. The Fyne CLI packages a *prebuilt*
`classes.dex` (gendex output baked into the tool as a base64 blob), so patching
`third_party/fyne`'s `GoNativeActivity.java` would otherwise never reach the
APK — which is why warm shared links were silently dropped before
`patches/fyne-2.7.4-android-newintent.patch` existed. The script recompiles that
patched activity with the same javac/d8 recipe gendex uses, alongside
`android/goapp/FyneNotificationReceiver.java` (a hand-reconstructed twin of the
receiver in the tool's dex, kept so the manifest's `<receiver>` still resolves).

A side benefit: the tool's prebuilt dex comes from whatever Fyne the *CLI* was
built against, which is NEWER than the v2.7.4 we link — it carries an
accessibility bridge (`onInitializeAccessibilityNodeInfo`, `ROLE_*`) that v2.7.4's
Go half never calls. Compiling `third_party/fyne`'s own Java keeps the Java and
Go halves a *matched pair*. If the toolkit is ever upgraded to a version whose
Go side does call those methods, `third_party/fyne` regenerates at the same
version, so they stay matched automatically.

```bash
# Debug/test APK (signed with the upload key, target 36) → cmd/mobile/BibleText.apk
scripts/build-android.sh

# Signed release AAB (Play, target 36) + APK (GitHub/sideload/Firebase)
# → ~/Library/Android/bibletext-dist/{BibleText.aab, BibleText-Android.apk}
scripts/build-android.sh --release
```

Both commands require the dedicated API.Bible environment or macOS Keychain
source, inject it through the linker wrapper, verify the finished package, and
fail closed when it is unavailable. They never read `.env.local`; see
[API_KEY_HANDLING.md](API_KEY_HANDLING.md).

The release path: `fyne release -os android` emits a signed `.aab` via
bundletool, then the script swaps in `base/dex/classes.dex`, adds
`base/dex/classes2.dex` and re-signs
(jarsigner for the AAB; apksigner v1+v2+v3 for the debug APK, after zipalign).
`versionCode` MUST strictly increase per Play upload. Fyne has no target-SDK
flag, so `setup-fyne-tools-patch.sh` regenerates its pinned CLI with target 36.
Do not use `-androidapi 36`: that flag controls the NDK minimum API and would
drop support for older devices rather than changing the target SDK.

**Gotcha:** the debug APK is signed with the *upload key*, not Fyne's built-in
debug key, so `adb install` fails against a previously-installed differently-
signed build — `adb uninstall uk.co.bibletext` first.

`Html.fromHtml` can't do CSS classes, so Android has its own chapter emitter
(`buildChapterHTMLAndroid`): verse numbers are `<sup><small><font><b>`, red
letter is `<font color>`, the search highlight is an inline `style=` span. Body
typography (serif, size, line spacing, justify) is set on the TextView, not in
HTML.

## Signing key — READ THIS

- Keystore: `~/Library/Android/bibletext-signing/bibletext-upload.keystore`
  (alias `bibletext`), password in `keystore-password.txt` (perms 600), both
  **outside the git repo**. NEVER commit the keystore or password.
- **Back it up somewhere safe** (password manager / offline). It is the **upload
  key**. With Google **Play App Signing** (the default), Google holds the real
  app-signing key and can reset a lost upload key via support — so losing it is
  recoverable, but don't rely on that.
- Before a release, verify the upload certificate's SHA-256 fingerprint directly:
  `keytool -list -v -keystore ~/Library/Android/bibletext-signing/bibletext-upload.keystore -alias bibletext`.

## Emulator (local testing)

```bash
avdmanager create avd -n bibletext_test \
  -k "system-images;android-36;google_apis;arm64-v8a" -d pixel_7
emulator -avd bibletext_test -no-window -no-audio -no-boot-anim \
  -gpu swiftshader_indirect &   # headless; works with the Mac display asleep
adb wait-for-device
adb install -r cmd/mobile/BibleText.apk
adb shell am start -n uk.co.bibletext/org.golang.app.GoNativeActivity  # launch
#   (monkey -p uk.co.bibletext 1 now exits 251 against the current manifest)
adb exec-out screencap -p > shot.png      # capture without a visible screen
```

VS Code: **Run Task → "Run on Android Emulator"** does the whole loop —
`scripts/build-android.sh`, boots the `bibletext_test` AVD when no emulator is
online, installs, launches. "Android Logcat (BibleText)" tails the app's log
(Go's `log.Printf` arrives under the `GoLog` tag).

## Getting it to Android testers — two paths

### A. Fast loop (the TestFlight analog): signed APK, no Play review
- **Firebase App Distribution** accepts a plain signed **APK** (not AAB). Free.
  ```bash
  npm install -g firebase-tools   # under ~ if npm prefix is user-owned
  firebase login
  firebase appdistribution:distribute BibleText-Android.apk \
    --app <FIREBASE_ANDROID_APP_ID> \
    --release-notes "Beta" --testers "a@x.com,b@y.com"
  ```
  Testers get an email + the Firebase Tester app; installs like TestFlight.
- **Direct sideload**: send the `.apk`; the tester taps it and grants "install
  unknown apps" for their browser/file manager. Simplest, zero infra.
- Note: an **AAB cannot be installed on a device** — only APKs sideload.

### B. Google Play (needs a developer account + the web Console)
Steps that ONLY the Play Console web UI can do (no CLI):
1. **Create a Google Play Developer account — $25 one-time.** Needs a Google
   account with 2-Step Verification, payment, and government-ID verification.
2. Create the app record (`uk.co.bibletext`), then fill: **store listing**
   (title, short/full description, screenshots, feature graphic, icon),
   **content rating** questionnaire, **Data safety** form, **target audience**,
   **app content** declarations (ads?, privacy-policy URL), **Play App Signing**
   opt-in (recommended).
3. Upload the **`.aab`** to a **Closed testing** track and add testers.
4. **New personal accounts (created after 2023-11-13) must run a closed test
   with ≥12 testers, continuously opted in for 14 days, BEFORE applying for
   production access.** (Was 20 testers; reduced to 12 on 2024-12-11.) Org
   accounts (need a D-U-N-S number) are exempt.
5. After the 14-day test, apply for production access, then roll out.
   Uploading the `.aab` and rolling tracks can be automated later (Play Developer
   Publishing API / Gradle Play Publisher); the listing + declarations + the
   production-access application are UI-only.

**Recommendation:** use path A (Firebase or sideload with the signed APK) to get
Android testers going immediately — same role TestFlight plays for iOS — and run
path B in parallel (create the account, start the 12×14 closed test) since that
gate takes two calendar weeks regardless.

## Watch-outs
- The API-36 target is carried by the pinned Fyne CLI patch, not by a
  `<uses-sdk>` entry in the source manifest. A Fyne tools upgrade must port or
  retire that patch and must pass the final-artifact SDK checks in the wrapper.
- The debug APK is ~120 MB (all ABIs bundled); the Play `.aab` splits per device
  so real downloads are far smaller.

## Tablets

The one mobile binary serves phones and tablets: `deviceIsTablet()` on Android
(`device_android.go`) applies the sw600dp convention to the live canvas — a
window whose smallest dimension is at least 600 logical units
(`isTabletDimensions`, `layout.go`) is tablet-class. Every touch device uses the
same Read / Books / Search composition, by the one rule iOS uses too
(`mobileRailWanted`): the bottom bar while the window is taller than it is
wide, and a left rail while it is wider, on tablets and phones alike; a
phone's Read tab reads full-screen in landscape instead (`phone_landscape.go`,
on by default, so the rail is what Books and Search get there). The
phone case preserves reading height on the short edge. The rail keeps clear
of a side inset the canvas reports, a three-button navigation bar or a
camera cutout, because Fyne lays the window's tree inside the system window
insets it reads; it adds no padding of its own. There is no tablet-only
sidebar/split mode. Every phone and tablet installs the layout watcher, which
also catches Android's real canvas size, absent until after the first build,
and rebuilds whenever the resolved bar/rail placement changes.

## Where the Bible caches live, and why it is not files/

Android's Auto Backup includes the app's `files/` directory by default and
uploads it to the reader's Google Drive backup, restoring it onto any device
they later set up. Fyne's app-storage root IS `files/fyne`, so a cache written
there travels off the device — and for the licensed translation that is a copy
of the publisher's text going somewhere no licence covers. It also defeats
`purgeUnavailableLicensedCaches`, which deletes the on-device copy when the
licence configuration goes away and has no reach into a cloud one.

The caches therefore go in `no_backup/bibletext` (`cache_path_android.go`),
which Android provides for exactly this: persistent like `files/`, excluded
from backup and device-to-device transfer, and — unlike `cache/` — never
cleared under storage pressure, which matters for a whole Bible a reader
expects to work offline.

Preferences are deliberately left in `files/` and still back up: the notes
scrapbook is irreplaceable, shared notes exist nowhere else, and it should
keep surviving a lost phone. That split is the whole point of relocating only
the caches rather than setting `android:allowBackup="false"`, which would have
protected the text by throwing away the reader's notes.

The reader's AI-provider keys used to be the hole in that reasoning — they sat
in `preferences.json`, so they backed up too. They now live encrypted beside
the caches; see the next section.

Existing installs re-download their translations once, into the new location.

## Where the AI keys live, and how to verify it on a device

The reader's bring-your-own-key API keys are wrapped with an AES-256-GCM key
generated in the Android Keystore, which never leaves the device, and the
ciphertext goes in `no_backup/bibletext/keys/ai-<account>.bin` — one file per
account, mode `0600`, framed `0x01 || iv(12) || ciphertext || tag(16)`. The
account id is the GCM **AAD**, so a blob is bound to its slot and a file moved
between providers fails authentication instead of decrypting into the wrong
field. Renaming an account id is therefore a key-destroying change.

`android/BtKeys.java` does the cipher call and nothing else. The envelope, the
atomic write and the `(found, ok)` answer are in `ai_secure_store_blob.go`,
which carries **no build tag** on purpose: there is no on-device Go test runner
here, so anything left in Java or in the JNI shim is code no test executes.
Only the cipher earns that.

The classification is deliberately lopsided. `found=false, ok=true` — the
answer that lets the caller erase the plaintext copy — is returned for exactly
one condition: the blob file does not exist. A missing alias, a failed
authentication, an unknown envelope version and a JNI call that could not run
all report a store *error*, which merely blocks a migration and leaves the
reader's working key alone. No exception-classification mistake, in Java or in
C, can reach that erase.

**The trade:** a Keystore key cannot be migrated, so an Android key is now
device-bound. `ai_secure_store_darwin.go` chose backup-restorable Keychain
accessibility precisely so an Apple key survives a device move; Android has no
third option — plaintext in the reader's Drive, or encrypted and device-bound.
A reader restoring onto a new phone has to paste theirs again.

### Verifying the crypto without installing anything

`BtKeys` needs no `Context`, so it runs standalone. This exercises the real
Keystore without disturbing whatever build is on the device — useful when
someone else is using the emulator.

```bash
# Compile the real BtKeys.java together with a harness that calls it.
AJ="$ANDROID_HOME/platforms/android-36/android.jar"
BT="$(ls -d "$ANDROID_HOME"/build-tools/* | tail -1)"
javac --release 8 -cp "$AJ" -d classes android/BtKeys.java Probe.java
"$BT/d8" --min-api 24 --lib "$AJ" --output dex $(find classes -name '*.class')
adb push dex/classes.dex /data/local/tmp/ksprobe.dex
adb shell "CLASSPATH=/data/local/tmp/ksprobe.dex app_process / Probe"
```

**The trap:** a bare `app_process` runtime has no `AndroidKeyStore` provider
registered — a real app gets it during startup — so `available()` returns false
and every call fails. That is the harness, not the code. The harness must
install it first, by reflection, and hidden-API enforcement has to be off for
the shell while it does:

```bash
adb shell settings put global hidden_api_policy 1     # restore when done
# in Probe.main, before touching BtKeys:
#   Class.forName("android.security.keystore2.AndroidKeyStoreProvider")
#        .getMethod("install").invoke(null);
#   ...falling back to android.security.keystore.AndroidKeyStoreProvider,
#   which is the class name before keystore2 (API 30).
adb shell settings delete global hidden_api_policy
```

Worth asserting in the harness: the round trip; that a blob is
`12 + len + 16`; that unwrapping under a **different account id** returns a
zero-length array (dead) rather than plaintext; that a flipped tag byte does
the same; that two wraps of one plaintext differ; and that a short blob returns
**null** (transient) rather than dead.

### Verifying the migration end to end

```bash
adb root                                    # emulator images allow this
P=/data/data/uk.co.bibletext/files/fyne/preferences.json
adb shell am force-stop uk.co.bibletext
# seed a plaintext key, as a pre-upgrade reader would have had
adb pull "$P" /tmp/p.json && python3 -c "import json;d=json.load(open('/tmp/p.json'));\
d['ai.key.gemini']='PROBE';json.dump(d,open('/tmp/p.json','w'))"
adb push /tmp/p.json "$P" && adb shell "chown u0_a174:u0_a174 $P; chmod 600 $P"
adb shell am start -n uk.co.bibletext/org.golang.app.GoNativeActivity
adb shell ls -la /data/data/uk.co.bibletext/no_backup/bibletext/keys/
```

**`run-as` does not work here** — the APK is signed with the upload key and is
not debuggable — so `adb root` is the way in.

**What the result proves.** The preference is cleared only when `Write` returns
true, and `Write` returns true only after reading the blob back and decrypting
it to the exact value. So an emptied `ai.key.gemini` alongside a new
`ai-gemini.bin` is proof that the device wrapped, wrote durably, read back and
unwrapped — not merely that a file appeared.

Use `am start`, not `monkey`: as noted under Emulator, `monkey` exits 251
against the current manifest and starts nothing, which reads exactly like a
migration that failed to run.

Earlier releases supported API 21–22, whose key-storage degradation was not
exercised on a genuinely old image (the gate is structural, pinned by
`TestBtKeysGatesOnAPI23`). Those versions are below the supported floor from
1.2.21. Still unverified: that `no_backup/` really is excluded from a
`bmgr backupnow`/restore cycle — which the Bible caches have always assumed too.
