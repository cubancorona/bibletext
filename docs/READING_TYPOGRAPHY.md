# How Scripture is set

The reference for the reading text itself: which faces set it, how large, how far
apart the lines sit, and how wide the column runs — on all six surfaces at once.

Read this before changing any of those four numbers. Each of them is shared, each
has at least one surface where the obvious edit does the wrong thing, and three of
the four were once wrong in ways that shipped.

`docs/SCRIPTURE_WORKLIST.md` is the investigation that produced these decisions,
including the sixty-six faces measured and rejected. This file is the outcome.

---

## The faces

| | |
|---|---|
| **Junicode** | Latin and polytonic Greek, four real cuts. Subsetted into `assets/fonts/reading/`. |
| **Ezra SIL** | Pointed Hebrew. Shipped unmodified in the app — "Ezra" and "SIL" are Reserved Font Names, so the web's subset is renamed (below). |

Two, because no single face passes. The faces that cover all three scripts have
three cuts, or put their small capitals in the regular alone, or reuse one upright
regular-weight Greek in every cut — which would set Greek upright inside an
italicised supplied word. The faces with four properly featured cuts have no
Hebrew at all.

Rebuild both with `scripts/build-reading-fonts.sh`, which checks that the subset
kept the small capitals, the Greek Extended and the superior figures. The small
capitals are scattered across three Unicode blocks and a subset that misses one
loses letters from the divine name silently.

### On the website

The site serves the same two faces as WOFF2 subsets of the files above, so a
shared link shows the page the app shows. Every page's stylesheet (`reader.css`,
`cmd/websitegen/assets.go`) declares Junicode's regular and bold
(`scripts/build-reading-fonts.sh`, `WEB_RANGES`) and, beside them, supplements a
page downloads only when it draws from one (`scripts/build-web-nkjv-fonts.sh`):

- the **true italic**, for the psalm titles (and the NKJV's supplied words). The
  public-domain titles were a slanted regular until 2 October 2026;
- the **Greek** of the WEB's notes, exactly the code points the pages draw
  (`webGreekRunes`, `web_fonts.go`), from the regular cut: the app sets it in
  Junicode, and the web subset has none, so a note drew basic Greek from one
  system face and polytonic from another inside one word;
- the **Hebrew**, of the WEB's notes on the divine name and the NKJV's Psalm 119
  stanza letters, in Ezra SIL as the app draws it: subsetted to exactly the
  Hebrew the pages draw (`webHebrewRunes`) and renamed **BibleText Hebrew**,
  because a subset is a Modified Version and "Ezra" and "SIL" are Reserved Font
  Names. Its copyright and licence records are kept and the licence is published
  beside it (`assets/hebrew-OFL.txt`). It joins the Junicode family by a
  `unicode-range`, declared at the regular weight and the bold so that it joins a
  bold heading's composite and is not thickened: the Apple panes' cascade draws
  the one Hebrew cut as it is, at the run's own size (measured, the same ink in
  a bold and a regular run), so the web does too.

The NKJV's pages add one stylesheet more (`nkjv.css`,
`cmd/websitegen/nkjv_assets.go`): the 25 **small capitals in each of the regular,
bold and italic cuts**. A browser matches a run against faces of its own weight
and style and no other, so the divine name in a bold heading or an italic
supplied word cannot borrow the regular cut's capitals; without its own it is
drawn from a system face.

`scripts/check-site-glyphs.py` holds every page of a publish to this, in both
states of the NKJV switch (`site_guard_glyphs`, `scripts/site-nkjv-guards.sh`):
a character a page sets in a web face that no face it declares carries, or a
run set in a cut the browser would have to fake, stops the publish. It reads the
built stylesheets and the faces' own files (each one's character map, and the
family, italic flag and weight class it names itself, so a file declared as a
cut it is not is refused), and refuses a stylesheet or a page it cannot
evaluate rather than guess. Its one exception is the interface's: the chapter
arrows and the chrome's italic.

---

## Four numbers

All four live in `reading_face_scale.go`.

| quantity | value | what it means |
|---|---|---|
| optical scale | `1.15178` | how much the nominal size opens up so the type reads its true size |
| leading | `1.2222` | baseline to baseline, as a multiple of the size the type is SET at |
| body base | `21` | the "Normal" reading size before the reader's own setting |
| measure | `27.5 em` | the reading column's width, in ems of the UNSCALED size |

### The optical scale, and the one thing it must not touch

Two faces set at the same nominal size do not draw the same size. What the eye
reads as "how big is this text" is the x-height, and the share of the em a face
spends on it varies enormously. Junicode spends 0.418; the screen serif the panes
used to resolve spends 0.4814. Swapping one for the other at an unchanged nominal
size shrank Scripture by 13.2% with no size in the code changing — on a phone, the
drawn x-height fell from 30 device pixels to 26.

