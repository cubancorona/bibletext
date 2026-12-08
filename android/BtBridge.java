package org.bibletext;

import android.app.Activity;
import android.app.Application;
import android.app.Dialog;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.Rect;
import android.os.Handler;
import android.os.Looper;
import android.text.Html;
import android.text.Layout;
import android.text.Selection;
import android.text.Spannable;
import android.text.Spanned;
import android.text.style.BackgroundColorSpan;
import android.text.style.SuperscriptSpan;
import android.provider.MediaStore;
import android.view.ActionMode;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.Menu;
import android.view.MenuItem;
import android.view.SubMenu;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import android.os.Build;
import android.content.pm.PackageManager;
import java.util.Arrays;

/**
 * BtBridge is BibleText's native Android reading overlay — the twin of the iOS
 * UITextView in reading_ios.go. It owns a selectable TextView (inside a
 * ScrollView) floated ABOVE the Fyne GL surface, so the reader gets real
 * Android text selection: long-press handles, the floating toolbar, and our
 * study actions injected into it.
 *
 * The overlay is its OWN WINDOW (a Dialog), NOT a child view: NativeActivity
 * calls Window.takeSurface(), after which the activity's view hierarchy still
 * does layout and input but NEVER DRAWS — a plain addContentView child would be
 * laid out, hit-testable, and invisible. A separate window brings its own
 * surface, composited above the GL.
 *
 * It must be a DIALOG (not a bare WindowManager.addView) for TWO reasons:
 *  1. A Dialog window is TYPE_APPLICATION (2), outside the sub-window range
 *     (1000–1999) where the Editor force-disables selection handles
 *     (`windowSupportsHandles`).
 *  2. A Dialog has a real DecorView. Text selection's floating toolbar is
 *     created by DecorView.startActionModeForChild; a bare WindowManager root
 *     bubbles that call up to ViewRootImpl, which returns null — so the word
 *     selects but no toolbar ever appears.
 * The Dialog is non-dimming, non-modal (FLAG_NOT_TOUCH_MODAL — touches on the
 * Fyne header/tabs fall through), animation-free, and positioned to the Fyne
 * reading rect. BACK is forwarded to the activity so navigation still works.
 *
 * Ships as classes2.dex (ART auto-loads classesN.dex on API 21+), compiled by
 * scripts/build-android.sh. The Go side (reading_android.go) calls the static
 * methods below from a JNI-attached background thread (fyne driver.RunNative);
 * every UI mutation hops to the main thread through the UI handler. Callbacks
 * into Go are the two `native` methods, resolved by name against the app .so
 * (System.loadLibrary was already called by GoNativeActivity), implemented in
 * reading_android_export.go.
 */
public final class BtBridge {
    private static final Handler UI = new Handler(Looper.getMainLooper());

    private static Activity activity;
    private static Application.ActivityLifecycleCallbacks lifecycleCallbacks;
    private static Dialog dialog;
    private static FrameLayout root;   // hosts the ScrollView + the floating pill
    private static ScrollView scroll;
    private static FrameLayout content; // the scroll's one child: the TextView + the note sticker
    private static TextView text;

    // --- Shared-note sticker (full-screen reading) -------------------------
    // The Android twin of the iOS in-text note bubble (reading_ios.go
    // bibleTextSetNote): the Go side pushes the WHOLE presentation on every
    // chapter render — the sender's words, the WHO line (byline + honest
    // counts, the app's own chrome), pill vs bubble, whether the count region
    // is a next-tap control, the anchor verse, and the five palette colors —
    // and this side compares the tuple and re-derives the views only when it
    // changed (the iOS `changed` gate), so a presentation flip renders even
    // when the chapter Spanned was not re-pushed. The sticker lives INSIDE
    // the scroll content (a sibling of the TextView in `content`), so it
    // scrolls with the verse it is anchored to — no per-scroll tracking.
    //
    // Geometry, honestly: iOS reserves the band with paragraphSpacingBefore
    // on the anchor paragraph; a TextView has no per-paragraph spacing, so
    // the band here is a one-character LineHeightSpan (NoteBandSpan) on the
    // anchor verse's first character that raises that line's top by the
    // measured sticker height + gap, and the sticker view is positioned into
    // the reserved gap from the Layout's line geometry. Verse 0 (an
    // unplaced-only chapter) reserves nothing and parks the pill at the top
    // of the text — the only honest place for notes with no verses here.
    private static View noteView;                        // the expanded bubble
    private static TextView notePillView;                // the collapsed pill
    private static String noteText = null;   // sender's words; null = none
    private static String noteWho = null;    // the app's chrome line; null = none
    // noteTail is the PUSHED decision "does this card point at a passage". It is
    // not "is it collapsed": a note parked at chapter scope points at nothing,
    // and a tail there claims verse 1.
    // The verb sets, in noteChrome.verbs()'s own order (notes_chrome.go). WHICH
    // CONTROLS the card carries is decided in Go and pushed; this pane used to
    // decide it again from noteOwn, which is the same decision made twice.
    static final int VERBS_NONE = 0, VERBS_RECEIVED = 1, VERBS_OWN = 2;
    private static int noteVerbs = VERBS_RECEIVED;
    // noteCounts is the SUBSTRING of noteWho that is a control — the counts
    // phrase and its chevron, exactly as they appear in the line. This pane had
    // no split at all: the whole who line was painted accent when it was
    // nextable, so the sender's byline was coloured as though it too were
    // pressable. Composed in Go now (noteCountsSpan) and found here by
    // lastIndexOf, which still works after fitWho has ellipsised the sender.
    private static String noteCounts;
    // The arrival classes, in noteArrival's own order (notes_arrival.go), and
    // the class this render was pushed. WHERE the view goes is decided in Go;
    // this pane used to decide it with `noteAnchorVerse == pendingVerse` — same
    // VERSE — under a comment that said "when the band belongs to this verse's
    // paragraph". Bible paragraphs run to many verses, so a link to any other
    // verse of the note's own paragraph scrolled to the verse's line while the
    // band pushed the card above the fold: exactly the failure the comment
    // claimed to prevent.
    static final int ARRIVE_NOTHING = 0, ARRIVE_VERSE = 1, ARRIVE_BAND = 2;
    private static int noteArrival = ARRIVE_NOTHING;
    private static boolean noteTail = true;
    private static boolean notePill = false;
    private static boolean noteNextable = false;
    private static int noteAnchorVerse = 0;
    // Palette, pushed with every tuple (never hardcoded past these first-paint
    // fallbacks, which match the app's light parchment).
    private static int noteBg = 0xFFF7F3EA, noteFg = 0xFF262119, noteMuted = 0xFF6B6455,
                       noteAccent = 0xFF2E4C87, noteBorder = 0xFFBDB49E;
    // NOTE_DEBUG gates the sticker's own trace (what Go pushed, whether the
    // pane was laid out, what got built). Off in normal builds; flip it when
    // the sticker misbehaves — it is what found the arrival delivering the
    // WRONG note's tuple.
    static final boolean NOTE_DEBUG = false;
    // SCROLL_DEBUG is the Android twin of iOS's BT_SCROLL_DEBUG (reading_ios.go):
    // it traces WHERE the pane decided to land and why — the arrival verse, the
    // restore fraction, or the top. Off in normal builds. The cold-start arrival
    // is invisible without it: the sticker can be placed perfectly while the
    // scroll silently falls through to the top, and no screenshot can tell you
    // which of the three branches ran.
    static final boolean SCROLL_DEBUG = false;
    // noteOwn: the live note is one the READER WROTE, shown because they asked
    // NOTHING BRANCHES ON IT ANY MORE — noteVerbs carries that decision. It
    // stays on the wire, and in the changed-test, only so this bridge grows by
    // one appended parameter at a time (reading_ios.go says why).
    //
    // for it. It picks the closing control's mark and joins setNote's compare.
    private static boolean noteOwn;
    private static boolean noteRetryPending;
    private static NoteBandSpan noteBandSpan; // the STICKER's band, so placement can read it
    // EVERY applied band span, the sticker's included. The take-back sweeps BY
    // CLASS over the whole Spannable rather than through this list, because a
    // span whose handle is overwritten is orphaned on the live text with no
    // reference left to take it back by — a permanent phantom gap no host test
    // can see (this file does not compile on the dev host). The list exists for
    // PLACEMENT lookups: which paragraph carries which reservation.
    private static final java.util.ArrayList<NoteBandSpan> noteBandSpans =
            new java.util.ArrayList<NoteBandSpan>();

    // THE PUSHED BAND SPECS — the Apple twins' shape: which groups need a
    // reservation, where each hangs, and the pill's whole label, composed in
    // Go. Empty until the per-paragraph gate flips.
    private static int[] noteSpecKeys = new int[0];
    private static int[] noteSpecVerses = new int[0];
    private static String[] noteSpecLabels = new String[0];
    // The verse that opens each of the page's paragraphs (its <p> blocks of
    // verses), pushed with the specs from the same chapter the page was built
    // from (androidParagraphOpeners). The paragraph a band hangs above is
    // read from these (paragraphStartOf), because the text alone cannot say
    // where one begins: a poem line's <br> and a paragraph's end are both a
    // '\n' once imported.
    private static int[] noteParaOpeners = new int[0];
    private static final java.util.ArrayList<TextView> notePillChips =
            new java.util.ArrayList<TextView>();

    /**
     * NoteBandSpan reserves the sticker's band: applied to ONE character (the
     * anchor verse's first), it raises that single line's top/ascent by the
     * band height, opening a gap above the verse for the sticker to sit in.
     * UpdateLayout is what makes DynamicLayout reflow when the span is added
     * or removed on the live Spannable.
     */
    // The band above the note's anchor verse — and two Android layout traps
    // that only the emulator could show (both measured, 19 Aug):
    //
    // 1. LineHeightSpan is a PARAGRAPH span: chooseHeight runs for EVERY line
    //    of the paragraph, not just the line the span covers. Adjusting
    //    unconditionally raised every following line by the sticker's whole
    //    height and tore the passage apart.
    // 2. Android reuses ONE FontMetricsInt across the paragraph's lines, so
    //    simply RETURNING for the other lines is not neutral: our subtraction
    //    is still sitting in the object, and the next line inherits it (traced:
    //    the anchor line and the one after it both came out with ascent -318,
    //    a 345px box where 85 was natural). A span that reserves space for one
    //    line must therefore put the metrics BACK on the next call.
    private static final class NoteBandSpan
            implements android.text.style.LineHeightSpan, android.text.style.UpdateLayout {
        final int band;
        final int at;
        // below: reserve the band under the line at `at` (the line BEFORE the
        // anchor verse) rather than above it. This is what keeps the verse's
        // WASH off the band: Android paints a character's background across
        // the whole line box, so inflating the ANCHOR line's ascent stretched
        // the highlight up into the reserved space and slid it under the
        // sticker. Reserving in the
        // previous line's descent puts the gap outside every washed character.
        final boolean below;
        // Which reservations this span carries: a span is ONE PER PARAGRAPH
        // with the heights SUMMED, because chooseHeight runs per paragraph over
        // one shared FontMetricsInt and two live spans there walk straight into
        // the traps documented above. pillPart is how much of `band` belongs to
        // pill reservations stacked ABOVE the sticker's own share (the styled
        // pane's ordering when a paragraph carries both).
        final int paraStart;
        final int pillPart;
        // The end offset of the line we adjusted, this layout pass. The next
        // call in the pass is the line that starts exactly there — the one
        // carrying our leftover metrics.
        private int inflatedTo = -1;
        NoteBandSpan(int band, int at, boolean below, int paraStart, int pillPart) {
            this.band = band; this.at = at; this.below = below;
            this.paraStart = paraStart; this.pillPart = pillPart;
        }
        @Override public void chooseHeight(CharSequence t, int start, int end,
                int spanstartv, int lineHeight, android.graphics.Paint.FontMetricsInt fm) {
            if (start <= at && at < end) {
                if (below) {
                    fm.descent += band;
                    fm.bottom += band;
                } else {
                    fm.ascent -= band;
                    fm.top -= band;
                }
                inflatedTo = end;
                return;
            }
            if (start == inflatedTo) {
                if (below) {
                    fm.descent -= band;
                    fm.bottom -= band;
                } else {
                    fm.ascent += band;
                    fm.top += band;
                }
                inflatedTo = -1;
            }
        }
    }

    // --- Paragraph air --------------------------------------------------------
    //
    // THE AIR BETWEEN PARAGRAPHS, IN EMS OF THE BODY — the numbers every other
    // pane keeps (reading.go: p and p.sec): 1em between paragraphs, 1.1em
    // before a publisher's heading, .35em after one. On the phone page the
    // importer separates paragraphs with a BLANK line, and a blank line is a
    // whole line of the pane's own pitch plus the extra setLineHeight adds —
    // nearly twice the iOS gap, which read as far too much air. Each blank
    // line now takes an exact height. The compact page has no blank line, so a
    // heading there reserves its lead in its own first line's ascent and its
    // tail in the following line's ascent, the way a note band reserves its
    // space (NoteBandSpan), and the wash rectangles subtract it the same way.
    // These five equal the Go constants in reading_spacing.go; a host test
    // (android_spacing_contract_test.go) holds them to it, since this file
    // cannot import Go. INDENT_EM is the reporter page's first-line indent.
    private static final float PARA_GAP_EM = 1.0f, HEAD_LEAD_EM = 1.1f, HEAD_TAIL_EM = 0.35f, TITLE_GAP_EM = 0.55f, INDENT_EM = 1.5f;
    private static final java.util.ArrayList<AirSpan> airSpans = new java.util.ArrayList<AirSpan>();

    // --- The small type inside the page ----------------------------------------
    //
    // THE SIZES INSIDE THE PAGE, IN EMS OF THE BODY AS SET — reading_page.go's
    // table, copied because this file cannot import Go; a host test
    // (android_page_sizes_contract_test.go) holds them to it. A verse number
    // is 0.66 of the body raised a third of it, baseline to baseline, as UIKit
    // and AppKit set the Apple dialect's sup.v; an omitted verse's mark is
    // 0.66 on the baseline; a footnote is 0.85, with a third of the body under
    // the rule and a fifth between entries. The importer's only size step is
    // <small>, 0.8, which is none of them, and its <sup> raises by half the
    // ascent of whatever size reaches it first — so the dialect marks each
    // with a tag of its own (<btnum>, <btgap>, <btfn>) and READING_SIZES turns
    // the tag into its span.
    private static final float NUM_EM = 0.66f, NUM_LIFT_EM = 0.33333f, GAP_MARK_EM = 0.66f, FN_EM = 0.85f, FN_RULE_GAP_EM = 0.33f, FN_ENTRY_GAP_EM = 0.2f;

    // NumeralSpan raises a verse number by a fixed distance, the lift above,
    // in place of the platform superscript's. A SuperscriptSpan still, because
    // the verse index reads those (buildVerseIndex); the plain one the <sup>
    // around it made is dropped as the chapter imports (dropPlainSuperscripts),
    // or the number would be raised twice.
    private static final class NumeralSpan extends SuperscriptSpan {
        final int lift;
        NumeralSpan(int lift) { this.lift = lift; }
        @Override public void updateDrawState(android.text.TextPaint tp) { tp.baselineShift -= lift; }
        @Override public void updateMeasureState(android.text.TextPaint tp) { tp.baselineShift -= lift; }
    }

    // FootnoteSizeSpan is the footnote section's size, a class of its own so
    // the paragraph air can tell the section's paragraphs (applyParagraphAir).
    private static final class FootnoteSizeSpan extends android.text.style.RelativeSizeSpan {
        FootnoteSizeSpan() { super(FN_EM); }
    }

    // GapMarkSpan is an omitted verse's mark's size ("[21]", <btgap>), a class
    // of its own so the verse index can find the mark: a verse ends at the mark
    // after it (buildVerseIndex), as on the Apple panes, so no verse's
    // narration lights it.
    private static final class GapMarkSpan extends android.text.style.RelativeSizeSpan {
        GapMarkSpan() { super(GAP_MARK_EM); }
    }

    // SizeMark holds an open size tag's start until the tag closes.
    private static final class SizeMark {
        final String tag;
        SizeMark(String tag) { this.tag = tag; }
    }

    private static final Html.TagHandler READING_SIZES = new Html.TagHandler() {
        @Override public void handleTag(boolean opening, String tag, android.text.Editable out,
                org.xml.sax.XMLReader xr) {
            if (!"btnum".equals(tag) && !"btgap".equals(tag) && !"btfn".equals(tag)) return;
            if (opening) {
                out.setSpan(new SizeMark(tag), out.length(), out.length(), Spanned.SPAN_MARK_MARK);
                return;
            }
            SizeMark open = null;
            for (SizeMark m : out.getSpans(0, out.length(), SizeMark.class)) {
                if (m.tag.equals(tag)) open = m;
            }
            if (open == null) return;
            int st = out.getSpanStart(open), en = out.length();
            out.removeSpan(open);
            if (st < 0 || st >= en) return;
            final int flags = Spanned.SPAN_EXCLUSIVE_EXCLUSIVE;
            if ("btnum".equals(tag)) {
                out.setSpan(new android.text.style.RelativeSizeSpan(NUM_EM), st, en, flags);
                out.setSpan(new NumeralSpan(Math.round(NUM_LIFT_EM * lastTextPx)), st, en, flags);
            } else if ("btgap".equals(tag)) {
                out.setSpan(new GapMarkSpan(), st, en, flags);
            } else if ("btfn".equals(tag)) {
                out.setSpan(new FootnoteSizeSpan(), st, en, flags);
            }
        }
    };

    // dropPlainSuperscripts removes the importer's own SuperscriptSpan wherever
    // a NumeralSpan covers the same run, so each verse number has one span that
    // raises it and the verse index still finds exactly one per verse.
    private static void dropPlainSuperscripts(Spannable sp) {
        for (NumeralSpan n : sp.getSpans(0, sp.length(), NumeralSpan.class)) {
            int st = sp.getSpanStart(n), en = sp.getSpanEnd(n);
            for (SuperscriptSpan s : sp.getSpans(st, en, SuperscriptSpan.class)) {
                if (s.getClass() == SuperscriptSpan.class
                        && sp.getSpanStart(s) == st && sp.getSpanEnd(s) == en) sp.removeSpan(s);
            }
        }
    }

    // footnotesTakeTheirNewlines extends each footnote span over the newline
    // that closes its paragraph. The importer writes that newline at </p>,
    // outside the <btfn> inside it, and a line's height is measured over every
    // character on it: at body size, the newline made each entry's last line
    // a body line tall, a fifth looser than the section's own pitch.
    private static void footnotesTakeTheirNewlines(Spannable sp) {
        for (FootnoteSizeSpan f : sp.getSpans(0, sp.length(), FootnoteSizeSpan.class)) {
            int st = sp.getSpanStart(f), en = sp.getSpanEnd(f);
            if (en < sp.length() && sp.charAt(en) == '\n') {
                sp.setSpan(f, st, en + 1, sp.getSpanFlags(f));
            }
        }
    }

    // isFootnoteParagraph: a paragraph of the footnote section carries its size.
    private static boolean isFootnoteParagraph(Spanned sp, int ps, int pe) {
        FootnoteSizeSpan[] f = sp.getSpans(ps, pe, FootnoteSizeSpan.class);
        return f != null && f.length > 0;
    }

    private static final class AirSpan
            implements android.text.style.LineHeightSpan, android.text.style.UpdateLayout {
        final int px;         // the air, in pixels
        final boolean exact;  // a blank separator line: px is the line's WHOLE height
        final int at;         // the character whose line takes the air (ascent mode)
        final int add;        // what setLineHeight adds to every line, taken back for an exact height
        private int inflatedTo = -1;
        AirSpan(int px, boolean exact, int at, int add) { this.px = px; this.exact = exact; this.at = at; this.add = add; }
        @Override public void chooseHeight(CharSequence t, int start, int end,
                int spanstartv, int lineHeight, android.graphics.Paint.FontMetricsInt fm) {
            if (exact) {
                // The line is its own paragraph, so this runs once. The layout
                // adds `add` after us; the box is set so the SUM is px.
                int h = Math.max(1, px - add);
                fm.top = fm.ascent = -h;
                fm.bottom = fm.descent = 0;
                return;
            }
            // The paragraph-wide traps NoteBandSpan documents: chooseHeight runs
            // for every line of the paragraph over one reused FontMetricsInt,
            // so inflate only the line carrying `at`, and put it back on the
            // next line.
            if (start <= at && at < end) {
                fm.ascent -= px;
                fm.top -= px;
                inflatedTo = end;
            } else if (start == inflatedTo) {
                fm.ascent += px;
                fm.top += px;
                inflatedTo = -1;
            }
        }
    }

    // isHeadingParagraph: the dialect writes a heading as <p><b>…</b></p>, which
    // the importer turns into a paragraph wholly under one StyleSpan(BOLD).
    private static boolean isHeadingParagraph(Spanned sp, int ps, int pe) {
        int e = pe;
        while (e > ps && Character.isWhitespace(sp.charAt(e - 1))) e--;
        if (e <= ps) return false;
        android.text.style.StyleSpan[] spans = sp.getSpans(ps, e, android.text.style.StyleSpan.class);
        if (spans == null) return false;
        for (android.text.style.StyleSpan st : spans) {
            if (st.getStyle() == android.graphics.Typeface.BOLD
                    && sp.getSpanStart(st) <= ps && sp.getSpanEnd(st) >= e) return true;
        }
        return false;
    }

    // isTitleParagraph: the dialect writes the psalm superscription as the
    // leading <p><i>…</i></p>, a first paragraph wholly under StyleSpan(ITALIC)
    // (findTitleRange reads the same premise).
    private static boolean isTitleParagraph(Spanned sp, int ps, int pe) {
        int e = pe;
        while (e > ps && Character.isWhitespace(sp.charAt(e - 1))) e--;
        if (e <= ps) return false;
        android.text.style.StyleSpan[] spans = sp.getSpans(ps, e, android.text.style.StyleSpan.class);
        if (spans == null) return false;
        for (android.text.style.StyleSpan st : spans) {
            if (st.getStyle() == android.graphics.Typeface.ITALIC
                    && sp.getSpanStart(st) <= ps && sp.getSpanEnd(st) >= e) return true;
        }
        return false;
    }

    // The pane justifies INTER_WORD from Android 15 (setStyle has why not
    // before); one answer, read by setStyle and by the heading pass below.
    private static boolean justifiesInterWord() {
        return android.os.Build.VERSION.SDK_INT >= 35;
    }

    // isRaggedParagraph: a paragraph the justified page sets ragged, which is
    // a heading, or the Psalm title: the text's first paragraph, wholly
    // italic (isTitleParagraph, found at the head as applyParagraphAir finds
    // it). One answer for the pass that sets the gaps (keepHeadingsRagged)
    // and for the text that leaves the page (readerText), so the two cannot
    // disagree on a paragraph.
    private static boolean isRaggedParagraph(Spanned sp, int ps, int pe) {
        return isHeadingParagraph(sp, ps, pe) || (ps == 0 && isTitleParagraph(sp, ps, pe));
    }

    // A HEADING, AND THE PSALM TITLE, IS SET RAGGED, as the web, the Apple
    // panes and the Windows and Linux pane set them. Justification belongs to
    // the whole TextView, and the layout spreads every line that does not end
    // at a hard break (Layout.isJustificationRequired), so a heading or a
    // title that wraps had its lines but the last spread to the measure. No
    // span can exempt one: TextLine.justify sets the word spacing after the
    // spans have set the paint. What it does skip is a line with no
    // stretchable space, and U+0020 is the only one
    // (TextLine.isStretchableWhitespace) — the only one Minikin's breaker lets
    // a justified line shrink, too (isWordSpace).
    //
    // So in either paragraph each space is a FOUR-PER-EM SPACE in the view. A
    // line breaks after one as after a space (line-break class BA), and the
    // layout drops one that ends a line as it drops a space, but a line of
    // them is neither spread nor allowed past the measure on the promise of
    // shrinking. In the bold reading face a heading is set in it is 250 units
    // to the space's 243, under half a pixel per gap. The italic face the
    // title is set in has a wider space, 278, that no breaking space comes
    // within a hundredth of an em of, and this one leaves a title's gaps 28
    // units narrower than it. One character for one, so every offset the verse
    // index, the wash and the note band keep is unchanged; readerText and
    // copyAsRead give the reader the spaces back.
    static final char HEADING_GAP = '\u2005';

    private static void keepHeadingsRagged(android.text.SpannableStringBuilder ssb) {
        int ps = 0;
        for (int i = 0; i <= ssb.length(); i++) {
            if (i < ssb.length() && ssb.charAt(i) != '\n') continue;
            if (isRaggedParagraph(ssb, ps, i)) {
                for (int j = ps; j < i; j++) {
                    if (ssb.charAt(j) == ' ') ssb.replace(j, j + 1, String.valueOf(HEADING_GAP));
                }
                if (ps == 0 && isTitleParagraph(ssb, ps, i)) keepTitleUnhyphenated(ssb, ps, i);
            }
            ps = i + 1;
        }
    }

    // A PSALM TITLE IS NEVER HYPHENATED, as the web and the Windows and Linux
    // pane leave its words whole (decided 6 October 2026). The view
    // hyphenates its whole text (HYPHENATION_FREQUENCY_NORMAL, setStyle), so
    // a title that wrapped could break a word, "over-whelmed" in Psalm 102 on
    // the API 35 emulator. The no-hyphenation span that API 35 brought turns
    // hyphenation off for the title's paragraph alone, and the selectable
    // view's layout honours it. Earlier releases have no such span, and from
    // API 23, where the view starts hyphenating, to 34 a title that wraps can
    // still break a word, a recorded divergence
    // (docs/PLATFORM_MATRIX.md); the pass that calls this runs only from
    // API 35, and this checks again.
    // The span shapes the page, not the words, and it is a framework
    // ParcelableSpan that Copy would carry into another app's editor, so the
    // text that leaves the page drops it (readerText, copyAsRead).
    private static void keepTitleUnhyphenated(android.text.SpannableStringBuilder ssb, int ps, int pe) {
        if (android.os.Build.VERSION.SDK_INT < 35 || pe <= ps) return;
        ssb.setSpan(android.text.style.LineBreakConfigSpan.createNoHyphenationSpan(), ps, pe,
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
    }

    // holdsPageOnlySpan reports whether [s0, s1) of the pane's text carries a
    // span that belongs to the page's layout alone (keepTitleUnhyphenated's),
    // which the text that leaves the page must not carry.
    private static boolean holdsPageOnlySpan(CharSequence cs, int s0, int s1) {
        if (android.os.Build.VERSION.SDK_INT < 35 || !(cs instanceof Spanned)) return false;
        return ((Spanned) cs).getSpans(s0, s1, android.text.style.LineBreakConfigSpan.class).length > 0;
    }

    // dropPageOnlySpans removes those spans from a copy of the pane's text.
    private static void dropPageOnlySpans(android.text.SpannableStringBuilder sb) {
        if (android.os.Build.VERSION.SDK_INT < 35) return;
        for (Object o : sb.getSpans(0, sb.length(), android.text.style.LineBreakConfigSpan.class)) {
            sb.removeSpan(o);
        }
    }

    // The LEFT-TO-RIGHT MARK the dialect opens a paragraph with when the
    // paragraph's first letter is right to left (androidDirectionMark,
    // android_chapter_html.go). The view gives each paragraph the direction of
    // its first strong character, and setTextDirection cannot overrule that
    // here: a View resolves any text direction to FIRST_STRONG unless the
    // application declares supportsRtl, which this one does not. readerText
    // drops the mark again.
    static final char PARA_LTR_MARK = '\u200E';

    // The em dash, which the BSB sets closed up between two words: a word a
    // selection ends inside reaches back to it (selectionHoldsScripture).
    static final char EM_DASH = (char) 0x2014;

    // readerText is [s0, s1) of the pane's text as the reader reads it: the
    // gaps of a heading or the title are spaces again, a paragraph's opening
    // direction mark is gone, and so is the title's no-hyphenation span
    // (dropPageOnlySpans). Everything else is returned as it is, spans
    // included. The platform's Copy puts the view's own text on the
    // clipboard with its spans (TextView: ClipData.newPlainText over
    // mTransformed.subSequence), so a heading pastes bold and the title
    // italic into an app that keeps formatting; this keeps them as well, by
    // copying the selection with its spans and putting each helper right
    // where it stands. SpannableStringBuilder's replace and delete leave every
    // span around the character in place.
    private static CharSequence readerText(CharSequence cs, int s0, int s1) {
        String raw = cs.subSequence(s0, s1).toString();
        if (!(cs instanceof Spanned)
                || (raw.indexOf(HEADING_GAP) < 0 && raw.indexOf(PARA_LTR_MARK) < 0
                    && !holdsPageOnlySpan(cs, s0, s1))) return raw;
        Spanned sp = (Spanned) cs;
        android.text.SpannableStringBuilder sb = new android.text.SpannableStringBuilder(cs, s0, s1);
        dropPageOnlySpans(sb);
        // The marks deleted so far: the character at i in cs is at
        // i - s0 - gone in sb.
        int gone = 0;
        int p = s0;
        while (p > 0 && cs.charAt(p - 1) != '\n') p--;
        while (p < s1) {
            int pe = p;
            while (pe < cs.length() && cs.charAt(pe) != '\n') pe++;
            boolean ragged = isRaggedParagraph(sp, p, pe);
            int end = Math.min(pe, s1);   // the paragraph's own '\n' is no helper
            for (int i = Math.max(p, s0); i < end; i++) {
                char c = cs.charAt(i);
                int at = i - s0 - gone;
                if (i == p && c == PARA_LTR_MARK) {
                    sb.delete(at, at + 1);
                    gone++;
                } else if (ragged && c == HEADING_GAP) {
                    sb.replace(at, at + 1, " ");
                }
            }
            p = pe + 1;
        }
        return sb;
    }

    // The floating toolbar's ActionMode while it is up, so a Copy or a drag
    // this bridge performs itself can close it as the platform's own does.
    private static ActionMode selectionMode;

    // selectionAsRead is the selection as the reader reads it (readerText)
    // when that differs from the text in the view — the gaps of a heading or
    // the title, a paragraph's direction mark, the title's no-hyphenation
    // span, which the characters alone do not show — and otherwise null,
    // leaving the platform's own verb to run on the view's text. Copy
    // (copyAsRead), the drag a long press starts (dragAsRead) and another
    // app the selection is handed to, Translate among them
    // (selectionTextAsRead, processTextAsRead), take their text from here,
    // so they cannot disagree. A drag started with a mouse is the
    // platform's own (Editor's SelectionModifierCursorController) and takes
    // the view's text.
    private static CharSequence selectionAsRead() {
        if (text == null) return null;
        int a = text.getSelectionStart(), b = text.getSelectionEnd();
        if (a < 0 || b < 0 || a == b) return null;
        int s0 = Math.min(a, b), s1 = Math.max(a, b);
        CharSequence cs = text.getText();
        CharSequence read = readerText(cs, s0, s1);
        if (android.text.TextUtils.equals(read, cs.subSequence(s0, s1))
                && !holdsPageOnlySpan(cs, s0, s1)) return null;
        return read;
    }

    // copyAsRead performs Copy with selectionAsRead's text, and otherwise
    // reports false, leaving the platform's own Copy to run. It sets the clip
    // as that Copy does, the styled text under ClipData.newPlainText, so bold
    // and italic paste where the platform's would.
    private static boolean copyAsRead() {
        CharSequence read = selectionAsRead();
        if (read == null) return false;
        android.content.ClipboardManager cm = (android.content.ClipboardManager)
                text.getContext().getSystemService(android.content.Context.CLIPBOARD_SERVICE);
        if (cm == null) return false;
        try {
            cm.setPrimaryClip(android.content.ClipData.newPlainText(null, read));
        } catch (Throwable t) {
            return false;
        }
        if (selectionMode != null) selectionMode.finish();
        return true;
    }

    // The lowest and the highest text offset under the fingers of the touch
    // on the reading view, or -1 for none: dragAsRead's test for a long
    // press inside the selection, kept as the platform keeps its own for the
    // same test (Editor.SelectionModifierCursorController's min and max
    // touch offsets). noteTouch sets both where the first finger goes down
    // and widens them as another finger goes down or lifts, on a screen that
    // tells fingers apart; resetTouchOffsets clears them where the platform
    // clears its own: once a long press inside the selection starts a drag,
    // when the view loses focus, when its text changes, and when it is
    // attached to a window.
    private static int touchMinOffset = -1, touchMaxOffset = -1;

    private static void resetTouchOffsets() {
        touchMinOffset = touchMaxOffset = -1;
    }

    // noteTouch reads a touch event before the reading view handles it, as
    // the platform reads its own offsets from it
    // (SelectionModifierCursorController.onTouchEvent).
    private static void noteTouch(TextView v, android.view.MotionEvent ev) {
        switch (ev.getActionMasked()) {
            case android.view.MotionEvent.ACTION_DOWN:
                touchMinOffset = touchMaxOffset = v.getOffsetForPosition(ev.getX(), ev.getY());
                break;
            case android.view.MotionEvent.ACTION_POINTER_DOWN:
            case android.view.MotionEvent.ACTION_POINTER_UP:
                if (!v.getContext().getPackageManager().hasSystemFeature(
                        PackageManager.FEATURE_TOUCHSCREEN_MULTITOUCH_DISTINCT)) break;
                for (int i = 0; i < ev.getPointerCount(); i++) {
                    int o = v.getOffsetForPosition(ev.getX(i), ev.getY(i));
                    if (o < touchMinOffset) touchMinOffset = o;
                    if (o > touchMaxOffset) touchMaxOffset = o;
                }
                break;
            default:
                break;
        }
    }

    // The most of the dragged text the drag's shadow shows, the platform's
    // (Editor.DRAG_SHADOW_MAX_TEXT_LENGTH).
    private static final int DRAG_SHADOW_MAX_CHARS = 20;

    // dragAsRead starts the drag the platform starts on a long press inside
    // the selection while the toolbar is up (Editor.performLongClick ->
    // startDragAndDrop): the selection as a styled plain-text clip any app
    // may take (View.DRAG_FLAG_GLOBAL), under a shadow of its first words,
    // with the toolbar closed after, as the platform closes it. The clip
    // holds selectionAsRead's text. It reports false, leaving the long press
    // to the platform, for every other long press: no toolbar up, a press
    // outside the selection, which selects the word there, and a selection
    // the platform's drag already carries as read. Inside the selection is
    // the platform's test (Editor.touchPositionIsInSelection): every offset
    // under the touch's fingers, from the selection's start up to but not
    // including its end. A press that passes it goes to a drag, this one
    // or, where there is nothing to clean, the platform's, so the touch's
    // offsets are cleared there, as the platform clears its own after its
    // drag. A shadow that measures nothing ends the long press with the
    // selection and its menu as they were, as performLongClick does when the
    // platform's measures nothing.
    private static boolean dragAsRead() {
        if (text == null || selectionMode == null) return false;
        int a = text.getSelectionStart(), b = text.getSelectionEnd();
        if (a < 0 || b < 0 || a == b) return false;
        if (touchMinOffset < Math.min(a, b) || touchMaxOffset >= Math.max(a, b)) return false;
        resetTouchOffsets();
        CharSequence read = selectionAsRead();
        if (read == null) return false;
        TextView shadow = dragShadowView(read);
        if (shadow == null) return true;
        text.startDragAndDrop(android.content.ClipData.newPlainText(null, read),
                new HeldShadow(shadow), null, View.DRAG_FLAG_GLOBAL);
        if (selectionMode != null) selectionMode.finish();
        return true;
    }

    // dragShadowView is the drag's shadow, as the platform draws its own
    // (Editor.getTextThumbnailBuilder): the first DRAG_SHADOW_MAX_CHARS of the
    // dragged text on one line, large, in the page's text colour; or null
    // where that measures nothing, which startDragAndDrop refuses.
    private static TextView dragShadowView(CharSequence read) {
        int end = Math.min(read.length(), DRAG_SHADOW_MAX_CHARS);
        if (end < read.length() && Character.isHighSurrogate(read.charAt(end - 1))) end--;
        TextView shadow = new TextView(text.getContext());
        shadow.setTextAppearance(android.R.style.TextAppearance_Large);
        shadow.setTextColor(text.getTextColors());
        shadow.setSingleLine(true);
        shadow.setGravity(Gravity.CENTER);
        shadow.setText(read.subSequence(0, end));
        int any = View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED);
        shadow.measure(any, any);
        int w = shadow.getMeasuredWidth(), h = shadow.getMeasuredHeight();
        if (w <= 0 || h <= 0) return null;
        shadow.layout(0, 0, w, h);
        return shadow;
    }

    // HeldShadow is a DragShadowBuilder that keeps its view. The platform's
    // builder holds its view only weakly, and nothing else holds the shadow,
    // which no window shows; a shadow collected before the drag measures it
    // has no size, and startDragAndDrop throws for that.
    private static final class HeldShadow extends View.DragShadowBuilder {
        private final View held;

        HeldShadow(View v) {
            super(v);
            held = v;
        }
    }

    // The request code processTextAsRead starts the chosen app with. Nothing
    // reads the result. The reading text is never edited, and the intent
    // says so (EXTRA_PROCESS_TEXT_READONLY); a result an app returns all the
    // same goes to Fyne's activity, which reads only the codes of its file
    // pickers (GoNativeActivity.onActivityResult: FILE_OPEN_CODE and
    // FILE_SAVE_CODE), so it never reaches the page.
    private static final int PROCESS_TEXT_REQUEST = 100;

    // The most of the selection the platform hands another app
    // (TextUtils.PARCEL_SAFE_TEXT_LENGTH), so one transaction carries it.
    private static final int PARCEL_SAFE_TEXT_LENGTH = 100000;

    // selectionTextAsRead is the selection as Copy gives it, as plain text,
    // for another app it is handed to: selectionAsRead's text where that
    // differs from the view's, and otherwise the view's own, as the
    // platform's Copy takes it then; null with nothing selected.
    private static String selectionTextAsRead() {
        if (text == null) return null;
        int a = text.getSelectionStart(), b = text.getSelectionEnd();
        if (a < 0 || b < 0 || a == b) return null;
        CharSequence read = selectionAsRead();
        if (read == null) read = text.getText().subSequence(Math.min(a, b), Math.max(a, b));
        return read.toString();
    }

    // handProcessTextAsRead gives processTextAsRead to each toolbar item
    // that hands the selection to another app: Translate, and any app that
    // offers to act on selected text (Intent.ACTION_PROCESS_TEXT). The
    // platform adds those items after this callback's onCreateActionMode, on
    // a view with an id (TextView.canProcessText), which the reading view is
    // given, and of the apps the manifest's queries entry lets it see, and,
    // when one is chosen, fills its intent with the view's own text
    // (TextView.getSelectedText) before any callback here hears of it. An
    // item's own click listener runs before the toolbar hands the click on
    // (MenuItem.OnMenuItemClickListener), so onPrepareActionMode, which runs
    // once the items are in, sets one on each. A Translate a text classifier
    // suggests, a smart action, stays off with smart selection
    // (TextClassifier.NO_OP); a Translate item an app offers is one of these.
    private static void handProcessTextAsRead(Menu menu) {
        for (int i = 0; i < menu.size(); i++) {
            MenuItem item = menu.getItem(i);
            Intent in = item.getIntent();
            if (in == null || !Intent.ACTION_PROCESS_TEXT.equals(in.getAction())) continue;
            item.setOnMenuItemClickListener(new MenuItem.OnMenuItemClickListener() {
                @Override public boolean onMenuItemClick(MenuItem it) {
                    return processTextAsRead(it.getIntent());
                }
            });
        }
    }

    // processTextAsRead starts the app a toolbar item or an accessibility
    // action names, as the platform starts it (Editor's
    // ProcessTextIntentActionsHandler.fireIntent): a copy of its intent, with
    // the selection as Copy gives it (selectionTextAsRead), cut to
    // PARCEL_SAFE_TEXT_LENGTH, as EXTRA_PROCESS_TEXT, started for a result.
    // The intent says the text cannot be replaced
    // (EXTRA_PROCESS_TEXT_READONLY), as the platform's says for text that
    // cannot be edited; it is set here whatever the intent carried. Every
    // such click comes here, a selection with nothing to clean included, so
    // each app gets its text one way, and nothing it returns is read
    // (PROCESS_TEXT_REQUEST). It reports false for any other intent, and
    // ends the click with nothing started where there is nothing to send or
    // the start throws, rather than handing it on with the view's text.
    private static boolean processTextAsRead(Intent in) {
        if (in == null || !Intent.ACTION_PROCESS_TEXT.equals(in.getAction())) return false;
        String sent = selectionTextAsRead();
        if (sent == null || !(text.getContext() instanceof Activity)) return true;
        if (sent.length() > PARCEL_SAFE_TEXT_LENGTH) {
            int end = PARCEL_SAFE_TEXT_LENGTH;
            if (Character.isHighSurrogate(sent.charAt(end - 1))) end--;
            sent = sent.substring(0, end);
        }
        Intent out = new Intent(in);
        out.putExtra(Intent.EXTRA_PROCESS_TEXT_READONLY, true);
        out.putExtra(Intent.EXTRA_PROCESS_TEXT, sent);
        try {
            ((Activity) text.getContext()).startActivityForResult(out, PROCESS_TEXT_REQUEST);
        } catch (Throwable ignored) {
            // Nothing started; the click ends here.
        }
        return true;
    }

    // The ids the platform gives the accessibility actions of other apps'
    // text actions (TextView.ACCESSIBILITY_ACTION_PROCESS_TEXT_START_ID), up
    // to the first id of its smart actions
    // (TextView.ACCESSIBILITY_ACTION_SMART_START_ID).
    private static final int A11Y_PROCESS_TEXT_FIRST = 0x10000100;
    private static final int A11Y_PROCESS_TEXT_END = 0x10001000;

    // The intents of the actions processTextActions last put in the reading
    // view's accessibility node, by action id.
    private static final android.util.SparseArray<Intent> a11yProcessText = new android.util.SparseArray<>();

    // processTextActions puts the reading view's own accessibility actions
    // for other apps' text actions where the platform put its own. On a view
    // with an id the platform offers each such app as an accessibility action
    // as well as a toolbar item, and performs it with the view's own text
    // (ProcessTextIntentActionsHandler.performAccessibilityAction), past the
    // listeners handProcessTextAsRead sets. So where the platform's node
    // offers them, they are taken out, and the apps the platform would list,
    // by the same query and test (loadSupportedActivities: this app's own,
    // or exported and asking no permission this app lacks), are offered
    // under their labels, with ids from the same range, which the view
    // performs itself (performAccessibilityAction -> processTextAsRead) with
    // the text as read. The apps are listed again at each node build that
    // finds the platform's actions, where the platform lists them once per
    // accessibility focus, and a build that finds none empties the list, so
    // an id from an earlier node then performs nothing and reports false,
    // where the platform would start the app with whatever is selected.
    private static void processTextActions(TextView v, android.view.accessibility.AccessibilityNodeInfo info) {
        boolean offered = false;
        for (android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction a
                : new java.util.ArrayList<>(info.getActionList())) {
            if (a.getId() < A11Y_PROCESS_TEXT_FIRST || a.getId() >= A11Y_PROCESS_TEXT_END) continue;
            info.removeAction(a);
            offered = true;
        }
        a11yProcessText.clear();
        if (!offered) return;
        android.content.Context c = v.getContext();
        PackageManager pm = c.getPackageManager();
        Intent query = new Intent(Intent.ACTION_PROCESS_TEXT).setType("text/plain");
        int id = A11Y_PROCESS_TEXT_FIRST;
        for (android.content.pm.ResolveInfo ri : pm.queryIntentActivities(query, 0)) {
            android.content.pm.ActivityInfo ai = ri.activityInfo;
            if (!c.getPackageName().equals(ai.packageName) && !(ai.exported && (ai.permission == null
                    || c.checkSelfPermission(ai.permission) == PackageManager.PERMISSION_GRANTED))) continue;
            if (id >= A11Y_PROCESS_TEXT_END) break;
            a11yProcessText.put(id, new Intent(query).setClassName(ai.packageName, ai.name));
            info.addAction(new android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction(id, ri.loadLabel(pm)));
            id++;
        }
    }

    // applyParagraphAir attaches the air spans for one chapter's Spanned. Runs
    // after the indent markers are resolved and before the text is set, so the
    // view receives its final spans in one assignment.
    private static void applyParagraphAir(android.text.SpannableStringBuilder ssb, TextView tv, boolean compact) {
        airSpans.clear();
        if (ssb == null || tv == null || lastTextPx <= 0f) return;
        final int em = Math.round(lastTextPx);
        final int add = Math.round(tv.getLineSpacingExtra());
        final int gap = Math.round(PARA_GAP_EM * em), lead = Math.round(HEAD_LEAD_EM * em), tail = Math.round(HEAD_TAIL_EM * em);
        final int titleGap = Math.round(TITLE_GAP_EM * em);
        final int fnRule = Math.round(FN_RULE_GAP_EM * em), fnEntry = Math.round(FN_ENTRY_GAP_EM * em);
        final int n = ssb.length();
        // Paragraph bounds, once: [starts[i], ends[i]) excludes the '\n'.
        java.util.ArrayList<int[]> paras = new java.util.ArrayList<int[]>();
        int ps = 0;
        for (int i = 0; i <= n; i++) {
            if (i == n || ssb.charAt(i) == '\n') { paras.add(new int[]{ps, i}); ps = i + 1; }
        }
        // WHICH PAGE THIS IS comes from the import, not from the text. It was
        // inferred from blank lines — any blank line meant the phone page —
        // and the compact page has two: the empty "paragraph" after the
        // closing newline every chapter ends with, and the one a psalm's title
        // writes for its own gap. Either turned the compact page's heading and
        // footnote air off entirely.
        // The footnote section's paragraphs, numbered from 1: the first is the
        // rule's, the rest are the entries. 0 is not the section.
        int[] fn = new int[paras.size()];
        int fnSeen = 0;
        for (int k = 0; k < paras.size(); k++) {
            int[] pr = paras.get(k);
            if (pr[1] > pr[0] && isFootnoteParagraph(ssb, pr[0], pr[1])) fn[k] = ++fnSeen;
        }
        for (int k = 0; k < paras.size(); k++) {
            int[] pr = paras.get(k);
            if (pr[1] == pr[0]) {
                // A blank separator line (the phone page). Its height depends on
                // what stands either side of it.
                if (pr[0] >= n) continue;
                boolean headNext = k + 1 < paras.size() && isHeadingParagraph(ssb, paras.get(k + 1)[0], paras.get(k + 1)[1]);
                boolean headPrev = k > 0 && isHeadingParagraph(ssb, paras.get(k - 1)[0], paras.get(k - 1)[1]);
                // The blank line after a psalm's title is the title's own gap
                // to verse 1, not a paragraph gap — unless a heading follows,
                // whose lead wins as it does on the Apple panes.
                boolean titlePrev = k == 1 && isTitleParagraph(ssb, paras.get(0)[0], paras.get(0)[1]);
                int h = headNext ? lead : (headPrev ? tail : (titlePrev ? titleGap : gap));
                // Inside the footnote section the air is the section's: under
                // the rule, then between entries.
                if (k > 0 && k + 1 < paras.size() && fn[k - 1] > 0 && fn[k + 1] > 0) {
                    h = fn[k - 1] == 1 ? fnRule : fnEntry;
                }
                AirSpan a = new AirSpan(h, true, pr[0], add);
                ssb.setSpan(a, pr[0], pr[0] + 1, android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                airSpans.add(a);
                continue;
            }
            if (!compact) continue; // the blank lines carry the air on this page
            if (fn[k] > 1) {
                // The compact page's footnotes: the entry's first line carries
                // the air above it, the way a heading's lead is reserved.
                AirSpan a = new AirSpan(fn[k] == 2 ? fnRule : fnEntry, false, pr[0], add);
                ssb.setSpan(a, pr[0], Math.min(pr[0] + 1, n), android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                airSpans.add(a);
                continue;
            }
            if (!isHeadingParagraph(ssb, pr[0], pr[1])) continue;
            // The compact page: lead above the heading (none at the very top),
            // tail on the paragraph after it.
            // A blank line beside the heading (a psalm title's) already
            // carries the air on that side.
            if (k > 0 && paras.get(k - 1)[1] > paras.get(k - 1)[0]) {
                AirSpan a = new AirSpan(lead, false, pr[0], add);
                ssb.setSpan(a, pr[0], Math.min(pr[0] + 1, n), android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                airSpans.add(a);
            }
            if (k + 1 < paras.size() && paras.get(k + 1)[1] > paras.get(k + 1)[0]) {
                int q = paras.get(k + 1)[0];
                AirSpan a = new AirSpan(tail, false, q, add);
                ssb.setSpan(a, q, Math.min(q + 1, n), android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                airSpans.add(a);
            }
        }
    }

    // --- Read-along (audio) state ------------------------------------------
    // The floating "Follow narration" pill, a child of the overlay window (the
    // reading text paints ABOVE the Fyne canvas, so only a native view in this
    // same window can float over the verses). Shown/hidden by the Go controller.
    private static Button followBtn;
    private static boolean followWanted = false;

    // Selection-menu AI gate, mirroring the app's Settings → Assistant choice
    // ("None" turns AI off). Pushed from Go via setAIEnabled on init and whenever
    // the setting changes; onCreateActionMode reads it (on the UI thread) to
    // include or omit the "Study with AI" submenu. Defaults to on, matching the
    // preference's default. volatile: the write arrives on the Go/JNI-attached
    // thread, not the UI thread, so this is what formally guarantees the UI
    // thread sees the new value on the next selection.
    private static volatile boolean aiEnabled = true;
    private static volatile boolean askEnabled = false;

    // Verse index for the current chapter's Spanned, built in setHtml by scanning
    // the verse-number SuperscriptSpans (Html.fromHtml turns <sup> into one).
    // verseNums[i] is the verse number; [verseStarts[i], verseEnds[i]) is its whole
    // span (number + words), so highlighting matches the iOS read-along range.
    private static int[] verseNums = new int[0];
    private static int[] verseStarts = new int[0];
    private static int[] verseEnds = new int[0];
    // Where scripture ends and the appended translators'-footnote section
    // starts (== the Spanned's length when there is none). The section opens
    // with a sentinel <sup> holding a no-break space; buildVerseIndex records
    // its start here, bounding the last verse's span (and with it read-along
    // tint and scroll anchors) automatically, while the selection verbs clamp
    // to it below — the Android twin of the Apple panes' content-end.
    private static int contentEnd;
    // Where scripture STARTS: the first verse-number sup's offset. Characters
    // before it are the Psalm superscription — text with no verse identity —
    // so the app verbs clamp to [contentStart, contentEnd): title words can
    // never be dispatched or cited under verse 1's number.
    private static int contentStart;
    // The Psalm superscription's char span, [titleStart, titleEnd) — the
    // read-along's verse 0; -1/-1 when the chapter has none. Measured with the
    // verse index (findTitleRange) and dropped with the view.
    private static int titleStart = -1, titleEnd = -1;

    // The read-along's three states, exactly as Go sends them (readalong.go:
    // readAlongNone / readAlongTitle / verse n); a host test holds these equal
    // to Go's. raVerse is the row currently tinted — RA_TITLE the Psalm's
    // title, RA_NONE nothing — and raSpan the span painting it (kept so each
    // tick can clear the previous cheaply — and so we remove OUR span, never
    // the search highlight's BackgroundColorSpan). raActive marks a live
    // read-along; raFollowing mirrors iOS's !gReadAlongUserLatch (auto-scroll
    // armed vs the reader has taken the scroll over).
    private static final int RA_NONE = -1;
    private static final int RA_TITLE = 0;
    private static int raVerse = RA_NONE;
    private static BackgroundColorSpan raSpan;

    // THE X OF AN OFFSET AS IT IS ACTUALLY DRAWN, justification included.
    //
    // Layout.getPrimaryHorizontal is justification-BLIND on every release from
    // 26 to 36: Layout.getHorizontal measures the line with TextLine WITHOUT
    // calling justify(), so on a justified line it answers where the glyph
    // WOULD be if the line were ragged — left of where it is. The line-level
    // extents (getLineLeft/getLineRight, through getLineExtent) DO justify, so
    // mixing the two puts one edge of a rectangle in each convention.
    //
    // That is exactly what the verse wash did. A verse ending mid-line had its
    // right edge measured blind and came up short: on Android 15 the full stop
    // closing the verse fell OUTSIDE the wash, while the same code on Android 13
    // — ragged, where the two conventions agree — included it.
    //
    // The platform justifies INTER_WORD: TextLine.justify spreads
    // (target - unjustified) over the line's stretchable spaces and adds it to
    // each one. So the drawn x of an offset is its blind x plus one share for
    // every stretchable space before it. Reconstructed here from public API
    // only, and self-disabling: on a ragged line, or one the layout did not
    // stretch, the extra comes out at or below zero and this returns the blind
    // value unchanged.
    private static int stretchableSpaces(CharSequence cs, int from, int to) {
        int n = 0;
        for (int i = from; i < to && i < cs.length(); i++) {
            if (cs.charAt(i) == ' ') n++;
        }
        return n;
    }

    private static float wordSpacingOn(Layout lay, int lnum) {
        CharSequence cs = lay.getText();
        int start = lay.getLineStart(lnum), end = lay.getLineEnd(lnum);
        if (cs == null || end <= start) return 0f;
        // Trailing whitespace is not stretched, and an offset AT the line end
        // belongs to the next line for getPrimaryHorizontal, so probe inside.
        int probe = end;
        while (probe > start && probe - 1 < cs.length()
                && (cs.charAt(probe - 1) == ' ' || cs.charAt(probe - 1) == '\n')) {
            probe--;
        }
        if (probe >= end) probe = end - 1;
        if (probe <= start) return 0f;
        int spaces = stretchableSpaces(cs, start, probe);
        if (spaces <= 0) return 0f;
        float left = lay.getLineLeft(lnum);
        float extra = (lay.getLineRight(lnum) - left) - (lay.getPrimaryHorizontal(probe) - left);
        if (extra <= 0.5f) return 0f;   // ragged, or nothing to spread
        return extra / spaces;
    }

    private static float drawnHorizontal(Layout lay, int lnum, int offset) {
        float x = lay.getPrimaryHorizontal(offset);
        float ws = wordSpacingOn(lay, lnum);
        if (ws <= 0f) return x;
        return x + ws * stretchableSpaces(lay.getText(), lay.getLineStart(lnum), offset);
    }


    // The chapter wash, drawn in the LINE-BACKGROUND pass rather than as the
    // BackgroundColorSpan Html.fromHtml makes from the tint table's
    // background-color. Layout.draw paints line backgrounds first, then the
    // selection path, then the text pass — where TextLine fills a
    // BackgroundColorSpan's rect ABOVE the selection. An opaque wash written
    // as that span therefore buried the reader's selection: inside a washed
    // verse only the handles showed (measured on API 33 and 35 against an
    // unwashed control; the same defect UIKit had, for the same order). Here
    // the wash goes under the selection and the 0x33 text-colour highlight
    // shows through it, as it does on bare paper. The narration span stays a
    // BackgroundColorSpan, translucent, and composites over this — the same
    // "narration over the chapter wash" the other panes draw.
    //
    // Glyph-tight per line, like the fill it replaces: a line's painted run
    // starts at the first washed character and ends at the last, clamped to
    // the line's own extent so a wrapped line's trailing space and the break
    // between paragraphs stay bare (the shape every other pane paints).
    private static final class WashSpan implements android.text.style.LineBackgroundSpan {
        private final android.graphics.Paint fill = new android.graphics.Paint();
        WashSpan(int color) {
            fill.setColor(color);
            fill.setStyle(android.graphics.Paint.Style.FILL);
        }
        @Override public void drawBackground(android.graphics.Canvas c, android.graphics.Paint p,
                                             int left, int right, int top, int baseline, int bottom,
                                             CharSequence cs, int start, int end, int lnum) {
            if (text == null || !(cs instanceof Spanned)) return;
            Layout lay = text.getLayout();
            if (lay == null || lnum < 0 || lnum >= lay.getLineCount()) return;
            Spanned sp = (Spanned) cs;
            int lo = Math.max(start, sp.getSpanStart(this)), hi = Math.min(end, sp.getSpanEnd(this));
            if (lo >= hi) return;
            int lineStart = lay.getLineStart(lnum), lineEnd = lay.getLineEnd(lnum);
            float x0 = lo <= lineStart ? lay.getLineLeft(lnum) : drawnHorizontal(lay, lnum, lo);
            // An offset AT the line end already belongs to the next line for
            // getPrimaryHorizontal; the line's own right extent is the
            // glyph-tight edge (it excludes trailing whitespace).
            float x1 = hi >= lineEnd ? lay.getLineRight(lnum) : drawnHorizontal(lay, lnum, hi);
            if (x1 <= x0) return;
            // A NOTE'S RESERVED AIR IS NOT PART OF THE LINE. applyNoteBand
            // reserves a note's band by growing a line's descent (or, for a
            // chapter's first paragraph, its ascent), and this rect is drawn to
            // the line's FULL box — so a washed line carrying a band would fill
            // the gap the note is about to be drawn in.
            //
            // It never showed on the phone page because the band is reserved on
            // the BLANK line between paragraphs, which has no wash to fill it.
            // The reporter page has no blank line (imported COMPACT), so the
            // band lands on the previous paragraph's last INK line — and that
            // line is washed whenever its verse is.
            int t = top, b = bottom;
            for (NoteBandSpan ns : noteBandSpans) {
                if (ns.below && ns.at == lineEnd - 1) {
                    b -= ns.band;
                } else if (!ns.below && ns.at == lineStart) {
                    t += ns.band;
                }
            }
            // A heading's lead or tail reserved in this line's ascent (the
            // compact page) is air, not text: keep the wash off it.
            for (AirSpan a : airSpans) {
                if (!a.exact && a.at == lineStart) t += a.px;
            }
            if (b <= t) return;
            c.drawRect(x0, t, x1, b, fill);
        }
    }

    // The import's BackgroundColorSpans become WashSpans: every background the
    // Apple/Android stylesheet emits is a chapter wash (the tint table is the
    // only emitter; a contract test on the Go side holds that), and the
    // narration span is not in a freshly imported Spanned. Adjacent pieces of
    // one colour merge first — the table paints a verse as several spans
    // (number, body, join space) whose rects would meet at fractional x and
    // draw a hairline seam if filled one by one.
    private static void liftWashToLineBackground(Spannable sp) {
        BackgroundColorSpan[] spans = sp.getSpans(0, sp.length(), BackgroundColorSpan.class);
        if (spans.length == 0) return;
        java.util.Arrays.sort(spans, new java.util.Comparator<BackgroundColorSpan>() {
            @Override public int compare(BackgroundColorSpan a, BackgroundColorSpan b) {
                return sp.getSpanStart(a) - sp.getSpanStart(b);
            }
        });
        int runLo = -1, runHi = -1, runColor = 0;
        for (BackgroundColorSpan b : spans) {
            int lo = sp.getSpanStart(b), hi = sp.getSpanEnd(b), color = b.getBackgroundColor();
            sp.removeSpan(b);
            if (runLo >= 0 && color == runColor && lo <= runHi) {
                runHi = Math.max(runHi, hi);
                continue;
            }
            if (runLo >= 0) sp.setSpan(new WashSpan(runColor), runLo, runHi, Spannable.SPAN_EXCLUSIVE_EXCLUSIVE);
            runLo = lo; runHi = hi; runColor = color;
        }
        if (runLo >= 0) sp.setSpan(new WashSpan(runColor), runLo, runHi, Spannable.SPAN_EXCLUSIVE_EXCLUSIVE);
    }
    private static boolean raActive = false;
    private static boolean raFollowing = true;

    // Colors pushed from the app palette (setReadAlongColors): the amber verse
    // wash, and the pill's semi-transparent ground + label. Sensible fallbacks.
    private static int raHighlightColor = 0x52FFCC4D;   // amber @ ~0.32 alpha
    private static int followBgColor = 0xC72E4C87;       // lapis @ ~0.78 alpha
    private static int followFgColor = 0xFFF5F7FC;

    // Pending frame: RAW Fyne pixel coords relative to the activity window (the
    // decor's on-screen origin is added late, in applyFrame) + size, and whether
    // the overlay should be visible. The Dialog is only shown once a real frame
    // has arrived; wantShown remembers a show() that landed before that. UI-thread.
    private static int frameX, frameY, frameW = 1, frameH = 1;
    private static boolean wantShown = false;

    // Suppress latch, same contract as iOS gReadingSuppressed: while a Fyne
    // modal is up, ANY show() is a no-op — a stray layout pass behind the modal
    // must not repaint the verses over it. Touched only on the UI thread.
    private static boolean suppressed = false;

    // The reading position is a verse (reading_state.go): the verse at the top
    // of the view and how far into it the top stands, as a fraction of the
    // verse's own height (verseBand), with the fraction of the scroll range
    // kept as the fallback for a verse the text does not hold. The position
    // used to be the scroll fraction alone, and the scroll range leaves out
    // the viewport's height, so a fraction names a point in the range, not in
    // the text: any change of content or viewport height moved the verse at
    // the top. Turning the phone moved it in 32 to 49% of positions, in 97 to
    // 98% of the WEB's chapters, and a text-size change in 58 to 68% (John 3
    // read from verse 3 came back at verse 2). A fraction of the verse's own
    // height rather than a pixel offset into it, because a verse that turning
    // the phone made shorter would put a pixel offset in the next verse.

    // One-shot scroll restore, applied after the next layout pass that follows
    // setHtml: the verse first (pendingRestoreVerse, 0 for none), else the
    // fraction of the scrollable height. Dropped on the first user scroll.
    // Guarded by the UI thread.
    private static float pendingFrac = -1f;
    private static int pendingRestoreVerse = 0;
    private static float pendingRestoreWithin = 0f;

    // A width change reflows every line and changes the scroll range. Capture
    // the live position before the Dialog is resized, then reapply it after the
    // TextView has laid out at the new width. pendingReflowFrac >= 0 is what
    // says a reflow is pending.
    private static float pendingReflowFrac = -1f;
    private static int pendingReflowVerse = 0;
    private static float pendingReflowWithin = 0f;

    // Width changes use a semantic character and a fraction of its line.
    // The original target survives intermediate layouts and scroll clamps.
    private static BtReadingReflow.Anchor semanticReflow;
    private static boolean pendingModalResume;
    private static String semanticReflowBook;
    private static int semanticReflowChapter, semanticReflowContentEnd;
    private static RecreatedReading recreatedReading;

    // Process-local carry across replacement of the activity window. Nothing
    // is persisted, and a hidden/suppressed reading pane cannot park a selection.
    private static final class RecreatedReading {
        final String book, page;
        final int chapter, end, start, finish;
        final BtReadingReflow.Anchor anchor;
        RecreatedReading() {
            book = textBook; chapter = textChapter;
            page = text.getText().toString(); end = contentEnd;
            boolean visible = dialog != null && dialog.isShowing() && !suppressed;
            start = visible ? text.getSelectionStart() : -1;
            finish = visible ? text.getSelectionEnd() : -1;
            anchor = semanticReflow;
        }
        RecreatedReading(RecreatedReading position) {
            book = position.book; page = position.page;
            chapter = position.chapter; end = position.end;
            anchor = position.anchor;
            start = finish = -1;
        }
    }

    private static void parkRecreatedReading() {
        if (text == null || textBook == null || textChapter <= 0 || text.length() <= 1) return;
        captureSemanticReflow();
        recreatedReading = new RecreatedReading();
    }


    private static void clearSemanticReflow() {
        pendingModalResume = false;
        semanticReflow = null;
        semanticReflowBook = null;
        semanticReflowChapter = 0;
    }

    private static void captureSemanticReflow() {
        if (semanticReflow != null || text == null || scroll == null || textBook == null
                || textChapter <= 0 || pendingVerse > 0 || pendingPlace) return;
        Layout layout = text.getLayout();
        if (layout == null || text.length() == 0) return;
        int y = scroll.getScrollY() - text.getTop() - text.getTotalPaddingTop();
        int line = layout.getLineForVertical(Math.max(0, y));
        int height = Math.max(1, layout.getLineBottom(line) - layout.getLineTop(line));
        semanticReflow = new BtReadingReflow.Anchor(text.getText(), layout.getLineStart(line),
                (float) (y - layout.getLineTop(line)) / height, scroll.getScrollY() <= 0);
        semanticReflowBook = textBook;
        semanticReflowChapter = textChapter;
        semanticReflowContentEnd = contentEnd;
    }

    private static boolean applySemanticReflow() {
        if (semanticReflow == null || text == null || scroll == null) return false;
        if (!semanticReflowBook.equals(textBook) || semanticReflowChapter != textChapter) {
            clearSemanticReflow();
            return false;
        }
        Layout layout = text.getLayout();
        if (layout == null) return false;
        int at = semanticReflow.map(text.getText(), semanticReflowContentEnd, contentEnd);
        if (at < 0 || at > text.length()) {
            clearSemanticReflow();
            return false;
        }
        int line = layout.getLineForOffset(at);
        int height = Math.max(1, layout.getLineBottom(line) - layout.getLineTop(line));
        int y = semanticReflow.top ? 0 : text.getTop() + text.getTotalPaddingTop()
                + layout.getLineTop(line) + Math.round(semanticReflow.lineFraction * height);
        ownScrollTo(Math.max(0, Math.min(y, scrollRange())));
        return true;
    }
    // A hidden reader can finish a provisional keyboard layout at the same
    // width. Restore its held point once, after the visible traversal settles;
    // width-change callbacks alone cannot place this return.
    private static void applyModalResume() {
        if (!pendingModalResume) return;
        if (semanticReflow == null || pendingVerse > 0 || pendingPlace) {
            pendingModalResume = false;
            return;
        }
        if (suppressed || dialog == null || !dialog.isShowing() || !placementLayoutReady()) return;
        pendingModalResume = false;
        applySemanticReflow();
    }

    // Touch ownership belongs to the ScrollView, including its padding and
    // sticker children. Merely touching or selecting text is not a scroll.
    private static final class ReaderScrollIntent {
        int pointer = -1;
        private float startY;
        private boolean dragging;

        void begin(int id, float y) { pointer = id; startY = y; dragging = false; }
        void replace(int id, float y) { pointer = id; startY = y; }
        void end() { pointer = -1; dragging = false; }

        boolean move(float y, int slop) {
            return pointer >= 0 && !dragging && Math.abs(y - startY) > slop;
        }

        void acquired() { dragging = true; }
    }

    private static boolean readerScrollStarted() {
        // Cold/explicit placement retains its existing priority until applied.
        if (pendingVerse > 0 || pendingPlace) return false;
        clearSemanticReflow();
        pendingReflowFrac = -1f;
        pendingReflowVerse = 0;
        placedAtMs = 0;
        pendingFrac = -1f;
        pendingRestoreVerse = 0;
        UI.removeCallbacks(clearOwnScroll);
        ownScroll = false;
        lastOwnScrollY = -1;
        return true;
    }

    // The text's width when the reflow was armed. A frame that brings the
    // width back to it before the text has laid out at any other width
    // leaves nothing to reflow, and the reflow is dropped (setFrame).
    private static int pendingReflowFromW = 0;

    // Last known scroll fraction, updated on every scroll change.
    private static volatile float lastFrac = 0f;

    // lastAnchor is {verse, within, frac} as of the last scroll the reader or
    // a placement made (anchorAt; verse 0 at the top of the chapter or above
    // verse 1's number), read by the Go side when it persists the reading
    // position (getScrollAnchor). One array, replaced whole on the UI thread,
    // so a read from another thread never mixes two scrolls.
    private static volatile float[] lastAnchor = {0f, 0f, 0f};

    // Set while OUR code drives scrollTo, so the scroll listener can tell a
    // restore/follow-scroll from a reader gesture (a reader gesture disarms
    // pendingFrac and schedules a position save). NOTE: ViewTreeObserver's
    // OnScrollChangedListener fires on the NEXT traversal, not synchronously
    // inside scrollTo — so ownScroll must stay latched for a short window AFTER a
    // programmatic scroll (endOwnScroll), or the async callback lands with
    // ownScroll already cleared and our own follow-scroll is misread as a reader
    // gesture (spuriously raising the "Follow narration" pill).
    private static boolean ownScroll = false;
    private static final Runnable clearOwnScroll = new Runnable() {
        @Override public void run() { ownScroll = false; }
    };
    // The Y of the last programmatic scrollTo. The 200ms ownScroll window can
    // expire before the async listener fires when the UI thread is throttled
    // (screen off / doze) — verified live: a lock-screen +15 skip's follow-scroll
    // was misread as a reader gesture and raised the pill. Position-compare is
    // timing-independent: scrollTo lands exactly on its target, so a callback at
    // that Y is ours. (A reader gesture landing on the same pixel just skips one
    // suspend — harmless.)
    private static int lastOwnScrollY = -1;

    // Quiet-timer for "scroll ended": Android has no deceleration-end callback
    // on ScrollView, so each scroll change re-arms a short timer and the save
    // fires when the view has been still for a beat.
    private static long readingIntent, nextReadingIntent, scrollIdleIntent;
    private static final Runnable scrollIdle = new Runnable() {
        @Override public void run() {
            if (pendingVerse > 0 || pendingPlace || scrollIdleIntent == 0) return;
            nativeScrolled(lastFrac, scrollIdleIntent);
        }
    };

    // The scheduled scroll event keeps the installed page's intent, not the
    // newer request that may already be waiting on the UI queue.
    public static void setReadingIntent(final long intent) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (nextReadingIntent != intent) UI.removeCallbacks(scrollIdle);
                nextReadingIntent = intent;
            }
        });
    }