The scale buys that back. It reaches **glyph sizes** and **every length reckoned in
ems of the set type** — leading, first-line indents, the space between paragraphs.
Those are marks made in the type's own units and they grow with it.

It does **not** reach a **MEASURE**. That exception is the whole design, and the
reason is not obvious:

```
Junicode's mean lowercase advance ÷ the reference face's  =  0.8691
0.8691 × 1.15178                                          =  1.0009
```

The narrower face already fits more characters into a column of a given width —
63 where the reporter measure was cut for 55. Holding that column at its old
physical width while the glyphs inside it grow puts the line back to its old
character count, within a tenth of a percent. **The two errors cancel.** Scale the
measure as well and both survive: the column widens 15%, the line keeps the
characters it should not have, and the reading column overtakes the list column
that `readable_column.go` exists to keep it in sympathy with — on a tablet at the
largest text size it stops fitting the page at all.

So: `readingReferencePx()` is for the measure and nothing else.
`readingGlyphPx()` is for everything else.

### The leading, which used to be an accident

The stylesheet asks for a unitless `line-height`. The HTML importer turns that
into a **minimum line height on each RUN**, and a paragraph takes its leading from
its **first** run — which in this document is always the 0.66em verse numeral. The
drawn pitch was therefore `2.0 × 0.66 × the body`: a number no reader of the
stylesheet could have predicted, and one that would have moved silently if that
numeral were ever resized.

It is set explicitly now, in each pane's paragraph sweep, from **each paragraph's
own largest font** — so the footnote apparatus and the section headings lead in
proportion to their own size rather than the body's.

> **The trap.** The importer hands out paragraph styles **per run**, not per
> paragraph. Taking "the largest font in the range the sweep is handed" therefore
> reads the verse numeral, sets the whole page's leading from a superscript, and
> collides the lines. Widen with `paragraphRangeForRange:` first. On macOS the
> sweep also mutates its string in place, so the font lookup reads an immutable
> copy taken before the sweep begins.

**Judge leading against the face's real ink, not its declared line box.**
Junicode's `hhea` box is 1.27 em; its actual ink over the characters Scripture
uses is 0.999 em. The declared box overstates by 27%, and believing it leads to
the conclusion that the face needs far more room than it does.

| setting | pitch | clearance between one line's deepest descender and the next line's tallest ascender |
|---|---|---|
| the old face at 21 px | 83 device px | 7.2 pt |
| the accident, 24 px | 95 device px | 7.7 pt |
| **chosen, 24 px** | **88 device px** | **5.4 pt** |

---

## Where each number lives, per surface

| surface | glyph size | leading | measure |
|---|---|---|---|
| Apple panes (iOS + macOS) | `reading.go` — the CSS `font-size`, from `readingGlyphPx()` | the native paragraph sweep, from `readingLinePitchEm` | `reporterMeasureEm × readingReferencePx()` across the bridge |
| Fyne canvas pane | `styledPaneTextSize()` — `readingGlyphSize` of `readingBodyBase` × the reader's setting, in Fyne units (a pixel at 100% on Windows and Linux), as the Apple panes use points; it took the toolkit's interface size, 18, until 24 September 2026, which set the page 14% small | `page.PitchEm × p.textSize` from the reading page (1.55 on its phone page and 1.3 on its book page until 24 September 2026) | `readingPageAt(width, p.referenceSize())` — the measure, the side and the page |
| Android overlay | Java: `textSizeDp × density × opticalScale` | Java: `page.PitchEm × textSizePx` | the page's `Measure` in dp, centred by `BtBridge.applyReadingPadding` |
| Verse-of-the-day card | `readingGlyphPx()`, the Apple/Android body size, as a `canvas.Text` `FontSource` | `readingLinePitchEm` × the body (`readingParagraph`), with `votdCardParaGapEm` at a `ParaStart` break | the card's inner width — no reporter measure; it is one passage |
| Cross-references selected passage (all editions) | `readingGlyphSize(crossRefPassageTextSize)` — the list's 17-point preview size opened by the optical scale, as a `canvas.Text` `FontSource` | the face's own line box (`readingParagraph`) | the list's width — no reporter measure; it is the selection |
| generated site | `remSize(webScriptureBaseRem)` | `ReadingPhonePitchEm()` / `ReadingBookPitchEm()` | `.wrap.page{max-width:37.96875rem}` — the measure plus the side minimum each side, in root rem, deliberately not em |
| share card | its own face rotation, auto-fitted | n/a | n/a |

**Verse numbers** are ordinary figures in the bold cut at `0.66` of the body,
their baseline a third of the body above the text's. On the Apple panes that is
the stylesheet (`sup.v`: weight 600, `0.66em`, superscript) and the reading-face
swap (Junicode-Bold); AppKit raises a superscript 8.0pt on a 24pt body in this
face. The canvas pane draws the same thing by hand (`styledNumeralText`,
`styledNumLift`), held to those figures by
`TestVerseNumbersAreDrawnAsTheApplePanesDrawThem`. Until 24 September 2026 it
drew the Unicode superscript figures the run's text carries, which the face
already sets small and raised, at `0.66` on top: a numeral half the size it is
everywhere else. An omitted verse's mark (`[36]`) is the same size, in the
regular cut, on the baseline — it is never a superscript.

The cross-references passage instead uses accent-coloured UI markers at
14 points at Normal: upright bold verse numbers and bold-italic note letters.
Their baseline lift is 0.2 of the optically adjusted passage size
(`crossRefPassageMarkLift`, `crossref_passage.go`). An adjacent number and letter
have a quarter-em gap at the marker size; other marker gaps remain
`readingMarkGap` (`1.5pt`), including after an italic word before a flush letter.
Standalone opening quotation marks after a letter stay with the following word
across line breaks. Unambiguous standalone closing quotation marks retain their
source spacing but stay with the preceding word.
`TestCrossRefExcerptEmphasizesOnlyItsSourceMarkers` checks
these faces, sizes and baselines and the unchanged ordinary-card defaults;
`TestCrossRefExcerptSeparatesAdjacentNumberAndLetter` checks the pair gap and
wrapping. `TestThePassageIsTheSelectedTextWithALetterBeforeEachNotesWord` keeps
the letter anchors, and `TestPassageLetteringTouchesItalicGapAndOpeningQuote`
holds the italic clearance and opening-quote grouping.

Two decisions that look like oversights and are not:

- **Android applies the optical scale in Java, not in the Go push.** Only that
  side knows whether it got the shipped face: the custom family needs API 29, and
  below that the overlay still draws in the platform serif, which needs no
  correction and would simply come out 15% too large. The leading is gated the
  same way, and that fleet keeps the value its own metrics were measured against.
- **The Fyne pane's fallback text widget takes no correction at all.** It draws in
  the chrome face — `bibleTheme.Font` returns the UI family for every
  non-monospace style — so scaling it would make it 15% too large.

**Hebrew takes the scale too, and should.** Ezra SIL is only ever reached for
Hebrew glyphs, through a cascade on Apple, a custom fallback on Android, the face
chosen per run on the Windows and Linux pane (`faceFor`, and `headingFaceFor` for
a heading line, which that pane draws as text objects of its own) and a
unicode-range on the web, so a uniform scale leaves Hebrew's size relative to the
Latin around it exactly where it was. Do not "correct" it by comparing Ezra's
Latin `x` against the reference — that glyph never draws. In a bold heading the
one Hebrew cut is drawn as it is, not thickened, on the Apple panes, the Windows
and Linux pane and the web alike; Android's fallback has not been measured on
that point.

---

## The reading page

The page — which page a surface draws, how wide its column is, and how large
everything inside it is set — is specified once, in `reading_page.go`, and every
surface derives what it needs from it. Decided 24 September 2026: the reading page
looks the same on every surface, in each platform's own logical unit (Apple
points; Fyne units, a pixel at 100% on Windows and Linux; Android dp; CSS pixels
at a 16px root), and the operating system scales that unit for its screen.

### Two pages, one rule

| | book page | phone page |
|---|---|---|
| column | the measure, `reporterMeasureEm × R`, centred | the pane less `readingPageSideMin` each side |
| side, pane edge to ink | `⌊(pane − measure)/2⌋`, never below 15 | 15 |
| line pitch | `readingBookPitchEm` × the body | `readingPhonePitchEm` × the body |
| between paragraphs | nothing | `readingParaGapEm` × the body |
| first-line indent | `reporterIndentEm` × the body, prose only | none |

**The book page is used when the pane is at least the measure plus 15 on each
side** (`readingBookPageFits`): 607.5 at Normal, 694.125 at Large, 780.75 at Extra
large. By width, never by device or orientation — a narrow Mac or iPad window
reads like a phone, a wide Android tablet like a book. The pane is the width the
text itself can occupy, with rails, sidebars and scrollers already taken away.
The one exception is a push made with no width known at all — a native pane
that has not reported one, in a window that has no size yet. The Mac takes the
book page. iOS and Android are rarely in this case: before the canvas has a
size iOS reads its window scene's width less the side safe-area insets
(`launchPaneWidth`) once the scene has been read, and Android its activity's
configured width over the bridge (`readingColdWidth`). Without that width an
iPhone takes the phone page and an iPad the book page, the device's resting
page (`readingUnsizedPage`), and Android the phone page. The pane's first
report corrects any of them.