    // Called from native (any thread). Selection/menu action chosen by the
    // reader; text is the exact selected substring, lo/hi its verse span
    // resolved against the Spanned's verse index (verseAtOffset; 0,0 when the
    // index has nothing for it) — position, not text, decides which verses a
    // share or cross-reference cites. heading is true when the whole
    // selection lies in a publisher's heading (headingSelectionVerse), and lo
    // and hi are then the verse below it. lead is the selection's place in
    // verse lo (selectionLead), null when there is none
    // (docs/SELECTION_OFFSET.md). book and chapter are the chapter the text
    // holds (textBook, textChapter), null and 0 before the first chapter lands.
    private static native void nativeSelectionAction(String action, String text, int lo, int hi, boolean heading,
                                                     String lead, String book, int chapter);
    // Called on the UI thread after the reader's scroll has been idle ~200ms.
    private static native void nativeScrolled(float frac, long intent);
    private static native void nativeNoteEntryDismiss(long owner);
    private static native void nativeNoteEntryChanged(long owner, byte[] text);
    private static native void nativeNoteEntryKeyboard(long owner, float pixels);

    public static void noteEntryShow(long owner, byte[] initial, byte[] placeholder,
                                     int textColor, int hintColor, int background, int border,
                                     float textPx, float scale) {
        BtNoteEntry.show(owner, initial, placeholder, textColor, hintColor, background, border, textPx, scale);
    }

    public static void noteEntryFrame(long owner, int x, int y, int width, int height) {
        BtNoteEntry.frame(owner, x, y, width, height);
    }

    public static void noteEntryHide(long owner) { BtNoteEntry.hide(owner); }

    public static void noteEntryFocus(long owner, boolean focus) { BtNoteEntry.focus(owner, focus); }

    static void composeDismiss(long owner) { nativeNoteEntryDismiss(owner); }
    static void composeChanged(long owner, byte[] value) { nativeNoteEntryChanged(owner, value); }
    static void composeKeyboard(long owner, float pixels) { nativeNoteEntryKeyboard(owner, pixels); }
    static int[] composeOrigin() { return windowContentOrigin(); }

    // The soft keyboard's on-screen overlap in RAW PIXELS, 0 when hidden. Not dp
    // and not Fyne units — those two differ (a dp is dpi/160, a Fyne unit is a
    // point at dpi/72), and conflating them is what made the lift overshoot; the
    // Go side converts with the live canvas scale.
    // Feeds the Go-side goto picker so its bottom verse row lifts to sit on the
    // keyboard — the Android twin of iOS's bibleTextKeyboardChanged. Observed
    // rather than adjustResize'd ON PURPOSE: resizing the canvas under the IME
    // flips the live smallest-dimension tablet test on landscape tablets and
    // layoutWatcher thrashes the whole window mid-keystroke (reviewed, reverted
    // 2026-08-11). This feed touches nothing but a number. (The canvas's SIZE,
    // which that test reads, never changes for the keyboard; its interactive
    // area does, through the driver's own inset read — the system-window
    // insets count the keyboard, this window being adjust-resize — which
    // installKeyboardWatcher keeps current.)
    private static native void nativeKeyboardChanged(float overlapPx);
    // Called on the UI thread with the overlay's content width in dp whenever
    // it changes: the width the Go side chooses the reading page from
    // (reading_page.go). A page that changes comes back as a new setStyle and
    // setHtml, which is the only way the paragraph grammar can change.
    private static native void nativeReadingWidthChanged(float widthDp);
    // Called on the UI thread when the reader scrolls by hand during read-along
    // (suspends follow) and when they tap the "Follow narration" pill (resumes it).
    private static native void nativeReadAlongUserScrolled();
    private static native void nativeReadAlongFollowTapped();
    // The note sticker's verbs, all fired on the UI thread by the
    // sticker's own controls; each dispatches to the SAME Go verb the iOS
    // sticker calls (reading_android_export.go / reading_jni_android.c).
    private static native void nativeNoteNextTapped();
    private static native void nativeNoteHidden();
    private static native void nativeNoteDeleted();
    private static native void nativeNoteRestored();
    // The KEYED verb (notes_action.go): verb 1 = Restore; key = the group the
    // pressed band pill belongs to. The un-keyed natives above stay for the
    // sticker's own controls.
    private static native void nativeNoteAction(int verb, int key);
    // Called on the UI thread with the full URL of a shared bibletext.co.uk
    // link the user tapped (App Links). Go decides whether it is a passage
    // link and ignores anything else.
    private static native void nativeOpenedLink(String url);