**R** is the reading size before the optical scale, `readingBodyBase × the
reader's setting` (21, 24.15, 27.3); the body is set at `R × readingOpticalScale()`.
The measure is figured from R and never from the set size, for the reason the
optical-scale section gives. Both pages' pitch is `readingLinePitchEm`, the value
every surface but the canvas pane already used; they have two names so that a
later decision about either page is one constant.

### Sizes inside the page, in ems of the body

| element | size | notes |
|---|---|---|
| Scripture, headings, the Psalm title | 1.0 | headings bold, the title italic |
| verse number | `readingNumeralEm` 0.66 | the bold cut; baseline `readingNumeralLiftEm` (a third of the body) above the text's |
| omitted-verse mark `[n]` | `readingGapMarkEm` 0.66 | regular, muted, on the baseline |
| footnote entries | `readingFootnoteEm` 0.85 | muted; `readingFootnoteRuleGapEm` under the rule, `readingFootnoteEntryGapEm` between entries |
| note card body / byline and pills | `noteBodySize` 15 / `noteWhoSize` 11 units | furniture, not Scripture: it does not follow the reader's text size |

### Justified prose

Prose is justified: each line a prose paragraph breaks for width is spread to
the measure, and a paragraph's last line and the line before an authored poem
break stay ragged. Past that, each surface does it through its own text system,
and they differ:

- **The web** decides by a paragraph's first verse: one that opens on a poem
  line is ragged throughout (`p.pm`), one that opens in prose is justified
  throughout, the rows of a wrapped poem line included (a defect,
  docs/SCRIPTURE_WORKLIST.md). It hyphenates, the Psalm title apart, which it
  sets ragged and whole (below).
- **Android** from API 35 justifies by the line: every line that is not the
  text's last and does not end at a hard break, whatever its paragraph — the
  rows of a wrapped poem line too. It hyphenates, the Psalm title apart
  (`keepTitleUnhyphenated`, below). Below API 35 it is ragged
  (docs/ANDROID.md). A heading and the Psalm title are set ragged, as every
  surface sets them: no span can exempt a line from the text view's
  justification, but a line with no U+0020 in it is not spread, so the bridge
  sets their word gaps as four-per-em spaces in the view and turns them back
  into spaces, the bold and italic kept, in the text a selection hands on and
  in Copy (`keepHeadingsRagged`, `isRaggedParagraph`, `readerText`,
  `copyAsRead`, `android/BtBridge.java`). The gap is 250 units to the space's
  243 in the bold cut a heading is set in; the italic cut the title is set in
  has a 278-unit space, so the title's gaps are 28 units narrower than on the
  other surfaces (docs/BACKLOG.md).
- **The Apple panes** leave any paragraph holding a poem line ragged (below),
  and their stylesheet asks for hyphenation, the Psalm title apart (below).
- **The Windows and Linux pane** (`readingJustifyProse`) justifies a paragraph
  that opens in prose, except the rows of its poetic verses — poetry is never
  justified there — and leaves a paragraph that opens on a poem line ragged
  throughout, as the web does. It does not hyphenate, so its narrow lines stand
  looser than the web's, and its footnote section stays ragged (both in
  docs/BACKLOG.md).

That pane lays its lines out itself, so it reads the rule from the constant:
`spreadLine` shares a line's slack evenly among its word gaps without moving the
first word, so an indent stays an indent; a justified line's words are drawn one
object each, since a merged string could only draw one space between them; and
a pointer between two spread words goes to the nearer one. Setting the constant
to `false` gives back the ragged page exactly. The code that goes with it
carries the name or stops compiling once the pieces that do are gone, and each
doc passage saying the pane justifies names it, so a search for the name finds
everything to edit. A dev build compares the two on one pane: the Links tab's
"Justify the Windows and Linux pane", or `BIBLETEXT_DEV_JUSTIFY=on|off` at
launch.

The Psalm title is not prose, and it is set ragged, as print sets it: on the
web (`.text p.pst`), on the Apple panes (`p.pst`), on the Windows and Linux
pane, which wraps it greedily (`reading_styled_super.go`), and on Android,
whose justification is scoped to the line and not the paragraph, so from API 35
the bridge sets the title's word gaps as four-per-em spaces, which the layout
does not spread (`isRaggedParagraph`, above). It is whole, never hyphenated, on
the web, which turns hyphenation off for it, on the Windows and Linux pane,
which hyphenates nothing, and on the Apple panes since 1.2.20: their `p.pst`
turns off, under both names, the `hyphens: auto` of their `p` rule, which the
title used to keep, and the importer reads that into the title's hyphenation
factor. AppKit's importer and UIKit's (on the iPhone simulator) both give the
title a factor of 0 where it had 1, and Psalm 18's title, laid out at 200 and
320 points, no longer breaks "Mu-sician", "de-livered" or "Yah-weh"
(`TestAppleTitleIsNotHyphenated` holds the rule). Android sets hyphenation on
the whole text view, and from API 35 turns it off for the title alone with the
no-hyphenation span that release brought (`keepTitleUnhyphenated`,
`android/BtBridge.java`, since 6 October 2026), so there the title is whole;
earlier releases have no such span, and from API 23 to 34 can still break a
word in a title that wraps, a divergence docs/PLATFORM_MATRIX.md records. These
are known differences (docs/BACKLOG.md). The site's generator justified and
hyphenated the title as well until 25 September 2026, and the published site
does until it is next published: the title is a `<p>` inside `.text`, and its rule said nothing of
alignment or hyphenation, so a title that wraps, such as Psalm 18's, took the
prose paragraph's.

### Where each surface stands

This list is kept current as each surface is brought to the spec.