    // deliverLaunchLink hands Go the shared link this activity was launched
    // from, if any. Android delivers an App Link as the launch Intent, so a
    // COLD tap (the common case — the app usually isn't running) is read here.
    //
    // consumed guards against re-delivery: init() runs again on things like a
    // configuration change, and re-reading the same Intent would yank the
    // reader back to the shared verse after they had navigated away.
    //
    // A tap while the app IS running arrives at onNewIntent, which the patched
    // GoNativeActivity (patches/fyne-2.7.4-android-newintent.patch) forwards to
    // onNewIntent below by reflection — WARM links are honoured now, not just
    // cold launches. singleTop (see the manifest) is what makes the running
    // activity receive it instead of a second instance being created.
    // Whether to offer writing a note. Set from Go on every reading-view build,
    // the same way aiOn gates the Study with AI item.
    // openInBrowser hands a shared link back out. A bare ACTION_VIEW would
    // resolve straight back to THIS app — we claim these links — so the default
    // browser is resolved and named explicitly. The probe URL is a generic https
    // one so the resolve cannot match our own filters.
    public static void openInBrowser(final String url) {
        final Activity act = activity;
        if (act == null || url == null || url.isEmpty()) return;
        act.runOnUiThread(new Runnable() { public void run() {
            try {
                android.content.pm.PackageManager pm = act.getPackageManager();
                android.content.Intent probe = new android.content.Intent(
                        android.content.Intent.ACTION_VIEW,
                        android.net.Uri.parse("https://example.invalid"));
                probe.addCategory(android.content.Intent.CATEGORY_BROWSABLE);
                android.content.pm.ResolveInfo ri = pm.resolveActivity(
                        probe, android.content.pm.PackageManager.MATCH_DEFAULT_ONLY);

                android.content.Intent go = new android.content.Intent(
                        android.content.Intent.ACTION_VIEW, android.net.Uri.parse(url));
                go.addCategory(android.content.Intent.CATEGORY_BROWSABLE);
                go.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK);
                if (ri != null && ri.activityInfo != null
                        && !act.getPackageName().equals(ri.activityInfo.packageName)) {
                    go.setPackage(ri.activityInfo.packageName);
                }
                act.startActivity(go);
            } catch (Throwable t) {
                // No browser, or the chooser refused: leaving the reader where
                // they are beats crashing over a link we chose not to open.
            }
        }});
    }

    public static boolean notesEnabled = true;
    public static void setNotesEnabled(boolean on) { notesEnabled = on; }

    private static boolean launchLinkConsumed = false;

    private static void deliverLaunchLink(final Activity act) {
        if (act == null || launchLinkConsumed) return;
        try {
            android.content.Intent it = act.getIntent();
            if (it == null || !android.content.Intent.ACTION_VIEW.equals(it.getAction())) return;
            android.net.Uri data = it.getData();
            if (data == null) return;
            launchLinkConsumed = true;
            nativeOpenedLink(data.toString());
        } catch (Throwable ignored) {
            // A malformed intent must never stop the reader from opening.
        }
    }

    /** onNewIntent receives a shared link tapped while the app is RUNNING —
     *  the warm half of link delivery, forwarded from the patched
     *  GoNativeActivity by reflection (so fyne's Java never needs a compile-
     *  time reference to this class). Same delivery as deliverLaunchLink, but
     *  no consumed latch: every distinct tap deserves a delivery. */
    public static void onNewIntent(final android.content.Intent it) {
        try {
            if (it == null || !android.content.Intent.ACTION_VIEW.equals(it.getAction())) return;
            android.net.Uri data = it.getData();
            if (data == null) return;
            nativeOpenedLink(data.toString());
        } catch (Throwable ignored) {
            // A malformed intent must never disturb the running reader.
        }
    }

    private BtBridge() {}

    // setAIEnabled mirrors the app's Settings → Assistant choice; called from Go
    // on init and on change (from the Go/JNI thread — the volatile on aiEnabled
    // makes the write visible to the UI thread's onCreateActionMode read).
    public static void setAIEnabled(boolean on) { aiEnabled = on; }
    public static void setAskEnabled(boolean on) { askEnabled = on; }

    // The reading palette, as last pushed by setStyle — the study popup below
    // draws itself in it, so it belongs to the page it floats over.
    private static int lastTextColor = 0xFF000000, lastPaperColor = 0xFFFFFFFF;
    // The study popup while it is up, so something other than its own rows can
    // close it (dismissStudyPopup). UI thread only.
    private static android.widget.PopupWindow studyPopup;

    // studyPopupStale is the decision setStyle takes the popup down on: its
    // card and rows were filled from the palette at the moment it opened, so a
    // push of any other text or paper colour — a light/dark change above all,
    // which re-renders the page beneath it — would leave it floating in the
    // old one: a parchment card over the dark page, or a dark one over
    // parchment. The popup is closed rather than recoloured in place: it is a
    // two-level choice on a selection the re-render has just replaced, and
    // the reader asks again from the new selection in the new palette.
    static boolean studyPopupStale(int oldText, int oldPaper, int newText, int newPaper) {
        return oldText != newText || oldPaper != newPaper;
    }

    // dismissStudyPopup closes the study popup if it is up. UI thread only.
    private static void dismissStudyPopup() {
        android.widget.PopupWindow pw = studyPopup;
        studyPopup = null;
        if (pw != null && pw.isShowing()) {
            try { pw.dismiss(); } catch (Throwable ignored) {}
        }
    }
    // Material list-item metrics for the study popup, in dp.
    private static final int STUDY_ROW_H = 48, STUDY_ROW_PAD_X = 16, STUDY_ROW_MIN_W = 196,
                             STUDY_CARD_PAD_Y = 8, STUDY_EDGE = 8, STUDY_GAP = 4;

    // showStudyPopup presents the study verbs (Explain / Analyze context /
    // Analyze translation / Compare perspectives) as
    // a popup at the selection — the inline "Study with AI" bar item's second
    // level (a floating toolbar cannot nest a real SubMenu inline). It used to
    // be a PopupMenu on a 1px anchor, which went wrong twice: PopupMenu shrinks
    // to the space BELOW its anchor and scrolls rather than flipping above, and
    // measures that space against the overlay window — which ends at the tab
    // bar — so a selection in the lower half clipped the last item; and it
    // took the overlay Dialog's theme, a white card over the dark reading
    // page. This popup is a Material-shaped list drawn in the reading palette,
    // placed below the selection's line when it fits and above it when it
    // does not, and kept inside the overlay either way.
    private static void showStudyPopup(final ActionMode mode, final String sel, int selEnd,
                                       final int selLo, final int selHi, final boolean selHeading,
                                       final String selLead, final String selBook, final int selChapter) {
        if (activity == null || root == null || text == null) return;
        float ax = 0; int lineTop = 0, lineBottom = 0;
        Layout lay = text.getLayout();
        if (lay != null && selEnd >= 0) {
            int line = lay.getLineForOffset(selEnd);
            // Layout coordinates exclude the view's padding; the view draws the
            // layout shifted by it. With the phone page's 10dp that error was
            // invisible, but the reporter page's centred column insets the text
            // by a large fraction of the width (applyReadingPadding) and the
            // popup would open that far to the left of the selection.
            ax = drawnHorizontal(lay, line, selEnd) + text.getTotalPaddingLeft()
                    + text.getLeft() - scroll.getScrollX();
            lineTop = lay.getLineTop(line) + text.getTotalPaddingTop()
                    + text.getTop() - scroll.getScrollY();
            lineBottom = lay.getLineBottom(line) + text.getTotalPaddingTop()
                    + text.getTop() - scroll.getScrollY();
        }

        final android.widget.LinearLayout list = new android.widget.LinearLayout(activity);
        list.setOrientation(android.widget.LinearLayout.VERTICAL);
        android.graphics.drawable.GradientDrawable card = new android.graphics.drawable.GradientDrawable();
        card.setColor(lastPaperColor);
        card.setCornerRadius(dp(4));
        list.setBackground(card);
        list.setElevation(dp(8));
        list.setPadding(0, dp(STUDY_CARD_PAD_Y), 0, dp(STUDY_CARD_PAD_Y));

        final android.widget.PopupWindow pw = new android.widget.PopupWindow(list,
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT, true);
        // Held while it is up (dismissStudyPopup), and let go however it
        // closes — a row, an outside tap, Back, or a palette change.
        dismissStudyPopup();
        studyPopup = pw;
        pw.setOnDismissListener(new android.widget.PopupWindow.OnDismissListener() {
            @Override public void onDismiss() {
                if (studyPopup == pw) studyPopup = null;
            }
        });
        pw.setOutsideTouchable(true);
        // A transparent window background so outside taps dismiss; the card
        // itself carries the paper colour and the shadow.
        pw.setBackgroundDrawable(new android.graphics.drawable.ColorDrawable(0));
        pw.setElevation(dp(8));

        android.util.TypedValue ripple = new android.util.TypedValue();
        activity.getTheme().resolveAttribute(android.R.attr.selectableItemBackground, ripple, true);
        // The study verbs, in the order every surface offers them (aiStudyVerbs
        // on the Go side, which a source test holds this list to).
        String[][] items = {{"Explain", "explain"}, {"Analyze context", "context"},
                            {"Analyze translation", "translation"},
                            {"Compare perspectives", "compare"},
                            {"Ask a question…", "ask"}};
        for (String[] it : items) {
            final String action = it[1];
            if ("ask".equals(action) && !askEnabled) continue;
            TextView row = new TextView(activity);
            row.setText(it[0]);
            row.setTextColor(lastTextColor);
            row.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 16);
            row.setPadding(dp(STUDY_ROW_PAD_X), 0, dp(STUDY_ROW_PAD_X), 0);
            row.setMinHeight(dp(STUDY_ROW_H));
            row.setMinWidth(dp(STUDY_ROW_MIN_W));
            row.setGravity(android.view.Gravity.CENTER_VERTICAL);
            if (ripple.resourceId != 0) row.setBackgroundResource(ripple.resourceId);
            row.setOnClickListener(new View.OnClickListener() {
                @Override public void onClick(View v) {
                    pw.dismiss();
                    try { mode.finish(); } catch (Throwable ignored) {}
                    nativeSelectionAction(action, sel, selLo, selHi, selHeading, selLead, selBook, selChapter);
                }
            });
            list.addView(row, new android.widget.LinearLayout.LayoutParams(
                    android.widget.LinearLayout.LayoutParams.MATCH_PARENT,
                    android.widget.LinearLayout.LayoutParams.WRAP_CONTENT));
        }

        list.measure(View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED),
                     View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
        int w = list.getMeasuredWidth(), h = list.getMeasuredHeight();
        int rootW = root.getWidth(), rootH = root.getHeight();
        int edge = dp(STUDY_EDGE), gap = dp(STUDY_GAP);
        int x = Math.max(edge, Math.min((int) ax, rootW - w - edge));
        int y = lineBottom + gap;
        if (y + h > rootH - edge) {
            y = lineTop - gap - h;                       // above the selection's line
            if (y < edge) y = Math.max(edge, rootH - h - edge); // nowhere fits: pin inside
        }
        pw.showAtLocation(root, android.view.Gravity.NO_GRAVITY, x, y);
    }

    /**
     * init stores the activity and builds the view lazily on the UI thread.
     * Called on every RunNative init AND whenever the activity changes: Android
     * recreates the activity (rotation, background→foreground), and a Dialog
     * cached against the destroyed activity's window token throws
     * BadTokenException on show(). So when a new activity arrives, tear the old
     * Dialog down and rebuild against the live one; the Go afterRebuild re-pushes
     * the frame + visibility, so we don't auto-show here.
     */
    // Last keyboard overlap reported, to fire the native callback only on change.
    private static float lastImePx = -1f;

    /**
     * Watch the soft keyboard's height on the ACTIVITY window (the window the
     * IME attaches to when a Fyne field focuses) and report its overlap in RAW
     * PIXELS — see the body comment: converting to dp here is exactly the bug.
     * API 30+ only: that is where WindowInsets delivers the IME type regardless
     * of softInputMode. Older releases keep the status quo (no lift) — the
     * alternative, adjustResize, breaks landscape tablets (see
     * nativeKeyboardChanged). The listener passes the insets through to the
     * platform handler, so NativeActivity's own inset processing is untouched,
     * and asks the decor for a layout pass on every change, which is where
     * Fyne's driver reads the insets (see the body).
     */
    private static void installKeyboardWatcher(final Activity act) {
        if (act == null || android.os.Build.VERSION.SDK_INT < 30) return;
        final android.view.View decor = act.getWindow().getDecorView();
        decor.setOnApplyWindowInsetsListener(new android.view.View.OnApplyWindowInsetsListener() {
            @Override
            public android.view.WindowInsets onApplyWindowInsets(android.view.View v, android.view.WindowInsets insets) {
                try {
                    // RAW PIXELS. Do not convert to dp here: Fyne's unit is a
                    // POINT (pixelsPerPt = dpi/72), not an Android dp (dpi/160),
                    // so a dp value read as Fyne units overstates the lift by
                    // ~2.2x. The Go side divides by the live canvas scale, the
                    // same px<->unit conversion pushChapterHTML already uses.
                    float px = insets.getInsets(android.view.WindowInsets.Type.ime()).bottom;
                    BtNoteEntry.activityKeyboard(act, px);
                    if (px != lastImePx) {
                        lastImePx = px;
                        nativeKeyboardChanged(px);
                        // Fyne reads the window's insets in one place, the
                        // decor's layout pass (GoNativeActivity.updateLayout,
                        // from an OnLayoutChangeListener), and the
                        // system-window insets it reads there count a raised
                        // keyboard as the bottom inset, this window being
                        // adjust-resize (NativeActivity's own setting): on
                        // the Android 15 emulator, 883 px up against 63 down.
                        // The canvas is laid out above the keyboard by
                        // whichever pass runs while it is up. On that Android
                        // the decor keeps its full height under the keyboard
                        // (a window targeting API 35 or later is drawn
                        // edge-to-edge), so the keyboard's departure arrives
                        // as this dispatch and brings no pass of its own. The
                        // one pass near it, the driver hiding its EditText,
                        // races the IME's inset update, and when it ran first
                        // the driver read the keyboard still in and the app
                        // stayed laid out at keyboard height until the
                        // activity was shown afresh. Asking for the pass here
                        // lays the decor out in this same traversal, with the
                        // insets as they now are; on a release that lays the
                        // decor out for the keyboard by itself (none was
                        // measured) the request coalesces into that pass.
                        v.requestLayout();
                    }
                } catch (Throwable ignored) {}
                return v.onApplyWindowInsets(insets);
            }
        });
    }

    // ─── The reading faces ───────────────────────────────────────────────────
    //
    // Scripture is set in the face the app ships, not in the platform's serif,
    // so a reader sees the same page here as on every other surface. Go writes
    // the files into <package>/no_backup/bibletext/fonts before the bridge
    // comes up (reading_fonts_android.go); getNoBackupFilesDir() is the same
    // root from this side.
    //
    // A FAMILY, not one face. The chapter markup uses <b> for verse numbers and
    // footnote keys and <i> for the Psalm title, and a Typeface built from a
    // single file leaves the platform to fake both — a smeared bold and a
    // mechanical slant. Building the family needs API 29, so below that the
    // platform serif is kept: today's look, rather than a worse one.
    //
    // The Hebrew rides as a FALLBACK inside the family. The reading face has no
    // Hebrew at all, and without this a footnote quoting it would fall to
    // whatever the system supplies, which is the borrowing this replaces.
    private static android.graphics.Typeface readingFace;
    private static boolean readingFaceTried;

    private static android.graphics.Typeface readingTypeface() {
        if (readingFaceTried) return readingFace;
        readingFaceTried = true;
        if (activity == null || android.os.Build.VERSION.SDK_INT < 29) return null;
        try {
            java.io.File dir = new java.io.File(activity.getNoBackupFilesDir(), "bibletext/fonts");
            java.io.File reg = new java.io.File(dir, "Junicode-Regular.ttf");
            if (!reg.isFile()) return null;
            android.graphics.fonts.FontFamily.Builder fam =
                new android.graphics.fonts.FontFamily.Builder(
                    new android.graphics.fonts.Font.Builder(reg).build());
            String[][] cuts = {
                {"Junicode-Italic.ttf", "400", "1"},
                {"Junicode-Bold.ttf", "700", "0"},
                {"Junicode-BoldItalic.ttf", "700", "1"},
            };
            for (String[] c : cuts) {
                java.io.File f = new java.io.File(dir, c[0]);
                if (!f.isFile()) continue;
                fam.addFont(new android.graphics.fonts.Font.Builder(f)
                    .setWeight(Integer.parseInt(c[1]))
                    .setSlant(c[2].equals("1")
                        ? android.graphics.fonts.FontStyle.FONT_SLANT_ITALIC
                        : android.graphics.fonts.FontStyle.FONT_SLANT_UPRIGHT)
                    .build());
            }
            android.graphics.Typeface.CustomFallbackBuilder b =
                new android.graphics.Typeface.CustomFallbackBuilder(fam.build());
            java.io.File heb = new java.io.File(dir, "EzraSIL-Regular.ttf");
            if (heb.isFile()) {
                b.addCustomFallback(new android.graphics.fonts.FontFamily.Builder(
                    new android.graphics.fonts.Font.Builder(heb).build()).build());
            }
            readingFace = b.build();
        } catch (Throwable t) {
            // Any failure keeps the platform serif. A reading pane that draws
            // in the wrong face is a blemish; one that throws is a blank page.
            readingFace = null;
        }
        return readingFace;
    }

    public static void init(final Activity act) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (activity == act && dialog != null) return;
                parkRecreatedReading();
                if (dialog != null) {
                    try { dialog.dismiss(); } catch (Throwable ignored) {}
                }
                clearSemanticReflow();
                // A recreated activity is a fresh window; ask again.
                extendIntoTheCutout(act);
                applySystemBars(act);
                dialog = null;
                root = null;
                scroll = null;
                content = null;
                text = null;
                followBtn = null;
                // The note sticker's views and band belonged to the destroyed
                // Dialog; reset the CACHED TUPLE too, or the re-pushed setNote
                // after recreation would compare equal and never rebuild them
                // (the read-along reset's lesson).
                noteView = null;
                notePillView = null;
                noteBandSpan = null;
                noteText = null;
                noteWho = null;
                notePill = false;
                noteNextable = false;
                noteAnchorVerse = 0;
                frameW = 1;
                frameH = 1;
                // wantShown/suppressed are re-asserted by the Go side after the
                // rebuild (notifyReadingOverlay / show/hide), so start neutral.
                wantShown = false;
                suppressed = false;
                // Read-along spans/index belonged to the destroyed view; reset. The
                // Go controller re-drives highlight/pill on the next audio tick.
                raSpan = null;
                raVerse = RA_NONE;
                raActive = false;
                raFollowing = true;
                followWanted = false;
                verseNums = new int[0];
                verseStarts = new int[0];
                verseEnds = new int[0];
                contentEnd = 0;
                contentStart = 0;
                titleStart = titleEnd = -1;
                pendingReflowFrac = -1f;
                pendingReflowVerse = 0;
                placedAtMs = 0;
                readingIntent = nextReadingIntent = scrollIdleIntent = 0;
                UI.removeCallbacks(scrollIdle);
                activity = act;
                BtNoteEntry.init(act);
                installKeyboardWatcher(act);
                deliverLaunchLink(act);

                if (lifecycleCallbacks == null && act != null) {
                    lifecycleCallbacks = new Application.ActivityLifecycleCallbacks() {
                        @Override public void onActivityCreated(Activity a, android.os.Bundle b) {}
                        @Override public void onActivityStarted(Activity a) {}
                        @Override public void onActivityResumed(Activity a) {}
                        @Override public void onActivityPaused(Activity a) {}
                        @Override public void onActivityStopped(Activity a) {}
                        @Override public void onActivitySaveInstanceState(Activity a, android.os.Bundle b) {}
                        @Override public void onActivityDestroyed(final Activity a) {
                            UI.post(new Runnable() {
                                @Override public void run() {
                                    if (activity == a) {
                                        parkRecreatedReading();
                                        if (dialog != null) {
                                            try { dialog.dismiss(); } catch (Throwable ignored) {}
                                        }
                                        dialog = null;
                                        root = null;
                                        scroll = null;
                                        content = null;
                                        text = null;
                                        followBtn = null;
                                        raSpan = null;
                                        noteView = null;
                                        notePillView = null;
                                        noteBandSpan = null;
                                        BtNoteEntry.destroy(a);
                                        activity = null;
                                    }
                                }
                            });
                        }
                    };
                    act.getApplication().registerActivityLifecycleCallbacks(lifecycleCallbacks);
                }

                ensureView();
            }
        });
    }

    private static void ensureView() {
        if (text != null) return;

        // A long press on text that is already selected starts a DRAG of it
        // (Editor.performLongClick -> View.startDragAndDrop), with a shadow the
        // framework builds by measuring the selected text on its own. On some
        // phones that shadow measures zero wide or high, and startDragAndDrop
        // throws IllegalStateException("Drag shadow dimensions must be
        // positive") out of the long-press callback, which nothing catches:
        // Play's vitals recorded it on 1.2.11, a Vivo phone on Android 14.
        // startDragAndDrop is final, so the long press is where it can be
        // held: that one exception ends the long press rather than the app,
        // and the selection and its menu stay as they were. Any other
        // exception from the long press still surfaces. A drag dragAsRead
        // starts measures its own shadow first and never reaches it.
        text = new TextView(activity) {
            @Override public boolean performLongClick() {
                try {
                    return super.performLongClick();
                } catch (IllegalStateException e) {
                    if (String.valueOf(e.getMessage()).contains("Drag shadow")) {
                        return true;
                    }
                    throw e;
                }
            }
            // Copy, from the floating toolbar or a keyboard shortcut, gives the
            // reader the text as read (readerText): the word gaps of a heading
            // or the title come back as the spaces they are
            // (keepHeadingsRagged), and a paragraph's direction mark is left
            // behind (PARA_LTR_MARK), with the bold and italic kept as the
            // platform's Copy keeps them (copyAsRead). Any other selection is
            // left to the platform's own Copy, untouched.
            @Override public boolean onTextContextMenuItem(int id) {
                if (id == android.R.id.copy && copyAsRead()) return true;
                return super.onTextContextMenuItem(id);
            }
            // The offsets under a touch's fingers, for the long press that
            // may follow (dragAsRead), read from the events the platform
            // reads its own from, before the view handles them; and cleared
            // where the platform clears its own (resetTouchOffsets).
            @Override public boolean onTouchEvent(android.view.MotionEvent ev) {
                noteTouch(this, ev);
                return super.onTouchEvent(ev);
            }
            // Capture against the old layout before TextView can rebuild it
            // for a different measured width. Ordinary same-width measures do
            // not pin a semantic target while a reader gesture is in progress.
            @Override protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
                boolean active = this == text && dialog != null && dialog.isShowing() && !suppressed;
                int previousWidth = getMeasuredWidth();
                int incomingWidth = android.view.View.MeasureSpec.getSize(widthMeasureSpec);
                if (active && previousWidth > 0 && incomingWidth > 0 && incomingWidth != previousWidth)
                    captureSemanticReflow();
                super.onMeasure(widthMeasureSpec, heightMeasureSpec);
            }
            // Even a same-bounds measure can finish a cold saved placement.
            @Override protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
                super.onLayout(changed, left, top, right, bottom);
                if (pendingPlace) applyPendingScroll();
            }
            // TextView's configuration callback closes the selection toolbar
            // and collapses its range before the replacement page can map it.
            // Carry only this visible view's current range across that callback;
            // the later chapter import still applies its own reflow guards.
            @Override protected void onConfigurationChanged(android.content.res.Configuration config) {
                boolean active = this == text && dialog != null && dialog.isShowing() && !suppressed;
                if (active) captureSemanticReflow();
                String selectedPage = active ? getText().toString() : null;
                int selectedStart = active ? getSelectionStart() : -1;
                int selectedEnd = active ? getSelectionEnd() : -1;
                int selectedContentEnd = contentEnd;
                String selectedBook = textBook;
                int selectedChapter = textChapter;
                super.onConfigurationChanged(config);
                boolean sameChapter = selectedBook != null && selectedBook.equals(textBook)
                        && selectedChapter > 0 && selectedChapter == textChapter;
                int[] kept = BtReadingReflow.selection(active && this == text && dialog != null
                                && dialog.isShowing() && !suppressed, sameChapter,
                        selectedPage, selectedContentEnd, selectedStart, selectedEnd,
                        getText(), contentEnd);
                if (kept != null && getText() instanceof Spannable) {
                    Selection.setSelection((Spannable) getText(), kept[0], kept[1]);
                }
            }
            @Override protected void onFocusChanged(boolean focused, int direction, Rect previous) {
                super.onFocusChanged(focused, direction, previous);
                if (!focused) resetTouchOffsets();
            }
            @Override protected void onTextChanged(CharSequence t, int start, int before, int after) {
                super.onTextChanged(t, start, before, after);
                resetTouchOffsets();
            }
            @Override protected void onAttachedToWindow() {
                super.onAttachedToWindow();
                resetTouchOffsets();
            }
            // From Android 13 the platform tells accessibility services that
            // selectable text it cannot edit takes no long click, unless a
            // long-click listener is set
            // (TextView.onInitializeAccessibilityNodeInfoInternal). The
            // view's listener below is there for the drag alone, so the node
            // says what the platform says without it. The reading text is
            // never editable, so being selectable is the whole of the
            // platform's test here. The actions that hand the selection to
            // another app are the view's own (processTextActions).
            @Override public void onInitializeAccessibilityNodeInfo(
                    android.view.accessibility.AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(info);
                if (Build.VERSION.SDK_INT >= 33 && isTextSelectable()) {
                    info.setLongClickable(false);
                    info.removeAction(android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction.ACTION_LONG_CLICK);
                }
                processTextActions(this, info);
            }
            // An accessibility action that hands the selection to another
            // app is performed here, with the text as read, and never by the
            // platform, which would send the view's own text.
            @Override public boolean performAccessibilityAction(int action, android.os.Bundle arguments) {
                if (action >= A11Y_PROCESS_TEXT_FIRST && action < A11Y_PROCESS_TEXT_END) {
                    return processTextAsRead(a11yProcessText.get(action));
                }
                return super.performAccessibilityAction(action, arguments);
            }
        };
        // An id, though nothing finds the view by it: the platform offers
        // other apps' text actions, Translate among them, in the toolbar and
        // as accessibility actions only on a view with one
        // (TextView.canProcessText). Each hands on the text as read
        // (handProcessTextAsRead, processTextActions).
        text.setId(View.generateViewId());
        // A drag from a long press gives the text as read, as Copy does:
        // dragAsRead starts the drag a long press inside the selection
        // starts. The drag is taken from a long-click listener, which runs
        // inside the view's own long press, so the press keeps the
        // platform's handling around it (its accessibility event and haptic
        // feedback, and the touch's lifting ignored after it), and where
        // dragAsRead declines the platform's long press runs as it did.
        // Setting the listener changes one thing outside the press, which
        // the view's onInitializeAccessibilityNodeInfo undoes: the
        // accessibility node of the text on Android 13 and later would
        // otherwise offer a long click.
        text.setOnLongClickListener(new View.OnLongClickListener() {
            @Override public boolean onLongClick(View v) {
                return dragAsRead();
            }
        });
        text.setFocusable(true);
        text.setFocusableInTouchMode(true);
        text.setText(" ", TextView.BufferType.SPANNABLE); // Editor needs content before selectable arms
        textBook = null; // no chapter until the next setHtml
        textChapter = 0;
        text.setTextIsSelectable(true);
        text.setLongClickable(true);
        text.setVerticalScrollBarEnabled(false);
        // NO_OP TextClassifier: with the default (async, network-y) classifier
        // the smart-selection round-trip must complete before the floating
        // toolbar is created, and that async continuation fails to raise the
        // toolbar in a WindowManager-added overlay window — the word selects
        // but no menu appears. NO_OP keeps selection synchronous so the toolbar
        // shows immediately. We don't need smart-selection for scripture anyway.
        // NO_OP also keeps out the actions a classifier suggests, a Translate
        // among them, from the toolbar and from the accessibility node: the
        // platform starts those with intents the classifier builds from the
        // view's own text, layout characters and all, past processTextAsRead
        // (TestAndroidReadingToolbarOffersOtherAppsTextActions).
        if (android.os.Build.VERSION.SDK_INT >= 26) {
            text.setTextClassifier(android.view.textclassifier.TextClassifier.NO_OP);
        }
        // Reading inset mirroring the iOS textContainerInset (14,10,14,10),
        // scaled by density on the Go side via setStyle padding args instead —
        // keep a sane default here.
        text.setCustomSelectionActionModeCallback(new ActionMode.Callback2() {
            @Override public boolean onCreateActionMode(ActionMode mode, Menu menu) {
                // Mirror the iOS selection menu: Study with AI leads, then the
                // Share pair, then Cross-references. Android's floating toolbar
                // can't show a SubMenu inline (only plain leaf items are eligible
                // for the visible bar) and it flattens SubMenus in the overflow —
                // so "Study with AI" is a PLAIN item pinned to the bar that opens
                // our own popup with the study actions (onActionItemClicked),
                // giving it the same lead position the iOS menu has. Keep Copy /
                // Select all; drop the system plain-text Share (ours, with the
                // reference, supersedes it) so there aren't two Shares.
                menu.removeItem(android.R.id.shareText);
                // Snapshot the volatile gate once so the menu is structurally
                // consistent even if it flips mid-build (read twice below).
                final boolean aiOn = aiEnabled;
                if (aiOn) {
                    MenuItem ai = menu.add(0, 200, 100, "Study with AI");
                    ai.setShowAsAction(MenuItem.SHOW_AS_ACTION_ALWAYS);
                    // Shown only while the selection holds a word of
                    // Scripture (studyOffered), here and each time the
                    // toolbar is prepared again (onPrepareActionMode).
                    ai.setVisible(studyOffered());
                }
                SubMenu sh = menu.addSubMenu(0, 201, 101, "Share");
                sh.add(0, 106, 0, "Share with citation");
                sh.add(0, 107, 1, "Share as image");
                sh.add(0, 108, 2, "Share as link");
                if (notesEnabled) sh.add(0, 109, 3, "Share with note");
                // Cross-references stays a plain root item: the toolbar may hoist
                // it inline after Study with AI when there's room (a bonus slot on
                // tablets), and when AI is off ("None") it takes Study with AI's
                // pinned inline slot ahead of Share — matching the iOS ordering.
                MenuItem xr = menu.add(0, 105, aiOn ? 102 : 100, "Cross-references");
                if (!aiOn) {
                    xr.setShowAsAction(MenuItem.SHOW_AS_ACTION_ALWAYS);
                }
                selectionMode = mode;
                return true;
            }
            // Each time the toolbar is prepared again, the items that hand
            // the selection to another app are given processTextAsRead
            // (handProcessTextAsRead), and Study with AI follows the
            // selection it then holds: hidden for one that holds no word of
            // Scripture, a heading's words or a verse number alone, shown
            // again once it takes a verse's words. Should a handle move the
            // selection without the toolbar being prepared again, choosing
            // the item asks once more (onActionItemClicked). Nothing else
            // here changes with the selection.
            @Override public boolean onPrepareActionMode(ActionMode mode, Menu menu) {
                handProcessTextAsRead(menu);
                MenuItem ai = menu.findItem(200);
                if (ai == null) return false;
                boolean show = studyOffered();
                if (ai.isVisible() == show) return false;
                ai.setVisible(show);
                return true;
            }
            @Override public boolean onActionItemClicked(ActionMode mode, MenuItem item) {
                int a = text.getSelectionStart(), b = text.getSelectionEnd();
                if (a < 0 || b < 0) return true;
                int s0 = Math.min(a, b), s1 = Math.max(a, b);
                // ONLY the app's own verbs from here down. System items
                // (Copy, Select all) and the Share submenu header must fall
                // through to the TextView's default handling FIRST — a
                // `return true` on any of them consumes the click and the
                // verb silently dies. Copy is therefore not clamped: it takes
                // the whole selection, apparatus included, exactly as the
                // Apple panes leave the system verbs unclamped, and takes it
                // as read — the view's onTextContextMenuItem hands it to
                // copyAsRead, which gives the gaps of a heading or the title
                // back as spaces and leaves a paragraph's direction mark
                // behind (readerText), keeping the bold and italic.
                int id = item.getItemId();
                boolean appItem = id == 200 || (id >= 105 && id <= 109);
                if (!appItem) return false;
                // Clamp the app's verbs to scripture (the Apple panes'
                // content-end contract): a selection wholly inside the
                // appended footnote section gets none of them — the
                // translators' words must never be dispatched or attributed
                // as scripture — and a straddling selection is cut at the
                // boundary. Clamped here, at click time, from the offsets the
                // selection holds when the item is chosen: handle drags and
                // Select all move them, and onPrepareActionMode only shows or
                // hides Study with AI as they move (studyOffered).
                int ce = contentEnd > 0 ? Math.min(contentEnd, text.getText().length()) : text.getText().length();
                if (s0 >= ce) {
                    mode.finish();
                    return true;
                }
                s1 = Math.min(s1, ce);
                // The same contract at the chapter's HEAD: a selection wholly
                // inside the Psalm superscription gets no app verbs, and one
                // straddling title and verse 1 is cut to the scripture half.
                if (s1 <= contentStart) { mode.finish(); return true; }
                s0 = Math.max(s0, contentStart);
                if (s1 <= s0) { mode.finish(); return true; }
                final String sel = readerText(text.getText(), s0, s1).toString();
                // The verse span and the lead, resolved NOW from the same offsets
                // the text was captured from (the popup below may collapse the
                // selection). A selection wholly inside a publisher's heading
                // is the verse below it, with no lead: it means the section
                // the heading introduces (headingSelectionVerse), where the
                // number before it named the verse above.
                final int headVerse = headingSelectionVerse(text.getText(), s0, s1);
                final boolean selHeading = headVerse > 0;
                final int selLo = selHeading ? headVerse : verseAtOffset(s0);
                final int selHi = selHeading ? headVerse : s1 > s0 ? verseAtOffset(s1 - 1) : selLo;
                final String selLead = selHeading ? null : selectionLead(text.getText(), s0);
                // And the chapter the text holds, with them: the reader's
                // chapter can move before the verb is chosen (narration
                // turns it when a chapter ends, with the popup up), and Go
                // reads the verses in this one.
                final String selBook = textBook;
                final int selChapter = textChapter;
                if (item.getItemId() == 200) {
                    // The inline "Study with AI": open our popup of the study
                    // actions, anchored at the selection. The selected text is
                    // captured NOW — opening the popup may collapse the selection
                    // and end the action mode. Not for a selection that holds no
                    // word of Scripture, should the item still stand for one
                    // the toolbar was not prepared again for.
                    if (!selectionHoldsScripture(text.getText(), s0, s1)) {
                        mode.finish();
                        return true;
                    }
                    showStudyPopup(mode, sel, s1, selLo, selHi, selHeading, selLead, selBook, selChapter);
                    return true;
                }
                String action;
                switch (item.getItemId()) {
                    case 105: action = "crossref"; break;
                    case 106: action = "share-cite"; break;
                    case 107: action = "share-image"; break;
                    case 108: action = "share-link"; break;
                    case 109: action = "share-link-note"; break;
                    default: return false; // submenu header (201) or system item
                }
                mode.finish();
                nativeSelectionAction(action, sel, selLo, selHi, selHeading, selLead, selBook, selChapter);
                return true;
            }
            @Override public void onDestroyActionMode(ActionMode mode) {
                if (selectionMode == mode) selectionMode = null;
            }
            @Override public void onGetContentRect(ActionMode mode, View view, Rect outRect) {
                super.onGetContentRect(mode, view, outRect);
            }
        });

        // requestChildRectangleOnScreen is how a focused selectable TextView
        // drags its cursor into view — and after setText the cursor sits at the
        // END, so the first window-focus pass could yank a freshly positioned
        // chapter to its last verse. The scroll listener would then interpret
        // the jump as a reader gesture and persist the end position. Every
        // intentional scroll uses scrollTo, so automatic bring-into-view must
        // be disabled.
        scroll = new ScrollView(activity) {
            private final ReaderScrollIntent readerTouch = new ReaderScrollIntent();

            @Override public boolean dispatchTouchEvent(android.view.MotionEvent event) {
                int action = event.getActionMasked();
                if (action == android.view.MotionEvent.ACTION_DOWN) {
                    readerTouch.begin(event.getPointerId(0), event.getY(0));
                } else if (action == android.view.MotionEvent.ACTION_POINTER_UP
                        && event.getPointerId(event.getActionIndex()) == readerTouch.pointer) {
                    int next = event.getActionIndex() == 0 ? 1 : 0;
                    if (next < event.getPointerCount()) readerTouch.replace(event.getPointerId(next), event.getY(next));
                    else readerTouch.end();
                }
                try {
                    return super.dispatchTouchEvent(event);
                } finally {
                    if (action == android.view.MotionEvent.ACTION_UP
                            || action == android.view.MotionEvent.ACTION_CANCEL) readerTouch.end();
                }
            }

            @Override public boolean onTouchEvent(android.view.MotionEvent event) {
                // This method receives child moves only once ScrollView has
                // intercepted them; dispatch above also saw the child's Down.
                if (event.getActionMasked() == android.view.MotionEvent.ACTION_MOVE) {
                    int index = event.findPointerIndex(readerTouch.pointer);
                    int slop = android.view.ViewConfiguration.get(getContext()).getScaledTouchSlop();
                    if (index >= 0 && readerTouch.move(event.getY(index), slop) && readerScrollStarted()) {
                        readerTouch.acquired();
                    }
                }
                return super.onTouchEvent(event);
            }

            @Override public boolean onGenericMotionEvent(android.view.MotionEvent event) {
                if (event.getActionMasked() == android.view.MotionEvent.ACTION_SCROLL
                        && event.getAxisValue(android.view.MotionEvent.AXIS_VSCROLL) != 0) readerScrollStarted();
                return super.onGenericMotionEvent(event);
            }

            @Override public boolean performAccessibilityAction(int action, android.os.Bundle args) {
                if (action == android.view.accessibility.AccessibilityNodeInfo.ACTION_SCROLL_FORWARD
                        || action == android.view.accessibility.AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD
                        || action == android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_UP.getId()
                        || action == android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_DOWN.getId()) {
                    readerScrollStarted();
                }
                return super.performAccessibilityAction(action, args);
            }

            @Override
            public boolean requestChildRectangleOnScreen(View child, Rect rectangle, boolean immediate) {
                return false;
            }
        };
        scroll.getViewTreeObserver().addOnPreDrawListener(
            new android.view.ViewTreeObserver.OnPreDrawListener() {
                @Override public boolean onPreDraw() {
                    applyModalResume();
                    return true;
                }
            });
        scroll.setFillViewport(true);
        scroll.setVerticalScrollBarEnabled(true);
        // The scroll's one child is a FrameLayout holding the TextView AND the
        // note sticker: a sticker inside the scrolled content rides
        // its anchor verse natively, with no per-scroll repositioning. The
        // TextView's own geometry (getLeft/getTop = 0) is unchanged, so the
        // study-popup anchor math and scrollRange() still hold.
        content = new FrameLayout(activity);
        content.addView(text, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT));
        // A cold Dialog can remain unattached until its Fyne frame arrives. Any
        // Handler/View.post retry queued before then may run before the first
        // measure, so the first real TextView layout is the durable liveness
        // signal for an arrival that is still waiting for verse geometry.
        text.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override public void onLayoutChange(View v, int l, int t, int r, int b,
                    int ol, int ot, int orr, int ob) {
                if (pendingVerse > 0) applyPendingScroll();
            }
        });
        // A real (or changed) WIDTH re-derives the sticker: the bubble wraps
        // its text at the content width, and the first refresh may have run
        // before any layout existed. Width only — the band itself changes the
        // HEIGHT on every refresh, and reacting to that would loop.
        content.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override public void onLayoutChange(View v, int l, int t, int r, int b,
                    int ol, int ot, int orr, int ob) {
                if ((r - l) != (orr - ol)) {
                    // The reading page is chosen from this width, on the Go
                    // side; a change of page re-pushes the chapter.
                    if (r > l && activity != null) {
                        float density = activity.getResources().getDisplayMetrics().density;
                        if (density > 0f) nativeReadingWidthChanged((r - l) / density);
                    }
                    // The reporter column is centred against this width, so it
                    // is re-derived here too — the same first-layout and
                    // rotation cases the sticker needs.
                    applyReadingPadding();
                    refreshNoteSticker();
                    applyPendingReflow();
                    replaceAfterWidth(r - l);
                }
            }
        });
        scroll.addView(content, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT));

        // The floating "Follow narration" pill, laid out bottom-centre over the
        // verses, hidden until read-along suspends follow. Semi-transparent rounded
        // ground, tap resumes following. Built once; colors set by setReadAlongColors.
        followBtn = new Button(activity);
        followBtn.setText("Follow narration");
        followBtn.setAllCaps(false);
        followBtn.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 15f);
        followBtn.setVisibility(View.GONE);
        followBtn.setElevation(8f);
        styleFollowBtn();
        followBtn.setOnClickListener(new View.OnClickListener() {
            @Override public void onClick(View v) { nativeReadAlongFollowTapped(); }
        });
        FrameLayout.LayoutParams fp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT);
        fp.gravity = Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL;
        fp.bottomMargin = dp(18);

        root = new FrameLayout(activity);
        root.addView(scroll, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        root.addView(followBtn, fp);

        dialog = new Dialog(activity, android.R.style.Theme_Translucent_NoTitleBar);
        dialog.setContentView(root);
        dialog.setCancelable(false); // BACK is forwarded to the activity, not consumed
        Window w = dialog.getWindow();
        w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        w.clearFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND);
        w.addFlags(WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL
                | WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN);
        WindowManager.LayoutParams lp = w.getAttributes();
        lp.gravity = Gravity.TOP | Gravity.START;
        lp.windowAnimations = 0;
        w.setAttributes(lp);
        // BACK on the overlay window drives the Fyne activity's back (nav/exit)
        // instead of dismissing the dialog.
        dialog.setOnKeyListener(new android.content.DialogInterface.OnKeyListener() {
            @Override public boolean onKey(android.content.DialogInterface d, int keyCode, KeyEvent e) {
                if (keyCode == KeyEvent.KEYCODE_BACK && e.getAction() == KeyEvent.ACTION_UP) {
                    activity.onBackPressed();
                    return true;
                }
                return false;
            }
        });

        scroll.getViewTreeObserver().addOnScrollChangedListener(
            new android.view.ViewTreeObserver.OnScrollChangedListener() {
                @Override public void onScrollChanged() {
                    // A hidden modal's layout/keyboard clamp is not reader input.
                    if (suppressed || pendingModalResume) return;
                    int range = Math.max(1, scrollRange());
                    int y = scroll.getScrollY();
                    lastFrac = clamp01((float) y / range);
                    // Resizing the Dialog can clamp the old absolute scrollY
                    // before the new-width restore runs. That is reflow, not a
                    // reader gesture; applyPendingReflow owns this traversal,
                    // and the position stays the one setFrame captured.
                    if (pendingReflowFrac >= 0) return;
                    if (pendingPlace) return;
                    float[] a = anchorAt(y);
                    lastAnchor = new float[]{a != null ? a[0] : 0f, a != null ? a[1] : 0f, lastFrac};
                    // Attaching and measuring a cold ScrollView can dispatch a
                    // scroll-change at y=0 even though no reader gesture occurred.
                    // An explicit arrival owns the first placement; keep it armed
                    // until applyPendingScroll resolves and consumes it.
                    if (pendingVerse > 0) return;
                    if (ownScroll) return;
                    if (lastOwnScrollY >= 0 && Math.abs(y - lastOwnScrollY) <= 2) {
                        return; // our own scrollTo arriving after the timed latch expired
                    }
                    // A reader gesture obsoletes any pending restore (frac and
                    // arrival verse alike), and the idle timer persists the new
                    // position once still.
                    lastOwnScrollY = -1;
                    clearSemanticReflow();
                    placedAtMs = 0;
                    pendingFrac = -1f;
                    pendingRestoreVerse = 0;
                    pendingVerse = 0;
                    UI.removeCallbacks(scrollIdle);
                    scrollIdleIntent = readingIntent;
                    UI.postDelayed(scrollIdle, 200);
                    // Read-along: a hand scroll while following suspends the
                    // follow (the highlight keeps tracking; the pill offers a way
                    // back). Fire once per suspension — iOS's gReadAlongUserLatch.
                    if (raActive && raFollowing) {
                        raFollowing = false;
                        nativeReadAlongUserScrolled();
                    }
                }
            });

        // The Dialog is not shown here — applyShow() shows it once a real frame
        // has arrived, so it never flashes at a 1×1 stub size.
    }

    private static int scrollRange() {
        View child = scroll.getChildAt(0);
        if (child == null) return 0;
        return Math.max(0, child.getHeight() - scroll.getHeight());
    }

    private static float clamp01(float f) { return f < 0 ? 0 : (f > 1 ? 1 : f); }

    // verseBand is where the verse at index i of the verse index stands in the
    // layout, {top, bottom}: from the top of the line its number is on to the
    // top of the line the next verse's number is on, or to the bottom of its
    // own last line where no verse follows or the next begins on its line.
    private static int[] verseBand(Layout lay, int i) {
        int top = lay.getLineTop(lay.getLineForOffset(verseStarts[i]));
        int bottom = i + 1 < verseNums.length ? lay.getLineTop(lay.getLineForOffset(verseStarts[i + 1])) : -1;
        if (bottom <= top) {
            int last = Math.max(verseStarts[i], verseEnds[i] - 1);
            bottom = lay.getLineBottom(lay.getLineForOffset(last));
        }
        if (bottom <= top) bottom = top + 1;
        return new int[]{top, bottom};
    }

    // anchorAt is the reading position when the view's top stands at scrollY:
    // {verse, within}, the verse whose number is the last at or before the top
    // line's first character (verseAtOffset's rule) and how far into its band
    // the top stands, 0 to 1. null at the top of the chapter, above verse 1's
    // number, and without a layout or a verse index.
    private static float[] anchorAt(int scrollY) {
        if (text == null || scrollY <= 0) return null;
        Layout lay = text.getLayout();
        if (lay == null || verseNums.length == 0) return null;
        int y = scrollY - text.getTop() - text.getTotalPaddingTop();
        if (y < 0) return null;
        int off = lay.getLineStart(lay.getLineForVertical(y));
        int idx = -1;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseStarts[i] > off) break;
            idx = i;
        }
        if (idx < 0) return null;
        int[] b = verseBand(lay, idx);
        return new float[]{verseNums[idx], clamp01((float) (y - b[0]) / (b[1] - b[0]))};
    }

    // anchorY is the scrollY that puts the top of the view within of the way
    // into verse's band, held to the scroll range, or -1 when the verse is not
    // in the index or there is no layout yet.
    private static int anchorY(int verse, float within) {
        if (text == null || scroll == null || verse <= 0) return -1;
        Layout lay = text.getLayout();
        if (lay == null) return -1;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseNums[i] != verse) continue;
            int[] b = verseBand(lay, i);
            int y = text.getTop() + text.getTotalPaddingTop() + b[0] + Math.round(clamp01(within) * (b[1] - b[0]));
            return Math.max(0, Math.min(y, scrollRange()));
        }
        return -1;
    }

    // THE SHARED NOTE SPACING SPEC — noteMetrics in notes_bubble.go, in dp.
    // These are not this file's numbers to choose: notes_spacing_spec_test.go
    // parses this line and fails if any of them leaves the Go table behind. Read
    // that comment for what each one means. NOTE_WHO_H is a RULE in the table
    // (ceil(whoSize x 1.27)); 14 is its value at this pane's 11sp who font.
    private static final int NOTE_GAP_ABOVE = 10, NOTE_GAP_BELOW = 10, NOTE_PAD = 12,
                             NOTE_WHO_H = 14, NOTE_WHO_GAP = 4, NOTE_TAIL = 9,
                             NOTE_TAIL_W = 18, NOTE_TAIL_X = 24,
                             NOTE_RADIUS = 10, NOTE_PILL_H = 28;
    // The pill's side padding and width floor — spec too (noteMetrics PillPadX /
    // PillMinW), and NOT NOTE_PAD: the pill is one line of chrome and wants more
    // air beside its text than a paragraph does. This pane had NOTE_PAD and no
    // floor at all, so a short label ("Note") made a visibly smaller pill here
    // than on the phone beside it.
    private static final int NOTE_PILL_PAD_X = 14, NOTE_PILL_MIN_W = 86;
    // NOT spec: the verb button's size, this platform's own touch target. The
    // verbs used to sit IN the card's vertical flow, so an 18sp glyph plus its
    // padding — not the spec — set the who row's height and pushed the byline
    // about 8dp lower than on every other surface. They float over the card now,
    // exactly as they do on iOS, macOS and the styled pane.
    private static final int NOTE_BTN = 30;
    // NOT spec either: how big the DRAWN bin is inside that 30dp target. iOS
    // sets 12.5 inside its own 30pt button and macOS 12 inside its 24; this
    // pane shares iOS's 30, so it takes iOS's 12.5 rounded to a whole dp — the
    // mark is the same drawing on all three, sized to each one's own thumb.
    private static final int NOTE_TRASH = 13;
    // How far below the top of the viewport an arrival lands. SPEC (Lead): four
    // surfaces each had their own — 12 and 16 on the Apple panes, 24 on the
    // styled pane, 16 here — so the same arrival sat at four different heights.
    private static final int NOTE_LEAD = 16;

    private static int dp(int v) {
        float d = activity != null ? activity.getResources().getDisplayMetrics().density : 2f;
        return Math.round(v * d);
    }

    // beginOwnScroll/endOwnScroll bracket a programmatic scrollTo. endOwnScroll
    // keeps the latch up briefly so the async OnScrollChangedListener that the
    // scroll triggers still sees ownScroll==true (see the field comment).
    private static void beginOwnScroll() {
        UI.removeCallbacks(clearOwnScroll);
        ownScroll = true;
    }
    private static void endOwnScroll() {
        UI.removeCallbacks(clearOwnScroll);
        UI.postDelayed(clearOwnScroll, 200);
    }

    // ownScrollTo is the ONLY way our code scrolls the view: it records the
    // target (the timing-independent guard) and brackets the timed latch.
    private static void ownScrollTo(int y) {
        int target = Math.max(0, Math.min(y, scrollRange()));
        lastOwnScrollY = target;
        beginOwnScroll();
        scroll.scrollTo(0, target);
        lastOwnScrollY = scroll.getScrollY();
        endOwnScroll();
    }

    // ---- Read-along (audio): highlight the narrated verse + the "Follow" pill ----

    private static void styleFollowBtn() {
        if (followBtn == null) return;
        GradientDrawable bg = new GradientDrawable();
        bg.setShape(GradientDrawable.RECTANGLE);
        bg.setCornerRadius(dp(19));
        bg.setColor(followBgColor);
        followBtn.setBackground(bg);
        followBtn.setTextColor(followFgColor);
        int px = dp(18), py = dp(8);
        followBtn.setPadding(px, py, px, py);
    }

    // buildVerseIndex records each verse's number and char span for the current
    // chapter's Spanned by scanning the verse-number SuperscriptSpans (Html.fromHtml
    // turns each <sup> into one), in document order. A verse's span runs from its
    // number through just before the next verse's number (or end of text) — number +
    // words, so the tint covers the whole verse, matching the iOS read-along range —
    // or through just before a publisher's heading between them (endBeforeHeading),
    // or through just before an omitted verse's mark between them (endAtMark).
    private static void buildVerseIndex(CharSequence cs) {
        verseNums = new int[0];
        verseStarts = new int[0];
        verseEnds = new int[0];
        contentEnd = cs != null ? cs.length() : 0;
        if (!(cs instanceof Spanned)) return;
        Spanned sp = (Spanned) cs;
        SuperscriptSpan[] sups = sp.getSpans(0, sp.length(), SuperscriptSpan.class);
        if (sups == null || sups.length == 0) return;
        int n = sups.length;
        int[] starts = new int[n];
        for (int i = 0; i < n; i++) starts[i] = sp.getSpanStart(sups[i]);
        Arrays.sort(starts);
        GapMarkSpan[] gaps = sp.getSpans(0, sp.length(), GapMarkSpan.class);
        int[] marks = new int[gaps == null ? 0 : gaps.length];
        for (int i = 0; i < marks.length; i++) marks[i] = sp.getSpanStart(gaps[i]);
        Arrays.sort(marks);
        int[] nums = new int[n];
        int[] ends = new int[n];
        int count = 0;
        for (int i = 0; i < n; i++) {
            int st = starts[i];
            int en = (i + 1 < n) ? starts[i + 1] : sp.length();
            int num = parseLeadingInt(sp, st, en);
            if (num <= 0) {
                // The only non-digit sup in the dialect is the footnote
                // section's sentinel: its start is the scripture/apparatus
                // boundary. First one wins (there is only one; being
                // defensive about a second costs nothing).
                if (st < contentEnd) contentEnd = st;
                continue;
            }
            nums[count] = num;
            starts[count] = st;
            ends[count] = endBeforeHeading(sp, st, endAtMark(marks, st, en));
            count++;
        }
        verseNums = Arrays.copyOf(nums, count);
        verseStarts = Arrays.copyOf(starts, count);
        verseEnds = Arrays.copyOf(ends, count);
        contentStart = count > 0 ? verseStarts[0] : 0;
    }

    // endAtMark: where a verse whose number starts at `st` ends, given the next
    // number at `en` and the sorted starts of the omitted verses' marks — at the
    // first mark between the two, or at `en`. The mark ("[21]") stands for the
    // hole and belongs to no verse, so the narration of the verse before it
    // leaves it bare, as the Apple panes' does (btIOSBuildVerseIndex,
    // btMacReadAlongRange); the verse after it starts at its own number. The
    // mark stands in the next verse's paragraph, after any heading before it,
    // so endBeforeHeading still finds a heading wholly before it.
    private static int endAtMark(int[] marks, int st, int en) {
        for (int m : marks) {
            if (m >= en) break;
            if (m > st) return m;
        }
        return en;
    }

    // endBeforeHeading: where a verse whose number starts at `st` ends, given the
    // next number at `en` — at `en`, or at the start of the first publisher's
    // heading between the two. A heading is its own paragraph and belongs to
    // neither verse; ending at the next number gave it to the verse ABOVE, so
    // the narration on that verse lit the heading as well. Only lines wholly
    // before `en` are asked: the next verse's own line holds its number. The
    // twin of the Apple panes' verse end (btIOSBuildVerseIndex,
    // btMacReadAlongRange).
    private static int endBeforeHeading(Spanned sp, int st, int en) {
        int nl = android.text.TextUtils.indexOf(sp, '\n', st);
        while (nl >= 0 && nl < en) {
            int ls = nl + 1;
            int le = android.text.TextUtils.indexOf(sp, '\n', ls);
            if (le < 0) le = sp.length();
            if (le > en) break;
            if (isHeadingParagraph(sp, ls, le)) return ls;
            nl = le;
        }
        return en;
    }

    // parseLeadingInt reads the run of digits starting at `from` (the verse number
    // sits at the very start of the superscript run); returns -1 if none.
    private static int parseLeadingInt(CharSequence cs, int from, int to) {
        int i = from, val = 0;
        boolean any = false;
        while (i < to) {
            char c = cs.charAt(i);
            if (c < '0' || c > '9') break;
            val = val * 10 + (c - '0');
            any = true;
            i++;
        }
        return any ? val : -1;
    }

    // selectionLead is the selection's lead: the reader text (readerText, as
    // the selection itself is taken) from the number run verseAtOffset(s0)
    // resolves to, up to s0. The span says which verses; the lead says where in
    // verse lo the selection begins, which tells a later copy of wording the
    // verse repeats from the first (docs/SELECTION_OFFSET.md). null when s0 is
    // above verse 1's number.
    private static String selectionLead(CharSequence cs, int s0) {
        int start = -1;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseStarts[i] > s0) break;
            start = verseStarts[i];
        }
        if (start < 0 || s0 > cs.length()) return null;
        return readerText(cs, start, s0).toString();
    }

    // verseAtOffset returns the verse whose number run is the last at or before
    // character offset `off` in the current Spanned (0 = above verse 1's number,
    // i.e. the chapter heading — the Go side clamps). verseStarts is in document
    // order, so the last start <= off wins; an offset inside a verse's NUMBER
    // resolves to that verse, matching the iOS btIOSVerseAtIndex contract.
    private static int verseAtOffset(int off) {
        int v = 0;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseStarts[i] > off) break;
            v = verseNums[i];
        }
        return v;
    }

    // headingSelectionVerse is the verse below the publisher's heading that
    // holds the whole selection [s0, s1), or 0 when no heading does. The
    // selection's characters, less the white space and a paragraph's
    // direction mark at either end, must lie between a verse's end, where
    // endBeforeHeading stopped it at the first heading after it (verseEnds),
    // and the next verse's number, and every line of them that is not blank
    // must be a heading's (isHeadingParagraph). verseAtOffset names the verse
    // above for such a selection, since its number is the last before it; but
    // a word of a heading means the section the heading introduces, which is
    // cited by the verse below and quotes nothing (selSpan.heading in Go). The
    // Apple panes keep the same rule (btIOSHeadingSelectionVerse,
    // btMacHeadingSelectionVerse). A heading above verse 1 never reaches this:
    // it stands before contentStart, where the app's verbs are not offered.
    private static int headingSelectionVerse(CharSequence cs, int s0, int s1) {
        if (!(cs instanceof Spanned) || s0 < 0 || s1 > cs.length()) return 0;
        Spanned sp = (Spanned) cs;
        int a = s0, b = s1;
        while (a < b && isBlankBesideHeading(cs.charAt(a))) a++;
        while (b > a && isBlankBesideHeading(cs.charAt(b - 1))) b--;
        if (a >= b) return 0;
        int k = -1;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseStarts[i] > a) break;
            k = i;
        }
        if (k < 0 || k + 1 >= verseNums.length) return 0;
        if (verseEnds[k] >= verseStarts[k + 1] || a < verseEnds[k] || b > verseStarts[k + 1]) return 0;
        int p = android.text.TextUtils.lastIndexOf(cs, '\n', a - 1) + 1;
        while (p < b) {
            int pe = android.text.TextUtils.indexOf(cs, '\n', p);
            if (pe < 0) pe = cs.length();
            boolean blank = true;
            for (int i = p; i < pe && blank; i++) blank = isBlankBesideHeading(cs.charAt(i));
            if (!blank && !isHeadingParagraph(sp, p, pe)) return 0;
            p = pe + 1;
        }
        return verseNums[k + 1];
    }

    // isBlankBesideHeading: white space, the gaps a heading is set with
    // (HEADING_GAP) and a paragraph's direction mark, none of them a
    // character of the heading's words.
    private static boolean isBlankBesideHeading(char c) {
        return Character.isWhitespace(c) || Character.isSpaceChar(c) || c == PARA_LTR_MARK;
    }

    // selectionHoldsScripture reports whether [s0, s1) holds a letter or
    // figure of a verse's words: one that stands after a verse's number
    // (numberEnd) and before that verse's end (verseEnds). Everything else
    // from contentStart to contentEnd is a verse number, a publisher's
    // heading (from a verse's end to the next number), an omitted verse's
    // mark (endAtMark), or the blanks and punctuation of the verses' words. A
    // selection of those alone holds no Scripture, and the study verbs are
    // not offered for it: Go quotes nothing for a heading's words, a verse
    // number or an omitted verse's mark, and punctuation alone for the rest,
    // and studies neither (aiStudyOffered), and its dispatch drops the verbs
    // too. A selection that crosses a heading, with no letter or figure of a
    // verse's words before the first character of the heading's words
    // (isHeadingParagraph) it holds,
    // h, does not count a word it ends inside, which reaches back to the
    // blank or the closed-up dash before it, as Go's end repair cuts back: Go
    // quotes nothing for a drag from a heading that ends inside the first
    // word of the verse below ("Solomon’" of "Solomon’s", "Well-" of
    // "Well-being"). One begun on punctuation in the verse above follows
    // the same rule. A complete word before or after the heading still
    // offers study. The Apple panes keep the same rule (btIOSSelectionHoldsScripture,
    // btMacSelectionHoldsScripture). With no verse index to read, the pane
    // cannot tell a verse's number from its words, so it asks only for a
    // letter or figure and leaves the rest to Go.
    private static boolean selectionHoldsScripture(CharSequence cs, int s0, int s1) {
        if (!(cs instanceof Spanned) || s0 < 0 || s1 > cs.length() || s0 >= s1) return false;
        if (verseNums.length == 0) return holdsLetterOrDigit(cs, s0, s1);
        Spanned sp = (Spanned) cs;
        int h = s1; // s1 while no heading's words are found
        boolean above = false; // a letter or figure of a verse's words stands before h
        for (int k = 0; k + 1 < verseNums.length && verseStarts[k] < s1 && h == s1; k++) {
            if (!above) above = verseWordsHold(sp, k, s0, s1, true);
            int a = Math.max(verseEnds[k], s0), b = Math.min(verseStarts[k + 1], s1);
            for (int i = a; i < b; i++) {
                if (isBlankBesideHeading(cs.charAt(i))) continue;
                int ls = android.text.TextUtils.lastIndexOf(cs, '\n', i) + 1;
                int le = android.text.TextUtils.indexOf(cs, '\n', i);
                if (le < 0) le = cs.length();
                if (isHeadingParagraph(sp, ls, le)) {
                    h = i;
                    break;
                }
            }
        }
        int end = s1;
        if (h < s1 && !above && end < cs.length() && Character.isLetterOrDigit(cs.charAt(end))) {
            while (end > h && !isBlankBesideHeading(cs.charAt(end - 1)) && cs.charAt(end - 1) != EM_DASH) end--;
        }
        for (int k = 0; k < verseNums.length && verseStarts[k] < end; k++) {
            if (verseWordsHold(sp, k, s0, end, true)) return true;
        }
        return false;
    }

    // verseWordsHold reports whether verse k's words, after its number
    // (numberEnd) and before its end (verseEnds), hold within [s0, s1) a
    // letter or figure (letters) or any character that is not blank
    // (isBlankBesideHeading).
    private static boolean verseWordsHold(Spanned sp, int k, int s0, int s1, boolean letters) {
        if (verseEnds[k] <= s0 || verseStarts[k] >= s1) return false;
        int a = Math.max(numberEnd(sp, verseStarts[k]), s0), b = Math.min(verseEnds[k], s1);
        for (int i = a; i < b; i++) {
            char c = sp.charAt(i);
            if (letters ? Character.isLetterOrDigit(c) : !isBlankBesideHeading(c)) return true;
        }
        return false;
    }

    // holdsLetterOrDigit reports whether [s0, s1) of cs holds a letter or
    // figure.
    private static boolean holdsLetterOrDigit(CharSequence cs, int s0, int s1) {
        for (int i = s0; i < s1; i++) {
            if (Character.isLetterOrDigit(cs.charAt(i))) return true;
        }
        return false;
    }

    // numberEnd: where the number of the verse whose number starts at st
    // ends, the end of the superscript it is set in (buildVerseIndex).
    private static int numberEnd(Spanned sp, int st) {
        int end = st;
        SuperscriptSpan[] sups = sp.getSpans(st, st + 1, SuperscriptSpan.class);
        if (sups != null) {
            for (SuperscriptSpan s : sups) {
                if (sp.getSpanStart(s) == st && sp.getSpanEnd(s) > end) end = sp.getSpanEnd(s);
            }
        }
        return end;
    }

    // studyOffered: whether the selection toolbar offers Study with AI for
    // the reading text's selection as it now stands, cut to scripture as the
    // app's verbs cut it (onActionItemClicked): only while it holds a word of
    // Scripture (selectionHoldsScripture). A selection inside the Psalm
    // superscription or the footnote section is cut to nothing, and holds
    // none.
    private static boolean studyOffered() {
        if (text == null) return false;
        CharSequence cs = text.getText();
        int a = text.getSelectionStart(), b = text.getSelectionEnd();
        if (a < 0 || b < 0) return false;
        int s0 = Math.max(Math.min(a, b), contentStart);
        int ce = contentEnd > 0 ? Math.min(contentEnd, cs.length()) : cs.length();
        int s1 = Math.min(Math.max(a, b), ce);
        return s1 > s0 && selectionHoldsScripture(cs, s0, s1);
    }

    /**
     * trimTrailingBlank pulls a verse range back off the whitespace that
     * follows its last word — the Apple panes' rule (btIOSRunWashRange), which
     * this side had never needed.
     *
     * A verse's span runs to the NEXT verse number, so it swallows the break
     * between two paragraphs. Painting that leaves a tag hanging off the end of
     * the passage, and on the reporter page the break is followed by the next
     * paragraph's em+en indent — two wide spaces that took the narration colour
     * as a block sitting alone at the head of a paragraph that is not being
     * read.
     */
    private static int[] trimTrailingBlank(CharSequence sp, int[] r) {
        if (r == null || r.length != 2) return r;
        int end = Math.min(r[1], sp.length());
        while (end > r[0]) {
            char c = sp.charAt(end - 1);
            if (Character.isWhitespace(c) || c == '\u00a0' || c == '\u2002' || c == '\u2003') end--;
            else break;
        }
        return new int[]{r[0], end};
    }

    // verseRange returns {start,end} for a verse number, or null if not indexed.
    private static int[] verseRange(int verse) {
        for (int i = 0; i < verseNums.length; i++) {
            if (verseNums[i] == verse) return new int[]{verseStarts[i], verseEnds[i]};
        }
        return null;
    }

    // findTitleRange locates the Psalm superscription for the read-along's
    // verse 0. Html.fromHtml turns the dialect's leading <p><i>…</i></p> into a
    // StyleSpan(ITALIC) at the head of the text whose end precedes the first
    // verse-number sup (contentStart): a heading's <b> is StyleSpan(BOLD) and
    // fails the style test, and a supplied-word italic inside a verse starts at
    // or after contentStart and fails the start test. Runs with the verse
    // index, never per tick; a chapter without a title leaves -1/-1.
    private static void findTitleRange(CharSequence cs) {
        titleStart = titleEnd = -1;
        if (!(cs instanceof Spanned) || contentStart <= 0) return;
        Spanned sp = (Spanned) cs;
        int lead = 0;   // the title starts at the first non-blank character
        while (lead < contentStart && Character.isWhitespace(sp.charAt(lead))) lead++;
        android.text.style.StyleSpan[] spans = sp.getSpans(0, contentStart, android.text.style.StyleSpan.class);
        if (spans == null) return;
        for (android.text.style.StyleSpan ss : spans) {
            if (ss.getStyle() != android.graphics.Typeface.ITALIC) continue;
            int st = sp.getSpanStart(ss), en = sp.getSpanEnd(ss);
            if (st <= lead && en > lead && en <= contentStart) {
                titleStart = st;
                titleEnd = en;
                return;
            }
        }
    }

    // readAlongRange is the read-along's own resolver: the title's span for
    // RA_TITLE (null when the chapter has none), verseRange otherwise.
    // verseRange keeps its other callers (note sticker, scroll anchors)
    // unchanged.
    private static int[] readAlongRange(int verse) {
        if (verse == RA_TITLE) {
            return (titleStart >= 0 && titleEnd > titleStart) ? new int[]{titleStart, titleEnd} : null;
        }
        return verseRange(verse);
    }

    /** readAlongHighlight tints the narrated row (clearing the previous) and, when
     *  follow is set, scrolls it into a comfortable band. RA_NONE clears; RA_TITLE
     *  is the Psalm's title, painted and followed like a verse and a no-op when the
     *  chapter has none. */
    public static void readAlongHighlight(final int verse, final boolean follow) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (text == null) return;
                CharSequence cs = text.getText();
                if (!(cs instanceof Spannable)) return;
                Spannable sp = (Spannable) cs;
                if (raSpan != null) {
                    try { sp.removeSpan(raSpan); } catch (Throwable ignored) {}
                    raSpan = null;
                }
                raVerse = RA_NONE;
                if (verse >= RA_TITLE) {
                    int[] r = readAlongRange(verse);
                    if (r != null) r = trimTrailingBlank(sp, r);
                    if (r != null && r[0] >= 0 && r[1] <= sp.length() && r[0] < r[1]) {
                        raSpan = new BackgroundColorSpan(raHighlightColor);
                        sp.setSpan(raSpan, r[0], r[1], Spannable.SPAN_INCLUSIVE_EXCLUSIVE);
                        raVerse = verse;
                    }
                }
                // Painted-ness, not the argument: a verse 0 in a chapter without a
                // title is nothing painted, and must not count as live.
                raActive = (raVerse != RA_NONE);
                if (follow) raFollowing = true;   // following again → re-arm the latch
                if (!follow || raVerse == RA_NONE) return;
                followScrollTo(raVerse);
            }
        });
    }

    // followScrollTo nudges the verse into view only when it has drifted out of a
    // comfortable band (above the fold, or past 70% down), so the text isn't yanked
    // on every verse. ownScroll marks it as our scroll so the listener won't treat
    // it as a reader gesture.
    private static void followScrollTo(int verse) {
        if (text == null || scroll == null) return;
        Layout layout = text.getLayout();
        if (layout == null) return;   // not laid out yet — the next tick catches it
        int[] r = readAlongRange(verse);
        if (r == null) return;
        int line = layout.getLineForOffset(r[0]);
        int verseY = text.getTotalPaddingTop() + layout.getLineTop(line);
        int scrollY = scroll.getScrollY();
        int visH = scroll.getHeight();
        if (visH <= 0) return;
        if (verseY < scrollY || verseY > scrollY + visH * 0.70f) {
            int target = Math.round(verseY - visH * 0.30f);
            int maxY = scrollRange();
            if (target < 0) target = 0;
            if (target > maxY) target = maxY;
            clearSemanticReflow();
            ownScrollTo(target);
        }
    }

    /** readAlongClear removes the tint (stop/nav). */
    public static void readAlongClear() {
        UI.post(new Runnable() {
            @Override public void run() {
                if (text != null && text.getText() instanceof Spannable && raSpan != null) {
                    try { ((Spannable) text.getText()).removeSpan(raSpan); } catch (Throwable ignored) {}
                }
                raSpan = null;
                raVerse = RA_NONE;
                raActive = false;
                raFollowing = true;
            }
        });
    }

    /** readAlongFollow shows/hides the floating "Follow narration" pill. */
    public static void readAlongFollow(final boolean show) {
        UI.post(new Runnable() {
            @Override public void run() {
                followWanted = show;
                applyFollowVisibility();
            }
        });
    }

    // applyFollowVisibility resolves the pill's real visibility: wanted by the
    // controller AND the reading overlay itself is up (a modal or tab switch that
    // hides the verses must take the pill down too).
    private static void applyFollowVisibility() {
        if (followBtn == null) return;
        boolean up = dialog != null && dialog.isShowing() && !suppressed;
        followBtn.setVisibility((followWanted && up) ? View.VISIBLE : View.GONE);
        if (followWanted && up) followBtn.bringToFront();
    }

    /** setReadAlongColors pushes the palette-derived amber wash + pill colors. */
    public static void setReadAlongColors(final int highlight, final int followBg, final int followFg) {
        UI.post(new Runnable() {
            @Override public void run() {
                raHighlightColor = highlight;
                followBgColor = followBg;
                followFgColor = followFg;
                styleFollowBtn();
            }
        });
    }

    // ---- Shared-note sticker (full-screen reading) -------------------------

    /**
     * setNote pushes the sticker tuple from Go (androidStickerPush — the same
     * composition as the iOS bibleTextSetNote push): sender text, WHO line,
     * pill / nextable presentation, anchor verse, and the five palette colors
     * as ARGB ints (surface, text, muted, accent, border). Compare-and-refresh:
     * the views are re-derived only when the tuple changed, so a presentation
     * flip renders without a chapter re-push, and an unchanged push is free.
     * Colors alone never change without a body change (the theme variant is
     * folded into the chapter fingerprint, and that re-push runs setHtml →
     * refresh), so they do not join the compare — the iOS rule.
     */
    // text/who arrive as UTF-8 BYTES, not jstrings: a note body with emoji is
    // 4-byte UTF-8, which is invalid modified UTF-8 and can abort NewStringUTF
    // under CheckJNI. Decoded here with the real charset; null/empty = absent.
    public static void setNote(final byte[] noteText_, final byte[] who_, final boolean pill,
                               final boolean nextable, final boolean own, final int anchorVerse,
                               final int bg, final int fg, final int muted,
                               final int accent, final int border, final boolean tail,
                               final int verbs, final byte[] counts_, final int arrival) {
        UI.post(new Runnable() {
            @Override public void run() {
                String t = (noteText_ == null || noteText_.length == 0)
                        ? null : new String(noteText_, java.nio.charset.StandardCharsets.UTF_8);
                String w = (who_ == null || who_.length == 0)
                        ? null : new String(who_, java.nio.charset.StandardCharsets.UTF_8);
                String counts = (counts_ == null || counts_.length == 0)
                        ? null : new String(counts_, java.nio.charset.StandardCharsets.UTF_8);
                boolean changed = !sameStr(t, noteText) || !sameStr(w, noteWho)
                        || notePill != pill || noteNextable != nextable
                        || noteTail != tail || noteVerbs != verbs
                        || !java.util.Objects.equals(noteCounts, counts)
                        || noteArrival != arrival
                        || noteOwn != own
                        || noteAnchorVerse != anchorVerse;
                noteText = t;
                noteWho = w;
                notePill = pill;
                noteNextable = nextable;
                noteTail = tail;
                noteVerbs = verbs;
                noteCounts = counts;
                noteArrival = arrival;
                noteOwn = own;
                noteAnchorVerse = anchorVerse;
                noteBg = bg;
                noteFg = fg;
                noteMuted = muted;
                noteAccent = accent;
                noteBorder = border;
                if (NOTE_DEBUG) android.util.Log.i("BtNote", "setNote t=" + (t == null ? "null" : t.length() + "ch")
                        + " w=" + w + " pill=" + pill + " anchor=" + anchorVerse + " changed=" + changed);
                if (changed) refreshNoteSticker();
            }
        });
    }

    private static boolean sameStr(String a, String b) { return a == null ? b == null : a.equals(b); }

    // setNoteBands pushes the per-paragraph band specs (the Apple panes'
    // bibleTextSetNoteBands): parallel key/verse arrays plus the pill labels
    // '\n'-joined — safe because sender names are sanitized newline-free
    // before they reach any label. Empty arrays turn the machinery off.
    // openers is the chapter's paragraph-opening verses (noteParaOpeners),
    // which every band and the band arrival read, specs or none.
    // UI-thread hop and changed-compare mirror setNote.
    public static void setNoteBands(final int[] keys, final int[] verses, final int[] openers, final byte[] labelsJoined) {
        UI.post(new Runnable() {
            @Override public void run() {
                int[] k = keys == null ? new int[0] : keys;
                int[] v = verses == null ? new int[0] : verses;
                int[] o = openers == null ? new int[0] : openers;
                String joined = (labelsJoined == null || labelsJoined.length == 0)
                        ? "" : new String(labelsJoined, java.nio.charset.StandardCharsets.UTF_8);
                String[] l = joined.isEmpty() ? new String[0] : joined.split("\n", -1);
                boolean changed = !java.util.Arrays.equals(k, noteSpecKeys)
                        || !java.util.Arrays.equals(v, noteSpecVerses)
                        || !java.util.Arrays.equals(o, noteParaOpeners)
                        || !java.util.Arrays.equals(l, noteSpecLabels);
                noteSpecKeys = k;
                noteSpecVerses = v;
                noteParaOpeners = o;
                noteSpecLabels = l;
                if (NOTE_DEBUG) android.util.Log.i("BtNote", "setNoteBands: n=" + k.length + " changed=" + changed);
                if (changed) refreshNoteSticker();
            }
        });
    }

    // notePresent / notePillNow are the iOS btIOSNotePresent / btIOSNotePill
    // questions verbatim: the sticker exists whenever text OR who does, and
    // "who without text" (an unplaced-only chapter) collapses to the pill by
    // construction — no sender words exist, and an empty sender bubble must
    // never render.
    private static boolean notePresent() { return noteText != null || noteWho != null; }
    private static boolean notePillNow() { return notePill || noteText == null; }

    /**
     * refreshNoteSticker tears the sticker down and re-derives it — views,
     * band, placement — against the text already on screen. UI thread only.
     * Runs from setNote (tuple changed), setHtml (fresh Spanned + verse
     * index), and the content width listener (first layout, rotation).
     */
    // btPillStackInkTop is notePillSeparatorLift's mirror (notes_bubble.go owns
    // the rule): a collapsed stack whose bottom neighbour is the passage
    // centres in the VISIBLE inter-paragraph air — the previous paragraph's
    // ink bottom (its last baseline plus the paint's descent) to the noted
    // paragraph's first ink top (its first baseline minus the cap height).
    // Centring in BOX space read wrong: the layout's leading is not split
    // evenly around the glyphs, so a box-centred pill carried the slack under
    // it and visibly hugged the wrong side, worse at larger text sizes. The
    // separator here is the blank line Html.fromHtml puts between paragraphs;
    // a band hanging off an INK line (a poem line's '\n', where a band hangs
    // only when no paragraph opener is pushed) has no separator above it and
    // stands down: the blank line is the one whose text is only the newline,
    // i.e. the line STARTS at the span's own character. Returns -1 to stand
    // down; the caller keeps the band-top arithmetic.
    //
    // THE COMPACT PAGE HAS NO SEPARATOR LINE. Its paragraphs meet with no
    // blank line between them, so the air a heading leaves under itself, its
    // tail, is reserved in the ascent of the next paragraph's first line
    // instead (an AirSpan that is not exact, applyParagraphAir), and the line
    // before the noted paragraph is the heading's own last ink line. Read
    // off a line, that looked like a poem's '\n' and stood the pill down,
    // which left it at the band's top: 7px higher in the heading's gap than
    // on the phone page, over the same distance from the heading to the
    // verse. So the air is read back off the span: where the noted
    // paragraph's first character carries ascent air, the stack centres
    // between the line above, the heading's last, and the noted line, as it
    // centres across a separator line on the phone page. Where the compact
    // page put no air, between two of its paragraphs, it stands down as
    // before.
    private static int btPillStackInkTop(Layout lay, NoteBandSpan span, int ps,
                                         int stackH, int capH) {
        if (lay == null || span == null || !span.below || ps <= 0) return -1;
        int sl = lay.getLineForOffset(ps - 1);
        int above;
        if (lay.getLineStart(sl) == ps - 1) {
            if (sl < 1) return -1;                      // nothing above the blank line
            above = sl - 1;                             // the line above the separator
        } else if (airInAscentAt(ps)) {
            above = sl;                                 // the compact page: the air is the noted line's
        } else {
            return -1;                                  // an ink line: mid-poem, or no air on the compact page
        }
        // OPTICAL edges, not metric extremes: a text block's bottom edge is
        // its BASELINE (descenders are sparse; centring to baseline+descent
        // sat the pill low by half the descent), and its top edge is the cap
        // line.
        float inkBottom = lay.getLineBaseline(above);
        float inkTop = lay.getLineBaseline(lay.getLineForOffset(ps)) - capH;
        float gap = inkTop - inkBottom;
        if (gap <= stackH) return -1;
        return Math.round(inkBottom + (gap - stackH) / 2f);
    }

    // airInAscentAt reports whether the line starting at ps carries air in
    // its ascent: an AirSpan of the compact page (not a separator line's
    // exact height) whose character is ps. The spans applyParagraphAir set
    // for the text on screen are the ones airSpans holds.
    private static boolean airInAscentAt(int ps) {
        for (AirSpan a : airSpans) {
            if (!a.exact && a.at == ps && a.px > 0) return true;
        }
        return false;
    }

    private static void refreshNoteSticker() {
        if (content == null || text == null) {
            if (NOTE_DEBUG) android.util.Log.i("BtNote", "refresh: no content/text yet");
            return;
        }
        if (noteView != null) { content.removeView(noteView); noteView = null; }
        if (notePillView != null) { content.removeView(notePillView); notePillView = null; }
        for (TextView c : notePillChips) content.removeView(c);
        notePillChips.clear();
        clearNoteBand();
        if (!notePresent()) {
            if (NOTE_DEBUG) android.util.Log.i("BtNote", "refresh: notePresent=false — nothing to draw");
            return;
        }
        // The card sits over the COLUMN, not the view. On the phone page the
        // text's own side padding is that same dp(10), so this is unchanged
        // there; on the reporter page the column is inset far more
        // (applyReadingPadding), and a full-width card over a narrow column
        // reads as a different surface's furniture.
        int side = Math.max(dp(10), text != null ? text.getPaddingLeft() : dp(10));
        int sideR = Math.max(dp(10), text != null ? text.getPaddingRight() : dp(10));
        // Both paddings, not twice the left: a landscape phone's reporter
        // column is centred on the window (applyReadingPadding), so on the
        // cutout side the two differ, and a card sized from the left alone
        // would run past the column on the right.
        int wpx = content.getWidth() - side - sideR;
        if (wpx < dp(60)) {
            // No real layout yet. The width LISTENER only fires when the width
            // CHANGES, so on an arrival into an already-sized pane it never
            // fires again and the sticker is simply never built — the band is
            // reserved and the card is missing, leaving the highlight too high
            // over an empty reservation. Ask again after this layout pass instead of
            // waiting for a change that will not come.
            if (NOTE_DEBUG) android.util.Log.i("BtNote", "refresh: content width too small (" + wpx + ") — retrying");
            if (!noteRetryPending) {
                noteRetryPending = true;
                content.post(new Runnable() {
                    @Override public void run() {
                        noteRetryPending = false;
                        refreshNoteSticker();
                    }
                });
            }
            return;
        }

        boolean pillNow = notePillNow();
        // THE STAND-DOWN (the Apple panes' rule): when per-paragraph specs
        // exist, the single sticker-as-pill retires — the specs carry every
        // count between them, so drawing both would say the same thing twice.
        // The expanded bubble still draws; the specs mark the paragraphs it
        // does not.
        boolean standDown = pillNow && noteSpecKeys.length > 0;

        final int gapAbove = dp(NOTE_GAP_ABOVE), gapBelow = dp(NOTE_GAP_BELOW);
        View sticker = null;
        FrameLayout.LayoutParams lp = null;
        int noteH = 0;
        if (!standDown) {
            sticker = pillNow ? buildNotePill() : buildNoteBubble();
            sticker.setElevation(6f);
            if (pillNow) {
                // The pill sizes to its label (capped at the content width).
                sticker.measure(View.MeasureSpec.makeMeasureSpec(wpx, View.MeasureSpec.AT_MOST),
                                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
                lp = new FrameLayout.LayoutParams(FrameLayout.LayoutParams.WRAP_CONTENT,
                                                  FrameLayout.LayoutParams.WRAP_CONTENT);
            } else {
                // The bubble is a full-width card, wrapped at the content measure.
                sticker.measure(View.MeasureSpec.makeMeasureSpec(wpx, View.MeasureSpec.EXACTLY),
                                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
                lp = new FrameLayout.LayoutParams(wpx, FrameLayout.LayoutParams.WRAP_CONTENT);
            }
            lp.leftMargin = side;
            noteH = sticker.getMeasuredHeight();
        }

        if (NOTE_DEBUG) android.util.Log.i("BtNote", "refresh: building, wpx=" + wpx + " pill=" + pillNow
                + " standDown=" + standDown + " specs=" + noteSpecKeys.length
                + " anchor=" + noteAnchorVerse + " verseIdx=" + verseNums.length);
        int[] r = (sticker != null && noteAnchorVerse > 0) ? verseRange(noteAnchorVerse) : null;
        if (sticker != null && r == null) {
            // Nothing to anchor to (verse 0 = unplaced-only, or a verse this
            // translation's index does not carry): park at the top of the
            // text with no band — the only honest place for notes with no
            // verses here (the iOS top-inset case, minus the reservation).
            lp.topMargin = dp(6);
            content.addView(sticker, lp);
            sticker = null; // parked; only the spec chips still need placing
        }
        // A gap on BOTH sides of the card — the styled pane's symmetry rule.
        // Reserving only below left the card butting against the line above
        // (0 against gap+tail), unlike the symmetric spacing on the other
        // platforms. Sticker offset -1 = "no sticker band" (stood down, parked,
        // or absent); the pushed specs still reserve theirs.
        applyNoteBand(sticker != null ? r[0] : -1,
                      sticker != null ? gapAbove + noteH + gapBelow : 0);

        // One chip per pushed spec, styled as the pill, pressed as the KEYED
        // Restore. Added hidden; the placement runnable reveals each in its
        // paragraph's reservation.
        for (int i = 0; i < noteSpecKeys.length; i++) {
            String label = i < noteSpecLabels.length ? noteSpecLabels[i] : null;
            TextView chip = buildNoteBandChip(noteSpecKeys[i], label);
            chip.setElevation(6f);
            chip.measure(View.MeasureSpec.makeMeasureSpec(wpx, View.MeasureSpec.AT_MOST),
                         View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
            FrameLayout.LayoutParams clp = new FrameLayout.LayoutParams(
                    FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT);
            clp.leftMargin = side;
            content.addView(chip, clp);
            chip.setVisibility(View.INVISIBLE); // never flash at 0,0 before placement
            notePillChips.add(chip);
        }

        // Place everything into the reserved gaps AFTER the reflow the bands
        // just caused, in ONE posted pass.
        final View vv = sticker;
        final boolean pillForm = pillNow;
        final int off = r != null ? r[0] : -1;
        if (vv != null) {
            content.addView(vv, lp);
            vv.setVisibility(View.INVISIBLE); // never flash at 0,0 before placement
        }
        if (vv == null && notePillChips.isEmpty()) return;
        text.post(new Runnable() {
            @Override public void run() {
                if (text == null) return;
                Layout lay = text.getLayout();
                if (lay == null) return; // hidden overlay: the next refresh places it
                int textTop = text.getTop() + text.getTotalPaddingTop();
                CharSequence cs3 = text.getText();
                // The body cap height, for the ink-centering rule: measured
                // off the live paint, so every text-size setting is honest.
                android.graphics.Rect capB = new android.graphics.Rect();
                text.getPaint().getTextBounds("N", 0, 1, capB);
                final int capH = capB.height();

                if (vv != null && vv.getParent() != null && off >= 0) {
                    // The band belongs to the paragraph, so the sticker hangs from
                    // the paragraph's first line — not the anchor verse's line.
                    int paraOff = paragraphStartOf(cs3, off);
                    int line = lay.getLineForOffset(paraOff);
                    // The reserved gap is [lineTop - band, lineTop): it lives at the
                    // bottom of the PREVIOUS line's box now (applyNoteBand), so the
                    // sticker hangs from there rather than from the anchor line's
                    // own top. The first-character case has no previous line and
                    // keeps the old ascent reservation, where lineTop IS the gap's
                    // top.
                    int lineTop = lay.getLineTop(line);
                    int gapTop = (noteBandSpan != null && noteBandSpan.below)
                            ? lineTop - noteBandSpan.band : lineTop;
                    // Below any pill share first: pills stack ABOVE the sticker
                    // when a paragraph carries both (the styled pane's ordering).
                    int pillPart = noteBandSpan != null ? noteBandSpan.pillPart : 0;
                    if (NOTE_DEBUG) {
                        int pl = line > 0 ? line - 1 : 0;
                        android.util.Log.i("BtNote", "geom: paraLine=" + line
                                + " top=" + lay.getLineTop(line)
                                + " bottom=" + lay.getLineBottom(line)
                                + " base=" + lay.getLineBaseline(line)
                                + " asc=" + lay.getLineAscent(line)
                                + " desc=" + lay.getLineDescent(line)
                                + " | prev top=" + lay.getLineTop(pl)
                                + " bottom=" + lay.getLineBottom(pl)
                                + " asc=" + lay.getLineAscent(pl)
                                + " desc=" + lay.getLineDescent(pl)
                                + " | band=" + (noteBandSpan != null ? noteBandSpan.band : -1)
                                + " below=" + (noteBandSpan != null && noteBandSpan.below)
                                + " pillPart=" + pillPart
                                + " paraOff=" + paraOff + " off=" + off);
                    }
                    // The card hangs gapAbove below its share's top edge — the
                    // same arithmetic the styled pane's place() and iOS's
                    // btIOSLayoutNote use.
                    int top = textTop + gapTop + pillPart + gapAbove;
                    // The single collapsed pill centres in the visible air
                    // (btPillStackInkTop, its stack being itself alone); the
                    // OPEN card never does — its tail's distance to the
                    // passage is the pinned invariant.
                    if (pillForm) {
                        int ink = btPillStackInkTop(lay, noteBandSpan, paraOff,
                                vv.getMeasuredHeight(), capH);
                        if (ink >= 0) top = textTop + ink;
                    }
                    FrameLayout.LayoutParams p = (FrameLayout.LayoutParams) vv.getLayoutParams();
                    p.topMargin = Math.max(0, top);
                    vv.setLayoutParams(p);
                    vv.setVisibility(View.VISIBLE);
                }

                // Each chip hangs in ITS paragraph's reservation, stacked in
                // spec order when two specs share one (verse-0 "unplaced" lands
                // on paragraph 0 beside a verse-1 group's).
                int pillBand = gapAbove + dp(NOTE_PILL_H) + gapBelow;
                java.util.HashMap<Integer, Integer> stacked = new java.util.HashMap<Integer, Integer>();
                for (int i = 0; i < notePillChips.size() && i < noteSpecVerses.length; i++) {
                    TextView chip = notePillChips.get(i);
                    if (chip.getParent() == null) continue;
                    int soff = 0;
                    if (noteSpecVerses[i] > 0) {
                        int[] sr = verseRange(noteSpecVerses[i]);
                        if (sr == null) continue; // never reserved; stays hidden
                        soff = sr[0];
                    }
                    int ps = paragraphStartOf(cs3, soff);
                    NoteBandSpan span = null;
                    for (NoteBandSpan b : noteBandSpans) {
                        if (b.paraStart == ps) { span = b; break; }
                    }
                    if (span == null) continue;
                    int lineTop = lay.getLineTop(lay.getLineForOffset(ps));
                    int bandTop = span.below ? lineTop - span.band : lineTop;
                    Integer prev = stacked.get(ps);
                    int slot = prev == null ? 0 : prev;
                    stacked.put(ps, slot + 1);
                    // The centering rule: the chip centres in the visible
                    // inter-paragraph air (btPillStackInkTop) — except beside
                    // a live OPEN card sharing this paragraph, which owns the
                    // bottom air (a live sticker with chips present is always
                    // the card: the pill form stands down when specs exist).
                    int ink = btPillStackInkTop(lay, span, ps, chip.getMeasuredHeight(), capH);
                    if (vv != null && vv.getParent() != null && off >= 0
                            && paragraphStartOf(cs3, off) == ps) ink = -1;
                    int ctop = ink >= 0 ? textTop + ink + slot * pillBand
                            : textTop + bandTop + slot * pillBand + gapAbove;
                    FrameLayout.LayoutParams cp = (FrameLayout.LayoutParams) chip.getLayoutParams();
                    cp.topMargin = Math.max(0, ctop);
                    chip.setLayoutParams(cp);
                    chip.setVisibility(View.VISIBLE);
                }
            }
        });
    }

    /**
     * buildNoteBubble is the expanded sticker: a rounded card in the pushed
     * surface + border colors, the WHO line (byline + honest counts), the
     * sender's words below it, and the Hide / Delete verbs FLOATED over the
     * card's top right — out of its vertical flow, exactly as on iOS, macOS
     * and the styled pane. The card's own rhythm is the shared spec's
     * (noteMetrics, notes_bubble.go), not this file's.
     */
    // NoteBubbleDrawable paints the card and its speech TAIL as one shape — the
    // thing that makes a note read as somebody speaking rather than as a system
    // card. Geometry copied from the Apple panes (notes_bubble.go's
    // noteTailDepth/Width/Inset, btMacNoteBubblePath): nine deep, eighteen
    // wide, twenty-four in from the left, pointing DOWN at the passage. Drawn
    // as ONE path so the border never runs across the tail's mouth.
    private static final class NoteBubbleDrawable extends android.graphics.drawable.Drawable {
        private final int fill, stroke, tailDepth, tailWidth, tailInset, radius;
        NoteBubbleDrawable(int fill, int stroke, int tailDepth, int tailWidth, int tailInset, int radius) {
            this.fill = fill; this.stroke = stroke;
            this.tailDepth = tailDepth; this.tailWidth = tailWidth;
            this.tailInset = tailInset; this.radius = radius;
        }
        private android.graphics.Path shape() {
            android.graphics.Rect b = getBounds();
            float l = b.left + 0.5f, t = b.top + 0.5f, r = b.right - 0.5f;
            float bot = b.bottom - tailDepth - 0.5f;
            float x0 = l + tailInset, x1 = x0 + tailWidth, apex = x0 + tailWidth / 2f;
            android.graphics.Path p = new android.graphics.Path();
            p.moveTo(l + radius, t);
            p.lineTo(r - radius, t);
            p.quadTo(r, t, r, t + radius);
            p.lineTo(r, bot - radius);
            p.quadTo(r, bot, r - radius, bot);
            p.lineTo(x1, bot);
            p.lineTo(apex, bot + tailDepth);   // the tail, pointing at the verse
            p.lineTo(x0, bot);
            p.lineTo(l + radius, bot);
            p.quadTo(l, bot, l, bot - radius);
            p.lineTo(l, t + radius);
            p.quadTo(l, t, l + radius, t);
            p.close();
            return p;
        }
        @Override public void draw(android.graphics.Canvas c) {
            android.graphics.Path p = shape();
            android.graphics.Paint paint = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
            paint.setStyle(android.graphics.Paint.Style.FILL);
            paint.setColor(fill);
            c.drawPath(p, paint);
            paint.setStyle(android.graphics.Paint.Style.STROKE);
            paint.setStrokeWidth(Math.max(1f, dp(1)));
            paint.setColor(stroke);
            c.drawPath(p, paint);
        }
        @Override public void setAlpha(int a) {}
        @Override public void setColorFilter(android.graphics.ColorFilter f) {}
        @Override public int getOpacity() { return android.graphics.PixelFormat.TRANSLUCENT; }
    }


    /**
     * The who line with the counts span in the accent colour and everything
     * else muted — the app's chrome, painted the way the other three paint it.
     *
     * The span is FOUND, not cut: Go composed the line and said which substring
     * of it is the control. lastIndexOf, because fitWho may have ellipsised the
     * sender half and the span sits at the end. Not found (a fit so tight the
     * counts gave way) leaves the line plain, with nothing accented promising a
     * tap — the same fallback as the Apple panes.
     */
    private static CharSequence noteWhoSpanned(String line) {
        if (line == null) return "";
        if (!noteNextable || noteCounts == null || noteCounts.isEmpty()) return line;
        int i = line.lastIndexOf(noteCounts);
        if (i < 0) return line;
        android.text.SpannableString sp = new android.text.SpannableString(line);
        sp.setSpan(new android.text.style.ForegroundColorSpan(noteAccent),
                i, i + noteCounts.length(), android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        return sp;
    }

    /**
     * fitWho is btIOSFitWho in Java: when the who line will not fit, the SENDER
     * half tail-truncates and the counts survive whole. Split at the first
     * " \u00b7 " — the same idiom iOS uses, and safe against a sender's name
     * because sanitizeSenderName maps the middle dot away (notes_byline.go).
     */
    private static String fitWho(TextView v, String who, int widthPx) {
        if (who == null || widthPx <= 0) return who;
        android.text.TextPaint tp = v.getPaint();
        if (tp.measureText(who) <= widthPx) return who;
        int sep = who.indexOf(" \u00b7 ");
        if (sep < 0) {
            return android.text.TextUtils.ellipsize(who, tp, widthPx,
                    android.text.TextUtils.TruncateAt.END).toString();
        }
        String sender = who.substring(0, sep), counts = who.substring(sep);
        float countsW = tp.measureText(counts);
        if (countsW >= widthPx) {
            // Even the counts alone overflow: keep their head rather than the
            // byline's, so "1 of 3" survives as far as it can.
            return android.text.TextUtils.ellipsize(counts, tp, widthPx,
                    android.text.TextUtils.TruncateAt.END).toString();
        }
        CharSequence head = android.text.TextUtils.ellipsize(sender, tp,
                widthPx - countsW, android.text.TextUtils.TruncateAt.END);
        return head + counts;
    }

    private static View buildNoteBubble() {
        // THE CARD IS THE SPEC'S CARD: pad / who row / who gap / message / pad,
        // with the tail's depth carried in the bottom padding so no child draws
        // into it. It used to be setPadding(12, 6, 4, 10+9) — a different
        // internal rhythm from the other three surfaces, with the right inset
        // patched back for the message alone by a rightMargin, so the byline and
        // its verbs sat 8dp further right than the words below them.
        android.widget.LinearLayout box = new android.widget.LinearLayout(activity);
        box.setOrientation(android.widget.LinearLayout.VERTICAL);
        box.setBackground(new NoteBubbleDrawable(noteBg, noteBorder,
                noteTail ? dp(NOTE_TAIL) : 0, dp(NOTE_TAIL_W), dp(NOTE_TAIL_X), dp(NOTE_RADIUS)));
        // The bottom pad reserves the tail; with no tail there is nothing to reserve.
        box.setPadding(dp(NOTE_PAD), dp(NOTE_PAD), dp(NOTE_PAD),
                dp(NOTE_PAD) + (noteTail ? dp(NOTE_TAIL) : 0));

        TextView who = new TextView(activity);
        // The WHO line is the app's chrome — byline + honest counts, composed
        // in Go — never the sender's words. When the passage holds more than
        // one note the whole line is the next-tap control: accent + chevron
        // say "press me", the same colour language the iOS counts span uses
        // (iOS accents only the counts; one TextView cannot split the tap, so
        // the line is the control — recorded simplification).
        // The chevron is already in this string: the Go side composes the whole
        // line (chapterNoteChrome), so no renderer appends its own any more.
        String whoLabel = noteWho != null ? noteWho : "Note from Friend";
        who.setText(noteWhoSpanned(whoLabel));
        who.setTag(whoLabel); // the unfitted string, for the width-aware fit below
        who.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 11f);
        who.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
        // MUTED, with the counts span alone in the accent — the same painting as
        // the other three. This pane used to colour the ENTIRE line accent when
        // it was nextable, which put the sender's byline in the app's "you can
        // press this" colour.
        who.setTextColor(noteMuted);
        // The spec's who height is a MINIMUM, not a fixed box: dp() scales with
        // display density and sp with the reader's font-size choice, so an
        // 11sp line inside a 14dp box clips from about fontScale 1.08 — and
        // Android's slider reaches 1.3, accessibility 2.0.
        // At the default scale the minimum IS the spec, so the geometry the
        // other three platforms hold to is unchanged.
        who.setMinHeight(dp(NOTE_WHO_H));
        who.setGravity(Gravity.CENTER_VERTICAL);
        who.setSingleLine(true);
        // NO ELLIPSIS. The who line is "<byline> · K of N in this chapter ›" and
        // the counts are at the END, so END-truncation drops exactly the half a
        // reader must never lose — and would leave the next-tap overlay
        // invisible but still tappable. iOS forbids this explicitly
        // (btIOSFitWho, reading_ios.go: "a reader must never lose '· 2 of 105 on
        // this passage' to an ellipsis while the constant byline survives"), and
        // fitWho below is that rule in Java: the SENDER half gives way, the
        // counts survive whole.
        // A FIXED box, spec height, with the verbs' width kept clear on the
        // right — not a flow row whose height a glyph decides.
        android.widget.LinearLayout.LayoutParams wlp = new android.widget.LinearLayout.LayoutParams(
                android.widget.LinearLayout.LayoutParams.MATCH_PARENT,
                android.widget.LinearLayout.LayoutParams.WRAP_CONTENT);
        // ONE slot for an own note, two for everyone else's — the count comes
        // from the verb set, not from a constant. This row reserved two either
        // way, so an own note's who line gave way a whole button sooner here
        // than on the Apple panes, which have always asked (own ? 1 : 2).
        wlp.rightMargin = noteVerbSlots() * dp(NOTE_BTN);
        box.addView(who, wlp);
        // Fit at LAYOUT time, where the row's real width is known — the same
        // moment iOS runs btIOSFitWho (btIOSLayoutNote). The unfitted string
        // lives on the tag, so every re-layout re-fits from the original rather
        // than from an already-truncated one; fit(fit(s)) == fit(s), and setText
        // only fires on a real change, so this settles in one extra pass.
        who.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override public void onLayoutChange(View v, int l, int t, int r, int b,
                    int ol, int ot, int oR, int ob) {
                if (!(v instanceof TextView) || !(v.getTag() instanceof String)) return;
                TextView tv = (TextView) v;
                int avail = (r - l) - tv.getPaddingLeft() - tv.getPaddingRight();
                if (avail <= 0) return;
                String fitted = fitWho(tv, (String) v.getTag(), avail);
                // Re-span after the fit: setText keeps only the spans it is
                // given, and the fitted string is a NEW one — a plain setText
                // here would silently drop the accent the moment the who line
                // was too wide to fit, which is exactly when it matters.
                if (!fitted.contentEquals(tv.getText())) tv.setText(noteWhoSpanned(fitted));
            }
        });

        TextView body = new TextView(activity);
        body.setText(noteText); // TEXT — nothing here parses markup
        body.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 15f);
        body.setTextColor(noteFg);
        android.widget.LinearLayout.LayoutParams blp = new android.widget.LinearLayout.LayoutParams(
                android.widget.LinearLayout.LayoutParams.MATCH_PARENT,
                android.widget.LinearLayout.LayoutParams.WRAP_CONTENT);
        blp.topMargin = dp(NOTE_WHO_GAP);
        box.addView(body, blp);

        // THE VERBS FLOAT OVER THE CARD, out of its vertical flow, at its top
        // right — the iOS/macOS/styled placement exactly (2 in from the top and
        // right edges). In flow they set the who row's height from an 18sp glyph
        // plus padding, which is the whole reason this card's rhythm never
        // matched anyone else's.
        FrameLayout wrap = new FrameLayout(activity);
        wrap.addView(box, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.WRAP_CONTENT));
        // The next-tap control is a TRANSPARENT overlay over the who line, not
        // the who TextView itself. The who row is a fixed 14dp spec box now, and
        // a 14dp tap target is not one; iOS has always used a separate button of
        // exactly this height (kNotePad + kNoteWho + 2) over the same span, so
        // the target is the card's whole top strip rather than the glyphs.
        // Added BEFORE the verbs, so the verbs stay on top of it.
        if (noteNextable) {
            View nxt = new View(activity);
            nxt.setClickable(true);
            nxt.setContentDescription("Next note");
            nxt.setOnClickListener(new View.OnClickListener() {
                @Override public void onClick(View v) { nativeNoteNextTapped(); }
            });
            FrameLayout.LayoutParams np = new FrameLayout.LayoutParams(
                    FrameLayout.LayoutParams.MATCH_PARENT,
                    dp(NOTE_PAD + NOTE_WHO_H + 2), Gravity.TOP | Gravity.START);
            np.rightMargin = noteVerbSlots() * dp(NOTE_BTN);
            wrap.addView(nxt, np);
        }
        // Minimize first, delete second: the destructive one is never what a
        // thumb reaches by accident (the iOS ordering).
        //
        // NOT ON YOUR OWN NOTE. There − and ✕ do the same thing — both end in
        // focus-to-none, mark cleared, re-project (hideCurrentNote /
        // dropCurrentNote) — and − promises a pill an own note can never have,
        // since it enters the plan only while focus names it and is built Open.
        // Slot 1 is the rightmost, so omitting slot 2 leaves ✕ where it was.
        if (noteVerbs != VERBS_OWN) {
            wrap.addView(noteVerb("–", 18f, new View.OnClickListener() { // en dash: Hide
                @Override public void onClick(View v) { nativeNoteHidden(); }
            }), noteVerbParams(2));
        }
        // THE MARK SAYS WHAT THE PRESS DOES: a bin where it deletes someone
        // else's message, ✕ where it only puts your own note away. The bin is
        // DRAWN (noteTrashDrawable), like the Apple panes' and the history
        // bar's; ✕ stays a glyph, as it is on every surface.
        View del;
        if (noteVerbs == VERBS_OWN) {
            del = noteVerb("✕", 14f, new View.OnClickListener() {
                @Override public void onClick(View v) { nativeNoteDeleted(); }
            });
        } else {
            android.widget.ImageView bin = new android.widget.ImageView(activity);
            bin.setImageDrawable(noteTrashDrawable(dp(NOTE_TRASH), noteMuted));
            bin.setScaleType(android.widget.ImageView.ScaleType.CENTER);
            bin.setClickable(true);
            bin.setContentDescription("Delete note");
            bin.setOnClickListener(new View.OnClickListener() {
                @Override public void onClick(View v) { nativeNoteDeleted(); }
            });
            del = bin;
        }
        wrap.addView(del, noteVerbParams(1));
        noteView = wrap;
        return wrap;
    }

    // How many verb slots the card reserves. An own note carries ✕ alone, so it
    // keeps one; every other card carries minimize beside delete and keeps two.
    // One function, because the who row, the next-tap overlay and the verbs
    // themselves must never disagree about how wide the verb corner is.
    private static int noteVerbSlots() {
        return noteVerbs == VERBS_OWN ? 1 : 2;
    }

    // noteVerbParams places one floated verb from the card's top-right corner:
    // slot 1 is the rightmost. dp(2) in from both edges, as on the Apple panes.
    private static FrameLayout.LayoutParams noteVerbParams(int slotFromRight) {
        FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(
                dp(NOTE_BTN), dp(NOTE_BTN), Gravity.TOP | Gravity.END);
        p.topMargin = dp(2);
        p.rightMargin = dp(2) + (slotFromRight - 1) * dp(NOTE_BTN);
        return p;
    }

    // noteVerb is one small sticker control (Hide "–" / Delete "✕"): muted, in a
    // fixed touch box (its size is the LayoutParams' now, so the glyph is
    // centred rather than padded out to a height of its own).
    /**
     * The SAME bin the other surfaces draw, so the app has one delete mark
     * rather than two designs. Fyne's theme.DeleteIcon() is Material's
     * "delete": a straight-sided can with a flat lid bar and a small trapezoid
     * handle. This is its SVG transcribed onto a 24x24 box and scaled, exactly
     * as btIOSTrashImage does it (reading_ios.go) — the emoji this replaced
     * rendered at the button's font size in the system's own colours, which is
     * a loud mark on a quiet card and a different bin from the history bar's.
     *
     *   body: M6 19c0 1.1.9 2 2 2h8c1.1 0 2-.9 2-2V7H6v12z
     *   lid:  M19 4h-3.5l-1-1h-5l-1 1H5v2h14V4z
     */
    private static android.graphics.drawable.Drawable noteTrashDrawable(int px, int tint) {
        final float u = px / 24f;
        android.graphics.Path path = new android.graphics.Path();
        // The can.
        path.moveTo(6 * u, 19 * u);
        path.cubicTo(6 * u, 20.1f * u, 6.9f * u, 21 * u, 8 * u, 21 * u);
        path.lineTo(16 * u, 21 * u);
        path.cubicTo(17.1f * u, 21 * u, 18 * u, 20.1f * u, 18 * u, 19 * u);
        path.lineTo(18 * u, 7 * u);
        path.lineTo(6 * u, 7 * u);
        path.close();
        // The lid, with its handle.
        path.moveTo(19 * u, 4 * u);
        path.lineTo(15.5f * u, 4 * u);
        path.lineTo(14.5f * u, 3 * u);
        path.lineTo(9.5f * u, 3 * u);
        path.lineTo(8.5f * u, 4 * u);
        path.lineTo(5 * u, 4 * u);
        path.lineTo(5 * u, 6 * u);
        path.lineTo(19 * u, 6 * u);
        path.close();

        android.graphics.Bitmap bmp =
                android.graphics.Bitmap.createBitmap(px, px, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas c = new android.graphics.Canvas(bmp);
        android.graphics.Paint paint = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
        paint.setStyle(android.graphics.Paint.Style.FILL);
        paint.setColor(tint);
        c.drawPath(path, paint);
        return new android.graphics.drawable.BitmapDrawable(activity.getResources(), bmp);
    }

    private static TextView noteVerb(String glyph, float sp, View.OnClickListener tap) {
        TextView b = new TextView(activity);
        b.setText(glyph);
        b.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, sp);
        b.setTextColor(noteMuted);
        b.setGravity(Gravity.CENTER);
        b.setClickable(true);
        b.setOnClickListener(tap);
        return b;
    }

    /**
     * buildNotePill is the collapsed marker: quiet, small, obviously a thing
     * to press. It carries the pushed WHO composition ("Notes · 3", or the
     * unplaced-only sentence), so minimizing the open note does not make the
     * rest of the set invisible. The press is the Restore verb; with no note
     * text behind it (unplaced-only) the Go side is a no-op, so the pill is
     * inert exactly when there is nothing to restore (iOS parity).
     */
    private static View buildNotePill() {
        TextView chip = styleNotePillChip(noteWho != null ? noteWho : "Note");
        chip.setOnClickListener(new View.OnClickListener() {
            @Override public void onClick(View v) { nativeNoteRestored(); }
        });
        notePillView = chip;
        return chip;
    }

    // buildNoteBandChip is the pill's shape carrying a pushed spec's label; the
    // press is the KEYED Restore (verb 1), landing the browser on that
    // paragraph's own group rather than whatever the sticker anchors.
    private static TextView buildNoteBandChip(final int key, String label) {
        TextView chip = styleNotePillChip(label != null && !label.isEmpty() ? label : "Notes");
        chip.setOnClickListener(new View.OnClickListener() {
            @Override public void onClick(View v) { nativeNoteAction(1, key); }
        });
        return chip;
    }

    // The ONE pill styling, whoever the label belongs to.
    private static TextView styleNotePillChip(String label) {
        TextView chip = new TextView(activity);
        chip.setText(label);
        chip.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 11f);
        chip.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
        chip.setTextColor(noteMuted);
        chip.setSingleLine(true);
        chip.setEllipsize(android.text.TextUtils.TruncateAt.END);
        GradientDrawable bg = new GradientDrawable();
        bg.setShape(GradientDrawable.RECTANGLE);
        bg.setCornerRadius(dp(NOTE_PILL_H) / 2f);
        bg.setColor(noteBg);
        bg.setStroke(Math.max(1, dp(1)), noteBorder);
        chip.setBackground(bg);
        // The pill's height is SPEC (noteMetrics.PillH), not whatever the label
        // plus a vertical padding happened to wrap to — it was ~26dp here, 30 on
        // iOS and 24 on macOS, all three of them the platform's VERB BUTTON size
        // leaking into a piece of content.
        chip.setPadding(dp(NOTE_PILL_PAD_X), 0, dp(NOTE_PILL_PAD_X), 0);
        // CENTER, not CENTER_VERTICAL: with a width floor the box is wider than
        // a short label, and iOS centres its title inside the same box (a
        // UIButton whose frame is the pill's bounds). Left-aligned text in a
        // floored pill reads as a mistake.
        chip.setGravity(Gravity.CENTER);
        chip.setMinHeight(dp(NOTE_PILL_H)); // a minimum, not a box — see the who row
        chip.setMinWidth(dp(NOTE_PILL_MIN_W));
        return chip;
    }

    private static void clearNoteBand() {
        noteBandSpan = null;
        noteBandSpans.clear();
        CharSequence cs = text != null ? text.getText() : null;
        if (!(cs instanceof Spannable)) return;
        Spannable sp = (Spannable) cs;
        // BY CLASS, never by field: whatever this pane ever applied, this sweep
        // can find, so no reservation can be orphaned by its handle being
        // overwritten.
        try {
            NoteBandSpan[] all = sp.getSpans(0, sp.length(), NoteBandSpan.class);
            for (NoteBandSpan b : all) sp.removeSpan(b);
        } catch (Throwable ignored) {}
    }

    // applyNoteBand reserves the band above the anchor verse's PARAGRAPH: a
    // one-character span (NoteBandSpan) on the character BEFORE the paragraph,
    // growing that line's DESCENT. Placing the span on the verse's own first
    // character raised that line's top. Both the paragraph location and descent
    // matter: a note must not open a hole inside a paragraph, and Android paints
    // a character's background across the whole line box,
    // so reserving in the anchor's own ascent stretched the verse's highlight up
    // into the gap and slid it under the card. A paragraph that opens the text
    // has no preceding line and keeps the ascent reservation — nothing is above
    // it to wash.
    // applyNoteBand reserves the STICKER's band plus one band per pushed spec,
    // coalesced ONE SPAN PER PARAGRAPH with the heights summed — chooseHeight
    // runs per paragraph over one shared FontMetricsInt, and two live spans on
    // one paragraph walk straight into the traps NoteBandSpan documents. Pills
    // stack ABOVE the sticker's share when a paragraph carries both (the styled
    // pane's ordering), which is what pillPart records for the placement.
    //
    // off < 0 means "no sticker band" (the sticker is absent, stood down, or
    // its verse is not on this string); spec bands still apply.
    private static void applyNoteBand(int off, int band) {
        CharSequence cs = text.getText();
        if (!(cs instanceof Spannable)) return;
        Spannable sp = (Spannable) cs;

        // paraStart -> {sticker share, pill share}
        java.util.TreeMap<Integer, int[]> shares = new java.util.TreeMap<Integer, int[]>();
        if (off >= 0 && off + 1 <= sp.length() && band > 0) {
            int ps = paragraphStartOf(sp, off);
            shares.put(ps, new int[]{band, 0});
        }
        int pillBand = dp(NOTE_GAP_ABOVE) + dp(NOTE_PILL_H) + dp(NOTE_GAP_BELOW);
        for (int i = 0; i < noteSpecKeys.length && i < noteSpecVerses.length; i++) {
            int v = noteSpecVerses[i];
            // Verse 0 = the chapter top: paragraph 0's start.
            int soff = 0;
            if (v > 0) {
                int[] r = verseRange(v);
                if (r == null) continue; // not on this string; the browser's business
                soff = r[0];
            }
            if (soff < 0 || soff + 1 > sp.length()) continue;
            int ps = paragraphStartOf(sp, soff);
            int[] cur = shares.get(ps);
            if (cur == null) { cur = new int[]{0, 0}; shares.put(ps, cur); }
            cur[1] += pillBand;
        }

        for (java.util.Map.Entry<Integer, int[]> e : shares.entrySet()) {
            int ps = e.getKey();
            int stickerShare = e.getValue()[0], pillShare = e.getValue()[1];
            // Attach to the character BEFORE the paragraph and grow THAT line's
            // descent: the reserved gap then belongs to a line the paragraph's
            // own wash does not cover. A paragraph opening the chapter has no
            // preceding line and keeps the ascent reservation.
            boolean below = ps > 0;
            int at = below ? ps - 1 : ps;
            NoteBandSpan span = new NoteBandSpan(stickerShare + pillShare, at, below, ps, pillShare);
            if (stickerShare > 0) noteBandSpan = span; // the sticker's placement handle
            noteBandSpans.add(span);
            sp.setSpan(span, at, at + 1, Spannable.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        // UpdateLayout makes DynamicLayout reflow; the explicit pair is
        // belt-and-braces for the TextView's own wrap_content height.
        text.requestLayout();
        text.invalidate();
    }

    // THE PARAGRAPH RULE, in one place. The band opens above the whole
    // paragraph carrying the verse, never between two of its lines. The
    // paragraph is the page's <p> block, and its opening verse is pushed
    // (noteParaOpeners): the verse that opens the block holding off's verse
    // starts on the block's first line, after at most the reporter indent and
    // an omitted verse's mark, so the block starts after the last '\n' before
    // it. Walking back from off itself stopped at the first '\n', and a poem
    // writes each line as a <br>, so in poetry it found the line: a note on
    // any verse below its stanza's first line opened its band, card or pill
    // inside the stanza, on about a fifth of the WEB's and the BSB's verses,
    // where every other surface opens it above the paragraph. Without an
    // opener at or before off (no push yet, or an offset above the first
    // verse) the walk starts from off, as it always did.
    private static int paragraphStartOf(CharSequence sp, int off) {
        int from = off;
        for (int i = 0; i < verseNums.length; i++) {
            if (verseStarts[i] > off) break;
            for (int o : noteParaOpeners) {
                if (o == verseNums[i]) { from = verseStarts[i]; break; }
            }
        }
        return paraStartAt(sp, from);
    }

    // paraStartAt is the start of the run of text after the last '\n' at or
    // before off: a line of the imported text, which is a paragraph only where
    // no <br> stands inside it.
    private static int paraStartAt(CharSequence sp, int off) {
        int ps = off;
        while (ps > 0 && sp.charAt(ps - 1) != '\n') ps--;
        return ps;
    }

    // The last style push's padding and reporter measure, in dp. Kept because
    // the measure is centred against a LIVE view width, so the answer changes
    // without a new push (a rotation, a split-window resize) and the width
    // listener re-asks with these.
    private static int lastPadLDp = 10, lastPadTDp = 14, lastPadRDp = 10, lastPadBDp = 14;
    private static float lastMeasureDp = 0f;
    // The reading text's size in pixels, as the last style push resolved it.
    // The reporter page's first-line indent is a multiple of it, and the
    // import needs the number without asking the view mid-assignment.
    private static float lastTextPx = 0f;

    /**
     * extendIntoTheCutout lets the activity window reach under the display
     * cutout on the short edges, which is what the black strip down the short
     * edge in landscape was. In the default cutout mode a window may sit under
     * a cutout only when that edge is at the TOP, so in landscape the window
     * manager letterboxes the window away from the cutout's whole short edge
     * and paints the letterbox itself, in black. Nothing the app draws reaches
     * it: this is a NativeActivity window (takeSurface), so the view hierarchy
     * never renders, and a window background or a system-bar colour set on it
     * is never drawn — measured on the API 33 emulator, where painting the
     * window changed nothing and this did. With the window extended, the
     * cutout arrives as an INSET instead: the canvas already keeps its content
     * out of insets and paints its paper over the whole surface, and the
     * overlay's frame follows the reading object (windowContentOrigin adds the
     * same inset back), so the strip becomes paper and nothing moves.
     *
     * API 28 to 34. The attribute is API 28, and from Android 15 the platform
     * forces the "always" mode on every window of an app targeting 35 or later
     * (this app targets 36), which is why the API 35 emulator never showed the
     * strip and why writing the attribute there would be ignored.
     */
    private static void extendIntoTheCutout(Activity act) {
        if (act == null || android.os.Build.VERSION.SDK_INT < 28 || android.os.Build.VERSION.SDK_INT >= 35) return;
        try {
            android.view.Window aw = act.getWindow();
            android.view.WindowManager.LayoutParams lp = aw.getAttributes();
            if (lp.layoutInDisplayCutoutMode
                    != android.view.WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES) {
                lp.layoutInDisplayCutoutMode =
                        android.view.WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
                aw.setAttributes(lp);
            }
        } catch (Throwable ignored) {}
    }

    /**
     * The system bars' icons, as the Go side last asked for them: -1 before it
     * has said anything, 1 for dark icons (a light page behind the bars), 0 for
     * light icons. Kept here because a recreated activity (a configuration
     * change the activity does not handle, a relaunch with the process alive)
     * is a fresh window in the theme's appearance, and the Go side sends only
     * when the page's variant moves.
     */
    private static int systemBarsLight = -1;

    /**
     * setSystemBarsLight gives the status bar and the navigation bar dark
     * icons over a light page and light icons over a dark one.
     *
     * Nothing else decides them. The view hierarchy that would paint a bar
     * colour never draws (extendIntoTheCutout), so the canvas's paper shows
     * through the bars, and the activity's theme is the platform's dark one,
     * so the icons started white whatever the page was: on the Android 16
     * emulator the clock stood at 1.19:1 on the light paper, and a three-button
     * navigation bar's buttons were as faint. (A gesture bar's handle samples
     * what is under it and was already dark there.)
     *
     * The flags are appearance only, and cannot make a bar worse: AOSP's
     * SystemUI darkens a bar's icons only while that bar is transparent, so a
     * bar the system draws opaque keeps light icons on its black whatever is
     * asked. SYSTEM_UI_FLAG_LIGHT_STATUS_BAR is API 23 and
     * SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR API 26; below 23, down to the app's
     * floor of 21, there is nothing to ask for.
     */
    public static void setSystemBarsLight(final boolean light) {
        UI.post(new Runnable() {
            @Override public void run() {
                systemBarsLight = light ? 1 : 0;
                applySystemBars(activity);
            }
        });
    }

    private static void applySystemBars(Activity act) {
        if (act == null || systemBarsLight < 0) return;
        final boolean light = systemBarsLight == 1;
        try {
            Window w = act.getWindow();
            if (Build.VERSION.SDK_INT >= 30) {
                android.view.WindowInsetsController c = w.getInsetsController();
                if (c != null) {
                    int mask = android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                            | android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
                    c.setSystemBarsAppearance(light ? mask : 0, mask);
                }
            } else if (Build.VERSION.SDK_INT >= 23) {
                View decor = w.getDecorView();
                int mask = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
                if (Build.VERSION.SDK_INT >= 26) mask |= View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
                int flags = decor.getSystemUiVisibility();
                decor.setSystemUiVisibility(light ? (flags | mask) : (flags & ~mask));
            }
        } catch (Throwable ignored) {}
    }

    /**
     * applyReadingPadding centres the reporter column, the way iOS centres it
     * in textContainerInset (btIOSApplyInsets): Go pushes the WIDTH the column
     * should occupy and this side owns both the density and the live view
     * width, so a width change re-centres without re-importing the chapter.
     * Which centre the column takes, the pane's or the window's, is
     * BtReadingColumn's.
     *
     * measureDp <= 0 is the phone page — the pushed padding stands. A measure
     * wider than the view (a large text size on a narrow window) would compute
     * a negative inset, so the pushed padding is also the floor. UI thread only.
     */
    private static boolean applyReadingPadding() {
        if (text == null) return false;
        float density = activity != null
                ? activity.getResources().getDisplayMetrics().density : 2f;
        int padL = Math.round(lastPadLDp * density), padT = Math.round(lastPadTDp * density);
        int padR = Math.round(lastPadRDp * density), padB = Math.round(lastPadBDp * density);
        if (lastMeasureDp > 0f) {
            int w = text.getWidth();
            int measurePx = Math.round(lastMeasureDp * density);
            if (w > 0) {
                // On the window where the pane stands evenly in it, on the
                // pane otherwise (BtReadingColumn.sides). The overlay takes
                // its frame from the Fyne reading object, and in landscape the
                // canvas keeps that object out of the display cutout — so the
                // frame sits 42px from one edge and 178px from the other on the
                // API 35 emulator, and a column centred in it lands 67px off
                // the screen's centre, to the side the cutout is not on. The
                // iPhone centres its column on the screen (its text view spans
                // the width; the measure keeps the words clear of the island),
                // and the window's centre matches it: the column's left edge is
                // placed at the window's centre minus half the measure, in
                // window coordinates, and the view's own offset is subtracted.
                // Beside a rail the pane does not stand evenly in the window,
                // and the column takes the pane's centre, as the iPad's does;
                // the window's set it about half the rail's width left of the
                // pane's centre.
                //
                // The view's place in the window is taken from the FRAME the
                // overlay was given (frameX, plus the inset the canvas sits
                // behind — the same sum applyFrame positions the window by),
                // not from the view's on-screen location: on a rotation the
                // first layout, and so this listener, runs before the overlay
                // window has moved to that frame, and a location read then
                // said x=0 — the column was centred for a window that was
                // still at the edge and landed ~130px off once it moved. Being
                // frame-driven also means applyFrame re-centres after every
                // move, which the width listener alone never would (the width
                // does not change when the window moves).
                //
                // A window whose width cannot be read is passed as 0, and the
                // column takes the pane's centre.
                int windowW = 0, insetL = 0, insetR = 0;
                try {
                    android.view.View decor = activity != null ? activity.getWindow().getDecorView() : null;
                    if (decor != null) {
                        android.view.WindowInsets wi = decor.getRootWindowInsets();
                        if (wi != null) {
                            insetL = wi.getSystemWindowInsetLeft();
                            insetR = wi.getSystemWindowInsetRight();
                        }
                        windowW = decor.getWidth();
                    }
                } catch (Throwable ignored) {
                    windowW = 0;
                }
                int[] sides = BtReadingColumn.sides(w, measurePx, padL, windowW,
                        insetL, insetR, frameX, frameW);
                if (sides != null) {
                    padL = sides[0];
                    padR = sides[1];
                }
            }
        }
        boolean changed = text.getPaddingLeft() != padL || text.getPaddingRight() != padR
                || text.getPaddingTop() != padT || text.getPaddingBottom() != padB;
        if (changed) {
            text.setPadding(padL, padT, padR, padB);
            // The "Follow narration" pill is centred in the overlay by its
            // gravity, and the overlay is where the canvas put the reading
            // object — clear of the cutout, so off the window's centre by half
            // the inset. There the column is centred on the window, and the pill
            // should sit under the COLUMN, whose centre is half the padding
            // difference from the overlay's. FrameLayout moves a centred child
            // by the WHOLE of leftMargin - rightMargin (its onLayout adds the
            // difference outright, not half of it), so the margin is half the
            // padding difference — measured: the full difference put the pill
            // 68px past the column on the API 35 emulator, on the far side.
            if (followBtn != null && followBtn.getLayoutParams() instanceof FrameLayout.LayoutParams) {
                FrameLayout.LayoutParams fp = (FrameLayout.LayoutParams) followBtn.getLayoutParams();
                fp.leftMargin = Math.max(0, (padL - padR) / 2);
                fp.rightMargin = Math.max(0, (padR - padL) / 2);
                followBtn.setLayoutParams(fp);
            }
        }
        return changed;
    }

    /**
     * setStyle pushes the palette + typography (all sizes in PIXELS — the Go
     * side multiplies Fyne units by the canvas scale). Re-sent on every render,
     * so light/dark flips restyle the view.
     */
    public static void setStyle(final int textColor, final int paperColor, final float textSizeDp,
                                final float lineMult, final int padLDp, final int padTDp,
                                final int padRDp, final int padBDp, final float measureDp,
                                final float opticalScale) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (text == null) return;
                captureSemanticReflow();
                // The pushed sizes are dp; THIS side owns the display density.
                // The Go side used to pre-multiply by the Fyne canvas scale,
                // which is bucketed by dpi, so the same "Normal" drew a
                // different size on every phone (reading_android.go says).
                float density = activity != null
                        ? activity.getResources().getDisplayMetrics().density : 2f;
                // THE OPTICAL SCALE, AND WHY IT IS DECIDED HERE. The pushed dp
                // is the reference size; the shipped face spends less of its em
                // on the lowercase than the platform serif and needs opening up
                // by ~15% to read the same size (reading_face_scale.go). But
                // that correction belongs to THAT face: readingTypeface()
                // returns null below API 29 and the overlay draws in the
                // platform serif, which would simply come out 15% too large.
                // Only this side knows which face it got, so only this side can
                // decide. Resolved before the size because the size depends on
                // the answer; the typeface is still SET below, where its
                // ordering against setLineHeight matters.
                android.graphics.Typeface face = readingTypeface();
                float textSizePx = textSizeDp * density * (face != null ? opticalScale : 1f);
                // BEFORE the palette moves: the study popup was drawn in the
                // one being replaced (studyPopupStale).
                if (studyPopupStale(lastTextColor, lastPaperColor, textColor, paperColor)) {
                    dismissStudyPopup();
                }
                lastTextColor = textColor;
                lastPaperColor = paperColor;
                lastPadLDp = padLDp; lastPadTDp = padTDp;
                lastPadRDp = padRDp; lastPadBDp = padBDp;
                lastMeasureDp = measureDp;
                lastTextPx = textSizePx;
                text.setTextColor(textColor);
                text.setBackgroundColor(paperColor);
                scroll.setBackgroundColor(paperColor);
                text.setTextSize(android.util.TypedValue.COMPLEX_UNIT_PX, textSizePx);
                // EXACT line height, not a multiplier, so this matches the Apple
                // pane by construction. iOS sets CSS line-height, which is a
                // multiple of the FONT SIZE; setLineSpacing's multiplier applies
                // to the font's NATURAL line height, which already carries the
                // ascent, descent and leading (~1.25-1.4x the em for this
                // serif). Passing the same number to both therefore made Android
                // noticeably looser than iOS.
                //
                // setLineHeight takes the pitch in pixels and is exactly CSS's
                // line-height. It needs API 28; below that fall back to the
                // multiplier, deriving it from the font's own metrics rather
                // than guessing, so the two paths agree as closely as the older
                // API allows.
                // THE TYPEFACE FIRST. setLineHeight reads the CURRENT paint's
                // font metrics and stores the difference as extra spacing, so a
                // typeface set afterwards leaves the stored extra measured
                // against a font that is not the one drawing, and the pitch
                // comes out wrong by the gap between the two. It was set after
                // for as long as this code has existed.
                text.setTypeface(face != null ? face : android.graphics.Typeface.SERIF);
                // lineMult is the leading the shipped face is set with. Below
                // API 29 readingTypeface() returned null and this overlay draws
                // in the platform serif, whose own leading was measured against
                // the iOS pane long before that face arrived — so that fleet
                // keeps the number it was tuned with rather than inheriting one
                // chosen for different metrics.
                final float pitch = (face != null) ? lineMult : 1.35f;
                if (android.os.Build.VERSION.SDK_INT >= 28) {
                    text.setLineHeight(Math.round(pitch * textSizePx));
                } else {
                    android.graphics.Paint.FontMetrics fm = text.getPaint().getFontMetrics();
                    float natural = fm.descent - fm.ascent + fm.leading;
                    float mult = natural > 0f ? (pitch * textSizePx) / natural : pitch;
                    text.setLineSpacing(0f, mult);
                }
                applyReadingPadding();
                // Say the break strategy and hyphenation out loud rather than
                // inheriting a release's default: Android 13 changed the
                // defaults.
                if (android.os.Build.VERSION.SDK_INT >= 23) {
                    text.setBreakStrategy(android.text.Layout.BREAK_STRATEGY_HIGH_QUALITY);
                    text.setHyphenationFrequency(android.text.Layout.HYPHENATION_FREQUENCY_NORMAL);
                }
                text.setHighlightColor((textColor & 0x00FFFFFF) | 0x33000000);
                // Justify only on Android 15+. A SELECTABLE TextView lays its
                // text out with a DynamicLayout, and before Android 15 that
                // layout never handed the justification mode to the Layout
                // that DRAWS: the line breaker still broke lines in justified
                // mode — which lets a line run past the width by the amount
                // its spaces could shrink — but nothing shrank them, so on 13
                // and 14 every such line spilled past the right edge and the
                // rest stayed ragged (stock API 33 emulator, measured: layout
                // width == view width, line width > both). Android 15's
                // DynamicLayout passes the mode through, and justified text
                // draws exactly as it breaks. Unjustified breaks never
                // overflow, so older releases read ragged but whole.
                if (android.os.Build.VERSION.SDK_INT >= 26) {
                    text.setJustificationMode(justifiesInterWord()
                            ? android.text.Layout.JUSTIFICATION_MODE_INTER_WORD
                            : android.text.Layout.JUSTIFICATION_MODE_NONE);
                }
            }
        });
    }

    // The chapter the text holds, as Go named it when it pushed the chapter:
    // the selection menu hands it to Go with every selection, beside the
    // verses and the lead, which are this chapter's whatever the reader is on
    // by the time a verb is chosen. Written only where the text is replaced
    // (setHtml), from the chapter announced just ahead of it on the UI queue
    // (setChapter). UI thread only.
    private static String textBook = null;
    private static int textChapter = 0;
    private static String nextBook = null;
    private static int nextChapter = 0;

    /** setChapter names the chapter of the HTML that follows it. Go calls it
     *  straight before setHtml, on the same thread, so the two land on the UI
     *  queue in that order and setHtml keys its text with it. */
    public static void setChapter(final String book, final int chapter) {
        UI.post(new Runnable() {
            @Override public void run() {
                nextBook = book;
                nextChapter = chapter;
            }
        });
    }

    /** setHtml atomically replaces a chapter and its initial placement: an
     *  arrival verse outranks frac, frac>=0 restores, otherwise the chapter
     *  starts at the top. */
    /** The rune the reporter page marks an indented paragraph with; deleted
     *  during the import and replaced by a real leading margin. */
    private static final char INDENT_MARKER = '\uE010';

    public static void setHtml(final String html, final float frac, final int arrivalVerse,
                               final int restoreVerse, final float restoreWithin,
                               final boolean preservePosition, final boolean preserveSelection) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (text == null) return;
                RecreatedReading parked = textBook == null && recreatedReading != null
                        && recreatedReading.book.equals(nextBook) && recreatedReading.chapter == nextChapter
                        ? recreatedReading : null;
                boolean sameChapter = parked != null || (textBook != null && textBook.equals(nextBook)
                        && textChapter > 0 && textChapter == nextChapter);
                if (!preservePosition || !sameChapter || arrivalVerse > 0) clearSemanticReflow();
                else if (parked != null) {
                    semanticReflow = parked.anchor;
                    semanticReflowBook = parked.book;
                    semanticReflowChapter = parked.chapter;
                    semanticReflowContentEnd = parked.end;
                } else captureSemanticReflow();
                CharSequence selectedPage = parked != null ? parked.page : text.getText();
                int selectedStart = parked != null ? parked.start : text.getSelectionStart();
                int selectedEnd = parked != null ? parked.finish : text.getSelectionEnd();
                int selectedContentEnd = parked != null ? parked.end : contentEnd;
                recreatedReading = null;
                pendingPlace = true; // import/layout clamps are never reader input
                // A chapter import carries its own top/restore/arrival placement
                // and supersedes any unfinished placement for the prior width.
                pendingReflowFrac = -1f;
                pendingReflowVerse = 0;
                placedAtMs = 0;
                // THE PARAGRAPH GAP IS THE IMPORTER'S. LEGACY mode separates two
                // blocks with a blank line, COMPACT with a single newline — so
                // the reporter page (a first-line indent and NO gap, the octavo
                // page's grammar) is imported COMPACT, and the phone page keeps
                // the blank line it has always had. The two are pushed together
                // and setStyle runs first, so lastMeasureDp is this chapter's
                // answer: a centred column and a gapless page are the same page.
                //
                // Downstream this only tightens the separator: paragraphStartOf
                // scans back to the last '\n' either way, and the verse index is built
                // from <sup> spans. The one thing it costs is the note pill's
                // stack-centring refinement, which centres IN the blank line and
                // stands down without one (btPillStackInkTop) — the pill still
                // places, one line higher.
                CharSequence s;
                if (android.os.Build.VERSION.SDK_INT >= 24) {
                    s = Html.fromHtml(html, lastMeasureDp > 0f
                            ? Html.FROM_HTML_MODE_COMPACT : Html.FROM_HTML_MODE_LEGACY, null, READING_SIZES);
                } else {
                    // The two-argument fromHtml is API 24. Below that the import
                    // is always LEGACY, so the reporter page would arrive with
                    // the indent AND the blank line it replaces — both paragraph
                    // markers at once, which is the one thing the grammar
                    // forbids. Collapse the blank lines instead; a
                    // SpannableStringBuilder moves its spans with the deletion.
                    s = Html.fromHtml(html, null, READING_SIZES);
                    if (lastMeasureDp > 0f && s instanceof android.text.SpannableStringBuilder) {
                        android.text.SpannableStringBuilder ssb = (android.text.SpannableStringBuilder) s;
                        for (int i = ssb.length() - 1; i > 0; i--) {
                            if (ssb.charAt(i) == '\n' && ssb.charAt(i - 1) == '\n') ssb.delete(i, i + 1);
                        }
                    }
                }
                // The wash moves off the importer's spans BEFORE the text is
                // set, so the view receives its final spans in one assignment
                // and no span mutation lands on a layout the arrival placement
                // is about to measure.
                // The reporter page's first-line indent arrives as a marker
                // rune, not as spaces: the indent has to be drawn somehow and
                // this importer has no CSS, but characters in the text are
                // characters the reader's Copy takes away. Each marker is
                // deleted and replaced by a real leading margin on its own
                // paragraph, so the text ends up with nothing extra in it.
                if (s instanceof android.text.SpannableStringBuilder) {
                    android.text.SpannableStringBuilder ssb = (android.text.SpannableStringBuilder) s;
                    float indentPx = lastTextPx > 0f ? lastTextPx * INDENT_EM : 0f;
                    for (int i = ssb.length() - 1; i >= 0; i--) {
                        if (ssb.charAt(i) != INDENT_MARKER) continue;
                        ssb.delete(i, i + 1);
                        if (indentPx <= 0f) continue;
                        int end = i;
                        while (end < ssb.length() && ssb.charAt(end) != '\n') end++;
                        if (end > i) {
                            ssb.setSpan(new android.text.style.LeadingMarginSpan.Standard((int) indentPx, 0),
                                    i, end, android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                        }
                    }
                }
                if (s instanceof Spannable) {
                    dropPlainSuperscripts((Spannable) s);
                    footnotesTakeTheirNewlines((Spannable) s);
                }
                if (s instanceof android.text.SpannableStringBuilder && justifiesInterWord()) {
                    keepHeadingsRagged((android.text.SpannableStringBuilder) s);
                }
                if (s instanceof android.text.SpannableStringBuilder) {
                    applyParagraphAir((android.text.SpannableStringBuilder) s, text, lastMeasureDp > 0f);
                }
                if (s instanceof Spannable) liftWashToLineBackground((Spannable) s);
                text.setText(s, TextView.BufferType.SPANNABLE);
                textBook = nextBook;
                textChapter = nextChapter;
                readingIntent = nextReadingIntent;
                // The prior chapter's highlight span belonged to the old text; drop
                // the reference (the span itself went with the replaced Spanned) and
                // re-index the verses for read-along on the fresh content.
                raSpan = null;
                raVerse = RA_NONE;
                buildVerseIndex(text.getText());
                int[] keptSelection = BtReadingReflow.selection(preserveSelection && arrivalVerse <= 0,
                        sameChapter, selectedPage, selectedContentEnd, selectedStart, selectedEnd,
                        text.getText(), contentEnd);
                if (keptSelection != null && text.getText() instanceof Spannable) {
                    Selection.setSelection((Spannable) text.getText(), keptSelection[0], keptSelection[1]);
                }
                findTitleRange(text.getText());   // the read-along's verse 0, bounded by contentStart
                // The note band went with the old Spanned too; re-derive the
                // sticker against the fresh text + verse index (the pushed
                // tuple for this chapter arrived just before this setHtml).
                noteBandSpan = null;
                refreshNoteSticker();
                pendingFrac = frac >= 0 ? frac : -1f;
                pendingRestoreVerse = restoreVerse > 0 ? restoreVerse : 0;
                pendingRestoreWithin = restoreWithin;
                if (arrivalVerse > 0) UI.removeCallbacks(scrollIdle);
                if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "setHtml: frac=" + frac
                        + " arrivalVerse=" + arrivalVerse + " replacing pendingVerse=" + pendingVerse);
                // Content and placement are one UI message. A non-arrival import
                // explicitly clears an obsolete target; an arrival cannot be
                // erased by a layout between separate setHtml/scroll messages.
                pendingVerse = arrivalVerse > 0 ? arrivalVerse : 0;
                pendingPlace = true; // this chapter is fresh: place it once
                applyPendingScroll();
            }
        });
    }

    // The one-shot arrival verse. Outranks pendingFrac in applyPendingScroll:
    // when both exist the reader ARRIVED somewhere specific; frac is the
    // "coming back" scroll. Consumed after successful placement, or disarmed
    // once a fully indexed chapter proves the verse is absent.
    private static int pendingVerse = 0;

    // pendingPlace is the FRAC-OR-TOP placement, and it is one-shot. Only the
    // apply that follows a setHtml may use it. A successful verse arrival
    // consumes it so a queued fallback cannot move the reader back to the top.
    private static boolean pendingPlace;

    /** applyPendingScroll positions the text AFTER the layout that follows a
     *  setText: verse first, else frac restore, else top. All
     *  callers run on the UI thread. An armed verse remains pending until both
     *  the TextView layout and verse index exist; the TextView layout listener
     *  re-enters this method after a cold Dialog's first real measure. */
    private static boolean placementLayoutReady() {
        if (text == null || scroll == null || content == null || !text.isAttachedToWindow()
                || !scroll.isAttachedToWindow() || text.isLayoutRequested() || scroll.isLayoutRequested()
                || content.isLayoutRequested() || text.getWidth() <= 0 || text.getHeight() <= 0
                || scroll.getWidth() <= 0 || scroll.getHeight() <= 0) return false;
        Layout layout = text.getLayout();
        int width = text.getWidth() - text.getCompoundPaddingLeft() - text.getCompoundPaddingRight();
        return layout != null && width > 0 && layout.getWidth() == width
                && android.text.TextUtils.equals(layout.getText(), text.getText());
    }

    private static void applyPendingScroll() {
        if (scroll == null) return;
        scroll.post(new Runnable() {
            @Override public void run() {
                if (text == null || scroll == null) return;
                if (pendingVerse > 0) {
                    Layout layout = text.getLayout();
                    int[] r = (layout != null) ? verseRange(pendingVerse) : null;
                    if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "apply: v" + pendingVerse
                            + " layout=" + (layout != null) + " range=" + (r != null)
                            + " attached=" + scroll.isAttachedToWindow()
                            + " indexed=" + verseNums.length + " verses");
                    // Geometry is not ready. Keep the arrival armed; the first
                    // real TextView layout above will try again. Do not consume
                    // pendingPlace here, because top/restore must not outrank an
                    // explicit verse arrival merely due to startup timing.
                    if (layout == null || verseNums.length == 0) {
                        return;
                    }
                    if (r != null) {
                        int line = layout.getLineForOffset(r[0]);
                        int top = layout.getLineTop(line);
                        // ARRIVING MUST SHOW THE NOTE. The band sits above this
                        // verse's paragraph, so scrolling to the verse's own
                        // line puts the bubble explaining it above the fold —
                        // clipped, on the one arrival where it matters most
                        // (a shared link's whole point).
                        //
                        // WHICH of those applies is decided in Go and pushed
                        // (notes_arrival.go). It used to be decided here, by
                        // comparing VERSES, which answered the question this
                        // comment describes only when the link happened to
                        // point at the note's own verse.
                        //
                        // A band that is not reserved yet (noteBandSpan null —
                        // refreshNoteSticker defers its measure below 60dp, and
                        // that runnable can land after this one) falls through
                        // to the verse's own line, never to nothing: silence
                        // here is indistinguishable from "already there" and
                        // leaves the reader wherever they were.
                        if (noteArrival == ARRIVE_BAND && noteBandSpan != null) {
                            int paraOff = paragraphStartOf(text.getText(), r[0]);
                            int paraLine = layout.getLineForOffset(paraOff);
                            top = layout.getLineTop(paraLine) - noteBandSpan.band;
                            // The drawn stack takes the centering lift and can
                            // sit ABOVE the band top; a target that ignored it
                            // ate the lead — nearly all of it at the largest
                            // text size — and the reader arrived with the pill
                            // against the screen edge. Land on whichever is
                            // higher: the band top or the lifted stack's top.
                            android.graphics.Rect ab = new android.graphics.Rect();
                            text.getPaint().getTextBounds("N", 0, 1, ab);
                            int ink = btPillStackInkTop(layout, noteBandSpan, paraOff,
                                    dp(NOTE_PILL_H), ab.height());
                            if (ink >= 0 && ink < top) top = ink;
                        }
                        int y = text.getTotalPaddingTop() + top - dp(NOTE_LEAD);
                        ownScrollTo(Math.max(y, 0));
                        float[] at = anchorAt(Math.max(y, 0));
                        notePlacement(at != null ? (int) at[0] : 0, at != null ? at[1] : 0f,
                                Math.max(y, 0));
                        // Consumed — BOTH of them. Clearing pendingVerse is what
                        // prevents later layout callbacks from applying it again.
                        // Clearing pendingPlace prevents the fresh chapter's
                        // top/restore fallback from undoing this placement.
                        pendingVerse = 0;
                        pendingPlace = false;
                        return;
                    }
                    // The text is fully indexed and this verse genuinely is not
                    // present. Disarm it and use the fresh chapter's fallback.
                    pendingVerse = 0;
                }
                if (!pendingPlace) {
                    // Nothing armed and no fresh chapter to place: leave the
                    // reader exactly where they are.
                    if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "apply: nothing to do"
                            + " (pendingVerse=" + pendingVerse + ") — leaving the scroll alone");
                    return;
                }
                if (!placementLayoutReady() || (pendingRestoreVerse > 0 && verseNums.length == 0)) return;
                pendingPlace = false;
                if (applySemanticReflow()) return;
                int vy = pendingRestoreVerse > 0 ? anchorY(pendingRestoreVerse, pendingRestoreWithin) : -1;
                if (vy >= 0) {
                    if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "apply: placing at verse "
                            + pendingRestoreVerse + " +" + pendingRestoreWithin);
                    ownScrollTo(vy);
                    notePlacement(pendingRestoreVerse, pendingRestoreWithin, vy);
                } else if (pendingFrac >= 0) {
                    if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "apply: placing at frac "
                            + pendingFrac);
                    ownScrollTo(Math.round(pendingFrac * scrollRange()));
                    notePlacement(0, 0f, Math.round(pendingFrac * scrollRange()));
                } else {
                    if (SCROLL_DEBUG) android.util.Log.i("BtScroll", "apply: placing at TOP");
                    ownScrollTo(0);
                }
            }
        });
    }

    /** armRestore arms/updates the one-shot scroll target without touching the
     *  text: the verse first, else the fraction; verse <= 0 and frac < 0
     *  disarm. */
    public static void armRestore(final int verse, final float within, final float frac, final boolean reflow) {
        UI.post(new Runnable() {
            @Override public void run() {
                pendingFrac = frac;
                pendingRestoreVerse = verse > 0 ? verse : 0;
                pendingRestoreWithin = within;
                if (!reflow) {
                    clearSemanticReflow();
                    UI.removeCallbacks(scrollIdle);
                }
                // A live repeat must capture where the reader is now. Its
                // unchanged saved arguments remain the pending page's fallback.
                if (text == null || reflow) return;
                int vy = verse > 0 ? anchorY(verse, within) : -1;
                if (vy >= 0) ownScrollTo(vy);
                else if (frac >= 0) ownScrollTo(Math.round(frac * scrollRange()));
            }
        });
    }

    /** getScrollAnchor is read by the Go side when persisting the reading
     *  position: {verse, within, frac} (lastAnchor). */
    public static float[] getScrollAnchor() {
        float[] a = lastAnchor;
        return new float[]{a[0], a[1], a[2]};
    }

    /** windowWidthDp is the activity window's width in dp, from its current
     *  configuration (screenWidthDp follows rotation and multi-window): the
     *  reading page's estimate before the overlay has laid out, read by the Go
     *  side. 0 before an activity exists. */
    public static float windowWidthDp() {
        try {
            return activity != null ? activity.getResources().getConfiguration().screenWidthDp : 0f;
        } catch (Throwable t) {
            return 0f;
        }
    }

    /** windowHeightDp is the activity window's height in dp, from the same
     *  configuration (screenHeightDp): with the width, the window's size and
     *  shape before the Fyne canvas has a size, read by the Go side. 0 before
     *  an activity exists. */
    public static float windowHeightDp() {
        try {
            return activity != null ? activity.getResources().getConfiguration().screenHeightDp : 0f;
        } catch (Throwable t) {
            return 0f;
        }
    }

    /** timeZoneID is the device's zone database name (Europe/London), read by the
     *  Go side to set its local zone: Go's own Android start-up leaves that at
     *  UTC, and fyne's launch-time repair fixes only the offset then in force. */
    public static String timeZoneID() { return java.util.TimeZone.getDefault().getID(); }

    /** setFrame stores the RAW Fyne pixel frame; applyFrame adds the screen origin. */
    public static void setFrame(final int x, final int y, final int w, final int h) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (dialog == null) return;
                if (frameW > 1 && w > 1 && frameW != w && pendingReflowFrac < 0
                        && pendingVerse <= 0 && !pendingPlace && scroll != null) {
                    captureSemanticReflow();
                    if (placementAwaitsReplace()) {
                        // The text has laid out at another width since the
                        // placement and has not been put back yet, so the
                        // scroll position reads that layout, not the place
                        // the reader was given.
                        pendingReflowVerse = placedVerse;
                        pendingReflowWithin = placedWithin;
                        pendingReflowFrac = placedFrac;
                    } else {
                        int range = scrollRange();
                        float[] a = anchorAt(scroll.getScrollY());
                        pendingReflowVerse = a != null ? (int) a[0] : 0;
                        pendingReflowWithin = a != null ? a[1] : 0f;
                        pendingReflowFrac = range > 0
                                ? clamp01((float) scroll.getScrollY() / range) : lastFrac;
                    }
                    placedAtMs = 0; // the reflow carries the placement from here
                    pendingReflowFromW = content != null ? content.getWidth() : 0;
                    lastAnchor = new float[]{pendingReflowVerse, pendingReflowWithin, pendingReflowFrac};
                } else if (pendingReflowFrac >= 0 && w > 1 && content != null
                        && w == pendingReflowFromW && content.getWidth() == pendingReflowFromW) {
                    // The width came back before the text laid out at any
                    // other: nothing will reflow, so applyPendingReflow never
                    // runs, and a reflow left armed makes the scroll listener
                    // drop every scroll of the reader's until the next
                    // chapter. A frame wider than the canvas for one pass of
                    // the mobile driver's paint did that, and the saved
                    // position stayed where the reader had arrived.
                    pendingReflowFrac = -1f;
                    pendingReflowVerse = 0;
                }
                frameX = x;   // RAW Fyne pixel coords (relative to the activity window).
                frameY = y;   // The decor's on-screen origin is added in applyFrame.
                frameW = w;
                frameH = h;
                if (dialog.isShowing()) {
                    applyFrame();
                } else if (wantShown) {
                    applyShow(); // a show() arrived before the first real frame
                }
            }
        });
    }

    // The last one-shot placement, an arrival or a restore: where it put the
    // reader, the text's width it was made at, and when. setFrame arms no
    // reflow while a placement is pending, and the placement runs at the
    // layout the text has when it runs, which can be a width the frame has
    // already left: the text then lays out again with nothing to re-place
    // the reader, or a frame that arrives in between arms a reflow from the
    // scroll position read against the other layout. A restore of John 3:14
    // made at 1017 px, with the text laying out at 954 px straight after,
    // put the reader at 13. For a moment after a placement, until the
    // reader scrolls, a width change re-places it (replaceAfterWidth) and a
    // reflow armed meanwhile carries it (setFrame).
    private static final long PLACEMENT_WIDTH_WINDOW_MS = 600;
    private static int placedVerse = 0;
    private static float placedWithin = 0f, placedFrac = 0f;
    private static int placedContentW = 0;
    private static long placedAtMs = 0;

    private static void notePlacement(int verse, float within, int y) {
        int range = scrollRange();
        placedVerse = verse > 0 ? verse : 0;
        placedWithin = within;
        placedFrac = range > 0 ? clamp01((float) y / range) : 0f;
        placedContentW = content != null ? content.getWidth() : 0;
        placedAtMs = android.os.SystemClock.uptimeMillis();
    }

    // placementAwaitsReplace: the text now lays out at a width other than
    // the one a placement of moments ago was made at, and the placement has
    // not been put back in it.
    private static boolean placementAwaitsReplace() {
        return placedAtMs != 0 && content != null && content.getWidth() != placedContentW
                && android.os.SystemClock.uptimeMillis() - placedAtMs <= PLACEMENT_WIDTH_WINDOW_MS;
    }

    // replaceAfterWidth runs on a change of the text's width: a placement
    // made at another width moments before is put back where it was, in the
    // text as it now lays out, unless a reflow, a reader's scroll or a new
    // chapter has taken it over by the time the post runs.
    private static void replaceAfterWidth(int width) {
        if (placedAtMs == 0 || width == placedContentW) return;
        if (android.os.SystemClock.uptimeMillis() - placedAtMs > PLACEMENT_WIDTH_WINDOW_MS) {
            placedAtMs = 0;
            return;
        }
        if (scroll == null) return;
        scroll.post(new Runnable() {
            @Override public void run() {
                if (scroll == null || text == null || placedAtMs == 0 || pendingReflowFrac >= 0
                        || pendingVerse > 0 || pendingPlace) return;
                if (applySemanticReflow()) return;
                int vy = placedVerse > 0 ? anchorY(placedVerse, placedWithin) : -1;
                ownScrollTo(vy >= 0 ? vy : Math.round(placedFrac * scrollRange()));
                if (content != null) placedContentW = content.getWidth();
            }
        });
    }

    private static void applyPendingReflow() {
        if (scroll == null || pendingReflowFrac < 0 || pendingVerse > 0 || pendingPlace) return;
        final float frac = pendingReflowFrac;
        scroll.post(new Runnable() {
            @Override public void run() {
                if (scroll == null || pendingReflowFrac != frac
                        || pendingVerse > 0 || pendingPlace) return;
                int vy = pendingReflowVerse > 0 ? anchorY(pendingReflowVerse, pendingReflowWithin) : -1;
                pendingReflowFrac = -1f;
                pendingReflowVerse = 0;
                if (!applySemanticReflow()) ownScrollTo(vy >= 0 ? vy : Math.round(frac * scrollRange()));
            }
        });
    }

    private static void applyFrame() {
        if (dialog == null || !dialog.isShowing()) return;
        try {
            int[] o = windowContentOrigin();
            Window w = dialog.getWindow();
            WindowManager.LayoutParams lp = w.getAttributes();
            lp.x = frameX + o[0];
            lp.y = frameY + o[1];
            lp.width = frameW;
            lp.height = frameH;
            w.setAttributes(lp);
            // The reporter column is placed against this frame
            // (applyReadingPadding), so a frame that moves re-centres it — and
            // the note card is laid out against the column, so a move that
            // changed the padding re-derives the card as a width change would.
            if (applyReadingPadding()) refreshNoteSticker();
        } catch (Throwable ignored) {
            // Window torn down mid-update (activity recreation) — harmless.
        }
    }

    // windowContentOrigin returns the ON-SCREEN origin of the Fyne GL canvas, which
    // this screen-absolute overlay (FLAG_LAYOUT_IN_SCREEN) must add to the raw Fyne
    // frame coords. Fyne insets its canvas below the status bar + display cutout
    // (e.g. y=136). Computed as decorTop + systemWindowInsetTop so it's correct in
    // BOTH window modes seen on Android 15 / target 35:
    //   - inset window (decor at [0,136]): 136 + 0 = 136
    //   - edge-to-edge window (decor at [0,0], enforced by target 35): 0 + 136 = 136
    // Resolved at apply time (not cached in setFrame) + re-asserted from applyShow,
    // because on a COLD START both terms read 0 until the window settles — caching
    // then would freeze the overlay 136px too high (over the header / audio transport).
    //
    // MINUS THE TASK'S OWN ORIGIN. The overlay is a Dialog, and the window
    // manager resolves a dialog's x/y against its TASK bounds, not the display
    // — FLAG_LAYOUT_IN_SCREEN does not change that. The decor's on-screen
    // location includes the task origin, so in a task that does not start at
    // the display origin (the bottom or right pane of split-screen, a freeform
    // window) the origin was counted twice and the overlay landed a whole pane
    // away, pinned to the far edge. The window metrics' bounds ARE the task
    // origin on API 30+, and (0,0) for a full-screen task, so the subtraction
    // is a no-op in the case that always worked. Below API 30 there is no
    // cheap way to read the task origin; a split pane there keeps the old
    // placement.
    private static int[] windowContentOrigin() {
        int[] loc = new int[2];
        int addTop = 0, addLeft = 0, taskLeft = 0, taskTop = 0;
        try {
            View decor = activity.getWindow().getDecorView();
            decor.getLocationOnScreen(loc);
            android.view.WindowInsets wi = decor.getRootWindowInsets();
            if (wi != null) {
                addTop = wi.getSystemWindowInsetTop();
                addLeft = wi.getSystemWindowInsetLeft();
            }
            if (android.os.Build.VERSION.SDK_INT >= 30) {
                android.graphics.Rect b = activity.getWindowManager().getCurrentWindowMetrics().getBounds();
                taskLeft = b.left;
                taskTop = b.top;
            }
        } catch (Throwable ignored) {}
        return new int[]{ loc[0] - taskLeft + addLeft, loc[1] - taskTop + addTop };
    }

    // Re-assert the frame after the decor settles (see applyFrame's cold-start note).
    private static final Runnable reassertFrame = new Runnable() {
        @Override public void run() { applyFrame(); }
    };

    public static void show() {
        UI.post(new Runnable() {
            @Override public void run() {
                wantShown = true;
                applyShow();
            }
        });
    }

    private static void applyShow() {
        if (dialog == null || suppressed || !wantShown) return;
        if (frameW <= 1 || frameH <= 1) return; // no real frame yet — setFrame retries
        if (activity == null || activity.isFinishing()) return;
        try {
            if (!dialog.isShowing()) {
                pendingModalResume = semanticReflow != null && pendingVerse <= 0 && !pendingPlace;
                dialog.show();
            }
            applyFrame();
            text.requestFocus(); // selection needs the view to hold focus in its window
            applyFollowVisibility(); // re-assert the pill after the overlay comes up
            // Cold start: the decor may not be at its final on-screen origin yet, so
            // the applyFrame above can resolve a too-high position; re-assert once the
            // window has settled so a later apply captures the real origin.
            UI.removeCallbacks(reassertFrame);
            UI.postDelayed(reassertFrame, 250);
            UI.postDelayed(reassertFrame, 700);
        } catch (Throwable t) {
            // Stale window token during an activity teardown — init() rebuilds
            // the Dialog against the next activity, and Go re-drives visibility.
        }
    }

    public static void hide() {
        UI.post(new Runnable() {
            @Override public void run() {
                wantShown = false;
                if (!suppressed) {
                    recreatedReading = null;
                    clearSemanticReflow();
                }
                // The popup is a window of its own: hiding the Dialog leaves it
                // up, over another tab or a Fyne sheet, acting on a selection
                // dismissSelection is about to clear.
                dismissStudyPopup();
                if (dialog == null || !dialog.isShowing()) return;
                dismissSelection();
                dialog.hide();
            }
        });
    }

    /** suppress hides AND latches (modal up); unsuppress only clears the latch. */
    public static void suppress() {
        UI.post(new Runnable() {
            @Override public void run() {
                // Keep the original visible point while modal/keyboard layouts
                // reflow the hidden reader. Repeated suppression must not sample
                // an intermediate width; selection is still dismissed below.
                if (!suppressed && dialog != null && dialog.isShowing()) captureSemanticReflow();
                pendingModalResume = false;
                suppressed = true;
                dismissStudyPopup(); // as in hide(): never over the modal
                dismissSelection();
                if (dialog == null || !dialog.isShowing()) return;
                dialog.hide();
            }
        });
    }

    public static void unsuppress() {
        UI.post(new Runnable() {
            @Override public void run() { suppressed = false; }
        });
    }

    // Clearing the selection takes the floating toolbar down with it — the
    // Android analog of iOS resignFirstResponder before hiding, so the menu
    // never floats orphaned over a Fyne modal.
    private static void dismissSelection() {
        // A replacement activity may still owe its first import. Retain only
        // the parked position so closing a modal cannot revive its selection.
        if (recreatedReading != null) recreatedReading = new RecreatedReading(recreatedReading);
        if (text == null) return;
        CharSequence cs = text.getText();
        if (cs instanceof Spannable) Selection.removeSelection((Spannable) cs);
    }

    /**
     * shareText opens the system share sheet for every text verb: Share with
     * note, Share with citation, Share as link and the verse of the day's
     * Share. A share the reader started must not end in silence (shareNotice),
     * so a chooser that cannot start says so, as shareImage's does. Uncaught,
     * the failure was thrown on the UI thread, out of this Runnable, and took
     * the app down with it. With no activity there is nothing to show a
     * message on, and the return stays bare.
     */
    public static void shareText(final String body) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (activity == null) return;
                try {
                    Intent i = new Intent(Intent.ACTION_SEND);
                    i.setType("text/plain");
                    i.putExtra(Intent.EXTRA_TEXT, body);
                    activity.startActivity(Intent.createChooser(i, null));
                } catch (Throwable t) {
                    android.util.Log.w("BtBridge", "shareText failed", t);
                    shareNotice("Could not share the passage.");
                }
            }
        });
    }

    /**
     * shareImage opens the system share sheet with the rendered verse card (a
     * PNG the Go side wrote to the app cache at `path`). Sharing a file needs a
     * content:// URI; rather than ship a FileProvider (which would need a custom
     * manifest + androidx we don't bundle), we publish the PNG through
     * MediaStore and share that URI. Side effect: the card also lands in the
     * user's Pictures — which is reasonable for an image the user is exporting.
     */
    /**
     * A SHARE THE READER STARTED MUST NEVER END IN SILENCE.
     *
     * Publishing through MediaStore needs no permission from API 29, where
     * each app owns what it inserts. Below that it writes to shared storage,
     * so WRITE_EXTERNAL_STORAGE must be requested at runtime on supported
     * API 24..28. The earlier API 23..28 path declared the permission but
     * never requested it, so the insert was refused. Every
     * failure then returned quietly: the reader
     * tapped Share as image and nothing happened at all — no sheet, no error,
     * not even a wrong result to report. Two of the paths out of this method
     * were a bare `return` and a `Log.w` nobody sees on a phone.
     *
     * The request is fire-and-forget, matching maybeRequestNotifPermission:
     * GoNativeActivity overrides no onRequestPermissionsResult, so there is no
     * callback to resume on, and the honest thing is to ask and say so rather
     * than pretend the share is still coming.
     */
    private static void shareNotice(String msg) {
        try {
            if (activity != null) Toast.makeText(activity, msg, Toast.LENGTH_LONG).show();
        } catch (Throwable ignored) {}
    }

    /**
     * shareFailed says msg in the share's toast (shareNotice) for a share the
     * Go side could not finish before anything reached this bridge: a card
     * the preview could not draw, said in the words shareImage says for a
     * card it cannot share (sayShareFailed, share_failed.go).
     */
    public static void shareFailed(final String msg) {
        UI.post(new Runnable() {
            @Override public void run() { shareNotice(msg); }
        });
    }

    private static boolean needsLegacyStoragePermission() {
        // 23 is the floor because checkSelfPermission and requestPermissions
        // do not exist below it — and below it there is nothing to ask for,
        // the manifest declaration having been granted at install.
        if (Build.VERSION.SDK_INT < 23 || Build.VERSION.SDK_INT >= 29 || activity == null) {
            return false;
        }
        try {
            return activity.checkSelfPermission("android.permission.WRITE_EXTERNAL_STORAGE")
                    != PackageManager.PERMISSION_GRANTED;
        } catch (Throwable t) {
            return false; // cannot tell; let the insert speak for itself
        }
    }

    public static void shareImage(final String path) {
        UI.post(new Runnable() {
            @Override public void run() {
                if (activity == null) return;
                if (needsLegacyStoragePermission()) {
                    try {
                        activity.requestPermissions(
                                new String[]{"android.permission.WRITE_EXTERNAL_STORAGE"}, 0xB1B8);
                    } catch (Throwable ignored) {}
                    shareNotice("BibleText needs permission to save the card. Allow it, then share again.");
                    return;
                }
                android.net.Uri uri = null;
                try {
                    java.io.File f = new java.io.File(path);
                    android.content.ContentValues cv = new android.content.ContentValues();
                    cv.put(MediaStore.Images.Media.DISPLAY_NAME,
                            f.getName().isEmpty() ? "bibletext-verse.png" : f.getName());
                    cv.put(MediaStore.Images.Media.MIME_TYPE, "image/png");
                    android.content.ContentResolver cr = activity.getContentResolver();
                    uri = cr.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, cv);
                    if (uri == null) {
                        shareNotice("Could not prepare the card to share.");
                        return;
                    }
                    java.io.InputStream in = new java.io.FileInputStream(f);
                    java.io.OutputStream out = cr.openOutputStream(uri);
                    byte[] buf = new byte[8192];
                    int n;
                    while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
                    in.close();
                    out.close();
                    Intent i = new Intent(Intent.ACTION_SEND);
                    i.setType("image/png");
                    i.putExtra(Intent.EXTRA_STREAM, uri);
                    i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    activity.startActivity(Intent.createChooser(i, null));
                } catch (Throwable t) {
                    android.util.Log.w("BtBridge", "shareImage failed", t);
                    shareNotice("Could not share the card.");
                    if (uri != null) {
                        try { activity.getContentResolver().delete(uri, null, null); } catch (Throwable ignored) {}
                    }
                }
            }
        });
    }
}