- **Windows and Linux canvas pane** — on the spec since 24 September 2026: the
  reading size (was the interface's 18), the Apple panes' verse numbers, its page
  and side from `readingPageAt` (its own gate sat 24 units lower, with a 12-unit
  inset and a second 7-unit pad beside it), the spec's pitch on both pages and in
  the footnotes (was 1.55, 1.3 and 1.4), and no 760-unit cap on the column (it
  kept the Extra large book page from ever fitting). Its footnote section is set
  as the Apple panes set theirs: muted throughout, keys in the bold cut, a third
  of the body under the rule and a fifth between entries (the key was in the
  verse number's colour and regular, the air a share of the section's line).
  Justified since 24 September 2026 (`readingJustifyProse`, above), the washes
  and selection following the spread words; its footnote section stays ragged.
- **The note card's text** — `noteBodySize` 15 and `noteWhoSize` 11 on every
  native surface since 24 September 2026 (the Mac set 13 and 10, the canvas pane
  the toolkit's 18), held by `TestNoteTextIsTheSpecsOnEverySurface`.
- **The Apple stylesheet** (iOS and macOS alike) — writes the spec's numbers
  since 24 September 2026: the body unrounded (24.19, was 24; the importer keeps
  the fraction), the pitch, the numeral, gap-mark and footnote sizes, and the
  footnote air in ems (was 8px and 5px, which did not follow the text size).
- **macOS and iOS** — choose their page by width since 24 September 2026: the
  pane reports its width (the scroll view's content on macOS, the frame on iOS),
  `reporterLayoutActive` asks `currentReadingPage`, and a width that settles on
  the other page re-renders the chapter in place (`reading_page_width.go`). The
  Mac always drew the book page, however narrow its window; iOS chose by device.
  Both place the ink at the spec's side minimum (the inset is the ink side less
  the container's line-fragment padding), so the book page's ink line is the
  measure itself — it was 10pt short.
- **Android** — chooses its page by width since 24 September 2026: the bridge
  reports the overlay's content width in dp (`btaReadingWidthChanged`), the
  side padding is the spec's 15 (was 10), and the pitch and measure are the
  page's. It had the book page only on a phone in landscape, behind a
  typography switch of its own, and never on a tablet; the switch is retired.
  A rotation pushes the right page first time: until the rotated pane reports,
  its last width moved by the window's change stands in
  (`readingPaneWidthNow`), which the emulator showed landing within 60dp of
  the real width both ways, one import per rotation. Android centres the
  book page on the window only while the pane stands evenly in it, less the
  system insets, to within 2 px (`BtReadingColumn.sides`), so a landscape
  phone's column clears the camera cutout evenly; otherwise it centres it on
  the pane, as the iPad does, so beside a tablet's side rail the column
  stands on the pane's centre, where 1.2.22 set it about half the rail's
  width to the left. A tablet held upright keeps the reading body's right
  theme pad in the pane's right margin, so its column too is centred on the
  pane, as the iPad's is (docs/ROADMAP.md, 1.2.23, row 2). The sizes inside
  the page are the spec's since the same day: the dialect carries them in
  tags of its own
  (`<btnum>`, `<btgap>`, `<btfn>`) that the bridge's `READING_SIZES` tag
  handler turns into spans — the numeral 0.66 raised a third of the body (the
  emulator measured 21px on a 63.5px body), the gap mark 0.66 on the baseline,
  the footnotes 0.85 with the section's own air — where all three had been the
  importer's `<small>`, 0.8, and the numeral raised by half the ascent. Two
  fixes rode with it, both measured on the emulator: each footnote's closing
  newline now takes the footnote size (at body size it made an entry's last
  line a body line tall; entries now stand 78px apart against the Apple
  panes' 78.6), and **the book page's heading air is live** — the bridge
  inferred the page from blank lines, and the compact import has one (the
  empty paragraph after the newline every chapter ends with; the blank line
  meant as a psalm title's own gap was swallowed by the import until 6
  October 2026, below), which turned the compact page's heading and footnote
  air off entirely; the page now comes from the import. The lead and tail now
  match the phone page to the pixel. A note pill under a heading sat 7px
  higher inside that air on the book page, because its stack-centring
  refinement needed the blank line only the phone page has, and on the book
  page a psalm title sat on verse 1 with no gap: the dialect wrote one `<br>`
  for the gap, and the COMPACT import counts its newline as the block's own
  end. Both fixed 6 October 2026: the bridge reads the heading's tail off the
  span that reserves it (`airInAscentAt`), and the title writes two line
  breaks, so the book page's title stands over the same blank line as the
  phone page's (docs/BACKLOG.md, "Android's compact page").
- **Web** — on the spec since 24 September 2026, generated but not yet
  published (`scripts/publish-site.sh` is the owner's). A chapter's column is
  the reading page (`.wrap.page`): the measure and 15px a side, 37.96875rem at
  most, and the book page is on through a container query on that column
  whenever it is the measure wide — so the page switches at 607.5px exactly,
  where the apps do, instead of at a 46rem viewport, and a classic scrollbar
  cannot switch it on a column narrower than the measure (a browser without
  container queries keeps the phone page). Every prose paragraph is indented
  on the book page, the first included, as every app pane indents it (the web
  alone skipped the first and the one after a poem, and gave a poem-opening
  paragraph .55rem of its own). One difference stays in the rule itself: a
  paragraph that opens in prose and turns to poetry is indented on the web,
  Android and the Windows and Linux pane, and justified where those surfaces
  justify — whole on the web and Android from API 35, its prose only on the
  Windows and Linux pane (`readingJustifyProse`) — and unindented and ragged on
  the Apple panes, which must
  leave any paragraph holding a poem line unjustified (TextKit stretches a
  justified paragraph's poem lines) and key their indent on justification. The verse number is raised a third of the body
  (.5051em of the numeral; was .45em), the omitted verses' holes are marked
  (the web drew none), the footnotes are the scripture face at .85 of the body
  with the page's pitch and a fifth of the body between entries (were the
  interface face at .86 of 16px, line-height 1.6), and the note card's text is
  15 and 11 (was .95rem and .78rem). The indexes and notice pages keep the
  plain 40rem column; so does the chapter's footer. Checked in a browser at
  1200, 608, 607 and 375px: 577.5px of text on the book page, the phone page
  one pixel under the switch, 15px and 345px at 375.

A dev build can force either page on any width: `BIBLETEXT_DEV_READING_PAGE=
book|phone` at launch, or the Links tab's "Reading page" choice while the app
runs (`dev_reading_page_on.go`). "By width" hands the choice back to the rule.

A dev build can also move the reading size continuously, to watch the page
follow it: the Links tab's "Text-size slider on the Read tab" puts a slider
above the reading pane, from ×0.8 to ×1.6 of the reading size, and the pane is
re-rendered in place as the thumb rests — on the Mac's native pane as on the
canvas pane. Under it a line gives the spec's numbers at that size: the
reference and set sizes, the measure, the width the book page needs, and the
page the pane is on. "Setting" hands the size back to the reader's own choice.
`BIBLETEXT_DEV_TEXT_SCALE=on|1.45` seeds it at launch (`dev_text_scale_on.go`).

## Vertical spacing of the reading pane

Everything that stacks vertically inside the reading pane, on every surface
that draws it: paragraphs, the publisher's section headings, a psalm's title,
poem lines, a note's band, the footnote section. The horizontal measure and
the type size are above; this is the air between the lines.

The lesson that produced this section, 11 Sep 2026: one rule for headings,
five surfaces, and four of them broke it — each for a different mechanical
reason, and nothing anyone could read showed the five side by side.

### The rule, once

All figures are in **ems of the size the type is set at** (`readingGlyphPx`
on the panes, the corrected scripture rem on the web) unless marked fixed.

| quantity | value | where it applies |
|---|---|---|
| leading | 1.2222 lines | every surface — see above |
| paragraph gap, gapped page | **1em** (`readingParaGapEm`) | phone pages: the blank space between paragraphs |
| paragraph gap, reporter page | 0, with a **1.5em** first-line indent (`reporterIndentEm`) | wide pages: the octavo grammar, no blank line |
| heading lead | **1.1em** above, **0.35em** below (`readingHeadLeadEm`, `readingHeadTailEm`); the heading at the body size, bold | every surface, one rule |
| heading at the top of a chapter | no lead | nothing stands above it to lead from |
| psalm title → verse 1 | **0.55em** (`readingTitleGapEm`) | the italic superscription's gap to the text |
| poem lines | a line break, no extra air | an authored line inside a paragraph |
| paragraph opening on a poem line | keeps the gap, takes no indent | the reporter page's one exception |
| note band | **10pt** above the card, the shape (a 9pt tail) and **10pt** below it — `noteMetrics()` in notes_bubble.go, in points because the card is chrome, not text; held by `notes_spacing_spec_test.go` on iOS, macOS, Android and the Fyne pane and by `cmd/websitegen/note_chrome_shared_test.go` on the web | reserved above the noted paragraph, ON TOP of whatever air already stands there (the paragraph gap, a heading's tail), never inside it; macOS's larger reservation is gone since 12 Sep 2026 |
| footnote section | its own gap and rule | after the last verse; each surface's own |

### One source, `reading_spacing.go`

The five numbers live once, in `reading_spacing.go`, and every surface derives
from them: the Apple stylesheet is formatted from them, the Fyne pane reads
them, the website substitutes them (`__PARA_GAP__`, `__HEAD_LEAD__`,
`__HEAD_TAIL__`, `__TITLE_GAP__`, `__INDENT__`), and the Android bridge's five
constants are held equal to them by `android_spacing_contract_test.go`,
since Java cannot import Go. Change a number there and every surface moves
together; change one surface's copy and its test fails. The note band's air
is the one vertical quantity that lives elsewhere — `noteMetrics()` in
notes_bubble.go, in points, with its own adjusting recipe — bound to the
natives by `notes_spacing_spec_test.go` and to the web by
`cmd/websitegen/note_chrome_shared_test.go`; the web card is an inline-level
box so its margins stack on the paragraph gap or the heading's tail instead
of collapsing into them.

Before 11 Sep 2026 they were five copies and had drifted: the Apple panes gave
a paragraph a fixed 24px that did not scale with the reader's size, the web a
full 1.22em line, the Fyne pane 0.65 of a 1.55 line, Android a blank line of
its pitch; a psalm's title stood 14px, 0.45 of a line, or a whole paragraph
gap above its psalm depending on the platform. The two decisions that settled
it: the gapped paragraph gap is **1em** (three surfaces already were, to
within rounding), and the title's gap is **0.55em** (what 0.45 of the leading
came to on the two surfaces that reckoned it that way).

### Where each quantity lives, and the trap on that surface

| surface | paragraph gap | heading | title gap | the trap |
|---|---|---|---|---|
| **Apple panes** | `reading.go`: `p { margin: 0 0 <readingParaGapEm> }` (gapped) / `margin: 0` + `bibleTextSetReporterIndent(reporterIndentEm × readingGlyphPx())` | `p.sec` (0.35em below) and **`p.pre-sec { margin-bottom: 1.1em }` on the paragraph or title BEFORE the heading**, set by the block loop | `p.pst { margin: 0 0 <readingTitleGapEm> }` | **The native sweeps zero `paragraphSpacingBefore` on every paragraph** (to remove the phantom the importer injects on the first), so a `margin-top` never reaches the page. Space above anything must be the bottom margin of what precedes it. |
| **Fyne pane** | `reading_styled_pane.go`: `paraGap = readingParaGapEm × textSize`, 0 on the reporter page; `indent = reporterIndentEm × textSize` | `reading_styled_layout.go` `appendHeadingLines`: `readingHeadLeadEm`/`readingHeadTailEm` × `styledLayoutParams.TextSize`; the paragraph after a heading skips its own gap | `reading_styled_super.go`: `readingTitleGapEm × size` | **The reporter page's paragraph gap is zero**, so anything figured "from the paragraph gap" vanishes on a wide window. Figure air from the text size. |
| **Android** | `BtBridge.java` `applyParagraphAir`: the importer's blank separator line takes an exact height (`PARA_GAP_EM`); the compact page has no blank line, `INDENT_MARKER` → `LeadingMarginSpan` `INDENT_EM` × text | same sweep: `HEAD_LEAD_EM` / `HEAD_TAIL_EM` on the separator either side; on the compact page an `AirSpan` in the heading line's ascent and the next line's | the blank line after the title takes `TITLE_GAP_EM`, on both pages: the book page's title writes two `<br>`, since the COMPACT import counts one as the block's own end (from API 24; below it the import is LEGACY and the bridge collapses the book page's blank lines, the title's too, so the title sits on verse 1 there) | **`Html.fromHtml` separates paragraphs with a blank LINE** whose height is the pane's pitch plus `setLineHeight`'s extra — not a margin. A `LineHeightSpan` runs for every line of its paragraph over one reused `FontMetricsInt`: inflate only the line named, and put the metrics back on the next call (see `NoteBandSpan`). The wash paints full line boxes, so reserved air must be subtracted from wash rects. |
| **web** | `cmd/websitegen/assets.go`: `--pgap` = `__PARA_GAP__` × body; `0rem` + `text-indent:__INDENT__` from 46rem up | `.text .sec`: `font-size:1em`, `margin:__HEAD_LEAD__ 0 __HEAD_TAIL__` | `p.pst{margin:0 0 __TITLE_GAP__}` | **The heading is an `<h2>`** for the outline, whose browser default is `font-size:1.5em`: leaving the size out is not inheriting. Margins figured from `--pgap` are zero on the reporter page. |

### To change one thing, touch these

- **Any of the five numbers**: `reading_spacing.go`, and the matching Java constant in
  `android/BtBridge.java` (the contract test names it). Nothing else.
- **The note band**: the spec table in `notes_bubble.go` and its "ADJUSTING IT"
  recipe; the spec test names each native's copy, and the web test the
  stylesheet's placeholders.
- **A surface's mechanism** (not the number): Apple `reading.go` (`p`, `p.sec`, `p.pre-sec`,
  `p.pst`); Fyne `reading_styled_pane.go` (`paraGap`, `indent`), `reading_styled_layout.go`
  (`appendHeadingLines`), `reading_styled_super.go`; Android `BtBridge.java`
  (`applyParagraphAir`, the `INDENT_MARKER` margin); web `cmd/websitegen/assets.go`.
  Tests: `reading_spacing_test.go`, `heading_lead_test.go`, `android_spacing_contract_test.go`,
  `cmd/websitegen/spacing_test.go`, `cmd/websitegen/reading_size_test.go`.
  The tint golden regenerates.

### Looking at it

A spacing change is looked at on every surface before it ships, on a chapter
with headings (the BSB has 3,091; the two World English editions have only
Psalm 119's acrostic letters, so "no headings" there is the data). The
picture to take is the `headnote` fixture (docs/VISUAL_TESTS.md): a note on
BSB John 11:17, the paragraph a section heading opens, so the paragraph
before, the heading's lead and tail, the note band and the paragraph gap are
all in one frame. The arrival pins the band to the top; scroll up a few
lines.

- desktop, native and both mimics: `go build -tags bibletextdev ./cmd/bibletext`,
  run with `BIBLETEXT_DEV_NOTES=headnote` and `BIBLETEXT_MIMIC=linux` or
  `windows`; bring the window to the front before `screencapture`, and scroll
  with real wheel events (the Fyne pane takes them only after a mouse move
  over it);
- iOS: `scripts/run-ios-sim.sh --dev`, then `SIMCTL_CHILD_BIBLETEXT_DEV_NOTES=headnote
  xcrun simctl launch <udid> uk.co.bibletext` and `xcrun simctl io booted screenshot`;
- Android: `BT_ANDROID_TAGS=bibletextdev scripts/build-android.sh`, `adb install -r`,
  open the fixture's link with `am start -a android.intent.action.VIEW -d <link>`,
  `adb exec-out screencap -p`; any AVD in landscape, or the Links tab's
  "Reading page: Book", for the compact page (the book page imports compact);
- web: `go run ./cmd/websitegen -out build/site -offline`, serve `build/site`
  locally, open the same link there, and read the computed styles in the
  browser rather than eyeballing.

## Changing any of this safely

The tests that will catch a mistake, and what each one is for:

| test | catches |
|---|---|
| `TestOpticalScaleMatchesTheShippedFace` | a rebuilt subset whose proportions moved. Reads the **outline**, not the OS/2 field — they disagree by 0.003 em in this family, always in the same direction. |
| `TestHoldingTheMeasureRestoresTheOldLineLength` | the advance ratio and the scale ceasing to be reciprocal, which is what makes leaving the measure alone correct |
| `TestTheCanvasPaneKeepsTheMeasureOffTheOpticalScale` | the desktop pane's two sizes collapsing into one |
| `TestScriptureIsSetAtTheOpticallyCorrectedSize` | the site drifting from the app on size or leading |
| `testdata/chapter_tint_golden.txt` | any change to the emitted stylesheet, on every surface and tint at once |

Then look at it. Three separate automated measurements of line pitch — an
autocorrelation, a peak detector, a band merge — each reported a plausible number
for a page whose lines were visibly overlapping. The only measurement that proved
stable was first-line-top to last-line-top divided by a line count taken from the
image. **A screenshot read by eye caught what none of them did.**

`BIBLETEXT_MIMIC=windows go run -tags bibletextdev ./cmd/bibletext` previews the
canvas pane on a Mac (see `docs/PLATFORM_MIMIC.md`); `scripts/run-ios-sim.sh` and
an Android install cover the rest.
