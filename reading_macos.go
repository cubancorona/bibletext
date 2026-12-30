//go:build darwin && !ios

package bibletext

// Native-macOS reading pane: a real AppKit NSTextView (editable=NO,
// selectable=YES) inside an NSScrollView, attached to the Fyne window's
// content view as an overlay. The user gets the full native macOS reading
// experience — character-level drag selection, and the system context menu
// on selection (curated below to Copy and Look Up, with the app's own study
// and share verbs appended) — none of which Fyne's widget.Entry can provide.
//
// This is the desktop twin of the iOS UITextView overlay (reading_ios.go); the
// two share buildChapterHTML so the typography and verse-number styling are
// identical. The Fyne side keeps a transparent placeholder widget that reserves
// the rectangle and, on every Resize/Move, pushes that rectangle (flipped into
// AppKit's bottom-left coordinate space) to the NSScrollView frame.

/*
// The Mac builds compile at the floor in config/product.json
// (macMinimumOSVersion, passed as -mmacosx-version-min), and an API newer
// than that floor, called without an @available check, is an error there
// rather than a warning: on an older macOS it can be an unrecognised selector
// or a missing symbol the moment it runs. cgo joins every file's CFLAGS for
// the package, so this holds every preamble a Mac build compiles. A build
// without the floor targets the macOS it runs on and cannot see such a call;
// the release builds can. Held by mac_floor_availability_contract_test.go.
#cgo CFLAGS: -x objective-c -fobjc-arc -Werror=unguarded-availability-new
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework QuartzCore

#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>   // CAShapeLayer, for the note bubble's outline
#import <stdlib.h>
#import <time.h>

// The note sticker, defined far below beside the rest of its machinery. Declared
// up here because btMacInstallPageLatched has to install the band right after it
// sets the text, and bibleTextMacScrollTV has to keep the sticker in view; both
// come first.
static void btMacRefreshNote(void);
static void btMacPlaceNoteAfterLayout(void);
void bibleTextNoteAction(int verb, int key);
enum { kMacNotePillTagBase = 2000 };
static CGFloat btMacNoteTopY(void);

// HBLayoutWatcher hears every completed layout pass of the reading text and
// re-places the note chrome against it. The card and the pills are subviews
// placed FROM the layout — nothing moves them when the text moves — and the
// text moves after they are placed more often than a refresh runs: the band
// query answers for the layout of the moment, and a later pass (a re-wrap, an
// attribute edit, the storage settling after an import) can put the passage
// a line lower with no refresh following. Measured: the card a line above its
// paragraph with the band's air under its tail, on the launch of a chapter
// with a saved position and an open note. It places; it does not refresh. The
// card's own reconcile may still install a band once when the band's height
// no longer matches the card's, which completes one more pass, after which
// the two agree and the pass places again without editing — bounded, and the
// same convergence the frame path relies on.
@interface HBLayoutWatcher : NSObject <NSLayoutManagerDelegate>
@end
@implementation HBLayoutWatcher
- (void)layoutManager:(NSLayoutManager *)lm didCompleteLayoutForTextContainer:(NSTextContainer *)tc atEnd:(BOOL)atEnd {
    if (!atEnd) return;
    // Off the layout pass itself: placing a view inside the pass is where the
    // reconcile's own re-entrancy trouble lives.
    dispatch_async(dispatch_get_main_queue(), ^{ btMacPlaceNoteAfterLayout(); });
}
@end
static HBLayoutWatcher *gMacLayoutWatcher = nil;
// The arrival classes, in noteArrival's own order (notes_arrival.go), and the
// class this render was pushed. Declared here, ahead of the other note state,
// because the scroll path is earlier in this file than any of it.
enum { kMacArriveNothing = 0, kMacArriveVerse = 1, kMacArriveBand = 2 };
// The twin of gNoteArrival (reading_ios.go): WHERE the view goes, decided in Go.
static int       gMacNoteArrival = 0;   // kMacArriveNothing
// The iOS twin's reason (gNoteArrivalVerse): the verse the arrival is expressed
// against, so an unresolvable band falls back to a verse rather than silence.
static int       gMacNoteArrivalVerse = 0;

// How far below the top of the viewport an arrival lands (spec: Lead). Declared
// here rather than with the other spec constants because the scroll path is
// earlier in this file than they are.
static const CGFloat kMacNoteLead = 16;

// Forward-declared for the scroll path, which needs
// and which therefore sits well above the sticker's own section.
static BOOL btMacNotePresent(void);
static NSRange btMacNoteAnchorRange(NSTextStorage *ts, NSUInteger len);

// Implemented in Go (ai_menu_darwin.go, //export). Called when the reader picks
// an AI study action; it copies every string immediately. lo/hi is the
// selection's verse span, resolved against the verse-number runs of the text
// storage at action time (0,0 = unresolved) — position, not text, decides which
// verses a share or cross-reference cites. heading is 1 when the whole
// selection lies in a publisher's heading (btMacHeadingSelectionVerse), and lo
// and hi are then the verse below it. lead is the selection's place in verse
// lo: the text from lo's number to the selection's first character, NULL when
// there is none (docs/SELECTION_OFFSET.md). book and chapter are the chapter
// the storage holds (gMacTextBook), NULL and 0 before one lands.
extern void bibleTextAIMenuTapped(char *action, char *text, int lo, int hi, int heading, char *lead, char *book, int chapter);
// Sibling callback for the non-AI selection-menu actions (Share verse, …).
extern void bibleTextStudyMenuTapped(char *action, char *text, int lo, int hi, int heading, char *lead, char *book, int chapter);
// The chapter the text view's storage holds, as Go named it when it pushed
// the chapter (bibleTextMacTVSetChapter): the menu's actions read it from
// the storage with the selection's text, span and lead, and hand it to Go
// beside them, since the reader's chapter in Go can have moved on by then.
// Written only where the storage is replaced (bibleTextMacTVSetHTML), from
// the chapter announced just ahead of that HTML on the main queue. Main
// thread only.
static NSString *gMacTextBook = nil;
static int gMacTextChapter = 0;
static NSString *gMacNextBook = nil;
static int gMacNextChapter = 0;
// Defined below with the rest of the verse-number machinery (it needs the font
// threshold); declared here because the menu handlers above it use it.
static void btMacVerseSpanForRange(NSTextStorage *ts, NSRange sel, int *outLo, int *outHi, NSUInteger *outLoLoc);
static NSString *btMacSelectionLead(NSTextStorage *ts, NSRange sel, int lo, NSUInteger loLoc);
static NSInteger btMacHeadingSelectionVerse(NSTextStorage *ts, NSRange r);
// Whether a selection holds a character of a verse's words (defined beside
// the heading test it reads).
static BOOL btMacSelectionHoldsScripture(NSTextStorage *ts, NSRange r);
// Where scripture ends and the appended translators'-footnote section starts
// (== length when there is none); defined beside the font threshold it shares
// its derivation with. The selection menu and its verbs clamp to it — and to
// the content START (past the Psalm superscription; tentative definition,
// initialised beside its finder below).
static NSUInteger btMacContentEnd(NSTextStorage *ts);
static NSUInteger gMacContentStart;
// Posted when the reader scrolls by hand while read-along is live (audio_export_apple.go).
extern void bibleTextReadAlongUserScrolled(void);
// The reader scrolled by hand (wheel, trackpad, scroller drag). The Go side
// drops any pending restore target — a saved position the reader has just
// scrolled away from must not be re-applied by a later same-chapter rebuild —
// and saves the live position. Declared here because HBReadingTextView is
// defined above the restore globals; defined beside them.
extern void bibleTextReadingScrolled(void);
// The width the reading text has, reported whenever it changes, so the page can
// be chosen from it (reading_page_width_darwin.go).
extern void btMacReadingWidthChanged(double w);
static void btMacUserScrolled(void);
// Posted when the floating "Follow narration" button is clicked (audio_export_apple.go).
extern void bibleTextReadAlongFollowTapped(void);
// The note sticker's three verbs (ai_menu_darwin.go, //go:build darwin — so the
// same exports already serve iOS's bubble; macOS calls them from the same kind
// of buttons for the same reasons).
extern void bibleTextNoteHidden(void);
extern void bibleTextNoteDeleted(void);
extern void bibleTextNoteRestored(void);
// The expanded sticker's count region ("2 of 3 in this chapter ›") — advances
// focus to the next note on the passage, wrapping.
extern void bibleTextNoteNextTapped(void);

// Selection-menu AI gate, mirroring the Settings → Assistant choice ("None" turns
// AI off). Set from Go (btMacSetAIEnabled) when the reading host is built and
// whenever the setting changes; menuForEvent: reads it to include or omit the
// "Study with AI" submenu. Defaults to on, matching the preference's default.
// Whether to offer writing a note in the contextual menu. Pushed from Go on
// every reading-view build, like the iOS twin.
static int gBTMacNotesEnabled = 1;
void btMacSetNotesEnabled(int on) { gBTMacNotesEnabled = on; }

static int gBTAIEnabled = 1;
void btMacSetAIEnabled(int on) { gBTAIEnabled = on; }
static int gBTMacAskEnabled = 0;
void btMacSetAskEnabled(int on) { gBTMacAskEnabled = on; }

// HBReadingTextView adds a "Study with AI" submenu (Explain / Analyze context /
// Analyze translation / Compare perspectives: the verbs of aiStudyVerbs, which a
// source test holds this list to) to the right-click selection menu and hands
// the selected text to Go.
// BEGIN MAC GEOMETRY SCROLL OWNERSHIP
// AppKit can adjust a clip origin while laying out a viewport or resizing its
// document. These synchronous geometry effects belong to the pane, not to a
// reader scroll. A counter nests with the bridge's existing scroll ownership.
static int gMacOwnScroll = 0;

@interface HBReadingScrollView : NSScrollView
@end
@implementation HBReadingScrollView
- (void)setFrame:(NSRect)frame {
    BOOL changed = !NSEqualSizes(frame.size, self.frame.size);
    if (changed) gMacOwnScroll++;
    @try { [super setFrame:frame]; }
    @finally { if (changed) gMacOwnScroll--; }
}
- (void)setFrameSize:(NSSize)size {
    BOOL changed = !NSEqualSizes(size, self.frame.size);
    if (changed) gMacOwnScroll++;
    @try { [super setFrameSize:size]; }
    @finally { if (changed) gMacOwnScroll--; }
}
- (void)tile {
    gMacOwnScroll++;
    @try { [super tile]; }
    @finally { gMacOwnScroll--; }
}
@end
// END MAC GEOMETRY SCROLL OWNERSHIP

@interface HBReadingScrollView (BTZoom) <NSMenuItemValidation>
- (void)btSmartMagnifyAtWindowPoint:(NSPoint)winPt animated:(BOOL)animated;
- (void)btZoomActualSize:(id)sender;
- (void)btZoomIn:(id)sender;
- (void)btZoomOut:(id)sender;
@end

@interface HBReadingTextView : NSTextView
@end

@implementation HBReadingTextView

// BEGIN MAC TEXT GEOMETRY SCROLL OWNERSHIP
- (void)setFrame:(NSRect)frame {
    BOOL changed = !NSEqualSizes(frame.size, self.frame.size);
    if (changed) gMacOwnScroll++;
    @try { [super setFrame:frame]; }
    @finally { if (changed) gMacOwnScroll--; }
}
- (void)setFrameSize:(NSSize)size {
    BOOL changed = !NSEqualSizes(size, self.frame.size);
    if (changed) gMacOwnScroll++;
    @try { [super setFrameSize:size]; }
    @finally { if (changed) gMacOwnScroll--; }
}
// END MAC TEXT GEOMETRY SCROLL OWNERSHIP


- (NSString *)hbSelectedText {
    NSRange sel = self.selectedRange;
    if (sel.length == 0 || NSMaxRange(sel) > self.textStorage.length) return @"";
    return [self.textStorage.string substringWithRange:sel];
}

// hbScriptureSelection is the selection clamped to the scripture half of the
// storage: a selection wholly inside the appended translators'-footnote
// section comes back {NSNotFound, 0}; one that straddles the boundary is cut
// at it. The app's Share/AI/citation verbs act on THIS, never the raw
// selection, so the translators' words can never be dispatched or attributed
// as scripture (the system Copy still copies what the reader selected).
- (NSRange)hbScriptureSelection {
    NSRange sel = self.selectedRange;
    if (sel.length == 0 || NSMaxRange(sel) > self.textStorage.length) return NSMakeRange(NSNotFound, 0);
    NSUInteger contentEnd = btMacContentEnd(self.textStorage);
    if (sel.location >= contentEnd) return NSMakeRange(NSNotFound, 0);
    if (NSMaxRange(sel) > contentEnd) sel.length = contentEnd - sel.location;
    NSUInteger contentStart = gMacContentStart <= self.textStorage.length ? gMacContentStart : 0;
    if (NSMaxRange(sel) <= contentStart) return NSMakeRange(NSNotFound, 0);
    if (sel.location < contentStart) {
        sel.length -= contentStart - sel.location;
        sel.location = contentStart;
    }
    return sel;
}

- (NSMenu *)menuForEvent:(NSEvent *)event {
    NSMenu *menu = [super menuForEvent:event];
    if (menu == nil || self.selectedRange.length == 0) return menu;

    // Snapshot the AI gate once so the menu is structurally consistent even if
    // the flag flips mid-build (it's read twice below: the AI-vs-xref slot and
    // the trailing xref add).
    BOOL aiOn = gBTAIEnabled != 0;

    // Curate the default selection menu down to the essentials. macOS auto-adds a
    // long list a Bible reader doesn't need — Translate, Search-the-web, Speech,
    // Font/Spelling/Substitutions, and its own Share (which duplicates ours below).
    // Keep only Copy and Look Up; drop the rest (and the now-stray separators), then
    // append our group. (The "Services" submenu is injected later, at display time,
    // so it can't be removed here — validRequestorForSendType: below suppresses it.)
    NSMutableArray<NSMenuItem *> *drop = [NSMutableArray array];
    for (NSMenuItem *it in menu.itemArray) {
        if (it.action == @selector(copy:) || [it.title hasPrefix:@"Look Up"]) continue;
        [drop addObject:it];
    }
    for (NSMenuItem *it in drop) [menu removeItem:it];

    // The appended translators'-footnote section gets the SYSTEM verbs only
    // (Copy, Look Up): the app's Share/AI/citation verbs would attribute the
    // translators' words to scripture. A selection wholly inside the section
    // keeps the curated menu as-is; the verbs themselves clamp a straddling
    // selection (hbScriptureSelection), so nothing below needs to.
    if (self.selectedRange.location >= btMacContentEnd(self.textStorage) ||
        NSMaxRange(self.selectedRange) <= gMacContentStart) return menu;

    // Our group below — set off by a separator, but only if Copy / Look Up survived
    // the curation above. With AI on (an assistant chosen in Settings): Study with
    // AI, Share, Cross-references (same order as iOS). With AI off ("None"):
    // Cross-references takes the study slot at the top, then Share.
    if (menu.numberOfItems > 0) [menu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *xref = [[NSMenuItem alloc] initWithTitle:@"Cross-references" action:@selector(hbCrossRefs:) keyEquivalent:@""];
    xref.target = self;

    // A selection that holds no word of Scripture, a heading's words, a
    // verse number or a mark of a verse's words alone, cut as the verbs cut
    // it, gets no Study with AI, and Share and Cross-references keep their
    // places (btMacSelectionHoldsScripture).
    NSRange scripture = [self hbScriptureSelection];
    BOOL study = aiOn && scripture.location != NSNotFound &&
        btMacSelectionHoldsScripture(self.textStorage, scripture);
    if (study) {
        NSMenu *ai = [[NSMenu alloc] initWithTitle:@"Study with AI"];
        for (NSArray *pair in @[@[@"Explain", @"explain"],
                                @[@"Analyze context", @"context"],
                                @[@"Analyze translation", @"translation"],
                                @[@"Compare perspectives", @"compare"],
                                @[@"Ask a question…", @"ask"]]) {
            if ([pair[1] isEqualToString:@"ask"] && !gBTMacAskEnabled) continue;
            SEL action = NSSelectorFromString([NSString stringWithFormat:@"hbAI_%@:", pair[1]]);
            NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:pair[0] action:action keyEquivalent:@""];
            it.target = self;
            [ai addItem:it];
        }
        NSMenuItem *aiItem = [[NSMenuItem alloc] initWithTitle:@"Study with AI" action:nil keyEquivalent:@""];
        aiItem.submenu = ai;
        [menu addItem:aiItem];
    } else if (!aiOn) {
        [menu addItem:xref];
    }

    // Share → with citation / as image / as link (all go to the macOS share sheet).
    NSMenu *share = [[NSMenu alloc] initWithTitle:@"Share"];
    NSMenuItem *sc = [[NSMenuItem alloc] initWithTitle:@"Share with citation" action:@selector(hbShare_cite:) keyEquivalent:@""];
    sc.target = self;
    [share addItem:sc];
    NSMenuItem *si = [[NSMenuItem alloc] initWithTitle:@"Share as image" action:@selector(hbShare_image:) keyEquivalent:@""];
    si.target = self;
    [share addItem:si];
    NSMenuItem *sl = [[NSMenuItem alloc] initWithTitle:@"Share as link" action:@selector(hbShare_link:) keyEquivalent:@""];
    sl.target = self;
    [share addItem:sl];
    if (gBTMacNotesEnabled) {
        NSMenuItem *sn = [[NSMenuItem alloc] initWithTitle:@"Share with note" action:@selector(hbShare_link_note:) keyEquivalent:@""];
        sn.target = self;
        [share addItem:sn];
    }
    NSMenuItem *shareItem = [[NSMenuItem alloc] initWithTitle:@"Share" action:nil keyEquivalent:@""];
    shareItem.submenu = share;
    [menu addItem:shareItem];

    // Cross-references sits last (below AI and Share) when AI is on — its usual
    // spot; with AI off it was already added in the study slot above.
    if (aiOn) [menu addItem:xref];
    return menu;
}

// AppKit appends a "Services" submenu to a text view's contextual menu at display
// time — after menuForEvent: returns — so the curation above can never remove it.
// That submenu is only inserted when the responder chain offers a valid Services
// requestor, and NSTextView claims to be one (so Services can act on the selection).
// This read-only reading pane has no use for Services, so we opt out by claiming we
// neither send nor receive anything; with no requestor in the chain, AppKit never
// inserts the submenu. Copy / Look Up / our own actions don't go through Services.
- (id)validRequestorForSendType:(NSPasteboardType)sendType returnType:(NSPasteboardType)returnType {
    return nil;
}

// hbSendAI / hbSendStudy read the selection ONCE — text, verse span and lead
// from the same selectedRange, at action time — so the words dispatched and the
// span and lead placing them can never come from different selections; and
// the chapter the same storage holds (gMacTextBook), so Go reads them in it.
// A selection wholly inside a publisher's heading is the verse below it, with
// no lead: a heading's words mean the section it introduces
// (btMacHeadingSelectionVerse), where the number before them named the verse
// above.
- (void)hbSendAI:(const char *)action {
    NSRange sel = [self hbScriptureSelection];
    if (sel.location == NSNotFound || sel.length == 0) return;
    int lo = 0, hi = 0;
    NSUInteger loLoc = NSNotFound;
    btMacVerseSpanForRange(self.textStorage, sel, &lo, &hi, &loLoc);
    NSString *text = [self.textStorage.string substringWithRange:sel];
    NSString *lead = btMacSelectionLead(self.textStorage, sel, lo, loLoc);
    int heading = 0;
    NSInteger headVerse = btMacHeadingSelectionVerse(self.textStorage, sel);
    if (headVerse > 0) { lo = hi = (int)headVerse; lead = nil; heading = 1; }
    bibleTextAIMenuTapped((char *)action, (char *)text.UTF8String, lo, hi, heading, (char *)lead.UTF8String,
                          (char *)gMacTextBook.UTF8String, gMacTextChapter);
}
- (void)hbSendStudy:(const char *)action {
    NSRange sel = [self hbScriptureSelection];
    if (sel.location == NSNotFound || sel.length == 0) return;
    int lo = 0, hi = 0;
    NSUInteger loLoc = NSNotFound;
    btMacVerseSpanForRange(self.textStorage, sel, &lo, &hi, &loLoc);
    NSString *text = [self.textStorage.string substringWithRange:sel];
    NSString *lead = btMacSelectionLead(self.textStorage, sel, lo, loLoc);
    int heading = 0;
    NSInteger headVerse = btMacHeadingSelectionVerse(self.textStorage, sel);
    if (headVerse > 0) { lo = hi = (int)headVerse; lead = nil; heading = 1; }
    bibleTextStudyMenuTapped((char *)action, (char *)text.UTF8String, lo, hi, heading, (char *)lead.UTF8String,
                             (char *)gMacTextBook.UTF8String, gMacTextChapter);
}
// One hbAI_<action>: method per pair above: the menu builds each selector from
// the pair's action string by name, so a pair without its method is a silent
// no-op at run time, and a source test holds the two lists equal.
- (void)hbAI_explain:(id)sender     { [self hbSendAI:"explain"]; }
- (void)hbAI_context:(id)sender     { [self hbSendAI:"context"]; }
- (void)hbAI_translation:(id)sender { [self hbSendAI:"translation"]; }
- (void)hbAI_compare:(id)sender     { [self hbSendAI:"compare"]; }
- (void)hbAI_ask:(id)sender         { [self hbSendAI:"ask"]; }
- (void)hbCrossRefs:(id)sender      { [self hbSendStudy:"crossref"]; }
- (void)hbShare_cite:(id)sender     { [self hbSendStudy:"share-cite"]; }
- (void)hbShare_image:(id)sender    { [self hbSendStudy:"share-image"]; }
- (void)hbShare_link_note:(id)sender { [self hbSendStudy:"share-link-note"]; }
- (void)hbShare_link:(id)sender     { [self hbSendStudy:"share-link"]; }
// Target of the floating "Follow narration" button (btMacEnsureFollowBtn) — the
// text view doubles as its action target so no extra controller object is needed.
- (void)hbFollowTapped:(id)sender {
    bibleTextReadAlongFollowTapped();
}
// Targets of the note sticker's buttons — same arrangement as the follow pill,
// and the same three verbs the iOS bubble posts.
- (void)btNoteHide:(id)sender    { bibleTextNoteHidden(); }
- (void)btNoteDelete:(id)sender  { bibleTextNoteDeleted(); }
- (void)btNoteRestore:(id)sender { bibleTextNoteRestored(); }
// A per-paragraph pill's press — the iOS twin's shape: the tag carries the
// group key (offset past kMacNotePillTagBase so a default zero tag can never
// read as group 0), and the keyed verb opens the note the reader aimed at.
- (void)btNotePillTap:(id)sender {
    // 1 == noteActionRestore (notes_action.go's iota).
    bibleTextNoteAction(1, (int)((NSView *)sender).tag - kMacNotePillTagBase);
}
- (void)btNoteNext:(id)sender    { bibleTextNoteNextTapped(); }

- (void)smartMagnifyWithEvent:(NSEvent *)event {
    NSScrollView *sv = self.enclosingScrollView;
    if ([sv isKindOfClass:[HBReadingScrollView class]]) {
        [(HBReadingScrollView *)sv btSmartMagnifyAtWindowPoint:event.locationInWindow animated:YES];
        return;
    }
    [super smartMagnifyWithEvent:event];
}

@end

// gMacReporterIndent is the reporter page's FIRST-LINE INDENT in points, the
// AppKit twin of the iOS one, and the ONLY thing that marks a paragraph on this
// pane. The reporter stylesheet sets margin:0 deliberately — the octavo page
// separates paragraphs by indenting, not by spacing — so without this a new
// paragraph opens flush left on the next line, indistinguishable from an
// ordinary line wrap. This pane is ALWAYS in that layout (reporter_macos.go),
// so the publishers' paragraphing has been invisible here since the indent
// stopped being two literal spaces in the text.
//
// It cannot come from the stylesheet: the HTML importer drops text-indent. As a
// paragraph attribute it is typography rather than text, which is the point —
// the two spaces it replaced were read straight out of the text storage into
// the reader's clipboard by the system's Copy.
// Defined in reading_fonts_apple.go. Returns the shipped reading face at a
// run's own size and traits, with a cascade to the Hebrew face.
extern CTFontRef btReadingFontLike(CTFontRef src);
// Also there: the reading face at a size with the traits asked for, for the
// page set without the importer (btMacFallbackPage).
extern CTFontRef btReadingFontOfSize(CGFloat size, CTFontSymbolicTraits traits);

static CGFloat gMacReporterIndent = 0;

// The leading, as a multiple of each paragraph's own largest font. 0 leaves the
// importer's own line metrics alone (reading_face_scale.go).
static CGFloat gReadingLinePitchEm = 0;

void bibleTextMacSetReadingLinePitch(double em) { gReadingLinePitchEm = (CGFloat)em; }

static NSScrollView *gScroll = nil;
static NSTextView   *gTextView = nil;

// Character range of the highlighted verse (set when arriving from a search
// result), or {NSNotFound, 0} for a plain chapter. bibleTextMacScrollTV uses it
// to land the highlighted verse near the top instead of pinning to verse 1.
static NSRange gMacHighlightRange = {NSNotFound, 0};
// Share with note's picker, waiting for the re-import that puts the note's
// card on the page (bibleTextShareTextAtWords; the iOS twin's gWordsShare*).
static NSString *gMacWordsShareText = nil;
static NSUInteger gMacWordsShareToken = 0;
static int gMacWordsShareVerse = 0, gMacWordsShareAt = 0, gMacWordsShareLen = 0;
static void btMacPresentWordsShare(NSUInteger token);

// gReadingSuppressed is raised while a Fyne modal (chapter picker, AI panel, AI
// settings) is open. The native NSTextView floats above the whole Fyne canvas,
// so it must stay down for the duration of the modal — not just be hidden once.
// A layout pass behind the modal can call bibleTextMacTVShow again (e.g. a scroll
// re-pins the overlay), which would paint the verses back over the popup and
// steal its clicks. While suppressed, Show is a no-op; only Unsuppress clears it.
static BOOL gReadingSuppressed = NO;

// BEGIN MAC TEXT REFLOW ANCHOR
// A live reflow keeps a character and a fraction through its line, not the
// point distance from a verse number. The target survives a resize burst;
// taking a new line start after each wrap would accumulate drift.
typedef struct { BOOL valid, top; NSUInteger character; CGFloat lineFraction; } BTMacTextReflowAnchor;
static BTMacTextReflowAnchor gMacTextReflowAnchor = {NO, NO, 0, 0};
static NSString *gMacTextReflowModel = nil;

// Page grammars may differ in presentation whitespace (notably before the
// footnote section). Keep word boundaries but collapse whitespace runs, and
// retain the actual UTF-16 location of every canonical character.
static NSString *btMacReflowText(NSString *text, NSMutableArray<NSNumber *> *locations) {
    NSMutableString *model = [NSMutableString string];
    NSCharacterSet *space = NSCharacterSet.whitespaceAndNewlineCharacterSet;
    BOOL pendingSpace = NO;
    NSUInteger spaceStart = 0;
    for (NSUInteger i = 0; i < text.length; i++) {
        unichar ch = [text characterAtIndex:i];
        if ([space characterIsMember:ch]) {
            if (!pendingSpace) spaceStart = i;
            pendingSpace = model.length > 0;
            continue;
        }
        if (pendingSpace) {
            [model appendString:@" "];
            [locations addObject:@(spaceStart)];
            pendingSpace = NO;
        }
        [model appendString:[text substringWithRange:NSMakeRange(i, 1)]];
        [locations addObject:@(i)];
    }
    return model;
}

static BTMacTextReflowAnchor btMacCaptureTextReflow(NSTextView *tv, NSClipView *clip, NSString **model) {
    BTMacTextReflowAnchor anchor = {NO, NO, 0, 0};
    if (tv == nil || clip == nil || tv.textStorage.length == 0) return anchor;
    NSLayoutManager *lm = tv.layoutManager;
    [lm ensureLayoutForTextContainer:tv.textContainer];
    if (lm.numberOfGlyphs == 0) return anchor;
    CGFloat y = clip.bounds.origin.y - tv.frame.origin.y;
    CGFloat textY = MAX(0, y-tv.textContainerInset.height);
    NSUInteger glyph = [lm glyphIndexForPoint:NSMakePoint(0, textY) inTextContainer:tv.textContainer];
    if (glyph >= lm.numberOfGlyphs) return anchor;
    NSRange range;
    [lm lineFragmentRectForGlyphAtIndex:glyph effectiveRange:&range];
    NSUInteger character = [lm characterIndexForGlyphAtIndex:range.location];
    NSMutableArray<NSNumber *> *locations = [NSMutableArray array];
    NSString *canonical = btMacReflowText(tv.string, locations);
    NSUInteger index = 0;
    while (index < locations.count && locations[index].unsignedIntegerValue < character) index++;
    if (index == locations.count) return anchor;
    glyph = [lm glyphIndexForCharacterAtIndex:locations[index].unsignedIntegerValue];
    NSRect line = [lm lineFragmentRectForGlyphAtIndex:glyph effectiveRange:NULL];
    if (line.size.height <= 0) return anchor;
    anchor.valid = YES;
    anchor.top = y <= 0.5;
    anchor.character = index;
    anchor.lineFraction = (y-tv.textContainerInset.height-line.origin.y)/line.size.height;
    if (!isfinite(anchor.lineFraction)) return (BTMacTextReflowAnchor){NO, NO, 0, 0};
    if (model != NULL) *model = [canonical copy];
    return anchor;
}

static BOOL btMacResolveTextReflow(NSTextView *tv, BTMacTextReflowAnchor anchor, NSString *model, CGFloat *y) {
    if (!anchor.valid || tv == nil || model == nil || !isfinite(anchor.lineFraction)) return NO;
    NSMutableArray<NSNumber *> *locations = [NSMutableArray array];
    if (![btMacReflowText(tv.string, locations) isEqualToString:model] || anchor.character >= locations.count) return NO;
    if (anchor.top) { *y = 0; return YES; }
    NSLayoutManager *lm = tv.layoutManager;
    [lm ensureLayoutForTextContainer:tv.textContainer];
    NSUInteger glyph = [lm glyphIndexForCharacterAtIndex:locations[anchor.character].unsignedIntegerValue];
    if (glyph >= lm.numberOfGlyphs) return NO;
    NSRect line = [lm lineFragmentRectForGlyphAtIndex:glyph effectiveRange:NULL];
    *y = line.origin.y+tv.textContainerInset.height+anchor.lineFraction*line.size.height;
    return isfinite(*y);
}

static void btMacClearTextReflow(void) {
    gMacTextReflowAnchor.valid = NO;
    gMacTextReflowModel = nil;
}

static void btMacKeepTextReflow(void) {
    CGFloat y;
    if (btMacResolveTextReflow(gTextView, gMacTextReflowAnchor, gMacTextReflowModel, &y)) return;
    NSString *model = nil;
    gMacTextReflowAnchor = btMacCaptureTextReflow(gTextView, gScroll.contentView, &model);
    gMacTextReflowModel = model;
}

static BOOL btMacPutTextReflow(void) {
    CGFloat y;
    if (gTextView == nil || gScroll == nil || !btMacResolveTextReflow(gTextView, gMacTextReflowAnchor, gMacTextReflowModel, &y)) {
        btMacClearTextReflow();
        return NO;
    }
    CGFloat maxX = MAX(0, gTextView.frame.size.width-gScroll.contentView.bounds.size.width);
    CGFloat x = MIN(MAX(0, gScroll.contentView.bounds.origin.x), maxX);
    CGFloat maxY = MAX(0, gTextView.frame.size.height-gScroll.contentView.bounds.size.height);
    y = MIN(MAX(0, y+gTextView.frame.origin.y), maxY);
    [gScroll.contentView scrollToPoint:NSMakePoint(x, y)];
    [gScroll reflectScrolledClipView:gScroll.contentView];
    return YES;
}
// END MAC TEXT REFLOW ANCHOR

// BEGIN MAC OPTICAL ZOOM
static const CGFloat kBTMacMinMagnification   = 1.0;
static const CGFloat kBTMacMaxMagnification   = 3.0;
static const CGFloat kBTMacSmartMagnification = 1.5;
static const CGFloat kBTMacZoomStepFactor     = 1.25;
static const CGFloat kBTMacZoomSnapEpsilon    = 1.03;

// Gated behind nextRelease (docs/NEXT.md): off in shipping builds until the
// next major release, enabled under -tags next.
static BOOL gMacOpticalZoomEnabled = NO;
static void btMacEnsureZoomMenuItems(HBReadingScrollView *sv);
static void btMacResetMagnification(NSScrollView *sv, BOOL animated);
void btMacSetOpticalZoomEnabled(int on) {
    BOOL want = (on != 0) ? YES : NO;
    gMacOpticalZoomEnabled = want;
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacOpticalZoomEnabled = want;
        if (gScroll == nil) return;
        if (!want && gScroll.magnification > 1.001) {
            btMacResetMagnification(gScroll, NO);
        }
        gScroll.allowsMagnification = want;
        if (want && [gScroll isKindOfClass:[HBReadingScrollView class]]) {
            btMacEnsureZoomMenuItems((HBReadingScrollView *)gScroll);
        }
    });
}

// btMacUnmagnifiedContentSize returns the scroll view's 1.0x content dimensions
// regardless of its live magnification. Under NSScrollView optical magnification
// sv.contentSize shrinks to frame.size / magnification; sizing or reporting the
// text view from sv.contentSize would reflow the lines and even cross the narrow
// phone-layout breakpoint during a pinch.
static NSSize btMacUnmagnifiedContentSize(NSScrollView *sv) {
    if (sv == nil) return NSZeroSize;
    Class vScroller = sv.hasVerticalScroller
        ? (sv.verticalScroller != nil ? [sv.verticalScroller class] : [NSScroller class])
        : nil;
    return [NSScrollView contentSizeForFrameSize:sv.frame.size
                         horizontalScrollerClass:nil
                           verticalScrollerClass:vScroller
                                      borderType:sv.borderType
                                     controlSize:NSControlSizeRegular
                                   scrollerStyle:sv.scrollerStyle];
}

static void btMacSyncDocumentSize(NSScrollView *sv, NSTextView *tv) {
    if (sv == nil || tv == nil) return;
    NSSize cs = btMacUnmagnifiedContentSize(sv);
    if (cs.width <= 0 || cs.height <= 0) return;
    tv.minSize = cs;
    tv.textContainer.containerSize = NSMakeSize(cs.width, CGFLOAT_MAX);
    NSRect tf = tv.frame;
    BOOL changed = NO;
    if (fabs(tf.size.width - cs.width) >= 0.5) {
        tf.size.width = cs.width;
        changed = YES;
    }
    if (tf.size.height < cs.height) {
        tf.size.height = cs.height;
        changed = YES;
    }
    if (changed) {
        [tv setFrame:tf];
    }
}

static CGFloat btMacClipScrollX(void) {
    if (gScroll == nil || gTextView == nil || gScroll.magnification <= 1.001) return 0;
    CGFloat maxX = gTextView.frame.size.width - gScroll.contentView.bounds.size.width;
    if (maxX <= 0) return 0;
    CGFloat curX = gScroll.contentView.bounds.origin.x;
    if (curX < 0) return 0;
    if (curX > maxX) return maxX;
    return curX;
}

static void btMacAfterMagnificationChanged(NSScrollView *sv) {
    if (sv == nil) return;
    NSTextView *tv = [sv.documentView isKindOfClass:[NSTextView class]] ? (NSTextView *)sv.documentView : nil;
    btMacSyncDocumentSize(sv, tv);
    BOOL zoomed = sv.magnification > 1.001;
    if (sv.hasHorizontalScroller != zoomed) {
        sv.hasHorizontalScroller = zoomed;
    }
    if (!zoomed && sv.contentView.bounds.origin.x != 0) {
        [sv.contentView scrollToPoint:NSMakePoint(0, sv.contentView.bounds.origin.y)];
        [sv reflectScrolledClipView:sv.contentView];
    }
}

static void btMacSetZoom(NSScrollView *sv, CGFloat target, NSPoint center, BOOL animated) {
    if (sv == nil) return;
    if (target < kBTMacMinMagnification || target < kBTMacZoomSnapEpsilon) target = kBTMacMinMagnification;
    if (target > kBTMacMaxMagnification) target = kBTMacMaxMagnification;
    if (fabs(sv.magnification - target) <= 0.0005) {
        if (target <= 1.001) btMacAfterMagnificationChanged(sv);
        return;
    }
    NSTextView *tv = [sv.documentView isKindOfClass:[NSTextView class]] ? (NSTextView *)sv.documentView : nil;
    btMacSyncDocumentSize(sv, tv);
    if (animated) {
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.18;
            ctx.allowsImplicitAnimation = YES;
            [sv setMagnification:target centeredAtPoint:center];
        } completionHandler:^{
            gMacOwnScroll++;
            @try { btMacAfterMagnificationChanged(sv); }
            @finally { gMacOwnScroll--; }
        }];
        return;
    }
    [sv setMagnification:target centeredAtPoint:center];
}

static NSPoint btMacDefaultZoomCenter(NSScrollView *sv) {
    NSRect cb = sv.contentView.bounds;
    NSTextView *tv = [sv.documentView isKindOfClass:[NSTextView class]] ? (NSTextView *)sv.documentView : nil;
    CGFloat cx = (sv.magnification <= 1.001 && tv != nil && tv.bounds.size.width > 0)
        ? NSMidX(tv.bounds)
        : NSMidX(cb);
    return NSMakePoint(cx, NSMidY(cb));
}

static void btMacStepMagnification(NSScrollView *sv, CGFloat factor) {
    if (sv == nil) return;
    CGFloat target = sv.magnification * factor;
    btMacSetZoom(sv, target, btMacDefaultZoomCenter(sv), NO);
}

static void btMacResetMagnification(NSScrollView *sv, BOOL animated) {
    if (sv == nil) return;
    NSRect cb = sv.contentView.bounds;
    btMacSetZoom(sv, kBTMacMinMagnification, NSMakePoint(NSMidX(cb), NSMidY(cb)), animated);
}

@implementation HBReadingScrollView (BTZoom)

- (void)setMagnification:(CGFloat)magnification {
    gMacOwnScroll++;
    @try {
        [super setMagnification:magnification];
        btMacAfterMagnificationChanged(self);
    } @finally {
        gMacOwnScroll--;
    }
}

- (void)setMagnification:(CGFloat)magnification centeredAtPoint:(NSPoint)point {
    gMacOwnScroll++;
    @try {
        [super setMagnification:magnification centeredAtPoint:point];
        btMacAfterMagnificationChanged(self);
    } @finally {
        gMacOwnScroll--;
    }
}

- (void)btSmartMagnifyAtWindowPoint:(NSPoint)winPt animated:(BOOL)animated {
    if (!gMacOpticalZoomEnabled || self.hidden || gReadingSuppressed || self.documentView == nil) return;
    if (self.magnification > 1.001) {
        btMacResetMagnification(self, animated);
        return;
    }
    NSPoint clipPt = [self.contentView convertPoint:winPt fromView:nil];
    NSTextView *tv = [self.documentView isKindOfClass:[NSTextView class]] ? (NSTextView *)self.documentView : nil;
    CGFloat cx = (tv != nil && tv.bounds.size.width > 0) ? NSMidX(tv.bounds) : clipPt.x;
    btMacSetZoom(self, kBTMacSmartMagnification, NSMakePoint(cx, clipPt.y), animated);
}

- (void)smartMagnifyWithEvent:(NSEvent *)event {
    if (!gMacOpticalZoomEnabled) {
        [super smartMagnifyWithEvent:event];
        return;
    }
    [self btSmartMagnifyAtWindowPoint:event.locationInWindow animated:YES];
}

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if (gMacOpticalZoomEnabled && !self.hidden && !gReadingSuppressed && self.documentView != nil) {
        NSEventModifierFlags mods = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
        NSEventModifierFlags nonShift = mods & ~NSEventModifierFlagShift;
        if (nonShift == NSEventModifierFlagCommand) {
            NSString *ch = event.charactersIgnoringModifiers;
            if ((mods & NSEventModifierFlagShift) == 0 && [ch isEqualToString:@"0"]) {
                btMacResetMagnification(self, NO);
                return YES;
            }
            if ([ch isEqualToString:@"="] || [ch isEqualToString:@"+"]) {
                btMacStepMagnification(self, kBTMacZoomStepFactor);
                return YES;
            }
            if ((mods & NSEventModifierFlagShift) == 0 && [ch isEqualToString:@"-"]) {
                btMacStepMagnification(self, 1.0 / kBTMacZoomStepFactor);
                return YES;
            }
        }
    }
    return [super performKeyEquivalent:event];
}

- (void)btZoomActualSize:(id)sender {
    if (!gMacOpticalZoomEnabled || self.hidden || gReadingSuppressed) return;
    btMacResetMagnification(self, NO);
}

- (void)btZoomIn:(id)sender {
    if (!gMacOpticalZoomEnabled || self.hidden || gReadingSuppressed) return;
    btMacStepMagnification(self, kBTMacZoomStepFactor);
}

- (void)btZoomOut:(id)sender {
    if (!gMacOpticalZoomEnabled || self.hidden || gReadingSuppressed) return;
    btMacStepMagnification(self, 1.0 / kBTMacZoomStepFactor);
}

- (BOOL)validateMenuItem:(NSMenuItem *)menuItem {
    if (!gMacOpticalZoomEnabled || self.hidden || gReadingSuppressed || self.documentView == nil) return NO;
    SEL action = menuItem.action;
    if (action == @selector(btZoomActualSize:) || action == @selector(btZoomOut:)) {
        return self.magnification > 1.001;
    }
    if (action == @selector(btZoomIn:)) {
        return self.magnification < (kBTMacMaxMagnification - 0.001);
    }
    return YES;
}

@end

static void btMacEnsureZoomMenuItems(HBReadingScrollView *sv) {
    if (sv == nil || NSApp == nil || NSApp.mainMenu == nil) return;
    NSMenu *main = NSApp.mainMenu;
    NSMenu *viewMenu = nil;
    NSInteger windowIdx = -1;
    for (NSInteger i = 0; i < main.numberOfItems; i++) {
        NSMenuItem *it = [main itemAtIndex:i];
        NSString *t = it.submenu != nil ? it.submenu.title : it.title;
        if ([t isEqualToString:@"View"]) {
            viewMenu = it.submenu;
            break;
        }
        if ([t isEqualToString:@"Window"] && windowIdx < 0) {
            windowIdx = i;
        }
    }
    if (viewMenu == nil) {
        viewMenu = [[NSMenu alloc] initWithTitle:@"View"];
        NSMenuItem *top = [[NSMenuItem alloc] initWithTitle:@"View" action:nil keyEquivalent:@""];
        top.submenu = viewMenu;
        if (windowIdx >= 0) [main insertItem:top atIndex:windowIdx];
        else [main addItem:top];
    }
    for (NSMenuItem *it in viewMenu.itemArray) {
        if (it.action == @selector(btZoomActualSize:)) {
            it.target = sv;
            for (NSMenuItem *other in viewMenu.itemArray) {
                if (other.action == @selector(btZoomIn:) || other.action == @selector(btZoomOut:)) {
                    other.target = sv;
                }
            }
            return;
        }
    }
    if (viewMenu.numberOfItems > 0) {
        [viewMenu addItem:[NSMenuItem separatorItem]];
    }
    NSMenuItem *actual = [[NSMenuItem alloc] initWithTitle:@"Actual Size" action:@selector(btZoomActualSize:) keyEquivalent:@"0"];
    actual.keyEquivalentModifierMask = NSEventModifierFlagCommand;
    actual.target = sv;
    [viewMenu addItem:actual];

    NSMenuItem *zin = [[NSMenuItem alloc] initWithTitle:@"Zoom In" action:@selector(btZoomIn:) keyEquivalent:@"+"];
    zin.keyEquivalentModifierMask = NSEventModifierFlagCommand;
    zin.target = sv;
    [viewMenu addItem:zin];

    NSMenuItem *zout = [[NSMenuItem alloc] initWithTitle:@"Zoom Out" action:@selector(btZoomOut:) keyEquivalent:@"-"];
    zout.keyEquivalentModifierMask = NSEventModifierFlagCommand;
    zout.target = sv;
    [viewMenu addItem:zout];
}
// END MAC OPTICAL ZOOM

// --- Reading-position restore -------------------------------------------------
// A one-shot scroll target applied when reopening into the last-read chapter
// (see reading_state.go). Verse numbers render as <sup> runs (buildChapterHTML),
// so we map between a verse number and its character location by enumerating the
// superscript runs — the trailing &nbsp; sits outside the <sup>, so each
// superscript run is exactly the verse digits.

// `ok` distinguishes "read the live scroll" (1, even at the top) from "couldn't
// read it — view gone" (0).
typedef struct { int verse; double delta; double frac; int ok; } BTAnchor;

static NSInteger gMacRestoreVerse = 0;
static CGFloat   gMacRestoreDelta = 0;
static CGFloat   gMacRestoreFrac  = 0;
static BOOL      gMacHasRestore   = NO;

// gMacOwnScroll, declared beside the native geometry subclasses, also owns
// the restore, highlight, import and bridge frame-change scrolls below.

// btMacUserScrolled ends a pending restore the moment the view moves for a
// reason that is not the restore itself: the reader scrolling by any means,
// or narration carrying them. On both sides of the bridge: natively at once,
// and on the Go side once the movement settles — bibleTextReadingScrolled
// clears state.restore and saves the position, and a bounds change arrives per
// tick, so the call is debounced to the end of the motion rather than made on
// every one (iOS calls it at drag/decelerate end for the same reason). This
// pane had no such hook at all, and the consequence was a launch restore that
// never died: state.restore stayed set, so every same-chapter rebuild — an
// appearance flip, a text-size change, a note verb on the slow path — re-armed
// the launch anchor and moved the reader back to it, however far they had
// read; and the native arm, disarmed only by a changed frame, re-applied it on
// the next window resize.
static unsigned gMacScrollSettleGen = 0;
static void btMacUserScrolled(void) {
    btMacClearTextReflow();
    gMacHasRestore = NO;
    // The arrival ends here too, as the iOS twin's does (btIOSEndArrival):
    // written only when Go pushes the note, it was re-asserted by the next
    // frame change (btMacReassertPlacement), so a window resized after the
    // reader had scrolled on, or narration had carried them, took them back
    // to the link's verse or note.
    gMacNoteArrival = kMacArriveNothing;
    gMacNoteArrivalVerse = 0;
    unsigned gen = ++gMacScrollSettleGen;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.3 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        if (gen == gMacScrollSettleGen) bibleTextReadingScrolled();
    });
}

// Verse numbers are the only small-font runs: buildChapterHTML renders them as
// <sup class="v"> at font-size 0.66em of the body size (which the reader can scale).
// Detecting them by font size (rather than a superscript attribute) matches the
// iOS overlay and reads the run's digits directly. The threshold is DERIVED from
// the rendered text (80% of the largest font in the storage) rather than a
// constant, because the reader can now scale the scripture text: superscripts
// are 0.66× the body at every size, so 0.8× cleanly separates them.
static CGFloat btMacVerseFontThreshold(NSTextStorage *ts) {
    __block CGFloat maxSize = 0;
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val != nil && ((NSFont *)val).pointSize > maxSize) maxSize = ((NSFont *)val).pointSize;
    }];
    // A DEAD ARM, and deliberately left as a literal. It is reached only when the
    // storage carries no font attribute anywhere — in which case the walks that
    // use this threshold find nothing to classify either, because they skip runs
    // with no font. The number no longer means what it once did: it was chosen to
    // sit above a numeral of 0.66 x 21pt = 13.86, and the optically corrected body
    // puts a numeral at 0.66 x 24 = 15.84 (reading_face_scale.go). Were the arm
    // ever live it would now under-classify — miss verse numbers rather than
    // invent them, which is the harmless direction — but do not read it as a
    // statement about what a verse number measures.
    return maxSize > 0 ? maxSize * 0.8 : 15.0;
}

// The scripture content's end: the character index where the appended
// translators'-footnote section starts, or the full length when there is
// none. buildChapterHTML renders that section at 0.85em — a size that exists
// nowhere else in the storage (body 1.0em, verse superscripts 0.66em) — so
// the boundary is derived from font geometry, exactly like the verse-number
// threshold above: the FIRST run in the [0.8, 0.95) band of the largest font.
// Recomputed on every install (btMacInstallPageLatched). The last verse's
// read-along/highlight range ends here instead of at ts.length, and the
// selection menu's app verbs clamp to it — the apparatus can never inherit a
// wash or be attributed to the last verse (see the iOS twin gContentEnd, and
// footnote_section.go for the Go side of the pact).
static NSUInteger gMacContentEnd = 0;
// btMacPageContentEnd finds that boundary on any page: the storage shown, or
// a page about to replace it (btMacCanPreserveSelection reads both).
static NSUInteger btMacPageContentEnd(NSAttributedString *ts) {
    if (ts == nil) return 0;
    __block CGFloat maxSize = 0;
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val != nil && ((NSFont *)val).pointSize > maxSize) maxSize = ((NSFont *)val).pointSize;
    }];
    __block NSUInteger end = ts.length;
    if (maxSize > 0) {
        [ts enumerateAttribute:NSFontAttributeName
                       inRange:NSMakeRange(0, ts.length)
                       options:0
                    usingBlock:^(id val, NSRange r, BOOL *stop) {
            if (val == nil || r.length == 0) return;
            CGFloat p = ((NSFont *)val).pointSize;
            if (p >= maxSize * 0.8 && p < maxSize * 0.95) { end = r.location; *stop = YES; }
        }];
    }
    return end;
}
static void btMacFindContentEnd(NSTextStorage *ts) {
    gMacContentEnd = btMacPageContentEnd(ts);
}

// btMacContentEnd is gMacContentEnd clamped to the given storage — the safe
// tail for range arithmetic even if a caller races a text swap.
static NSUInteger btMacContentEnd(NSTextStorage *ts) {
    if (ts == nil) return 0;
    return (gMacContentEnd > 0 && gMacContentEnd <= ts.length) ? gMacContentEnd : ts.length;
}

// The scripture content's START: the first verse-number run's location.
// Characters before it are the Psalm superscription — text with no verse
// identity — so the selection verbs clamp to [start, end): title words can
// never be dispatched or cited under verse 1's number. The mirror of the
// content-end clamp, recomputed at import beside it.
static NSUInteger gMacContentStart = 0;
static void btMacFindContentStart(NSTextStorage *ts) {
    gMacContentStart = 0;
    if (ts == nil) return;
    CGFloat thr = btMacVerseFontThreshold(ts);
    __block NSUInteger loc = 0;
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        if ([[ts.string substringWithRange:r] integerValue] > 0) { loc = r.location; *stop = YES; }
    }];
    gMacContentStart = loc;
}

// The Psalm superscription's character range — the read-along's verse 0. The
// line-for-line twin of the iOS finder: a paragraph wholly BEFORE the content
// start, and ITALIC, which separates it from a bold `p.sec` heading standing
// above verse 1. Found once per import beside the content boundary it depends
// on; NSNotFound when the chapter has no title, and then verse 0 paints nothing.
static NSRange gMacTitleRange = {NSNotFound, 0};
static void btMacFindTitleRange(NSTextStorage *ts) {
    gMacTitleRange = NSMakeRange(NSNotFound, 0);
    if (ts == nil || ts.length == 0) return;
    NSUInteger start = gMacContentStart;
    if (start == 0) return;
    NSString *s = ts.string;
    NSCharacterSet *blank = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    NSUInteger loc = 0;
    while (loc < start) {
        NSRange para = [s paragraphRangeForRange:NSMakeRange(loc, 0)];
        if (para.length == 0 || NSMaxRange(para) > start) break;
        // The font at the paragraph's first non-blank character decides.
        NSUInteger i = para.location;
        while (i < NSMaxRange(para) && [blank characterIsMember:[s characterAtIndex:i]]) i++;
        if (i < NSMaxRange(para)) {
            NSFont *f = [ts attribute:NSFontAttributeName atIndex:i effectiveRange:NULL];
            if (f != nil && (CTFontGetSymbolicTraits((__bridge CTFontRef)f) & kCTFontTraitItalic)) {
                gMacTitleRange = para;
                return;
            }
        }
        loc = NSMaxRange(para);
    }
}

// btMacTitleRange is gMacTitleRange clamped to the given storage — NSNotFound
// unless the whole range fits, like btMacContentEnd's clamp.
static NSRange btMacTitleRange(NSTextStorage *ts) {
    if (ts == nil || gMacTitleRange.location == NSNotFound || NSMaxRange(gMacTitleRange) > ts.length)
        return NSMakeRange(NSNotFound, 0);
    return gMacTitleRange;
}

// btMacVerseSpanForRange maps a selected character range to its verse span:
// lo/hi are the last verse-number runs at or before the range's first and last
// characters, and outLoLoc (may be NULL) gets the location of lo's run. A
// selection that starts inside a verse's NUMBER run starts at or after that
// run's location, so it resolves to that verse; one that starts
// above verse 1's number (the chapter heading) reports lo=0 and the Go side
// clamps to verse 1. macOS has no prebuilt verse index (unlike iOS's
// gVerseIndex — see btIOSBuildVerseIndex, built to unhook an O(n) walk from
// scroll-settle); this runs once per MENU ACTION, where one enumeration is
// nothing.
static void btMacVerseSpanForRange(NSTextStorage *ts, NSRange sel, int *outLo, int *outHi, NSUInteger *outLoLoc) {
    *outLo = 0; *outHi = 0;
    if (outLoLoc) *outLoLoc = NSNotFound;
    if (ts == nil || sel.length == 0 || NSMaxRange(sel) > ts.length) return;
    CGFloat thr = btMacVerseFontThreshold(ts);
    NSUInteger start = sel.location, last = NSMaxRange(sel) - 1;
    __block NSInteger lo = 0, hi = 0;
    __block NSUInteger loLoc = NSNotFound;
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (r.location > last) { *stop = YES; return; }
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        NSInteger v = [[ts.string substringWithRange:r] integerValue];
        if (v <= 0) return;
        if (r.location <= start) { lo = v; loLoc = r.location; }
        hi = v;
    }];
    *outLo = (int)lo;
    *outHi = (int)hi;
    if (outLoLoc) *outLoLoc = loLoc;
}

// btMacSelectionLead is the selection's lead: the storage's text from verse
// lo's number run (loLoc, from btMacVerseSpanForRange) to the selection's
// first character. The span says which verses; the lead says where in verse lo
// the selection begins, which tells a later copy of wording the verse repeats
// from the first (docs/SELECTION_OFFSET.md). nil, sent as NULL, when the
// selection starts above verse 1's number.
static NSString *btMacSelectionLead(NSTextStorage *ts, NSRange sel, int lo, NSUInteger loLoc) {
    if (ts == nil || lo <= 0 || loLoc == NSNotFound || loLoc > sel.location || sel.location > ts.length) return nil;
    return [ts.string substringWithRange:NSMakeRange(loLoc, sel.location - loLoc)];
}

// btMacGapMarkNumber is the omitted number a small run spells as a hole's mark,
// "[21]" -> 21, and 0 for any other run: digits in square brackets, nothing
// else, the shape verseGapMark writes. The iOS twin is btGapMarkNumber. A mark
// reads as 0 to integerValue, so it never enters a verse lookup.
static NSInteger btMacGapMarkNumber(NSString *run) {
    NSUInteger len = run.length;
    if (len < 3 || [run characterAtIndex:0] != '[' || [run characterAtIndex:len - 1] != ']') return 0;
    NSInteger v = 0;
    for (NSUInteger i = 1; i + 1 < len; i++) {
        unichar c = [run characterAtIndex:i];
        if (c < '0' || c > '9' || v > 100000) return 0;
        v = v * 10 + (c - '0');
    }
    return v;
}

// btMacGapRange is the mark of omitted verse n ("[n]"), its own small run, or
// NSNotFound when the page draws none: the footnotes are off, or the page is
// the plain fallback, which draws the mark at body size. Read only where a
// tint run names an omitted number (btMacRunSpanRange).
static NSRange btMacGapRange(NSTextStorage *ts, NSInteger n) {
    __block NSRange found = NSMakeRange(NSNotFound, 0);
    CGFloat thr = btMacVerseFontThreshold(ts);
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, btMacContentEnd(ts))
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        if (btMacGapMarkNumber([ts.string substringWithRange:r]) == n) {
            found = r;
            *stop = YES;
        }
    }];
    return found;
}

// btMacLocForVerse returns the character location of `verse`'s number run, or
// NSNotFound.
static NSUInteger btMacLocForVerse(NSTextStorage *ts, NSInteger verse) {
    __block NSUInteger found = NSNotFound;
    CGFloat thr = btMacVerseFontThreshold(ts);
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        if ([[ts.string substringWithRange:r] integerValue] == verse) {
            found = r.location;
            *stop = YES;
        }
    }];
    return found;
}

// btMacVerseAtIndex returns the verse whose number run is the last at or before
// character index ci (the top-visible verse), writing its location to *outLoc.
static NSInteger btMacVerseAtIndex(NSTextStorage *ts, NSUInteger ci, NSUInteger *outLoc) {
    __block NSInteger verse = 0;
    __block NSUInteger loc = 0;
    CGFloat thr = btMacVerseFontThreshold(ts);
    [ts enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, ts.length)
                   options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (r.location > ci) { *stop = YES; return; }
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        NSInteger n = [[ts.string substringWithRange:r] integerValue];
        if (n > 0) { verse = n; loc = r.location; }
    }];
    if (outLoc) *outLoc = loc;
    return verse;
}

// ---- Read-along: highlight the verse being narrated + gently follow-scroll -------
// The read-along's three states, exactly as Go sends them (readalong.go:
// readAlongNone / readAlongTitle / verse n); a host test holds these equal to
// Go's. gReadAlongVerse is the row the narration is on — 0 the Psalm's title,
// the negative sentinel nothing painted — and it is the ONLY thing remembered
// about it: see the iOS twin for why the char range that used to sit beside it
// was the half that goes stale.
static const NSInteger kBTReadAlongNone = -1;
static const NSInteger kBTReadAlongTitle = 0;
static NSInteger gReadAlongVerse = kBTReadAlongNone;
static NSColor *gReadAlongColor = nil;

// ---- The chapter's wash model ------------------------------------------------
//
// The macOS twin of reading_ios.go's block of the same name, and deliberately
// line-for-line its shape: what each verse's background SHOULD BE, pushed from
// Go (reading_tint_apple.go) out of the one function that answers that for every
// surface. A character has exactly ONE NSBackgroundColorAttributeName and two
// things want it — the chapter's wash and the narration's — so the narration
// cannot be allowed to "clear" what it did not put there.
#define BT_MAX_TINT_RUNS 32
typedef struct { int lo; int hi; double r, g, b, a; } BTTintRun;
typedef struct { int n; BTTintRun r[BT_MAX_TINT_RUNS]; } BTTintModel;
static BTTintModel gTint = {0};

// Which chapter the STORAGE holds, and the verse the narration is on — see the
// iOS twin for both, which this mirrors line for line. The short version: the
// model crosses as VERSE NUMBERS, so a failed import (bibleTextMacApplyHTML
// returns NO and leaves the previous chapter in place) would have the next
// mutation light verse 3 of the wrong chapter; and a body rebuild of the SAME
// chapter mid-playback must carry the narration wash across its own re-import
// rather than drop it until the next verse tick.
static int  gBodyGenPending = 0;
static int  gBodyGenApplied = 0;
static BOOL gTintUnpainted  = NO;
static NSInteger gPendingReadAlongVerse = kBTReadAlongNone;

// --- Timing, for the two paths this seam exists to tell apart -----------------
// Off unless BIBLETEXT_PERF is set in the environment. It prints the two costs
// the design claim rests on: the NSAttributedString re-import a wash change USED
// to pay, and the live range mutation it pays now.
static int btMacPerfOn(void) {
    static int on = -1;
    if (on < 0) { const char *e = getenv("BIBLETEXT_PERF"); on = (e && *e && *e != '0') ? 1 : 0; }
    return on;
}
static uint64_t btMacPerfNow(void) { return btMacPerfOn() ? clock_gettime_nsec_np(CLOCK_MONOTONIC) : 0; }
static void btMacPerfLog(const char *what, uint64_t t0) {
    if (!btMacPerfOn() || t0 == 0) return;
    NSLog(@"bibletext-perf: %s %.3f ms", what,
          (double)(clock_gettime_nsec_np(CLOCK_MONOTONIC) - t0) / 1e6);
}

// btMacTintRunForVerse returns the index of the run washing `verse`, or -1.
static int btMacTintRunForVerse(NSInteger verse) {
    for (int i = 0; i < gTint.n; i++)
        if (verse >= gTint.r[i].lo && verse <= gTint.r[i].hi) return i;
    return -1;
}

// EVERY COLOUR IN THIS BLOCK IS sRGB, AND THAT IS NOT A STYLE CHOICE.
//
// The wash a verse carries can arrive by two roads: the HTML importer reads
// `background-color: #ffe08a` out of buildChapterHTML's stylesheet and resolves
// it as sRGB, and the live mutation below builds an NSColor from the SAME three
// numbers. -colorWithCalibratedRed: reads them as NSCalibratedRGB, which is a
// different space: (255,224,138) there lands on sRGB (255,229,155). So a verse
// the mutation repainted came back a paler, greener gold than the one beside it
// that the import had painted — one mark rendered in two colours, permanently,
// because nothing rebuilds after a repaint. iOS never had it (UIColor's
// -colorWithRed: is sRGB), which is exactly the twin divergence tint.go's shared
// wash table exists to stop. -colorWithSRGBRed: is what the rest of this file
// already uses for palette colours crossing this boundary (btMacNoteColor).
static NSColor *btMacTintColor(int i) {
    if (i < 0 || i >= gTint.n) return nil;
    return [NSColor colorWithSRGBRed:gTint.r[i].r green:gTint.r[i].g
                                blue:gTint.r[i].b alpha:gTint.r[i].a];
}

// The narration wash, ONCE — see the iOS twin. sRGB for the same reason as
// btMacTintColor, and additionally so that the two halves of one narrated verse
// cannot disagree: btMacOverlayColor's arithmetic treats these constants as sRGB
// and emits sRGB, while btMacPaintVerseWash paints the tail beyond the chapter
// wash with this colour directly.
static const CGFloat kBTReadAlong[4] = {1.0, 0.80, 0.30, 0.32};

static NSColor *btMacReadAlongColor(void) {
    if (gReadAlongColor == nil)
        gReadAlongColor = [NSColor colorWithSRGBRed:kBTReadAlong[0] green:kBTReadAlong[1]
                                               blue:kBTReadAlong[2] alpha:kBTReadAlong[3]];
    return gReadAlongColor;
}

// btMacOverlayColor composites the narration wash OVER a chapter wash.
//
// The narration tint is translucent BECAUSE it is meant to be seen through —
// that is how the styled pane draws it, on its own layer above the verse wash.
// TextKit has no second layer here: one attribute, one colour. So the layering
// is done in arithmetic instead, source-over, and the note wash shows through
// the narration's amber exactly as it does on the desktop styled pane.
//
// The base arrives from btMacTintColor, which is sRGB, so the conversion below
// is an identity today — it stays as the guard that the arithmetic and the
// colour it composites over are read in the SAME space, whatever a future
// caller hands in.
static NSColor *btMacOverlayColor(NSColor *base) {
    NSColor *b = [base colorUsingColorSpace:[NSColorSpace sRGBColorSpace]];
    if (b == nil) return btMacReadAlongColor();
    CGFloat br = 0, bg = 0, bb = 0, ba = 0;
    [b getRed:&br green:&bg blue:&bb alpha:&ba];
    const CGFloat ar = kBTReadAlong[0], ag = kBTReadAlong[1],
                  ab = kBTReadAlong[2], aa = kBTReadAlong[3];
    CGFloat oa = aa + ba * (1 - aa);
    if (oa <= 0) return btMacReadAlongColor();
    return [NSColor colorWithSRGBRed:(ar * aa + br * ba * (1 - aa)) / oa
                               green:(ag * aa + bg * ba * (1 - aa)) / oa
                                blue:(ab * aa + bb * ba * (1 - aa)) / oa
                               alpha:oa];
}
// gReadAlongActive marks a live read-along; gReadAlongUserLatch makes the
// user-scrolled callback one-shot (reset when following resumes or read-along ends);
// gReadAlongOwnScroll is raised around OUR OWN follow-scroll so the bounds-change
// observer below can tell the reader's scrolling from ours.
static BOOL gReadAlongActive = NO;
static BOOL gReadAlongUserLatch = NO;
static BOOL gReadAlongOwnScroll = NO;

// --- Floating "Follow narration" button -------------------------------------
// A semi-transparent pill floated bottom-centre over the reading pane while the
// reader has scrolled away mid-narration (follow suspended). Native (AppKit)
// because the NSTextView overlay paints ABOVE the whole Fyne canvas — a Fyne
// widget could never float over the verses. Shown/hidden by the Go controller
// via bibleTextMacFollowButton; its colours arrive from the app palette via
// bibleTextMacSetFollowButtonColors (re-pushed on every reading-view build, so
// a light/dark flip restyles it).
static NSButton *gMacFollowBtn = nil;
static BOOL      gMacFollowWanted = NO;
static CGFloat   gMacFollowBg[3] = {0.18, 0.30, 0.53}; // lapis fallback
static CGFloat   gMacFollowFg[3] = {0.96, 0.97, 0.99};

static void btMacStyleFollowBtn(void) {
    if (gMacFollowBtn == nil) return;
    // attributedTitle REPLACES the cell's default centred alignment — without an
    // explicit centred paragraph style the label renders left-aligned in the pill.
    NSMutableParagraphStyle *ps = [[NSMutableParagraphStyle alloc] init];
    ps.alignment = NSTextAlignmentCenter;
    NSDictionary *attrs = @{
        NSFontAttributeName: [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold],
        // sRGB, like every other palette colour crossing this boundary (and like
        // the iOS pill, whose -colorWithRed: is sRGB) — the numbers are the app
        // palette's, and NSCalibratedRGB would land them somewhere else.
        NSForegroundColorAttributeName: [NSColor colorWithSRGBRed:gMacFollowFg[0]
                                                            green:gMacFollowFg[1]
                                                             blue:gMacFollowFg[2] alpha:1.0],
        NSParagraphStyleAttributeName: ps,
    };
    gMacFollowBtn.attributedTitle =
        [[NSAttributedString alloc] initWithString:@"Follow narration" attributes:attrs];
    gMacFollowBtn.layer.backgroundColor =
        [NSColor colorWithSRGBRed:gMacFollowBg[0] green:gMacFollowBg[1]
                             blue:gMacFollowBg[2] alpha:0.78].CGColor; // semi-transparent
}

// btMacLayoutFollowBtn centres the pill over the reading pane's bottom edge.
// The superview is non-flipped (bottom-left origin), so "18pt above the pane's
// bottom" is frame.origin.y + 18.
static void btMacLayoutFollowBtn(void) {
    if (gMacFollowBtn == nil || gScroll == nil) return;
    NSSize sz = gMacFollowBtn.frame.size;
    NSRect sf = gScroll.frame;
    gMacFollowBtn.frame = NSMakeRect(NSMidX(sf) - sz.width / 2,
                                     sf.origin.y + 18, sz.width, sz.height);
}

static void btMacEnsureFollowBtn(void) {
    if (gScroll == nil || gScroll.superview == nil) return;
    if (gMacFollowBtn == nil) {
        NSButton *b = [[NSButton alloc] initWithFrame:NSZeroRect];
        b.bordered = NO;
        b.wantsLayer = YES;
        [b setButtonType:NSButtonTypeMomentaryChange];
        b.target = gTextView;
        b.action = @selector(hbFollowTapped:);
        b.layer.cornerRadius = 15;
        b.hidden = YES;
        gMacFollowBtn = b;
        btMacStyleFollowBtn();
        [b sizeToFit];
        // A roomier pill than sizeToFit's tight text box: ~14pt side padding, 30pt tall.
        b.frame = NSMakeRect(0, 0, b.frame.size.width + 28, 30);
    }
    if (gMacFollowBtn.superview != gScroll.superview) {
        [gMacFollowBtn removeFromSuperview];
        [gScroll.superview addSubview:gMacFollowBtn positioned:NSWindowAbove relativeTo:nil];
    }
}

// btMacFrontFollowBtn keeps the pill above the scroll view — EnsureTV/TVShow
// re-add gScroll at the top of the sibling order on every call.
static void btMacFrontFollowBtn(void) {
    if (gMacFollowBtn != nil && gMacFollowBtn.superview != nil) {
        [gMacFollowBtn.superview addSubview:gMacFollowBtn positioned:NSWindowAbove relativeTo:nil];
    }
}

// btMacApplyFollowVisibility resolves the pill's actual visibility: wanted by
// the controller AND the reading overlay itself is up (a modal or tab switch
// that hides the verses must take the pill down with them).
static void btMacApplyFollowVisibility(void) {
    if (gMacFollowBtn == nil) return;
    BOOL show = gMacFollowWanted && gScroll != nil && !gScroll.hidden && !gReadingSuppressed;
    gMacFollowBtn.hidden = !show;
    if (show) { btMacLayoutFollowBtn(); btMacFrontFollowBtn(); }
}

void bibleTextMacFollowButton(int show) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacFollowWanted = (show != 0);
        if (gMacFollowWanted) btMacEnsureFollowBtn();
        btMacApplyFollowVisibility();
    });
}

void bibleTextMacSetFollowButtonColors(double bgR, double bgG, double bgB,
                                       double fgR, double fgG, double fgB) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacFollowBg[0] = bgR; gMacFollowBg[1] = bgG; gMacFollowBg[2] = bgB;
        gMacFollowFg[0] = fgR; gMacFollowFg[1] = fgG; gMacFollowFg[2] = fgB;
        btMacStyleFollowBtn();
    });
}

// btMacIsHeadingParagraph reports whether a paragraph is a publisher's heading:
// it holds no verse number, and its first non-blank character is set BOLD at
// body size. buildChapterHTML sets p.sec at weight 700 and the reading-face swap
// keeps the trait (Junicode-Bold, reading_fonts_apple.go); the size bound keeps
// out the verse numerals, which are bold too. The twin of iOS's
// btIOSIsHeadingParagraph, which leaves the verse-number half to its caller
// because iOS has the verse index to hand; this pane has none, so the paragraph
// is asked directly — it is short, and this runs per mutation, not per frame.
static BOOL btMacIsHeadingParagraph(NSTextStorage *ts, NSRange para, CGFloat thr) {
    if (ts == nil || para.length == 0 || NSMaxRange(para) > ts.length) return NO;
    NSString *s = ts.string;
    NSCharacterSet *blank = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    NSUInteger i = para.location, e = NSMaxRange(para);
    while (i < e && [blank characterIsMember:[s characterAtIndex:i]]) i++;
    if (i >= e) return NO;
    NSFont *f = [ts attribute:NSFontAttributeName atIndex:i effectiveRange:NULL];
    if (f == nil || f.pointSize < thr) return NO;
    if (!(CTFontGetSymbolicTraits((__bridge CTFontRef)f) & kCTFontTraitBold)) return NO;
    __block BOOL numbered = NO;
    [ts enumerateAttribute:NSFontAttributeName inRange:para options:0
                usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (val == nil || r.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        if ([[s substringWithRange:r] integerValue] > 0) { numbered = YES; *stop = YES; }
    }];
    return !numbered;
}

// btMacHeadingBlockEndAt: when a publisher's heading paragraph starts exactly at
// `at`, where the block of headings starting there ends (a stack of them, each
// paragraph's newline included, never past `limit`); NSNotFound otherwise.
static NSUInteger btMacHeadingBlockEndAt(NSTextStorage *ts, NSUInteger at, NSUInteger limit, CGFloat thr) {
    NSString *s = ts.string;
    NSUInteger end = NSNotFound;
    while (at < limit && at < s.length) {
        NSRange para = [s paragraphRangeForRange:NSMakeRange(at, 0)];
        if (para.location != at || !btMacIsHeadingParagraph(ts, para, thr)) break;
        end = NSMaxRange(para) < limit ? NSMaxRange(para) : limit;
        at = end;
    }
    return end;
}

// btMacHeadingSelectionVerse is the verse below the publisher's heading that
// holds the whole of range r, or 0 when no heading does: r's characters, less
// the white space at either end, open in a heading paragraph
// (btMacIsHeadingParagraph) and end inside the block of headings that starts
// there (btMacHeadingBlockEndAt), and the verse is the first whose number
// follows the block. btMacVerseSpanForRange names the verse above for such a
// selection, since its number is the last before it; but a word of a heading
// means the section the heading introduces, which is cited by the verse below
// and quotes nothing (selSpan.heading in Go). The twin of iOS's
// btIOSHeadingSelectionVerse, which reads the heading range its verse index
// keeps; this pane has no index, so the paragraphs are asked, once per menu
// action. A heading above verse 1 never reaches this: it stands before
// gMacContentStart, which hbScriptureSelection cuts the selection to.
static NSInteger btMacHeadingSelectionVerse(NSTextStorage *ts, NSRange r) {
    if (ts == nil || r.length == 0 || NSMaxRange(r) > ts.length) return 0;
    NSString *s = ts.string;
    NSCharacterSet *blank = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    NSUInteger a = r.location, b = NSMaxRange(r);
    while (a < b && [blank characterIsMember:[s characterAtIndex:a]]) a++;
    while (b > a && [blank characterIsMember:[s characterAtIndex:b - 1]]) b--;
    if (a >= b) return 0;
    CGFloat thr = btMacVerseFontThreshold(ts);
    NSUInteger contentEnd = btMacContentEnd(ts);
    NSRange para = [s paragraphRangeForRange:NSMakeRange(a, 0)];
    NSUInteger end = btMacHeadingBlockEndAt(ts, para.location, contentEnd, thr);
    if (end == NSNotFound || b > end || end >= contentEnd) return 0;
    __block NSInteger below = 0;
    [ts enumerateAttribute:NSFontAttributeName inRange:NSMakeRange(end, contentEnd - end)
                   options:0 usingBlock:^(id val, NSRange run, BOOL *stop) {
        if (val == nil || run.length == 0 || ((NSFont *)val).pointSize >= thr) return;
        NSInteger v = [[s substringWithRange:run] integerValue];
        if (v > 0) { below = v; *stop = YES; }
    }];
    return below;
}

// btMacVerseWordsHold reports whether range r, inside one paragraph that is
// no publisher's heading, holds a character of set in a verse's words: in a
// run set at or above the verse-number threshold, since a verse's number and
// an omitted verse's mark are the only runs below it
// (btMacVerseFontThreshold).
static BOOL btMacVerseWordsHold(NSTextStorage *ts, NSRange r, CGFloat thr, NSCharacterSet *set) {
    NSString *s = ts.string;
    __block BOOL found = NO;
    [ts enumerateAttribute:NSFontAttributeName inRange:r options:0
                usingBlock:^(id val, NSRange run, BOOL *stop) {
        if (val != nil && ((NSFont *)val).pointSize < thr) return;
        for (NSUInteger i = run.location; i < NSMaxRange(run); i++) {
            if ([set characterIsMember:[s characterAtIndex:i]]) { found = YES; *stop = YES; return; }
        }
    }];
    return found;
}

// btMacSelectionHoldsScripture reports whether range r holds a letter or
// figure of a verse's words: one set at or above the verse-number threshold
// in no publisher's heading paragraph (btMacIsHeadingParagraph,
// btMacVerseWordsHold). A selection of verse numbers, headings, omitted
// verses' marks and the white space and punctuation of the verses' words
// alone holds no Scripture, and the study verbs are not offered for it: Go
// quotes nothing for the first three and punctuation alone for the rest,
// and studies neither (aiStudyOffered), and its dispatch drops the verbs
// too. A selection that crosses a heading, with no letter or figure of a
// verse's words before the first of the heading's words it holds, does not count a
// word it ends inside, back to the space or closed-up dash before it; one
// begun on punctuation in the verse above follows the same rule. A complete
// word before or after the heading still offers study. The twin of iOS's
// btIOSSelectionHoldsScripture, which reads its verse index;
// this pane has none, so the paragraphs and runs are asked, once per menu.
static BOOL btMacSelectionHoldsScripture(NSTextStorage *ts, NSRange r) {
    if (ts == nil || r.length == 0 || NSMaxRange(r) > ts.length) return NO;
    NSString *s = ts.string;
    NSCharacterSet *blank = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    NSCharacterSet *word = [NSCharacterSet alphanumericCharacterSet];
    const unichar dash = 0x2014; // the em dash, set closed up between words
    CGFloat thr = btMacVerseFontThreshold(ts);
    NSUInteger a = r.location, b = NSMaxRange(r);
    NSUInteger h = NSNotFound;
    BOOL above = NO; // a letter or figure of a verse's words stands before h
    for (NSUInteger p = a; p < b && h == NSNotFound;) {
        NSRange para = [s paragraphRangeForRange:NSMakeRange(p, 0)];
        NSUInteger pe = NSMaxRange(para) < b ? NSMaxRange(para) : b;
        if (pe <= p) break;
        if (btMacIsHeadingParagraph(ts, para, thr)) {
            for (NSUInteger i = p; i < pe; i++) {
                if (![blank characterIsMember:[s characterAtIndex:i]]) { h = i; break; }
            }
        } else if (!above) {
            above = btMacVerseWordsHold(ts, NSMakeRange(p, pe - p), thr, word);
        }
        p = pe;
    }
    if (h != NSNotFound && !above && b < s.length && [word characterIsMember:[s characterAtIndex:b]]) {
        while (b > h && ![blank characterIsMember:[s characterAtIndex:b - 1]] && [s characterAtIndex:b - 1] != dash) b--;
    }
    for (NSUInteger p = a; p < b;) {
        NSRange para = [s paragraphRangeForRange:NSMakeRange(p, 0)];
        NSUInteger pe = NSMaxRange(para) < b ? NSMaxRange(para) : b;
        if (pe <= p) break;
        if (!btMacIsHeadingParagraph(ts, para, thr) &&
            btMacVerseWordsHold(ts, NSMakeRange(p, pe - p), thr, word)) return YES;
        p = pe;
    }
    return NO;
}

// btMacReadAlongRange returns verse's number-run start through just before the next
// verse's number run (or end of text) — i.e. the whole verse, number + words —
// or through just before a publisher's heading standing between the two. A
// heading is its own paragraph and belongs to neither verse; the old end gave it
// to the verse ABOVE, so a note, a search hit or the narration on that verse
// washed the heading too. The iOS twin records the same end in its verse index
// (btIOSBuildVerseIndex); the Go model is endOf in reading_tint_wash_shape_test.go.
// Verse 0 (kBTReadAlongTitle) is the Psalm's title paragraph, resolved AHEAD of
// btMacLocForVerse, which enumerates for integerValue == verse and would accept
// any sub-threshold non-numeric run for 0; the title ends at or before the first
// number run, so neither range can absorb the other.
static NSRange btMacReadAlongRange(NSTextStorage *ts, NSInteger verse) {
    if (verse == kBTReadAlongTitle) return btMacTitleRange(ts);
    NSUInteger start = btMacLocForVerse(ts, verse);
    if (start == NSNotFound) return NSMakeRange(NSNotFound, 0);
    // The LAST verse ends at the content end, not ts.length — the appended
    // footnote section must never inherit its wash (see gMacContentEnd).
    __block NSUInteger nextLoc = btMacContentEnd(ts);
    CGFloat thr = btMacVerseFontThreshold(ts);
    // The next verse's number, or an omitted verse's mark before it ("[21]",
    // verse_gaps.go): the mark stands for the hole and belongs to no verse, so
    // a mark on the verse before it leaves it bare, as the markup does. The
    // iOS twin records the same end in its verse index.
    [ts enumerateAttribute:NSFontAttributeName inRange:NSMakeRange(start, ts.length - start)
                   options:0 usingBlock:^(id val, NSRange r, BOOL *stop) {
        if (r.location <= start || val == nil || r.length == 0 ||
            ((NSFont *)val).pointSize >= thr) return;
        NSString *run = [ts.string substringWithRange:r];
        if ([run integerValue] > 0 || btMacGapMarkNumber(run) > 0) { nextLoc = r.location; *stop = YES; }
    }];
    // The paragraphs after the one holding this verse's number and wholly before
    // the next number: the first heading among them ends the verse.
    NSString *s = ts.string;
    NSUInteger p = NSMaxRange([s paragraphRangeForRange:NSMakeRange(start, 0)]);
    while (p < nextLoc) {
        NSRange para = [s paragraphRangeForRange:NSMakeRange(p, 0)];
        if (para.length == 0 || NSMaxRange(para) > nextLoc) break;
        if (btMacIsHeadingParagraph(ts, para, thr)) { nextLoc = para.location; break; }
        p = NSMaxRange(para);
    }
    if (start >= nextLoc) return NSMakeRange(NSNotFound, 0);
    return NSMakeRange(start, nextLoc - start);
}

// btMacRunElementRange is what number k of a tint run covers: verse k's span,
// or, where the page omits verse k, the mark that stands for it. A run names
// an omitted number only where Go walked its mark (nativeTintRuns). The iOS
// twin is btIOSRunElementRange.
static NSRange btMacRunElementRange(NSTextStorage *ts, int k) {
    NSRange r = btMacReadAlongRange(ts, k);
    return r.location != NSNotFound ? r : btMacGapRange(ts, k);
}

// btMacRunSpanRange is the whole character span of verses lo..hi, untrimmed:
// from the first of its numbers the page draws, a verse or a hole's mark, to
// the end of the last. A run from a mark the page does not draw (the plain
// fallback) starts at the verse after it rather than painting nothing.
static NSRange btMacRunSpanRange(NSTextStorage *ts, int lo, int hi) {
    NSRange a = NSMakeRange(NSNotFound, 0);
    int first = lo;
    for (; first <= hi; first++) {
        a = btMacRunElementRange(ts, first);
        if (a.location != NSNotFound) break;
    }
    if (a.location == NSNotFound) return NSMakeRange(NSNotFound, 0);
    NSRange b = a;
    for (int k = hi; k > first; k--) {
        NSRange r = btMacRunElementRange(ts, k);
        if (r.location != NSNotFound) { b = r; break; }
    }
    NSUInteger end = NSMaxRange(b);
    if (end < NSMaxRange(a)) end = NSMaxRange(a);
    if (end > ts.length) end = ts.length;
    if (a.location >= end) return NSMakeRange(NSNotFound, 0);
    return NSMakeRange(a.location, end - a.location);
}

// btMacRunWashRange is run i's OUTER bound: its span, trimmed of trailing
// whitespace. Per RUN, not per verse — see the iOS twin for why that distinction
// is the band's shape (the join between two washed verses is inside the band;
// the space after the last one is not). What is actually painted inside it is
// btMacPaintRunWash's business, which also takes the inter-verse breaks back out.
static NSRange btMacRunWashRange(NSTextStorage *ts, int i) {
    if (i < 0 || i >= gTint.n) return NSMakeRange(NSNotFound, 0);
    NSRange r = btMacRunSpanRange(ts, gTint.r[i].lo, gTint.r[i].hi);
    if (r.location == NSNotFound) return r;
    NSCharacterSet *ws = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    while (r.length > 0 &&
           [ws characterIsMember:[ts.string characterAtIndex:NSMaxRange(r) - 1]])
        r.length--;
    return r.length > 0 ? r : NSMakeRange(NSNotFound, 0);
}

// btMacUnwashBreaks removes the background from every BREAK CHARACTER in a
// range, which is the one rule that makes a painted band the same shape as an
// imported one.
//
// MEASURED, not assumed. Feeding the importer
//     <span class="hl">washed one<br>washed two</span>
// and asking for the background at each break gives:
//     idx 16  BREAK(U+2028)  background=NONE
//     idx 33  BREAK(U+000A)  background=NONE
// — so a break is bare even when it sits INSIDE the highlighted span. TextKit
// paints a background-attributed break out to the right margin, which is why an
// unwashed one is not a detail: a band that keeps it grows a full-width tail off
// every poem line and every paragraph end, permanently, because nothing rebuilds
// after a live repaint.
//
// This replaces a narrower rule that stripped only the break before the NEXT
// VERSE NUMBER. That was written from the HTML markup, where an intra-verse <br>
// really is nested inside the .hl span — but what the markup CONTAINS and what
// the importer PAINTS are different questions, and only the second one decides
// pixels. The narrow rule left every poetic verse the wrong shape, on a
// single-verse mark, on both panes.
static void btMacUnwashBreaks(NSTextStorage *ts, NSRange r) {
    if (r.location == NSNotFound || r.length == 0) return;
    NSString *s = ts.string;
    NSUInteger end = NSMaxRange(r);
    if (end > s.length) return;
    NSCharacterSet *ws = [NSCharacterSet whitespaceAndNewlineCharacterSet];
    CGFloat thr = btMacVerseFontThreshold(ts);
    for (NSUInteger i = r.location; i < end; i++) {
        unichar ch = [s characterAtIndex:i];
        if (ch != '\n' && ch != '\r' && ch != 0x2028 && ch != 0x2029) continue;
        // The WHOLE whitespace run around the break: the reporter layout's
        // first-line indent (EM SPACE + EN SPACE) is written by the <p> that
        // FOLLOWS the break and is outside the span as well. A join space whose
        // run holds no break is inside the band and stays.
        NSUInteger lo = i, hi = i;
        while (lo > r.location && [ws characterIsMember:[s characterAtIndex:lo - 1]]) lo--;
        for (;;) {
            while (hi < end && [ws characterIsMember:[s characterAtIndex:hi]]) hi++;
            // A publisher's heading opens right after a break (it is its own
            // paragraph), so the break's run swallows it and the whitespace
            // after it — a heading standing inside a multi-verse mark stays on
            // plain paper, as the markup leaves it. The iOS twin is
            // btIOSBareRanges.
            if (hi >= end) break;
            NSUInteger tail = btMacHeadingBlockEndAt(ts, hi, end, thr);
            if (tail == NSNotFound) break;
            hi = tail;
        }
        [ts removeAttribute:NSBackgroundColorAttributeName range:NSMakeRange(lo, hi - lo)];
        i = hi;
    }
}

// btMacChapterWashRange is the part of `verse` the CHAPTER wash covers: its own
// span inside the run, minus the break the HTML leaves bare between it and the
// verse after it.
static NSRange btMacChapterWashRange(NSTextStorage *ts, NSInteger verse) {
    NSRange run = btMacRunWashRange(ts, btMacTintRunForVerse(verse));
    NSRange v = btMacReadAlongRange(ts, verse);
    if (run.location == NSNotFound || v.location == NSNotFound) return NSMakeRange(NSNotFound, 0);
    NSRange x = NSIntersectionRange(run, v);
    if (x.length == 0) return NSMakeRange(NSNotFound, 0);
    return x.length > 0 ? x : NSMakeRange(NSNotFound, 0);
}

// btMacPaintRunWash paints run i's chapter wash the shape buildChapterHTML gives
// it: the whole span, then every BREAK CHARACTER inside it taken back out. See
// the iOS twin for why the difference is visible.
static void btMacPaintRunWash(NSTextStorage *ts, int i, NSColor *c) {
    if (i < 0 || i >= gTint.n || c == nil) return;
    NSRange r = btMacRunWashRange(ts, i);
    if (r.location == NSNotFound) return;
    [ts addAttribute:NSBackgroundColorAttributeName value:c range:r];
    btMacUnwashBreaks(ts, r);
}

// btMacPaintVerseWash sets the one background attribute each character of
// `verse` may carry, FROM THE MODEL — the chapter wash underneath, the narration
// over it, or their composite where both apply.
//
// This is the restoreTint / applyTint pair, and deliberately one function:
// narrated==NO is "put back what should be here now", narrated==YES is "and lay
// the narration over it". Written as two functions they would be two lists of
// what a verse's background can be, and the erasing bug this replaces was
// exactly one of those lists being shorter than the other.
static void btMacPaintVerseWash(NSTextStorage *ts, NSInteger verse, BOOL narrated) {
    if (verse < kBTReadAlongTitle || ts == nil) return;
    NSRange whole = btMacReadAlongRange(ts, verse);
    if (whole.location == NSNotFound || NSMaxRange(whole) > ts.length) return;
    [ts removeAttribute:NSBackgroundColorAttributeName range:whole];
    NSRange wash = btMacChapterWashRange(ts, verse);
    NSColor *base = btMacTintColor(btMacTintRunForVerse(verse));
    if (wash.location != NSNotFound && base != nil)
        [ts addAttribute:NSBackgroundColorAttributeName
                   value:(narrated ? btMacOverlayColor(base) : base) range:wash];
    if (!narrated) {
        // A break is bare however it came to be painted — see btMacUnwashBreaks.
        btMacUnwashBreaks(ts, whole);
        return;
    }
    NSUInteger from = (wash.location != NSNotFound) ? NSMaxRange(wash) : whole.location;
    if (from < NSMaxRange(whole))
        [ts addAttribute:NSBackgroundColorAttributeName value:btMacReadAlongColor()
                   range:NSMakeRange(from, NSMaxRange(whole) - from)];
    btMacUnwashBreaks(ts, whole);
}

// btMacRefreshHighlightRange re-derives the scroll/tap target from the model,
// for the live-mutation path. bibleTextMacApplyHTML derives the same thing from
// the freshly imported background runs; here there is no import to enumerate.
static void btMacRefreshHighlightRange(NSTextStorage *ts) {
    NSRange u = (NSRange){NSNotFound, 0};
    for (int i = 0; i < gTint.n; i++) {
        NSRange r = btMacRunWashRange(ts, i);
        if (r.location == NSNotFound) continue;
        u = (u.location == NSNotFound) ? r : NSUnionRange(u, r);
    }
    gMacHighlightRange = u;
}

// bibleTextMacSetTintRuns replaces the chapter's wash model.
//
// repaint==0 means "the HTML about to arrive already carries this wash" — the
// full-rebuild path, where painting now would wash the OUTGOING chapter's verses
// for a frame. repaint==1 is the whole point of the seam: the text on screen is
// already right and only the wash changed, so the change is an attribute over a
// known range instead of buildChapterHTML plus a complete NSAttributedString
// re-import.
void bibleTextMacSetTintRuns(const BTTintRun *runs, int n, int repaint) {
    BTTintModel m; m.n = 0;
    if (n > BT_MAX_TINT_RUNS) n = BT_MAX_TINT_RUNS;
    for (int i = 0; i < n && runs != NULL; i++) m.r[m.n++] = runs[i];
    BOOL paint = repaint != 0;
    void (^block)(void) = ^{
        BTTintModel old = gTint;
        gTint = m;
        if (!paint || gTextView == nil) return;
        // The storage has to be the string this model was computed for — see the
        // gBodyGenPending block above, and the iOS twin.
        if (gBodyGenApplied != gBodyGenPending) {
            gTintUnpainted = YES;
            NSLog(@"bibletext(mac): wash mutation deferred — storage is not the pushed chapter");
            return;
        }
        NSTextStorage *ts = gTextView.textStorage;
        if (ts.length == 0) return;
        uint64_t t0 = btMacPerfNow();
        [ts beginEditing];
        // Clear the OLD wash first: the model is the only writer of these ranges,
        // so what it painted last time is exactly what has to come off, and a
        // verse that has just LOST its wash is otherwise left lit.
        for (int i = 0; i < old.n; i++) {
            NSRange r = btMacRunSpanRange(ts, old.r[i].lo, old.r[i].hi);
            if (r.location != NSNotFound)
                [ts removeAttribute:NSBackgroundColorAttributeName range:r];
        }
        for (int i = 0; i < gTint.n; i++) btMacPaintRunWash(ts, i, btMacTintColor(i));
        // The narration keeps its place whatever the chapter wash just did —
        // including when the wash it was sitting on has just gone away.
        if (gReadAlongVerse != kBTReadAlongNone) btMacPaintVerseWash(ts, gReadAlongVerse, YES);
        [ts endEditing];
        btMacRefreshHighlightRange(ts);
        // A wash change can arrive with the window long idle (a note cleared from
        // a menu, a link handled while the app was in the background), where a
        // coalesced display update can drop an attribute change's invalidation.
        [gTextView setNeedsDisplayInRect:gTextView.visibleRect];
        btMacPerfLog("tint-mutate", t0);
    };
    if ([NSThread isMainThread]) block();
    else dispatch_async(dispatch_get_main_queue(), block);
}

// bibleTextMacBeginChapterPush announces the body push about to be sent.
// sameChapter is 1 when it re-renders the chapter already on screen and 0 when it
// replaces it; a same-chapter push carries the live narration verse across its own
// re-import. The iOS twin, and see gPendingReadAlongVerse there for the whole of it.
//
// It returns the push's generation, issued here on the caller's thread, which Go
// hands to bibleTextMacTVSetHTML with the push (see the iOS twin). Go calls this
// from the Fyne goroutine, which on macOS is the main thread, where the block
// below runs at once and the push's blocks run later, so a generation read on
// the main queue would be shared by two pushes made in one turn, and a retry of
// the first could install the older chapter over the second and confirm it.
// The block only ever moves the generation forward, as the iOS twin's does.
static int gBodyGenIssued = 0;
static BOOL gMacPreserveSelectionForPush = NO;
static NSString *gMacSelectionTargetBook = nil;
static int gMacSelectionTargetChapter = 0;
int bibleTextMacBeginChapterPush(int sameChapter) {
    int gen = __atomic_add_fetch(&gBodyGenIssued, 1, __ATOMIC_SEQ_CST);
    dispatch_block_t block = ^{
        if (gen <= gBodyGenPending) return;
        gBodyGenPending = gen;
        gMacPreserveSelectionForPush = NO;
        gMacSelectionTargetBook = nil;
        gMacSelectionTargetChapter = 0;
        gPendingReadAlongVerse = sameChapter ? gReadAlongVerse : kBTReadAlongNone;
        if (!sameChapter) btMacClearTextReflow();
    };
    if ([NSThread isMainThread]) block();
    else dispatch_async(dispatch_get_main_queue(), block);
    return gen;
}

// Selection carry belongs to one page-grammar push, never to a later chapter.
void bibleTextMacPreserveSelectionForPush(int gen, int preserve, const char *book, int chapter) {
    NSString *target = book != NULL ? [NSString stringWithUTF8String:book] : nil;
    dispatch_block_t block = ^{
        if (gen != gBodyGenPending) return;
        gMacPreserveSelectionForPush = preserve != 0;
        if (!gMacPreserveSelectionForPush) btMacClearTextReflow();
        gMacSelectionTargetBook = target;
        gMacSelectionTargetChapter = chapter;
    };
    if ([NSThread isMainThread]) block();
    else dispatch_async(dispatch_get_main_queue(), block);
}

// btMacRepaintChapterWashFromModel re-asserts the whole model over a freshly
// imported string — the recovery for a mutation refused while the storage was not
// the model's. See the iOS twin.
static void btMacRepaintChapterWashFromModel(void) {
    if (gTextView == nil) return;
    NSTextStorage *ts = gTextView.textStorage;
    if (ts.length == 0) return;
    [ts beginEditing];
    [ts removeAttribute:NSBackgroundColorAttributeName range:NSMakeRange(0, ts.length)];
    for (int i = 0; i < gTint.n; i++) btMacPaintRunWash(ts, i, btMacTintColor(i));
    [ts endEditing];
}

// bibleTextMacReadAlongClear takes the narration wash off, PUTTING BACK whatever
// the chapter says belongs on that verse rather than removing the attribute.
void bibleTextMacReadAlongClear(void) {
    // Reachable from the Fyne goroutine (main on macOS) but also from AVSpeechSynthesizer
    // delegate callbacks, whose thread is not documented — marshal to main like the iOS twin.
    if (![NSThread isMainThread]) {
        dispatch_async(dispatch_get_main_queue(), ^{ bibleTextMacReadAlongClear(); });
        return;
    }
    if (gTextView == nil) return;
    NSTextStorage *ts = gTextView.textStorage;
    if (gReadAlongVerse != kBTReadAlongNone) {
        [ts beginEditing];
        btMacPaintVerseWash(ts, gReadAlongVerse, NO);
        [ts endEditing];
        // Unlike the per-tick highlight (always mid-playback, window active), this
        // clear can fire after long idle — e.g. closing the audio card much later —
        // where a coalesced/napped display update can drop the attribute change's
        // invalidation. Force the repaint so the tint never visibly lingers.
        [gTextView setNeedsDisplayInRect:gTextView.visibleRect];
    }
    gReadAlongVerse = kBTReadAlongNone;
    gReadAlongActive = NO;
    gReadAlongUserLatch = NO;
}

// bibleTextMacHighlightVerse tints the narrated verse (restoring the previous one
// to whatever the chapter says belongs on it) and follow-scrolls only when the
// verse has drifted out of a comfortable band, so the text isn't yanked on every
// verse. kBTReadAlongNone clears (recording's intro); kBTReadAlongTitle is the
// Psalm's title, painted and followed like a verse, and a no-op in a chapter
// without one.
//
// MOVING OFF A VERSE IS A REPAINT, NOT AN ERASE. This used to removeAttribute
// over the range it had tinted, which is only correct when nothing was
// underneath — over a verse carrying a note or a search hit it deleted the
// reader's own mark as the audio walked past. btMacPaintVerseWash asks the model.
void bibleTextMacHighlightVerse(int verse, int follow) {
    if (![NSThread isMainThread]) {   // see bibleTextMacReadAlongClear
        dispatch_async(dispatch_get_main_queue(), ^{ bibleTextMacHighlightVerse(verse, follow); });
        return;
    }
    if (gTextView == nil) return;
    NSTextStorage *ts = gTextView.textStorage;
    uint64_t t0 = btMacPerfNow();
    [ts beginEditing];
    if (gReadAlongVerse != kBTReadAlongNone) btMacPaintVerseWash(ts, gReadAlongVerse, NO);
    gReadAlongVerse = kBTReadAlongNone;
    NSRange painted = NSMakeRange(NSNotFound, 0);
    if (verse >= kBTReadAlongTitle) {
        NSRange r = btMacReadAlongRange(ts, verse);
        if (r.location != NSNotFound && NSMaxRange(r) <= ts.length) {
            btMacPaintVerseWash(ts, verse, YES);
            gReadAlongVerse = verse;
            painted = r;   // local: the follow-scroll below is its only reader
        }
    }
    [ts endEditing];
    if (btMacPerfOn()) NSLog(@"bibletext-perf: readalong-verse %d", verse);
    btMacPerfLog("readalong-move", t0);
    // Painted-ness, not the argument: a verse 0 in a chapter without a title is
    // nothing painted, and active with nothing painted is the lie the bounds
    // observer acts on (see the import reset).
    gReadAlongActive = (gReadAlongVerse != kBTReadAlongNone);
    if (follow) gReadAlongUserLatch = NO;   // following again → re-arm the one-shot

    if (!follow) return;   // reader scrolled away; tint only, never yank the view

    // Follow-scroll: keep the narrated verse in a comfortable band. All geometry stays in
    // the text view's OWN bounds space — visibleRect for "where are we" and -scrollPoint:
    // for the move — so it's immune to the text view's frame origin, which the layout can
    // leave non-zero inside the clip view. (A raw clip-view scrollToPoint:0 assumes the
    // document sits at origin 0; when it doesn't, the content lands offset below the top,
    // leaving a stale gap above verse 1.) Only scrolls when the verse drifts above the top
    // or past 70% down, so the text isn't yanked on every verse.
    if (painted.location != NSNotFound) {
        NSLayoutManager *lm = gTextView.layoutManager;
        NSRange g = [lm glyphRangeForCharacterRange:painted actualCharacterRange:NULL];
        NSRect rect = [lm boundingRectForGlyphRange:g inTextContainer:gTextView.textContainer];
        CGFloat vTop = rect.origin.y + gTextView.textContainerInset.height;
        // Where the view stands, FROM THE CLIP VIEW, as the capture reads it
        // (bibleTextMacCaptureAnchor): narration follows while the pane is
        // hidden, on the Books and Search tabs and under a sheet, and AppKit
        // answers NSZeroRect for a hidden view's visibleRect, so every verse
        // narrated there was scrolled to the very top of the view, not into
        // the band. Less the text view's frame origin, the clip's bounds are
        // what visibleRect gives a shown pane.
        NSRect vis = gTextView.visibleRect;
        if (gScroll != nil) {
            NSRect clip = gScroll.contentView.bounds;
            vis = NSMakeRect(0, clip.origin.y - gTextView.frame.origin.y, clip.size.width, clip.size.height);
        }
        if (vTop < vis.origin.y || vTop > vis.origin.y + vis.size.height * 0.70) {
            CGFloat y = vTop - vis.size.height * 0.30;
            if (y < 0) y = 0;
            gReadAlongOwnScroll = YES;   // our scroll — not the reader taking over
            [gTextView scrollPoint:NSMakePoint(btMacClipScrollX(), y)];
            gReadAlongOwnScroll = NO;
            // Not the reader's scroll, but the reader has been carried: a
            // restore re-applied after this would drag them back from where
            // narration is. It ends here as it would under their own hand.
            btMacUserScrolled();
        }
    }
}

// bibleTextMacScrollTV positions the chapter, in priority order: the highlighted
// verse (a search jump), then a one-shot restore target (reopening where the
// reader left off), otherwise the very top. NSTextView is flipped, so larger y is
// further down; we scroll the clip view to the target glyph rect.
// btMacScrollToHighlight lands the view on the chapter's wash, returning NO when
// there is none to land on. Factored out of bibleTextMacScrollTV so the
// reposition can be issued WITHOUT a re-import — see the iOS twin
// (btIOSScrollToHighlight) for why that is the whole point of the seam.
//
// The frame-origin normalisation stays with the CALLER, because both branches
// below need it and this one can also be reached on its own.

static BOOL btMacScrollToHighlight(void) {
    if (gTextView == nil || gScroll == nil) return NO;
    // The class is decided in Go (notes_arrival.go) and pushed — see the iOS
    // twin: arriveNothing means this render places NOTHING, so a plain entry
    // into a chapter whose wash is still lit opens at the top like any other.
    if (gMacNoteArrival == kMacArriveNothing) return NO;
    { NSRect tf = gTextView.frame; if (tf.origin.y != 0) { tf.origin.y = 0; [gTextView setFrame:tf]; } }
    CGFloat noteY = btMacNoteTopY();
    CGFloat y = 0;
    BOOL hasHighlight = gMacHighlightRange.location != NSNotFound &&
                        gMacHighlightRange.length > 0 &&
                        NSMaxRange(gMacHighlightRange) <= gTextView.textStorage.length;
    if (hasHighlight) {
        NSLayoutManager *lm = gTextView.layoutManager;
        NSRange glyphs = [lm glyphRangeForCharacterRange:gMacHighlightRange
                                    actualCharacterRange:NULL];
        NSRect rect = [lm boundingRectForGlyphRange:glyphs
                                    inTextContainer:gTextView.textContainer];
        y = rect.origin.y + gTextView.textContainerInset.height - kMacNoteLead;
    } else if (gMacNoteArrival != kMacArriveNothing && gMacNoteArrivalVerse > 0 &&
               btMacLocForVerse(gTextView.textStorage, gMacNoteArrivalVerse) != NSNotFound) {
        // The iOS twin's fallback: no wash range, but Go said where this
        // arrival is going, so the verse's own line is the target rather than
        // a silent return NO.
        NSUInteger len2 = gTextView.textStorage.length;
        NSUInteger loc = btMacLocForVerse(gTextView.textStorage, gMacNoteArrivalVerse);
        NSLayoutManager *lm = gTextView.layoutManager;
        NSRange glyphs = [lm glyphRangeForCharacterRange:NSMakeRange(loc, loc < len2 ? 1 : 0)
                                    actualCharacterRange:NULL];
        NSRect rect = [lm boundingRectForGlyphRange:glyphs
                                    inTextContainer:gTextView.textContainer];
        y = rect.origin.y + gTextView.textContainerInset.height - kMacNoteLead;
    } else if (noteY >= 0) {
        // A chapter-level note has no wash range. Its sticker is still a real
        // placement target at the top of the chapter.
        y = noteY - kMacNoteLead;
    } else {
        return NO;
    }
    // WHEN THE ARRIVAL SAYS BAND, LAND ON THE BAND — decided in Go and pushed
    // (notes_arrival.go); the iOS twin carries the full reasoning. A band that
    // cannot be measured yet falls back to the verse target already computed,
    // never to nothing.
    if (gMacNoteArrival == kMacArriveBand && noteY >= 0) y = noteY - kMacNoteLead;
    if (y < 0) y = 0;
    [[gScroll contentView] scrollToPoint:NSMakePoint(btMacClipScrollX(), y)];
    [gScroll reflectScrolledClipView:gScroll.contentView];
    return YES;
}

// bibleTextMacScrollToHighlight is the REPOSITION half of an arrival, on its own
// — the macOS twin of bibleTextIOSScrollToHighlight, and the reason
// state.forceReposition no longer has to mean "re-import the chapter".
void bibleTextMacScrollToHighlight(void) {
    // SetNote is queued on this same serial queue. Keeping placement queued
    // guarantees the new sticker anchor is installed before its scroll runs.
    dispatch_async(dispatch_get_main_queue(), ^{ btMacClearTextReflow(); btMacScrollToHighlight(); });
}


// btMacTrashImage is the iOS twin: Fyne's own Material "delete" path, so the
// note card, the history bar and every other bin in the app are one drawing.
// Drawn FLIPPED so the coordinates are the SVG's own, top-left origin, and the
// transcription can be compared with reading_ios.go line for line.
static NSImage *btMacTrashImage(CGFloat pt) {
    return [NSImage imageWithSize:NSMakeSize(pt, pt) flipped:YES
                   drawingHandler:^BOOL(NSRect rect) {
        CGFloat s = pt / 24.0;
        NSBezierPath *p = [NSBezierPath bezierPath];
        [p moveToPoint:NSMakePoint(6*s, 19*s)];
        [p curveToPoint:NSMakePoint(8*s, 21*s)
          controlPoint1:NSMakePoint(6*s, 20.1*s)
          controlPoint2:NSMakePoint(6.9*s, 21*s)];
        [p lineToPoint:NSMakePoint(16*s, 21*s)];
        [p curveToPoint:NSMakePoint(18*s, 19*s)
          controlPoint1:NSMakePoint(17.1*s, 21*s)
          controlPoint2:NSMakePoint(18*s, 20.1*s)];
        [p lineToPoint:NSMakePoint(18*s, 7*s)];
        [p lineToPoint:NSMakePoint(6*s, 7*s)];
        [p closePath];
        [p moveToPoint:NSMakePoint(19*s, 4*s)];
        [p lineToPoint:NSMakePoint(15.5*s, 4*s)];
        [p lineToPoint:NSMakePoint(14.5*s, 3*s)];
        [p lineToPoint:NSMakePoint(9.5*s, 3*s)];
        [p lineToPoint:NSMakePoint(8.5*s, 4*s)];
        [p lineToPoint:NSMakePoint(5*s, 4*s)];
        [p lineToPoint:NSMakePoint(5*s, 6*s)];
        [p lineToPoint:NSMakePoint(19*s, 6*s)];
        [p closePath];
        [[NSColor whiteColor] setFill];
        [p fill];
        return YES;
    }];
}

static void btMacScrollTVLatched(BOOL pinTop);
static void bibleTextMacScrollTV(void) {
    gMacOwnScroll++;
    btMacScrollTVLatched(YES);
    gMacOwnScroll--;
}
// btMacReassertPlacement is the frame-change re-assert: the same restore-then-
// arrival order, and NO pin to the top. A re-assert reads the arrival class when
// it runs, and a render the reader did not ask for pushes "nothing" — so a
// reader who scrolled away from a lit wash and then resized the window was thrown
// to the top of the chapter. "Nothing" was never meant to mean the top
// (notes_arrival.go). The iOS twin is btIOSReassertPlacement.
static void btMacReassertPlacement(void) {
    gMacOwnScroll++;
    btMacScrollTVLatched(NO);
    gMacOwnScroll--;
}
static void btMacScrollTVLatched(BOOL pinTop) {
    if (gTextView == nil || gScroll == nil) return;
    // Programmatic scrolling (e.g. read-along follow-scroll) can leave the
    // verticallyResizable text view's frame origin non-zero inside the clip view.
    // Every case below computes its target in frame space and scrolls the clip view,
    // which assumes the document sits at origin 0 — a stale origin would land the
    // content offset below the top (a gap above verse 1). Normalize it first.
    { NSRect tf = gTextView.frame; if (tf.origin.y != 0) { tf.origin.y = 0; [gTextView setFrame:tf]; } }
    // ORDER MATTERS, and it is restore-before-highlight — the same rule iOS
    // states and for the same reason (reading_ios.go, bibleTextIOSScrollTV).
    //
    // A pending restore only ever exists on a REOPEN: every explicit arrival —
    // a tapped link, a note, a search result — clears it (share_link_open.go,
    // openSearchResultRange) precisely so it falls through to the highlight
    // below. So an armed restore means "the reader is coming back", and coming
    // back should land where they stopped reading, not on whatever happens to
    // be highlighted there. This pane had the two the other way round, so a
    // chapter carrying a note or a search hit dragged the reader to it on every
    // reopen — the defect iOS records as fixed, still live here and on the
    // Windows/Linux pane until 19 Aug 2026.
    //
    // The restore only WINS if it resolves: the y >= 0 guard inside falls
    // through to the highlight when the verse is gone and no fraction is
    // usable, which is iOS's behaviour too.
    if (gMacNoteArrival == kMacArriveNothing && btMacPutTextReflow()) return;
    if (gMacHasRestore) {
        NSLayoutManager *lm = gTextView.layoutManager;
        NSTextStorage *ts = gTextView.textStorage;
        CGFloat insetH = gTextView.textContainerInset.height;
        CGFloat y = -1;
        if (gMacRestoreVerse > 0) {
            NSUInteger loc = btMacLocForVerse(ts, gMacRestoreVerse);
            if (loc != NSNotFound) {
                NSRange g = [lm glyphRangeForCharacterRange:NSMakeRange(loc, 1)
                                       actualCharacterRange:NULL];
                NSRect rr = [lm boundingRectForGlyphRange:g inTextContainer:gTextView.textContainer];
                y = rr.origin.y + insetH + gMacRestoreDelta;
            }
        }
        if (y < 0 && gMacRestoreFrac > 0) {
            CGFloat docH = [lm usedRectForTextContainer:gTextView.textContainer].size.height + insetH * 2;
            CGFloat viewH = gScroll.contentView.bounds.size.height;
            CGFloat scrollable = docH - viewH;
            if (scrollable > 0) y = gMacRestoreFrac * scrollable;
        }
        if (y >= 0) {
            CGFloat maxY = gTextView.frame.size.height - gScroll.contentView.bounds.size.height;
            if (maxY < 0) maxY = 0;
            CGFloat want = y;
            if (y > maxY) y = maxY;
            if (y < 0) y = 0;
            // The iOS pane's BT_SCROLL_DEBUG trace, in this pane's terms.
            if (getenv("BT_SCROLL_DEBUG"))
                fprintf(stderr, "[scroll] mac restore: verse=%ld delta=%.1f frac=%.3f insetH=%.1f "
                                "want=%.1f maxY=%.1f -> y=%.1f (frame.h=%.1f clip.h=%.1f)\n",
                    (long)gMacRestoreVerse, gMacRestoreDelta, gMacRestoreFrac, insetH, want, maxY, y,
                    gTextView.frame.size.height, gScroll.contentView.bounds.size.height);
            [[gScroll contentView] scrollToPoint:NSMakePoint(btMacClipScrollX(), y)];
            [gScroll reflectScrolledClipView:gScroll.contentView];
            return;
        }
        if (getenv("BT_SCROLL_DEBUG"))
            fprintf(stderr, "[scroll] mac restore: verse=%ld unresolved, frac=%.3f -> falling through\n",
                (long)gMacRestoreVerse, gMacRestoreFrac);
    }
    if (btMacScrollToHighlight()) { if (getenv("BT_SCROLL_DEBUG")) fprintf(stderr, "[scroll] mac: landed on highlight\n"); return; }
    if (!pinTop) {
        if (getenv("BT_SCROLL_DEBUG")) fprintf(stderr, "[scroll] mac re-assert: nothing to place — view left where it is\n");
        return;
    }
    if (getenv("BT_SCROLL_DEBUG")) fprintf(stderr, "[scroll] mac: pinned to TOP\n");
    CGFloat keepX = btMacClipScrollX();
    [gTextView scrollRangeToVisible:NSMakeRange(0, 0)];
    [[gScroll contentView] scrollToPoint:NSMakePoint(keepX, 0)];
    [gScroll reflectScrolledClipView:gScroll.contentView];
}

// Find the Fyne window. Fyne (via glfw) creates one standard NSWindow; prefer
// the key window, fall back to the first window.
static NSWindow *bibleTextMacWindow(void) {
    NSWindow *w = NSApp.keyWindow;
    if (w == nil) w = NSApp.mainWindow;
    if (w == nil && NSApp.windows.count > 0) w = NSApp.windows.firstObject;
    return w;
}

// The bounds notification also reports viewport size changes. Keep the last
// observed rectangle up to date even for owned geometry: only an unowned move
// of the origin, with no size transition, says the reader changed position.
// Geometry subclasses own origin clamps emitted separately from a resize.
static BOOL btMacReadingOriginMoved(NSClipView *clip, NSRect *lastBounds) {
    NSRect bounds = clip.bounds;
    BOOL moved = !NSEqualPoints(bounds.origin, lastBounds->origin);
    BOOL resized = !NSEqualSizes(bounds.size, lastBounds->size);
    *lastBounds = bounds;
    return moved && !resized;
}

static BOOL btMacApplyInsets(CGFloat w);

// Ensure the scroll view + text view exist and are parented to the current
// window's content view.
static void bibleTextMacEnsureTV(void) {
    dispatch_block_t block = ^{
        NSWindow *win = bibleTextMacWindow();
        if (win == nil || win.contentView == nil) return;

        if (gScroll == nil) {
            HBReadingScrollView *sv = [[HBReadingScrollView alloc] initWithFrame:NSMakeRect(0, 0, 200, 200)];
            sv.borderType = NSNoBorder;
            sv.hasVerticalScroller = YES;
            sv.hasHorizontalScroller = NO;
            sv.autohidesScrollers = YES;
            sv.drawsBackground = NO;
            sv.allowsMagnification = gMacOpticalZoomEnabled;
            sv.minMagnification = kBTMacMinMagnification;
            sv.maxMagnification = kBTMacMaxMagnification;

            NSSize contentSize = btMacUnmagnifiedContentSize(sv);
            HBReadingTextView *tv = [[HBReadingTextView alloc] initWithFrame:NSMakeRect(0, 0, contentSize.width, contentSize.height)];
            if (gMacLayoutWatcher == nil) gMacLayoutWatcher = [HBLayoutWatcher new];
            tv.layoutManager.delegate = gMacLayoutWatcher;
            tv.editable = NO;
            tv.selectable = YES;
            tv.richText = YES;
            tv.drawsBackground = NO;
            tv.textContainerInset = NSMakeSize(16, 14);
            tv.minSize = contentSize;
            tv.maxSize = NSMakeSize(CGFLOAT_MAX, CGFLOAT_MAX);
            tv.verticallyResizable = YES;
            tv.horizontallyResizable = NO;
            tv.autoresizingMask = NSViewNotSizable;
            tv.textContainer.containerSize = NSMakeSize(contentSize.width, CGFLOAT_MAX);
            tv.textContainer.widthTracksTextView = YES;

            sv.documentView = tv;
            sv.hidden = YES;

            [[NSNotificationCenter defaultCenter]
                addObserverForName:NSScrollViewDidEndLiveMagnifyNotification
                            object:sv queue:nil usingBlock:^(NSNotification *n) {
                if (sv.magnification < kBTMacZoomSnapEpsilon && sv.magnification > 1.0005) {
                    btMacResetMagnification(sv, NO);
                } else {
                    gMacOwnScroll++;
                    @try { btMacAfterMagnificationChanged(sv); }
                    @finally { gMacOwnScroll--; }
                }
            }];
            [[NSNotificationCenter defaultCenter]
                addObserverForName:NSPreferredScrollerStyleDidChangeNotification
                            object:nil queue:nil usingBlock:^(NSNotification *n) {
                if (gScroll == nil || gTextView == nil) return;
                gMacOwnScroll++;
                @try {
                    btMacSyncDocumentSize(gScroll, gTextView);
                    CGFloat uw = btMacUnmagnifiedContentSize(gScroll).width;
                    if (btMacApplyInsets(uw)) { btMacRefreshNote(); btMacPutTextReflow(); }
                } @finally {
                    gMacOwnScroll--;
                }
            }];

            // Any scroll moves the clip view's bounds. Our own follow-scroll raises
            // gReadAlongOwnScroll around its scrollPoint call, so a bounds change
            // WITHOUT that flag while read-along is live = the reader scrolling
            // (trackpad, mouse wheel, scroller drag — the live-scroll notification
            // alone misses discrete wheel events).
            sv.contentView.postsBoundsChangedNotifications = YES;
            sv.contentView.postsFrameChangedNotifications = YES;
            __block NSRect lastClipBounds = sv.contentView.bounds;
            [[NSNotificationCenter defaultCenter]
                addObserverForName:NSViewFrameDidChangeNotification
                            object:sv.contentView queue:nil usingBlock:^(NSNotification *n) {
                lastClipBounds.size = sv.contentView.bounds.size;
                if (gMacOwnScroll > 0) {
                    lastClipBounds.origin = sv.contentView.bounds.origin;
                }
            }];
            [[NSNotificationCenter defaultCenter]
                addObserverForName:NSViewBoundsDidChangeNotification
                            object:sv.contentView queue:nil usingBlock:^(NSNotification *n) {
                // BEGIN MAC READING BOUNDS OBSERVER
                if (!btMacReadingOriginMoved(sv.contentView, &lastClipBounds)) return;
                if (gReadAlongActive && !gReadAlongOwnScroll && gMacOwnScroll == 0 && !gReadAlongUserLatch) {
                    gReadAlongUserLatch = YES;
                    bibleTextReadAlongUserScrolled();
                }
                if (gMacOwnScroll == 0 && !gReadAlongOwnScroll) btMacUserScrolled();
                // END MAC READING BOUNDS OBSERVER
            }];

            gScroll = sv;
            gTextView = tv;
            if (gMacOpticalZoomEnabled) btMacEnsureZoomMenuItems(sv);
        }
        if (gScroll.superview != win.contentView) {
            [gScroll removeFromSuperview];
            [win.contentView addSubview:gScroll];
        }
        [gScroll.superview addSubview:gScroll positioned:NSWindowAbove relativeTo:nil];
        btMacFrontFollowBtn(); // keep the follow pill above the re-fronted overlay
    };
    if ([NSThread isMainThread]) block();
    else dispatch_sync(dispatch_get_main_queue(), block);
}

// A development build's switch that makes every import fail, so the page a
// failed import leaves (btMacFallbackPage) can be seen and driven in a
// scratch build: BIBLETEXT_DEV_FAIL_IMPORT=1 (dev_fail_import_on.go). Nothing
// in a release build sets it. Set on the main queue, ahead of the push it is
// meant for.
static int gBTMacFailImports = 0;
void bibleTextMacFailImports(int on) {
    dispatch_async(dispatch_get_main_queue(), ^{ gBTMacFailImports = on; });
}

static NSMutableAttributedString *btMacImportHTML(NSData *data);
static void btMacInstallPageLatched(NSAttributedString *as);

// btMacInstallPage installs a chapter's page (btMacInstallPageLatched) under
// the own-scroll latch: the new storage replaces the old, and a shorter
// chapter clamps the clip view's bounds before the restore can place it —
// our scroll, not the reader's.
static void btMacInstallPage(NSAttributedString *as) {
    gMacOwnScroll++;
    btMacInstallPageLatched(as);
    gMacOwnScroll--;
}

// bibleTextMacApplyHTML parses `data` as HTML and installs it in the text
// view, returning YES on success (NO without touching the view on failure,
// so the caller can retry). Main-thread only.
static BOOL bibleTextMacApplyHTML(NSData *data) {
    if (gTextView == nil || data == nil) return NO;
    NSMutableAttributedString *as = btMacImportHTML(data);
    if (as == nil) return NO;
    btMacInstallPage(as);
    return YES;
}

// btMacImportHTML parses `data` as HTML into the page this pane shows: the
// importer's string with the first paragraph's phantom spacing zeroed, the
// leading and the reporter indent set and the reading face swapped in. nil
// when the import fails, having touched nothing.
static NSMutableAttributedString *btMacImportHTML(NSData *data) {
    if (gBTMacFailImports) return nil;
    NSDictionary *opts = @{
        NSDocumentTypeDocumentAttribute: NSHTMLTextDocumentType,
        NSCharacterEncodingDocumentAttribute: @(NSUTF8StringEncoding),
    };
    NSError *err = nil;
    uint64_t t0 = btMacPerfNow();
    NSMutableAttributedString *as =
        [[NSMutableAttributedString alloc] initWithData:data options:opts
                                     documentAttributes:nil error:&err];
    if (as == nil) return nil;
    btMacPerfLog("html-import", t0);
    // The HTML importer injects a phantom paragraphSpacingBefore on the first
    // paragraph; zero it so the chapter starts flush at the top.
    //
    // The sweep mutates `as` in place, so the leading below reads its font sizes
    // off an immutable snapshot rather than enumerating the string it is editing.
    NSAttributedString *imported = [as copy];
    [as enumerateAttribute:NSParagraphStyleAttributeName
                   inRange:NSMakeRange(0, as.length) options:0
                usingBlock:^(id v, NSRange r, BOOL *stop) {
        if (v == nil) return;
        NSMutableParagraphStyle *ps = [(NSParagraphStyle *)v mutableCopy];
        ps.paragraphSpacingBefore = 0;
        // THE LEADING, SAID OUT LOUD — see the iOS twin. Taken from each
        // paragraph's OWN largest font, so the footnote apparatus and the
        // headings lead in proportion to their own size rather than the body's.
        if (gReadingLinePitchEm > 0) {
            // The RANGE MATTERS. The importer hands out paragraph styles per RUN,
            // not per paragraph, so `r` is routinely just the verse numeral —
            // taking the largest font over it set the whole page's leading from
            // a 0.66em superscript and the lines collided. Widen to the real
            // paragraph first.
            NSRange pr = [imported.string paragraphRangeForRange:r];
            __block CGFloat big = 0;
            [imported enumerateAttribute:NSFontAttributeName inRange:pr options:0
                              usingBlock:^(id fv, NSRange fr, BOOL *fstop) {
                if (fv != nil && ((NSFont *)fv).pointSize > big) big = ((NSFont *)fv).pointSize;
            }];
            if (big > 0) {
                ps.minimumLineHeight = big * gReadingLinePitchEm;
                ps.maximumLineHeight = big * gReadingLinePitchEm;
            }
        }
        // The reporter page's first-line indent, on the PROSE paragraphs only.
        // Poetry is never first-line indented in print, and the two are already
        // told apart by the alignment the stylesheet gave them: justified for
        // prose, left for a paragraph that opens on a poem line. Alignment is
        // one of the few properties the importer keeps.
        if (gMacReporterIndent > 0) {
            ps.firstLineHeadIndent = (ps.alignment == NSTextAlignmentJustified) ? gMacReporterIndent : 0;
        }
        [as addAttribute:NSParagraphStyleAttributeName value:ps range:r];
    }];
    // THE READING FACE. The stylesheet cannot ask for it: the HTML importer
    // will not resolve an app-private font by name and silently returns the
    // system serif instead, so the family is replaced here, run by run, at each
    // run's OWN point size. The size is what carries meaning on this pane — the
    // verse number is 0.66 of the body and the footnote section 0.85 — so it is
    // read off the imported font rather than recomputed.
    //
    // Hebrew needs no handling: the substituted font carries a cascade list to
    // the Hebrew face and CoreText falls through to it per glyph.
    [as enumerateAttribute:NSFontAttributeName
                   inRange:NSMakeRange(0, as.length) options:0
                usingBlock:^(id v, NSRange r, BOOL *stop) {
        if (v == nil) return;
        CTFontRef sub = btReadingFontLike((__bridge CTFontRef)v);
        if (sub == NULL) return;
        [as addAttribute:NSFontAttributeName value:(__bridge NSFont *)sub range:r];
        CFRelease(sub);
    }];
    return as;
}

// Whether the storage holds the chapter of the push that asked for the carry.
static BOOL btMacSelectionChapterMatches(NSString *storedBook, int storedChapter, NSString *targetBook, int targetChapter) {
    return storedBook != nil && targetBook != nil && storedChapter > 0 && storedChapter == targetChapter && [storedBook isEqualToString:targetBook];
}

// A style-only import keeps the selection's UTF-16 offsets only where both
// pages hold the same characters: the whole page when the two strings are
// identical, otherwise the Scripture text before the content end
// (btMacPageContentEnd), which must then be identical on both and hold every
// range. With the footnotes shown the book page opens their section with a
// line break the phone page does not (writeFootnoteSection), so the two pages
// differ only after the Scripture text, and a range that reaches into the
// section would name other characters on the new page.
static BOOL btMacCanPreserveSelection(BOOL requested, BOOL sameChapter, NSAttributedString *before, NSAttributedString *after, NSArray<NSValue *> *ranges) {
    if (!requested || !sameChapter || before == nil || after == nil || ranges.count == 0) return NO;
    NSUInteger limit = before.length;
    if (![before.string isEqualToString:after.string]) {
        limit = btMacPageContentEnd(before);
        if (limit != btMacPageContentEnd(after) ||
            ![[before.string substringToIndex:limit] isEqualToString:[after.string substringToIndex:limit]]) return NO;
    }
    BOOL selected = NO;
    for (NSValue *value in ranges) {
        NSRange range = value.rangeValue;
        if (range.location == NSNotFound || range.location > limit || range.length > limit-range.location) return NO;
        if (range.length > 0) selected = YES;
    }
    return selected;
}

// btMacInstallPageLatched puts a chapter's page into the text view and
// derives every cached range from it, each after the one it depends on. It is
// the one path for both pages a push can leave: the imported one
// (bibleTextMacApplyHTML) and the one set from Go's fallback page when every
// import fails (btMacFallbackPage, bibleTextMacTVSetHTML). The fallback used
// to set its text and re-derive the ranges in a list of its own, which had to
// be kept in this order by hand and could only clear what plain text could
// not answer; through here the fallback page has the content start, the
// title, the highlight, the note and the placement an imported page has.
// Called under the own-scroll latch (btMacInstallPage).
static void btMacInstallPageLatched(NSAttributedString *as) {
    if (gTextView == nil || as == nil) return;
    // Read only when an import or fallback has succeeded. A reader may have
    // changed the selection while an earlier import attempt was being retried.
    NSArray<NSValue *> *selected = gMacPreserveSelectionForPush ? [gTextView.selectedRanges copy] : nil;
    NSSelectionAffinity affinity = gTextView.selectionAffinity;
    BOOL sameChapter = btMacSelectionChapterMatches(gMacTextBook, gMacTextChapter,
        gMacSelectionTargetBook, gMacSelectionTargetChapter);
    BOOL preserveSelection = btMacCanPreserveSelection(gMacPreserveSelectionForPush, sameChapter,
        gTextView.textStorage, as, selected);
    if (gMacPreserveSelectionForPush && sameChapter && gMacNoteArrival == kMacArriveNothing) btMacKeepTextReflow();
    else btMacClearTextReflow();
    // New chapter text: a narration wash from the previous chapter must not be
    // "restored" against the new storage (audio already stopped via stopAudioForNav).
    // ALL THREE, like the iOS twin: gReadAlongActive left YES with nothing painted
    // is a lie, and the bounds observer above acts on it — one scroll belonging to
    // no live narration would latch gReadAlongUserLatch and kill follow-scroll for
    // the rest of the recording.
    gReadAlongVerse = kBTReadAlongNone;
    gReadAlongActive = NO;
    gReadAlongUserLatch = NO;
    [gTextView.textStorage setAttributedString:as];
    // Scripture/apparatus boundaries for the fresh storage, before anything
    // derives a range from them (see gMacContentEnd / gMacContentStart).
    btMacFindContentEnd(gTextView.textStorage);
    btMacFindContentStart(gTextView.textStorage);
    btMacFindTitleRange(gTextView.textStorage); // the read-along's verse 0, bounded by the content start
    // The storage now holds the chapter Go announced; anything refused while it
    // did not gets re-asserted. See gBodyGenPending.
    gBodyGenApplied = gBodyGenPending;
    if (gTintUnpainted) { btMacRepaintChapterWashFromModel(); gTintUnpainted = NO; }
    // WHERE THE HIGHLIGHT RANGE COMES FROM: the MODEL, on this path as well as on
    // the mutation path (btMacRefreshHighlightRange), so the import and the
    // mutation cannot give different scroll targets for the same chapter. It used
    // to take the FIRST imported background run and stop, which is the union's
    // answer only while there is one run — and this whole model exists for the
    // plural case. (The iOS twin unions on both paths for the same reason.)
    btMacRefreshHighlightRange(gTextView.textStorage);
    // Put the narration back if it is still live on this chapter — a body rebuild
    // mid-playback (hiding a note, a theme flip, a text-size change) otherwise
    // drops its wash until the next verse tick. Painted, not follow-scrolled: the
    // scroll below owns where the view lands.
    if (gPendingReadAlongVerse != kBTReadAlongNone) {
        NSTextStorage *rts = gTextView.textStorage;
        NSRange rr = btMacReadAlongRange(rts, gPendingReadAlongVerse);
        if (rr.location != NSNotFound && NSMaxRange(rr) <= rts.length) {
            [rts beginEditing];
            btMacPaintVerseWash(rts, gPendingReadAlongVerse, YES);
            [rts endEditing];
            gReadAlongVerse = gPendingReadAlongVerse;
            gReadAlongActive = YES;
        }
    }
    // AFTER the text and after the import's paragraphSpacingBefore-zeroing
    // pass (btMacImportHTML; the fallback page sets no spacing before) — the
    // note's band is a spacing-before on the anchor paragraph, so installing
    // it any earlier would be wiped by that pass, and the anchor is a VERSE,
    // which needs the text present to resolve to a character location.
    btMacRefreshNote();
    if (preserveSelection) [gTextView setSelectedRanges:selected affinity:affinity stillSelecting:NO];
    bibleTextMacScrollTV();
    // A Share with note waiting for this page presents beside its words once
    // the page has settled (bibleTextShareTextAtWords).
    if (gMacWordsShareText != nil) {
        NSUInteger token = gMacWordsShareToken;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.35 * NSEC_PER_SEC)),
                       dispatch_get_main_queue(), ^{ btMacPresentWordsShare(token); });
    }
}

// ---- The page shown when every import of a chapter fails --------------------
//
// The iOS twin's: Go builds it with every push, from the HTML it pushes
// (reading_apple_fallback.go), with runs that say where each verse number,
// the psalm's title and each heading stand, in UTF-16 units. The run kinds
// are Go's appleFallbackRunKind; a host test holds the two lists equal.
enum { kBTFallbackNumeral = 1, kBTFallbackTitle = 2, kBTFallbackHeading = 3 };
typedef struct { double bodyPt, numeralPt, inkR, inkG, inkB, numR, numG, numB; } BTFallbackStyle;

// btMacFallbackFont is the reading face at a size with the traits asked for
// (Georgia with them when the reading faces are not registered), or the
// system font when no font can be made.
static NSFont *btMacFallbackFont(CGFloat size, CTFontSymbolicTraits traits) {
    CTFontRef f = btReadingFontOfSize(size, traits);
    if (f == NULL) return [NSFont systemFontOfSize:size];
    return (__bridge_transfer NSFont *)f;
}

// btMacFallbackPage sets Go's fallback page in the faces the importer gives
// the same markup: the body face and the text's colour throughout, each verse
// number at the numeral's size, bold, in the numbers' colour, the title
// italic and each heading bold, all at the import's leading. The faces are
// what this pane's walks read: a number is a run below 0.8 of the largest size
// (btMacVerseFontThreshold, read by btMacFindContentStart,
// btMacVerseSpanForRange and btMacLocForVerse), the title the italic
// paragraph above verse 1 (btMacFindTitleRange). Installed through
// btMacInstallPage, the page then has every range an imported page has, and a
// selection on it sends its span and lead. The colours are sRGB, as the
// importer reads the stylesheet's (see btMacTintColor). A run that does not
// fit the text is skipped.
static NSAttributedString *btMacFallbackPage(NSString *text, NSData *runs, BTFallbackStyle st) {
    NSMutableParagraphStyle *ps = [[NSMutableParagraphStyle alloc] init];
    if (gReadingLinePitchEm > 0) {
        ps.minimumLineHeight = st.bodyPt * gReadingLinePitchEm;
        ps.maximumLineHeight = st.bodyPt * gReadingLinePitchEm;
    }
    NSMutableAttributedString *as = [[NSMutableAttributedString alloc] initWithString:text attributes:@{
        NSFontAttributeName: btMacFallbackFont(st.bodyPt, 0),
        NSForegroundColorAttributeName: [NSColor colorWithSRGBRed:st.inkR green:st.inkG blue:st.inkB alpha:1.0],
        NSParagraphStyleAttributeName: ps,
    }];
    NSFont *numeral = btMacFallbackFont(st.numeralPt, kCTFontTraitBold);
    NSColor *numeralColor = [NSColor colorWithSRGBRed:st.numR green:st.numG blue:st.numB alpha:1.0];
    NSFont *italic = btMacFallbackFont(st.bodyPt, kCTFontTraitItalic);
    NSFont *bold = btMacFallbackFont(st.bodyPt, kCTFontTraitBold);
    const int *r = (const int *)runs.bytes;
    NSUInteger n = runs.length / (3 * sizeof(int));
    for (NSUInteger i = 0; i < n; i++) {
        int kind = r[3 * i], loc = r[3 * i + 1], len = r[3 * i + 2];
        if (loc < 0 || len <= 0 || (NSUInteger)loc + (NSUInteger)len > as.length) continue;
        NSRange rr = NSMakeRange((NSUInteger)loc, (NSUInteger)len);
        switch (kind) {
        case kBTFallbackNumeral:
            [as addAttribute:NSFontAttributeName value:numeral range:rr];
            [as addAttribute:NSForegroundColorAttributeName value:numeralColor range:rr];
            break;
        case kBTFallbackTitle:
            [as addAttribute:NSFontAttributeName value:italic range:rr];
            break;
        case kBTFallbackHeading:
            [as addAttribute:NSFontAttributeName value:bold range:rr];
            break;
        }
    }
    return as;
}

// bibleTextMacTVSetChapter names the chapter of the HTML that follows it. Go
// calls it straight before bibleTextMacTVSetHTML, so the two blocks reach
// the main queue in that order and the HTML's block takes this chapter with
// it (the iOS twin, bibleTextTVSetChapter).
void bibleTextMacTVSetChapter(const char *book, int chapter) {
    NSString *b = book != NULL ? [NSString stringWithUTF8String:book] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacNextBook = b;
        gMacNextChapter = chapter;
    });
}

// bibleTextMacTVSetHTML shows a chapter: html is buildChapterHTML's page, and
// the fallback arguments are the page Go built from it for the case where it
// will not import (reading_apple_fallback.go). Every argument is copied
// before this returns, since Go frees them then. The chapter is the one
// bibleTextMacTVSetChapter announced just ahead of it, and the page
// installed, imported or the fallback, is keyed with it (gMacTextBook). gen
// is the generation bibleTextMacBeginChapterPush issued for this push.
void bibleTextMacTVSetHTML(const char *html, const char *fallbackText, const int *fallbackRuns,
                           int fallbackRunCount, BTFallbackStyle fallbackStyle, int gen) {
    if (html == NULL) return;
    NSString *s = [NSString stringWithUTF8String:html];
    NSData *data = [s dataUsingEncoding:NSUTF8StringEncoding];
    NSString *fbText = fallbackText != NULL ? [NSString stringWithUTF8String:fallbackText] : nil;
    NSData *fbRuns = (fallbackRuns != NULL && fallbackRunCount > 0)
        ? [NSData dataWithBytes:fallbackRuns length:(NSUInteger)fallbackRunCount * 3 * sizeof(int)]
        : [NSData data];
    dispatch_async(dispatch_get_main_queue(), ^{
        // Each step, the first import included, runs only while this push is
        // still the latest (see the iOS twin): a push made since owns the view.
        if (gen != gBodyGenPending) return;
        // This HTML's chapter, taken now: a retry below runs after the next
        // chapter's announcement may have landed.
        NSString *book = gMacNextBook;
        int chapter = gMacNextChapter;
        bibleTextMacEnsureTV();
        if (gTextView == nil) return;
        // Each path that replaces the storage keys it with the chapter.
        if (bibleTextMacApplyHTML(data)) { gMacTextBook = book; gMacTextChapter = chapter; return; }
        // Never drop raw markup into the view; retry, then show the fallback
        // page.
        dispatch_async(dispatch_get_main_queue(), ^{
            if (gen != gBodyGenPending) return;
            if (bibleTextMacApplyHTML(data)) { gMacTextBook = book; gMacTextChapter = chapter; return; }
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.25 * NSEC_PER_SEC)),
                           dispatch_get_main_queue(), ^{
                if (gen != gBodyGenPending) return;
                if (bibleTextMacApplyHTML(data)) { gMacTextBook = book; gMacTextChapter = chapter; return; }
                NSLog(@"bibletext(mac): HTML import failed after retries; showing plain text");
                // Installed as an imported page is (btMacInstallPage), and
                // keyed with its chapter as an imported page is. The
                // translators' notes are not on it: Go cut them off, since
                // their size, which ends Scripture on an imported page, is not
                // set here. Nor is the chapter's wash, which the importer
                // paints from the stylesheet's classes: marked unpainted, the
                // install paints it from the model, as after a mutation it
                // refused (iOS draws the wash from the model on every page).
                if (gTextView != nil && fbText != nil) {
                    gTintUnpainted = YES;
                    btMacInstallPage(btMacFallbackPage(fbText, fbRuns, fallbackStyle));
                    gMacTextBook = book;
                    gMacTextChapter = chapter;
                }
            });
        });
    });
}

// bibleTextMacTVSetFrame positions the overlay. Inputs are Fyne coordinates
// (top-left origin, points). AppKit content views are non-flipped (bottom-left
// origin), so we flip Y using the content view height.
// The reporter measure (27.5em × body px), the NSTextView twin of the iPad's
// bibleTextSetReadingMeasure: cap the text column and centre it by growing the
// horizontal textContainerInset. NSTextView applies the inset width to BOTH
// sides and the container tracks the view width, so one number does the whole
// job. Floors at the legacy 16pt so a narrow window degrades to today's look.
static CGFloat gMacReadingMeasure = 0;
// Reports whether the inset changed: a new side inset is a new container
// width, the text re-wraps to it, and the note chrome — subviews placed from
// the layout — must be placed again. The caller refreshes, once, so a frame
// change that also moves the inset does not refresh twice.
// gMacReadingSideMin is the reading page's side minimum (readingPageSideMin,
// reading_page.go), pushed from Go: the least distance from the pane's edge to
// the INK, each side.
static CGFloat gMacReadingSideMin = 15;

static BOOL btMacApplyInsets(CGFloat w) {
    if (gTextView == nil || w <= 0) return NO;
    // The spec states where the INK starts; AppKit adds the container's line-
    // fragment padding inside the inset, so the inset is the ink side less it,
    // and the book page's ink line is the measure itself (it was 10pt short).
    CGFloat pad = gTextView.textContainer.lineFragmentPadding;
    CGFloat ink = gMacReadingSideMin;
    if (gMacReadingMeasure > 0) {
        ink = floor((w - gMacReadingMeasure) / 2.0);
        if (ink < gMacReadingSideMin) ink = gMacReadingSideMin;
    }
    CGFloat side = ink - pad;
    if (side < 0) side = 0;
    NSSize cur = gTextView.textContainerInset;
    if (fabs(cur.width - side) < 0.5) return NO;
    if (getenv("BT_NOTE_GEOM"))
        fprintf(stderr, "[geom] side inset: %.1f -> %.1f (w=%.1f, measure=%.1f)\n", cur.width, side, w, gMacReadingMeasure);
    gTextView.textContainerInset = NSMakeSize(side, cur.height);
    [gTextView.layoutManager ensureLayoutForTextContainer:gTextView.textContainer];
    return YES;
}

void bibleTextMacSetReadingSideMin(double s) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacOwnScroll++;
        if (gScroll != nil && fabs(gMacReadingSideMin-(CGFloat)s) >= 0.5 &&
            gMacNoteArrival == kMacArriveNothing && (!gMacHasRestore || gMacTextReflowAnchor.valid)) btMacKeepTextReflow();
        gMacReadingSideMin = (CGFloat)s;
        if (gScroll != nil && btMacApplyInsets(btMacUnmagnifiedContentSize(gScroll).width)) { btMacRefreshNote(); btMacPutTextReflow(); }
        gMacOwnScroll--;
    });
}

void bibleTextMacSetReadingMeasure(double m) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gMacOwnScroll++;
        if (gScroll != nil && fabs(gMacReadingMeasure-(CGFloat)m) >= 0.5 &&
            gMacNoteArrival == kMacArriveNothing && (!gMacHasRestore || gMacTextReflowAnchor.valid)) btMacKeepTextReflow();
        gMacReadingMeasure = (CGFloat)m;
        if (gScroll != nil && btMacApplyInsets(btMacUnmagnifiedContentSize(gScroll).width)) { btMacRefreshNote(); btMacPutTextReflow(); }
        gMacOwnScroll--;
    });
}

void bibleTextMacSetReporterIndent(double pts) {
    dispatch_async(dispatch_get_main_queue(), ^{ gMacReporterIndent = (CGFloat)pts; });
}

// ─── The note sticker ────────────────────────────────────────────────────────
//
// The AppKit twin of the iOS bubble (reading_ios.go). Ported because the Fyne
// BANNER that stood in for it here could not do the three things that make a
// note read as somebody talking about a passage: it sat above the pane so it
// never moved with the text, it was a rectangle with no tail pointing at
// anything, and the collapsed chip was frozen at the top of the pane whatever
// verse the note belonged to. All three are the same defect — the banner lives
// outside the text, and the note belongs inside it.
//
// The trick is the same one iOS uses: the sticker is a subview of the TEXT
// VIEW, whose frame is in content coordinates, so it scrolls with the passage
// for nothing. The band it sits in is reserved by giving the anchor paragraph a
// paragraphSpacingBefore, so the sticker is part of the layout rather than
// floated over it and no verse is ever covered.
//
// AppKit differences from the iOS original, all of which bit during the port:
//   · NSTextView IS flipped, so y-down arithmetic carries over unchanged — but
//     NSBezierPath's arc angles are DEGREES and are measured counter-clockwise
//     in the view's own (flipped) space, which inverts the sense of `clockwise`
//     relative to UIBezierPath. The path below is wound to match the iOS one
//     visually, not textually.
//   · textContainerInset is an NSSize, so its height applies to the top AND the
//     bottom. Reserving the first-paragraph band there costs an equal strip of
//     empty space after the last verse; harmless, and the alternative (a
//     spacing-before that collapses at the top of a container) is what the iOS
//     code had to work around too.
//   · NSTextField/NSButton replace UILabel/UIButton, and a plain NSView needs
//     wantsLayer before a CAShapeLayer will draw into it.
// The sticker's container is FLIPPED. AppKit views are y-up by default, and the
// whole bubble — the bezier outline, the label frames, the button frames — is
// ported from UIKit, which is y-down. Drawn in a stock NSView the port came out
// upside down in every particular: the speech tail pointed UP out of the card's
// shoulder instead of down at the passage, and "Note from Friend" sat BELOW the
// message it attributes. One override fixes all of it at the root, which is why
// this is a flipped container rather than a pile of h-minus-y arithmetic.
@interface BTFlippedView : NSView
@end
@implementation BTFlippedView
- (BOOL)isFlipped { return YES; }

// THE CURSOR. The sticker is a subview of an NSTextView, and a text view claims
// the I-beam across its whole area — so the pointer stayed an I-beam over the
// card and, worse, over its buttons and the collapsed chip, which read as "this
// is text you can select" when it is in fact a thing you press.
//
// Cursor rects are the AppKit answer and they resolve innermost-first, so a rect
// on this view wins over the text view's. The card itself takes the arrow (it is
// a message, not selectable text — the note is deliberately not part of the text
// model), and anything pressable takes the pointing hand.
- (void)resetCursorRects {
    [self addCursorRect:self.bounds cursor:[NSCursor arrowCursor]];
    for (NSView *sub in self.subviews) {
        if ([sub isKindOfClass:[NSButton class]]) {
            [self addCursorRect:sub.frame cursor:[NSCursor pointingHandCursor]];
        }
    }
}
@end

static NSView       *gMacNoteView = nil;
static CAShapeLayer *gMacNoteCard = nil;
static NSString     *gMacNoteText = nil;      // the sender's words, ALONE (S9)
static NSString     *gMacNoteWho = nil;       // the app's chrome: byline + counts, composed in Go
static BOOL          gMacNoteMinimized = NO;  // pushed pill presentation (minimize OR suppression)
static BOOL          gMacNoteNextable = NO;   // the count region is a control (S10 next-tap)
// gMacNoteOwn: the live note is one the READER WROTE, shown because they asked.
// NOTHING BRANCHES ON IT ANY MORE (the iOS twin says why it is still on the
// wire): gMacNoteVerbs carries the decision, and `own` goes when the next
// appended field makes the arity change visible.
// It decides the closing control's mark — a bin deletes, ✕ only dismisses — and
// it joins bibleTextMacSetNote's compare so moving between your note and a
// friend's repaints rather than leaving the wrong mark on the card.
static BOOL          gMacNoteOwn = NO;
static NSInteger     gMacNoteAnchorVerse = 0;

// gMacNoteTail is the PUSHED decision "does this card point at a passage", and
// gMacNoteShapeExtra is that decision resolved to a height ONCE. The band
// formulae read it through btMacNoteShapeExtra, the DRAWN shape's extra: the
// tail's depth when the shape is the card and it points at a passage, nothing
// when the shape is a pill — two conditions, both the right question. "Is it
// collapsed" once stood in for "does it point somewhere" (a note parked at
// chapter scope points at nothing, and a tail there claims verse 1); that
// decision is pushed. A pill's tail-lessness is the other condition, and
// forgetting it reserved the card's tail slot, empty, under every collapsed
// sticker.
// The twin of gNoteVerbs (reading_ios.go): WHICH CONTROLS, decided in Go.
// The twin of gNoteCounts (reading_ios.go): the substring of the who line
// that is a control, composed in Go and FOUND here by a backwards search.
static NSString *gMacNoteCounts = nil;
static int       gMacNoteVerbs = 1;   // kMacNoteVerbsReceived
static BOOL      gMacNoteTail = YES;
static CGFloat   gMacNoteShapeExtra = 0;   // set by SetNote, which always precedes a draw
// btMacNoteShapeExtra is the DRAWN shape's extra (the iOS twin is
// btIOSNoteShapeExtra): the tail's depth under an open card whose anchor
// names a passage, and nothing under a pill — a pill has no tail whatever its
// anchor says, and the band and the view must not keep the card's tail slot
// empty beneath it (that phantom sat the collapsed sticker a tail's depth
// above where the spec puts a pill's bottom).
static BOOL btMacNotePill(void);
static CGFloat btMacNoteShapeExtra(void) { return btMacNotePill() ? 0 : gMacNoteShapeExtra; }
static CGFloat       gMacNoteBandH = 0;
static CGFloat       gMacNoteTopInset = 0;
static CGFloat gMacNoteBg[3]     = {0.99, 0.98, 0.97};
static CGFloat gMacNoteFg[3]     = {0.15, 0.13, 0.11};
static CGFloat gMacNoteMuted[3]  = {0.42, 0.39, 0.34};
static CGFloat gMacNoteAccent[3] = {0.18, 0.30, 0.53};
static CGFloat gMacNoteBorder[3] = {0.74, 0.70, 0.62};

static NSColor *btMacNoteColor(CGFloat c[3]) {
    return [NSColor colorWithSRGBRed:c[0] green:c[1] blue:c[2] alpha:1.0];
}
// The note card's text: noteBodySize and noteWhoSize (reading_page.go), the same
// 15 and 11 as every other surface, held there by
// TestNoteTextIsTheSpecsOnEverySurface. This pane set 13 and 10 until the reading
// page was specified once, which made the same note visibly smaller on the Mac.
static NSFont *btMacNoteBodyFont(void) { return [NSFont systemFontOfSize:15]; }
static NSFont *btMacNoteWhoFont(void)  { return [NSFont systemFontOfSize:11 weight:NSFontWeightSemibold]; }

// THE SHARED NOTE SPACING SPEC — noteMetrics in notes_bubble.go. These are not
// this file's numbers to choose: notes_spacing_spec_test.go parses these lines
// and fails if any of them leaves the Go table behind. kMacNoteWho is the spec's
// RULE, ceil(whoSize × 1.27), at this pane's 11pt who font: 14, as on iOS.
static const CGFloat kMacNoteGapAbove = 10, kMacNoteGapBelow = 10, kMacNotePad = 12;
// The pill's side padding and width floor — spec (noteMetrics PillPadX /
// PillMinW). This pane had 12/76 of its own, which made the same "Notes · 3"
// visibly narrower here than on the phone beside it.
static const CGFloat kMacNotePillPadX = 14, kMacNotePillMinW = 86;
// The bin's DRAWN size on the card — small, like the rest of this pane's chrome.
static const CGFloat kMacNoteTrashPt = 12;
static const CGFloat kMacNoteWho = 14, kMacNoteWhoGap = 4, kMacNotePill = 28, kMacNoteRad = 10;
// kMacNoteBtn is NOT spec: it is the verb button's size, this platform's 24pt
// pointer target. The pill used to borrow it (24), which is how a pointer-target
// decision came to set the height of a piece of content.
static const CGFloat kMacNoteBtn = 24;
// The verb sets, in noteChrome.verbs()'s own order (notes_chrome.go).
enum { kMacNoteVerbsNone = 0, kMacNoteVerbsReceived = 1, kMacNoteVerbsOwn = 2 };


static const CGFloat kMacNoteTail = 9, kMacNoteTailW = 18, kMacNoteTailX = 24;
// btMacNoteTopGap is the air reserved ABOVE the card: the spec's GapAbove, the
// same ten points every other surface hangs its card below the band's top.
//
// Until 12 Sep 2026 this reserved max(GapAbove, one line of the anchor
// paragraph's font) instead — 31pt at the normal size with Junicode's 1.27em
// box, 21pt more than the spec (26 at Large, 30 at Extra large) — as a
// correction for line fragments whose ink overhung their box at the reporter
// leading. That overhang belonged to the pre-sweep pitch, set by the 0.66em
// verse numeral, and to a card placed from a stale layout. Since the import
// sweep pins min = max line height (btMacApplyHTML) and the card is placed
// once layout has completed (HBLayoutWatcher), the descender ink ends inside
// its box at all three sizes, and what the correction reserved was an empty
// line: the same fixture measured a whole em more air between a heading and
// the card here than on iOS, Android, the styled pane or the web. The
// function keeps its shape so the band (btMacInstallNote), the chapter-top
// inset, the reconcile and the trace all read one answer.
//
// The sticker is still placed BOTTOM-UP off the passage (btMacNoteStickerY):
// the tail→passage distance is the pinned invariant, so any slack falls into
// the air above the card, never below it.
static CGFloat btMacNoteTopGap(NSTextStorage *ts, NSRange para) {
    const CGFloat floorGap = kMacNoteGapAbove;   // the spec's own reservation
    (void)ts; (void)para;
    return floorGap;
}

static void btMacInstallNote(void);
static void btMacLayoutNote(void);

// btMacNotePresent / btMacNotePill — the two questions every sticker function
// asks since S9, twins of the iOS pair. PRESENT: an unplaced-only chapter
// pushes NO text but a who sentence — the sticker exists whenever either
// does. PILL: the pushed minimized flag (a reader's minimize OR the plan's
// derived suppression), and ALSO an empty text — no sender words exist, and
// an empty sender bubble must never render, so "who without text" collapses
// to the pill by construction.
static BOOL btMacNotePresent(void) { return gMacNoteText != nil || gMacNoteWho != nil; }
static BOOL btMacNotePill(void)    { return gMacNoteMinimized || gMacNoteText == nil; }

static BOOL btMacSameStr(NSString *a, NSString *b) {
    return a == b || (a != nil && b != nil && [a isEqualToString:b]);
}

// btMacFitWho keeps the WHO line's counts whole when the label is too narrow:
// everything before the first " · " is the sender half, and it alone is
// tail-truncated — never the count (the iOS twin is btIOSFitWho; keep them
// matched). With no separator the field's own tail truncation stands; in the
// degenerate case the sender half becomes a bare ellipsis.
static NSString *btMacFitWho(NSString *who, CGFloat width, NSFont *font) {
    if (who == nil || width <= 0) return who;
    NSDictionary *attrs = @{NSFontAttributeName: font};
    if ([who sizeWithAttributes:attrs].width <= width) return who;
    NSRange sep = [who rangeOfString:@" · "];
    if (sep.location == NSNotFound) return who;
    NSString *counts = [who substringFromIndex:sep.location]; // " · 1 of 3 …"
    NSString *sender = [who substringToIndex:sep.location];
    CGFloat avail = width - ceil([counts sizeWithAttributes:attrs].width);
    while (sender.length > 0) {
        NSString *cand = [sender stringByAppendingString:@"…"];
        if (ceil([cand sizeWithAttributes:attrs].width) <= avail) {
            return [cand stringByAppendingString:counts];
        }
        NSRange last = [sender rangeOfComposedCharacterSequenceAtIndex:sender.length - 1];
        sender = [sender substringToIndex:last.location];
    }
    return [@"…" stringByAppendingString:counts];
}

// The bubble's whole outline — card and speech tail — as ONE continuous path,
// for the reason spelled out on the iOS twin: drawn as two shapes, the card's
// bottom stroke runs straight across the mouth of the tail and no z-ordering
// removes it, because the card must be on top for its fill to hide the tail's
// base. Walking the bottom edge and detouring into the tail leaves no crossing
// line to hide.
static NSBezierPath *btMacNoteBubblePath(CGFloat w, CGFloat h) {
    const CGFloat r = kMacNoteRad;   // the card's corner radius (spec)
    const CGFloat in = 0.5;   // half the 1pt stroke, kept inside bounds
    CGFloat left = in, top = in, right = w - in, bottom = h - in;
    CGFloat tx0 = kMacNoteTailX, tx1 = kMacNoteTailX + kMacNoteTailW;
    // The apex is kMacNoteTail below the card's bottom EDGE. The "- 1" that used
    // to be here survived from the two-shape era, when the tail's top row had to
    // overlap the card's bottom border by a point to hide it; a single outline has
    // no border to cover, so it only made the drawn tail a point shorter than the
    // constant naming it — and a point shorter than the other three surfaces'.
    CGFloat apexX = kMacNoteTailX + kMacNoteTailW / 2, apexY = bottom + kMacNoteTail;

    NSBezierPath *p = [NSBezierPath bezierPath];
    [p moveToPoint:NSMakePoint(left + r, top)];
    [p lineToPoint:NSMakePoint(right - r, top)];
    [p appendBezierPathWithArcWithCenter:NSMakePoint(right - r, top + r) radius:r
                             startAngle:270 endAngle:360 clockwise:NO];
    [p lineToPoint:NSMakePoint(right, bottom - r)];
    [p appendBezierPathWithArcWithCenter:NSMakePoint(right - r, bottom - r) radius:r
                             startAngle:0 endAngle:90 clockwise:NO];
    // The detour is what makes this a speech bubble; with no passage to point
    // at, the bottom edge runs straight on. Still ONE path — a separate triangle
    // leaves the card's bottom stroke across its mouth, whatever the shape.
    if (gMacNoteTail) {
        [p lineToPoint:NSMakePoint(tx1, bottom)];
        [p lineToPoint:NSMakePoint(apexX, apexY)];   // the tail's point, aimed at the passage
        [p lineToPoint:NSMakePoint(tx0, bottom)];
    }
    [p lineToPoint:NSMakePoint(left + r, bottom)];
    [p appendBezierPathWithArcWithCenter:NSMakePoint(left + r, bottom - r) radius:r
                             startAngle:90 endAngle:180 clockwise:NO];
    [p lineToPoint:NSMakePoint(left, top + r)];
    [p appendBezierPathWithArcWithCenter:NSMakePoint(left + r, top + r) radius:r
                             startAngle:180 endAngle:270 clockwise:NO];
    [p closePath];
    return p;
}

// The bubble as the CGPath its shape layer draws. NSBezierPath's own CGPath
// property exists only from macOS 14 (API_AVAILABLE(macos(14.0)) in
// NSBezierPath.h), and the app is offered from macOS 12. So the path is
// copied element by element — every point as the bezier path holds it, the
// arcs already cubic curves, nothing re-approximated — which is the outline
// the property gives on macOS 14 and later, element for element. The caller
// owns the result.
//
// The two curve kinds are matched by value. AppKit names them
// NSBezierPathElementCubicCurveTo (2) and NSBezierPathElementQuadraticCurveTo
// (4), both API_AVAILABLE(macos(14.0)), and this file compiles with
// -Werror=unguarded-availability-new at the macOS 12 floor; today's compiler
// lets a case label name them, and one that stops doing so would fail the Mac
// release on its day. The cubic's older name, NSBezierPathElementCurveTo, is
// deprecated from macOS 14 and warns in every build that targets it, which is
// every host build; the quadratic has no older name.
enum { btMacPathCubic = 2, btMacPathQuadratic = 4 };
static CGPathRef btMacCGPathCreate(NSBezierPath *p) CF_RETURNS_RETAINED;
static CGPathRef btMacCGPathCreate(NSBezierPath *p) {
    CGMutablePathRef m = CGPathCreateMutable();
    NSPoint pts[3];
    for (NSInteger i = 0, n = p.elementCount; i < n; i++) {
        switch ([p elementAtIndex:i associatedPoints:pts]) {
        case NSBezierPathElementMoveTo:
            CGPathMoveToPoint(m, NULL, pts[0].x, pts[0].y);
            break;
        case NSBezierPathElementLineTo:
            CGPathAddLineToPoint(m, NULL, pts[0].x, pts[0].y);
            break;
        case btMacPathCubic:
            CGPathAddCurveToPoint(m, NULL, pts[0].x, pts[0].y, pts[1].x, pts[1].y,
                                  pts[2].x, pts[2].y);
            break;
        case btMacPathQuadratic:   // only made by macOS 14's API
            CGPathAddQuadCurveToPoint(m, NULL, pts[0].x, pts[0].y, pts[1].x, pts[1].y);
            break;
        case NSBezierPathElementClosePath:
            CGPathCloseSubpath(m);
            break;
        }
    }
    return m;
}

// The height of the CARD at this width. The view is this plus the tail, and the
// reserved band is the view plus the gap. Measured BEFORE the band is reserved,
// because the band's height IS this number.
static CGFloat btMacNoteHeightForWidth(CGFloat w) {
    if (!btMacNotePresent()) return 0;
    if (btMacNotePill()) return kMacNotePill;    // the collapsed pill has no tail
    CGFloat inner = w - 2 * kMacNotePad;
    if (inner < 40) inner = 40;
    NSRect r = [gMacNoteText boundingRectWithSize:NSMakeSize(inner, CGFLOAT_MAX)
                                          options:(NSStringDrawingUsesLineFragmentOrigin |
                                                   NSStringDrawingUsesFontLeading)
                                       attributes:@{NSFontAttributeName: btMacNoteBodyFont()}];
    return kMacNotePad + kMacNoteWho + kMacNoteWhoGap + ceil(r.size.height) + kMacNotePad;
}

// The character range the note is anchored to. The note carries its OWN verse
// rather than borrowing the highlight's, because minimizing CLEARS the
// highlight — and a sticker that loses its anchor jumps to the top of the
// chapter, which is precisely the "frozen at the top" the banner did always.
static NSRange btMacNoteAnchorRange(NSTextStorage *ts, NSUInteger len) {
    if (gMacNoteAnchorVerse > 0 && ts != nil) {
        NSUInteger loc = btMacLocForVerse(ts, gMacNoteAnchorVerse);
        if (loc != NSNotFound && loc < len) return NSMakeRange(loc, 0);
    }
    if (gMacHighlightRange.location != NSNotFound && NSMaxRange(gMacHighlightRange) <= len) {
        return gMacHighlightRange;
    }
    return NSMakeRange(0, 0);
}

// Apply (or clear) the first-paragraph reservation, which rides the container
// inset because paragraphSpacingBefore collapses at the top of a container.
static void btMacApplyNoteInset(void) {
    if (gTextView == nil) return;
    NSSize ins = gTextView.textContainerInset;
    CGFloat wanted = 14 + gMacNoteTopInset;   // 14 is the pane's own top inset
    if (fabs(ins.height - wanted) > 0.5) {
        if (getenv("BT_NOTE_GEOM"))
            fprintf(stderr, "[geom] inset: %.1f -> %.1f (topInset=%.1f)\n", ins.height, wanted, gMacNoteTopInset);
        gTextView.textContainerInset = NSMakeSize(ins.width, wanted);
    }
}

// Reserve the band in the text. Runs AFTER the text is in the view, because the
// anchor is a VERSE and the verse index is what turns that into a character
// location — and after the pass that zeroes paragraphSpacingBefore across the
// string (btMacImportHTML), or the reservation would be wiped on every
// render.
// gMacNoteReservedPara: the paragraph currently carrying the band, or
// NSNotFound — the iOS twin's gNoteReservedPara, for the same reason: the
// next-tap (S10) can move the sticker to another verse of the string already
// on screen, and no re-import wipes the old reservation, so the install must
// take it back itself. On a fresh import the zeroing pass has already cleared
// every paragraphSpacingBefore, so the guarded clear is a no-op there.
// THE RESERVATION LIST — the iOS twin's shape, for the iOS twin's reasons
// (its declaration carries them: a swept list is the discipline a scalar
// handle cannot keep once a paragraph can hold two reservations).
typedef struct {
    int     key;
    NSRange para;         // {NSNotFound,0} = the container-inset tenancy
    CGFloat contribution;
} BTMacNoteBandRes;
enum { kMacNoteMaxBands = 24 };
// Group keys are >= 0 (Go's group list), so the sticker's record needs a key
// no group can hold — recorded as 0 it collided with group 0's pill, and the
// pill's lookup found the sticker's tenancy (the iOS twin's sentinel).
enum { kMacNoteStickerBandKey = -1 };
static BTMacNoteBandRes gMacNoteBands[kMacNoteMaxBands];
static int              gMacNoteBandCount = 0;

// THE PUSHED SPECS — the iOS twin's, verbatim in meaning.
typedef struct {
    int       key;
    int       verse;
    NSString *label;
} BTMacNoteBandSpec;
static BTMacNoteBandSpec gMacNoteBandSpecs[kMacNoteMaxBands];
static int               gMacNoteBandSpecCount = 0;
static NSMutableArray<NSButton *> *gMacNotePillViews = nil;

static void btMacClearReservedBands(NSTextStorage *ts) {
    int count = gMacNoteBandCount;
    gMacNoteBandCount = 0;
    if (ts == nil) return;
    for (int i = 0; i < count; i++) {
        BTMacNoteBandRes *b = &gMacNoteBands[i];
        CGFloat mine = b->contribution;
        NSRange old = b->para;
        if (old.location == NSNotFound || NSMaxRange(old) > ts.length) continue;
        NSParagraphStyle *base = [ts attribute:NSParagraphStyleAttributeName atIndex:old.location
                                effectiveRange:NULL];
        if (base == nil || base.paragraphSpacingBefore == 0) continue;
        NSMutableParagraphStyle *ps = [base mutableCopy];
        // Subtract this band's contribution; a residue within a point of zero
        // IS zero (the iOS twin says why a ghost point matters).
        CGFloat left = ps.paragraphSpacingBefore - mine;
        if (left < 1.0) left = 0;
        ps.paragraphSpacingBefore = left;
        [ts beginEditing];
        [ts addAttribute:NSParagraphStyleAttributeName value:ps range:old];
        [ts endEditing];
    }
}

// btMacInstallNote reserves EVERYTHING under one sweep — the iOS twin's shape
// and reasons (btIOSInstallNote): every old band back, the sticker's, one per
// pushed spec, then the container inset applied once for both halves' sum.
static void btMacInstallStickerBand(void);
static void btMacInstallPillBands(void);
static void btMacInstallNote(void) {
    gMacNoteBandH = 0;
    gMacNoteTopInset = 0;
    if (gTextView == nil) return;
    btMacClearReservedBands(gTextView.textStorage); // bands may have MOVED (next-tap): take every old one back
    btMacInstallStickerBand();
    btMacInstallPillBands();
    btMacApplyNoteInset();
}

static void btMacInstallStickerBand(void) {
    NSTextStorage *ts = gTextView.textStorage;
    if (!btMacNotePresent() || ts.length == 0) { return; }
    // THE PILLS REPLACE THE COLLAPSED STICKER (the iOS twin's rule; decided by
    // receivedSetShownAs in Go — this conjunction mirrors it over pushed
    // facts). An OPEN card keeps its band beside the pills: X16's fix.
    if (gMacNoteBandSpecCount > 0 && btMacNotePill()) { return; }

    CGFloat w = gTextView.textContainer.size.width - 2 * gTextView.textContainer.lineFragmentPadding;
    CGFloat h = btMacNoteHeightForWidth(w);
    if (h <= 0) { return; }
    // The paragraph first: the chapter-top inset branch and the band record
    // are keyed by it, so the band cannot be placed before we know which
    // paragraph it belongs to.
    NSRange anchor = btMacNoteAnchorRange(ts, ts.length);
    NSRange para = [ts.string paragraphRangeForRange:anchor];
    if (para.location == NSNotFound || NSMaxRange(para) > ts.length) {
        return;
    }
    gMacNoteBandH = btMacNoteTopGap(ts, para) + h + btMacNoteShapeExtra() + kMacNoteGapBelow;
    if (getenv("BT_NOTE_GEOM")) fprintf(stderr, "[geom] install: w=%.1f h=%.1f topGap=%.1f bandH=%.1f para={%lu,%lu}\n",
        w, h, btMacNoteTopGap(ts, para), gMacNoteBandH, (unsigned long)para.location, (unsigned long)para.length);
    if (para.location == 0) {
        gMacNoteTopInset = gMacNoteBandH;
        // The inset tenancy, recorded like any other band (the iOS twin).
        if (gMacNoteBandCount < kMacNoteMaxBands) {
            gMacNoteBands[gMacNoteBandCount++] =
                (BTMacNoteBandRes){kMacNoteStickerBandKey, NSMakeRange(NSNotFound, 0), gMacNoteBandH};
        }
        return;
    }

    NSParagraphStyle *base = [ts attribute:NSParagraphStyleAttributeName atIndex:para.location
                            effectiveRange:NULL];
    NSMutableParagraphStyle *ps = base ? [base mutableCopy] : [[NSMutableParagraphStyle alloc] init];
    // ADD, never assign — the iOS twin says why (assignment is the
    // single-tenant assumption in write form).
    ps.paragraphSpacingBefore += gMacNoteBandH;
    [ts beginEditing];
    [ts addAttribute:NSParagraphStyleAttributeName value:ps range:para];
    [ts endEditing];
    // Record it in the LIST, so a second reservation cannot orphan this one.
    if (gMacNoteBandCount < kMacNoteMaxBands) {
        gMacNoteBands[gMacNoteBandCount++] = (BTMacNoteBandRes){kMacNoteStickerBandKey, para, gMacNoteBandH};
    }
}

// btMacInstallPillBands — the iOS twin's plural half: one reservation per
// pushed spec, added and recorded, with the chapter-top spec (or a spec whose
// paragraph is the first) summing into the container inset.
static CGFloat btMacPillBandH(void) {
    return kMacNoteGapAbove + kMacNotePill + kMacNoteGapBelow;
}

// btMacPillSeparatorLift is notePillSeparatorLift's mirror here (the iOS twin
// is btIOSPillSeparatorLift; notes_bubble.go owns the rule): a collapsed
// stack whose bottom neighbour is the PASSAGE centres in the air above it,
// lifting half the separator above its band top. The separator is the
// PREVIOUS paragraph's after-spacing — a section heading's tail or a psalm
// title's gap on this reporter page, whose plain paragraphs carry 0 — so the
// plain case falls out with no branch. Zero when an OPEN card shares the
// spot: the card is the stack's bottom neighbour there, and the card never
// centres — its tail's distance to the passage is the pinned invariant.
static CGFloat btMacPillSeparatorLift(NSTextStorage *ts, NSRange para) {
    if (ts == nil || para.location == NSNotFound || para.location == 0 ||
        para.location > ts.length) return 0;
    for (int b = 0; b < gMacNoteBandCount; b++) {
        if (gMacNoteBands[b].key != kMacNoteStickerBandKey) continue;
        if (gMacNoteBands[b].para.location == para.location && !btMacNotePill()) return 0;
        break;
    }
    NSParagraphStyle *pv = [ts attribute:NSParagraphStyleAttributeName
                                 atIndex:para.location - 1 effectiveRange:NULL];
    CGFloat sep = pv ? pv.paragraphSpacing : 0;
    if (sep <= 0) return 0;
    return sep / 2;
}

// btMacPillStackH is the drawn height of the pill stack sharing a spot (the
// iOS twin is btIOSPillStackH): n pills and the gaps between them. The
// sticker never counts — a card-sharing spot stands down before this.
static CGFloat btMacPillStackH(int bi) {
    if (bi < 0 || bi >= gMacNoteBandCount) return kMacNotePill;
    BTMacNoteBandRes *me = &gMacNoteBands[bi];
    int n = 0;
    for (int b = 0; b < gMacNoteBandCount; b++) {
        BTMacNoteBandRes *o = &gMacNoteBands[b];
        if (o->key == kMacNoteStickerBandKey) continue;
        BOOL sameSpot = (me->para.location == NSNotFound)
            ? (o->para.location == NSNotFound)
            : (o->para.location == me->para.location);
        if (sameSpot) n++;
    }
    if (n < 1) n = 1;
    return n * kMacNotePill + (n - 1) * (kMacNoteGapBelow + kMacNoteGapAbove);
}

// btMacPillStackInkTop is btIOSPillStackInkTop's twin: where a pill stack's
// FIRST pill goes, in the text view's content coordinates, centred in the
// VISIBLE inter-paragraph air — the ink bottom of whatever stands above to the
// noted paragraph's first ink top. This import piles its leading ABOVE each
// line's glyphs too, so the box answer (the separator lift alone) sat the pill
// a few points low. Ink bottom is the previous line's used-rect bottom plus
// the font's descender; ink top is the BODY run's baseline minus its cap
// height — the passage's own cap line, not the raised verse number's top.
// Returns -1 to stand down — no separator above, an open card sharing the
// spot (btMacPillSeparatorLift's gates), degenerate geometry — and the caller
// keeps the band arithmetic.
static CGFloat btMacPillStackInkTop(NSLayoutManager *lm, NSTextStorage *ts,
                                    NSRange para, NSUInteger paraGlyph, CGFloat stackH) {
    if (lm == nil || btMacPillSeparatorLift(ts, para) <= 0) return -1;
    NSRange pg = [lm glyphRangeForCharacterRange:NSMakeRange(para.location - 1, 1)
                             actualCharacterRange:NULL];
    if (pg.length == 0) return -1;
    NSRect pUsed = [lm lineFragmentUsedRectForGlyphAtIndex:pg.location effectiveRange:NULL];
    NSFont *pf = [ts attribute:NSFontAttributeName atIndex:para.location - 1 effectiveRange:NULL];
    NSRange lineGlyphs;
    NSRect nFrag = [lm lineFragmentRectForGlyphAtIndex:paraGlyph effectiveRange:&lineGlyphs];
    NSRange lineChars = [lm characterRangeForGlyphRange:lineGlyphs actualGlyphRange:NULL];
    __block NSFont *body = nil;
    __block NSUInteger bodyChar = lineChars.location;
    [ts enumerateAttribute:NSFontAttributeName inRange:lineChars options:0
                usingBlock:^(id v, NSRange r, BOOL *stop) {
        NSFont *f = v;
        if (f != nil && (body == nil || f.pointSize > body.pointSize)) {
            body = f;
            bodyChar = r.location;
        }
    }];
    if (body == nil) return -1;
    NSRange bg = [lm glyphRangeForCharacterRange:NSMakeRange(bodyChar, 1) actualCharacterRange:NULL];
    if (bg.length == 0) return -1;
    NSPoint bLoc = [lm locationForGlyphAtIndex:bg.location];
    CGFloat inkBottom = NSMaxY(pUsed) + (pf ? pf.descender : 0);
    CGFloat inkTop = NSMinY(nFrag) + bLoc.y - body.capHeight;
    CGFloat gap = inkTop - inkBottom;
    if (gap <= stackH) return -1;
    return inkBottom + (gap - stackH) / 2 + gTextView.textContainerInset.height;
}

// btMacBandStackAbove is the height of the co-tenants stacked ABOVE band bi
// within its tenancy — the records sharing its spot (the inset, or one
// paragraph). Pills stack above the sticker when they share a spot (the
// styled pane's ordering), so the sticker counts every pill share while a
// pill counts only the pills recorded before it. The iOS twin, verbatim.
static CGFloat btMacBandStackAbove(int bi) {
    if (bi < 0 || bi >= gMacNoteBandCount) return 0;
    BTMacNoteBandRes *me = &gMacNoteBands[bi];
    BOOL meSticker = (me->key == kMacNoteStickerBandKey);
    CGFloat above = 0;
    for (int b = 0; b < gMacNoteBandCount; b++) {
        if (b == bi) continue;
        BTMacNoteBandRes *o = &gMacNoteBands[b];
        BOOL sameSpot = (me->para.location == NSNotFound)
            ? (o->para.location == NSNotFound)
            : (o->para.location == me->para.location);
        if (!sameSpot) continue;
        if (o->key == kMacNoteStickerBandKey) continue; // the sticker is always the bottom tenant
        if (meSticker || b < bi) above += o->contribution;
    }
    return above;
}

// btMacBandStackBelow is the bottom-up complement: the height of the
// co-tenants stacked BELOW pill band bi. This pane places paragraph tenants
// off the passage's text top (btMacNoteStickerY says why fragment-origin
// top-down failed here), so a paragraph pill subtracts what sits between it
// and the text — the sticker's share, and every pill recorded after it.
static CGFloat btMacBandStackBelow(int bi) {
    if (bi < 0 || bi >= gMacNoteBandCount) return 0;
    BTMacNoteBandRes *me = &gMacNoteBands[bi];
    CGFloat below = 0;
    for (int b = 0; b < gMacNoteBandCount; b++) {
        if (b == bi) continue;
        BTMacNoteBandRes *o = &gMacNoteBands[b];
        BOOL sameSpot = (me->para.location == NSNotFound)
            ? (o->para.location == NSNotFound)
            : (o->para.location == me->para.location);
        if (!sameSpot) continue;
        if (o->key == kMacNoteStickerBandKey || b > bi) below += o->contribution;
    }
    return below;
}

static void btMacInstallPillBands(void) {
    if (gMacNoteBandSpecCount == 0 || gTextView == nil) return;
    NSTextStorage *ts = gTextView.textStorage;
    if (ts.length == 0) return;
    CGFloat bandH = btMacPillBandH();
    for (int i = 0; i < gMacNoteBandSpecCount; i++) {
        BTMacNoteBandSpec *spec = &gMacNoteBandSpecs[i];
        if (spec->verse <= 0) {
            gMacNoteTopInset += bandH;
            if (gMacNoteBandCount < kMacNoteMaxBands) {
                gMacNoteBands[gMacNoteBandCount++] =
                    (BTMacNoteBandRes){spec->key, NSMakeRange(NSNotFound, 0), bandH};
            }
            continue;
        }
        NSUInteger loc = btMacLocForVerse(ts, spec->verse);
        if (loc == NSNotFound || loc >= ts.length) continue;
        NSRange para = [ts.string paragraphRangeForRange:NSMakeRange(loc, 0)];
        if (para.location == NSNotFound || NSMaxRange(para) > ts.length) continue;
        if (para.location == 0) {
            gMacNoteTopInset += bandH;
            if (gMacNoteBandCount < kMacNoteMaxBands) {
                gMacNoteBands[gMacNoteBandCount++] =
                    (BTMacNoteBandRes){spec->key, NSMakeRange(NSNotFound, 0), bandH};
            }
            continue;
        }
        NSParagraphStyle *base = [ts attribute:NSParagraphStyleAttributeName atIndex:para.location
                                effectiveRange:NULL];
        NSMutableParagraphStyle *ps = base ? [base mutableCopy] : [[NSMutableParagraphStyle alloc] init];
        ps.paragraphSpacingBefore += bandH;
        [ts beginEditing];
        [ts addAttribute:NSParagraphStyleAttributeName value:ps range:para];
        [ts endEditing];
        if (gMacNoteBandCount < kMacNoteMaxBands) {
            gMacNoteBands[gMacNoteBandCount++] = (BTMacNoteBandRes){spec->key, para, bandH};
        }
    }
}

// btMacEnsurePillViews / btMacLayoutPillViews — the iOS twins, with NSButton.
// A pill centres in the air above its paragraph: in the visible ink where
// btMacPillStackInkTop can measure it, by btMacPillSeparatorLift's half-
// separator otherwise, standing down only at a 0 separator (the reporter
// page's plain paragraphs, the chapter top) or beside an open card — where it
// hangs the spec's gap above the text top, the bottom-up arithmetic this
// pane uses for the sticker, for the documented reason the fragment-origin
// approach failed here twice.
static void btMacEnsurePillViews(void) {
    if (gMacNotePillViews == nil) gMacNotePillViews = [NSMutableArray array];
    for (NSButton *b in gMacNotePillViews) [b removeFromSuperview];
    [gMacNotePillViews removeAllObjects];
    if (gMacNoteBandSpecCount == 0 || gTextView == nil) return;
    for (int i = 0; i < gMacNoteBandSpecCount; i++) {
        BTMacNoteBandSpec *spec = &gMacNoteBandSpecs[i];
        NSButton *chip = [NSButton buttonWithTitle:(spec->label ?: @"Note")
                                            target:gTextView action:@selector(btNotePillTap:)];
        chip.bezelStyle = NSBezelStyleInline;
        chip.bordered = NO;
        chip.font = btMacNoteWhoFont();
        chip.contentTintColor = btMacNoteColor(gMacNoteMuted);
        chip.wantsLayer = YES;
        chip.layer.backgroundColor = btMacNoteColor(gMacNoteBg).CGColor;
        chip.layer.borderColor = btMacNoteColor(gMacNoteBorder).CGColor;
        chip.layer.borderWidth = 1;
        chip.layer.cornerRadius = kMacNotePill / 2;
        chip.tag = kMacNotePillTagBase + spec->key;
        [gTextView addSubview:chip];
        [gMacNotePillViews addObject:chip];
    }
}

static void btMacLayoutPillViews(void) {
    if (gMacNotePillViews.count == 0 || gTextView == nil) return;
    NSLayoutManager *lm = gTextView.layoutManager;
    NSTextContainer *tc = gTextView.textContainer;
    NSTextStorage *ts = gTextView.textStorage;
    if (lm == nil || tc == nil || ts == nil || ts.length == 0) return;
    CGFloat inset = gTextView.textContainerInset.height;
    CGFloat w = tc.size.width - 2 * tc.lineFragmentPadding;
    for (NSUInteger i = 0; i < gMacNotePillViews.count && (int)i < gMacNoteBandSpecCount; i++) {
        NSButton *chip = gMacNotePillViews[i];
        BTMacNoteBandSpec *spec = &gMacNoteBandSpecs[i];
        int bandIdx = -1;
        for (int b = 0; b < gMacNoteBandCount; b++) {
            if (gMacNoteBands[b].key == spec->key) { bandIdx = b; break; }
        }
        // No reservation, no drawing: a spec whose install found no verse made
        // no room, and the old NSNotFound fallthrough parked its pill in the
        // inset over whoever actually reserved it.
        if (bandIdx < 0) { chip.hidden = YES; continue; }
        NSRange para = gMacNoteBands[bandIdx].para;
        CGFloat y;
        if (para.location == NSNotFound) {
            // The inset tenancy: the pill sits in the container inset above the
            // chapter's first line, a flat gap down from the window edge —
            // below whatever co-tenants stack above it (the iOS twin's rule;
            // one flat y drew every top pill over the same spot).
            y = 14 + btMacBandStackAbove(bandIdx) + kMacNoteGapAbove;
        } else if (NSMaxRange(para) <= ts.length) {
            NSRange g = [lm glyphRangeForCharacterRange:para actualCharacterRange:NULL];
            if (g.length == 0) { chip.hidden = YES; continue; }
            [lm ensureLayoutForCharacterRange:para];
            NSRect used = [lm lineFragmentUsedRectForGlyphAtIndex:g.location effectiveRange:NULL];
            NSRect frag = [lm lineFragmentRectForGlyphAtIndex:g.location effectiveRange:NULL];
            NSParagraphStyle *eff = [ts attribute:NSParagraphStyleAttributeName atIndex:para.location
                                   effectiveRange:NULL];
            CGFloat textTopRaw = used.origin.y;
            if (eff != nil && eff.paragraphSpacingBefore > 0) {
                CGFloat floorY = frag.origin.y + eff.paragraphSpacingBefore;
                if (textTopRaw < floorY) textTopRaw = floorY;
            }
            // Hang the pill a gap above where the reader sees the passage
            // start — the sticker's own bottom-up rule (btMacNoteStickerY) —
            // less whatever co-tenants sit between it and the text: the
            // sticker's share and any later pill's (btMacBandStackBelow) —
            // and lifted by half the separator above the paragraph, so the
            // stack centres in the air the reader sees (btMacPillSeparatorLift).
            y = textTopRaw + inset - btMacBandStackBelow(bandIdx) - kMacNoteGapBelow - kMacNotePill
                - btMacPillSeparatorLift(ts, para);
            // …and, where the ink can be measured, centred in the VISIBLE air
            // instead (the iOS twin's rule): this import piles its leading
            // above the glyphs, so the box lift alone read a few points low.
            CGFloat inkY = btMacPillStackInkTop(lm, ts, para, g.location, btMacPillStackH(bandIdx));
            if (inkY >= 0) { y = inkY + btMacBandStackAbove(bandIdx); }
        } else {
            chip.hidden = YES;
            continue;
        }
        NSString *title = spec->label ?: @"Note";
        CGFloat tw = ceil([title sizeWithAttributes:@{NSFontAttributeName: btMacNoteWhoFont()}].width);
        CGFloat cw = tw + 2 * kMacNotePillPadX;
        if (cw < kMacNotePillMinW) cw = kMacNotePillMinW;
        if (cw > w) cw = w;
        chip.hidden = NO;
        // The COLUMN's left edge, not the view's: this pane centres a measured
        // column inside wide margins (textContainerInset.width), and the
        // sticker's own x is derived the same way. Parked at the view edge, the
        // first live pill floated in the left gutter.
        CGFloat px = gTextView.textContainerInset.width + tc.lineFragmentPadding;
        chip.frame = NSMakeRect(px, y, cw, kMacNotePill);
    }
}

// Build (or rebuild) the sticker's subviews for the current note and palette.
static void btMacEnsureNoteView(void) {
    if (gMacNoteView) { [gMacNoteView removeFromSuperview]; gMacNoteView = nil; }
    gMacNoteCard = nil;
    // The pills replace the collapsed sticker (btMacInstallStickerBand's rule);
    // no band was reserved, so no view may be built.
    if (gMacNoteBandSpecCount > 0 && btMacNotePill()) { return; }
    if (!btMacNotePresent() || gTextView == nil) return;

    NSView *box = [[BTFlippedView alloc] initWithFrame:NSZeroRect];
    box.wantsLayer = YES;                      // no layer, no CAShapeLayer
    // A flipped view's layer needs telling too, or the CAShapeLayer path (which
    // is authored y-down, like the rest of the port) draws mirrored inside it.
    box.layer.geometryFlipped = YES;
    box.layer.backgroundColor = NSColor.clearColor.CGColor;

    if (btMacNotePill()) {
        // The collapsed marker is a plain pill — no tail, exactly as on iOS and
        // on the web. Since S9 it carries the pushed WHO composition
        // ("Notes · 3", or the unplaced-only sentence), so minimizing the open
        // note does not make the rest of the set invisible. The press is the
        // Restore verb; with no note text behind it (unplaced-only) the Go
        // side is a no-op, so the pill is inert exactly when there is nothing
        // to restore.
        box.layer.backgroundColor = btMacNoteColor(gMacNoteBg).CGColor;
        box.layer.borderColor = btMacNoteColor(gMacNoteBorder).CGColor;
        box.layer.borderWidth = 1;
        box.layer.cornerRadius = kMacNotePill / 2;

        NSButton *chip = [NSButton buttonWithTitle:(gMacNoteWho ?: @"Note")
                                            target:gTextView action:@selector(btNoteRestore:)];
        chip.bezelStyle = NSBezelStyleInline;
        chip.bordered = NO;
        chip.font = btMacNoteWhoFont();
        chip.contentTintColor = btMacNoteColor(gMacNoteMuted);
        chip.tag = 901;
        [box addSubview:chip];
    } else {
        gMacNoteCard = [CAShapeLayer layer];
        gMacNoteCard.fillColor = btMacNoteColor(gMacNoteBg).CGColor;
        gMacNoteCard.strokeColor = btMacNoteColor(gMacNoteBorder).CGColor;
        gMacNoteCard.lineWidth = 1;
        [box.layer addSublayer:gMacNoteCard];

        // The WHO line is the app's chrome — the byline and the counts,
        // pushed from Go (appleStickerPush) — never the sender's words. The
        // fallback keeps the frame honest if a push ever missed.
        NSTextField *who = [NSTextField labelWithString:(gMacNoteWho ?: @"Note from Friend")]; // a person, never the app
        who.font = btMacNoteWhoFont();
        who.textColor = btMacNoteColor(gMacNoteMuted);
        who.lineBreakMode = NSLineBreakByTruncatingTail;
        who.tag = 902;
        [box addSubview:who];

        // TEXT, never markup — the note is somebody else's words and nothing
        // here parses them.
        NSTextField *body = [NSTextField labelWithString:gMacNoteText];
        body.font = btMacNoteBodyFont();
        body.textColor = btMacNoteColor(gMacNoteFg);
        body.lineBreakMode = NSLineBreakByWordWrapping;
        body.maximumNumberOfLines = 0;
        body.tag = 903;
        [box addSubview:body];

        // Minimize first, delete second: the destructive one is never what the
        // pointer reaches by accident.
        //
        // NOT ON YOUR OWN NOTE — see the iOS twin for the whole reason: − and ✕
        // run the identical three lines there (hideCurrentNote /
        // dropCurrentNote), and − promises a pill an own note can never have.
        if (gMacNoteVerbs != kMacNoteVerbsOwn) {
            NSButton *hide = [NSButton buttonWithTitle:@"–" target:gTextView action:@selector(btNoteHide:)];
            hide.bordered = NO;
            hide.font = [NSFont systemFontOfSize:17 weight:NSFontWeightMedium];
            hide.contentTintColor = btMacNoteColor(gMacNoteMuted);
            hide.tag = 904;
            [box addSubview:hide];
        }

        // A bin where the press DELETES someone else's message; ✕ where it only
        // puts your own note away (see the iOS twin).
        //
        // The bin is DRAWN, not typed. It was the 🗑 emoji, which renders at the
        // button's font size in its own colours — a large loud mark on a card
        // whose other chrome is 10pt muted. SF Symbols' filled trash matches
        // the Material bin the Fyne surfaces use, and as a template image it
        // takes the muted tint like everything else here.
        NSButton *del;
        if (gMacNoteVerbs == kMacNoteVerbsOwn) {
            del = [NSButton buttonWithTitle:@"✕" target:gTextView action:@selector(btNoteDelete:)];
        } else {
            NSImage *bin = btMacTrashImage(kMacNoteTrashPt);
            bin.template = YES;
            if (bin != nil) {
                del = [NSButton buttonWithImage:bin target:gTextView action:@selector(btNoteDelete:)];
                del.contentTintColor = btMacNoteColor(gMacNoteMuted);
            } else {
                del = [NSButton buttonWithTitle:@"✕" target:gTextView action:@selector(btNoteDelete:)];
            }
        }
        del.bordered = NO;
        del.font = [NSFont systemFontOfSize:13 weight:NSFontWeightMedium];
        del.contentTintColor = btMacNoteColor(gMacNoteMuted);
        del.tag = 905;
        [box addSubview:del];

        if (gMacNoteNextable) {
            // The WHO line's count region is a CONTROL when the passage holds
            // more than one note (S10) — the iOS twin's arrangement: a
            // transparent button over the counts span, whose affordance is
            // the span itself drawn in the accent with a trailing chevron
            // (btMacLayoutNote).
            NSButton *nxt = [NSButton buttonWithTitle:@"" target:gTextView action:@selector(btNoteNext:)];
            nxt.bordered = NO;
            nxt.transparent = YES;
            nxt.accessibilityLabel = @"Next note";
            nxt.tag = 906;
            [box addSubview:nxt];
        }
    }

    // A subview of the TEXT VIEW — the scroll view's document view — so this
    // frame is in content coordinates and the sticker scrolls with the passage
    // for free. Layout is the only thing that has to move it.
    [gTextView addSubview:box];
    gMacNoteView = box;
}

// btMacNoteStickerY is where the sticker's top goes, in the text view's content
// coordinates. ONE function, used by both the layout and the scroll target, so
// the two cannot disagree about where the note is.
//
// It does not simply trust the anchor paragraph's line-fragment origin, which is
// what the iOS twin does and what the first cut here did. Before the import
// sweep pinned the line pitch, the reporter layout's line height was tighter
// than this serif face's box and the PRECEDING line's glyphs overflowed the
// bottom of their fragment — the card was placed correctly with respect to the
// fragments and still landed across the line above it. The pin has since put
// the descender ink back inside its box at every text size (btMacNoteTopGap
// says how that was measured), and this stays because asking the layout
// manager for the glyphs' actual bounding rect is the measurement that matches
// what a reader sees, whether or not the fragments happen to agree with it.
static CGFloat btMacNoteStickerY(NSLayoutManager *lm, NSTextContainer *tc,
                                 NSTextStorage *ts, NSRange para, NSRange g) {
    CGFloat inset = gTextView.textContainerInset.height;
    // The sticker's own recorded tenancy decides the inset case — never
    // "does any inset exist": a chapter-top pill's inset must not relocate a
    // mid-chapter card (the iOS twin's rule, btIOSStickerBandY). An inset
    // tenant sits below the pill shares stacked above it.
    for (int b = 0; b < gMacNoteBandCount; b++) {
        if (gMacNoteBands[b].key != kMacNoteStickerBandKey) continue;
        if (gMacNoteBands[b].para.location == NSNotFound) {
            return 14 + btMacBandStackAbove(b) + btMacNoteTopGap(ts, para);
        }
        break;   // a paragraph tenancy: the bottom-up arithmetic below
    }

    // HANG THE CARD OFF THE PASSAGE, not off the band's top edge.
    //
    // The obvious placement — the anchor paragraph's line-fragment origin plus a
    // gap, which is what the iOS twin uses — put the card across the bottom half
    // of the line ABOVE it here, twice, for two different reasons I chased in
    // turn (descender overflow, then the fragment origin itself). Both were
    // guesses about how TextKit distributes paragraphSpacingBefore inside the
    // fragment rect, and the fragment is simply not a reliable way to ask.
    //
    // The USED rect of the paragraph's first glyph is: it is where the reader
    // sees the passage start. Hanging the sticker a fixed gap above that puts
    // its tail a fixed distance from the words it points at — which is the thing
    // that should be constant — and lets the leftover band space fall above the
    // card, where the previous line already is.
    // The USED rect, not the fragment rect and not boundingRectForGlyphRange —
    // both of those report the FRAGMENT, which is precisely the box the reserved
    // spacing lives inside, so asking either where the text starts returns where
    // the BAND starts and the card lands a band's height too high. The used rect
    // is the sub-box the glyphs occupy.
    // The queries below are only as good as the layout behind them, and the
    // install (or its reconcile) has just EDITED this paragraph's style —
    // asked too soon, the used rect answers with pre-edit geometry, the card
    // sticks a band too high, and nothing after corrects it: the bubble covers
    // the previous paragraph's last line and leaves a dead gap under its tail.
    // Force the paragraph's layout current
    // before asking anything.
    [lm ensureLayoutForCharacterRange:para];
    NSRect used = [lm lineFragmentUsedRectForGlyphAtIndex:g.location effectiveRange:NULL];
    NSRect frag = [lm lineFragmentRectForGlyphAtIndex:g.location effectiveRange:NULL];
    NSParagraphStyle *eff = [ts attribute:NSParagraphStyleAttributeName atIndex:para.location
                           effectiveRange:NULL];
    // Cross-check the used rect against the band's own arithmetic: TextKit
    // lays paragraphSpacingBefore INSIDE the first line's fragment (measured:
    // used.y == frag.y + spacingBefore, exactly), so the passage can never
    // start above frag.y + spacingBefore. A used rect claiming otherwise is
    // the stale answer above — take the honest one.
    CGFloat textTopRaw = used.origin.y;
    if (eff != nil && eff.paragraphSpacingBefore > 0) {
        CGFloat floorY = frag.origin.y + eff.paragraphSpacingBefore;
        if (textTopRaw < floorY) textTopRaw = floorY;
    }
    CGFloat textTop = textTopRaw + inset;
    CGFloat stickerH = btMacNoteHeightForWidth(tc.size.width - 2 * tc.lineFragmentPadding)
                     + btMacNoteShapeExtra();
    if (getenv("BT_NOTE_GEOM")) {
        fprintf(stderr, "[geom] layout: used.y=%.1f frag.y=%.1f frag.h=%.1f inset=%.1f stickerH=%.1f "
                        "bandH=%.1f spacingBefore=%.1f y=%.1f\n",
            used.origin.y, frag.origin.y, frag.size.height, inset, stickerH,
            gMacNoteBandH, eff ? eff.paragraphSpacingBefore : -1,
            textTop - kMacNoteGapBelow - stickerH);
        // GROUND TRUTH, a second later: where the passage's first glyph and the
        // card actually are in the window, and what the layout says of the
        // paragraph once it has settled. A disagreement with the arithmetic
        // above is drift AFTER layout, which is what HBLayoutWatcher exists
        // to catch — this is how it was found.
        NSUInteger paraLoc = para.location;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.0 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
            if (gTextView == nil || gMacNoteView == nil) return;
            if (paraLoc + 1 > gTextView.textStorage.length) return; // the storage moved on
            NSRect glyphWin = [gTextView firstRectForCharacterRange:NSMakeRange(paraLoc, 1) actualRange:NULL];
            NSRect glyphInWin = [gTextView.window convertRectFromScreen:glyphWin];
            NSRect cardInWin = [gMacNoteView convertRect:gMacNoteView.bounds toView:nil];
            NSLayoutManager *lm2 = gTextView.layoutManager;
            NSRange g2 = [lm2 glyphRangeForCharacterRange:NSMakeRange(paraLoc, 1) actualCharacterRange:NULL];
            NSRect fragNow = [lm2 lineFragmentRectForGlyphAtIndex:g2.location effectiveRange:NULL];
            fprintf(stderr, "[geom] settled: frag.y=%.1f | glyph(win) y=%.1f h=%.1f | card(win) y=%.1f h=%.1f\n",
                fragNow.origin.y, glyphInWin.origin.y, glyphInWin.size.height, cardInWin.origin.y, cardInWin.size.height);
        });
    }
    // The single collapsed pill centres in the air above like any stack (its
    // stack is itself alone), in the visible ink where it can be measured
    // and by the box lift otherwise; the open card never does — the pinned
    // tail.
    CGFloat lift = btMacNotePill() ? btMacPillSeparatorLift(ts, para) : 0;
    if (btMacNotePill() && g.length > 0) {
        CGFloat inkY = btMacPillStackInkTop(lm, ts, para, g.location, kMacNotePill);
        if (inkY >= 0) return inkY;
    }
    return textTop - kMacNoteGapBelow - stickerH - lift;
}

// Put the sticker in the band the text reserved. Runs after every layout.
static void btMacLayoutNote(void) {
    if (gMacNoteView == nil || gTextView == nil || !btMacNotePresent()) return;
    NSLayoutManager *lm = gTextView.layoutManager;
    NSTextContainer *tc = gTextView.textContainer;
    NSTextStorage *ts = gTextView.textStorage;
    if (lm == nil || tc == nil || ts == nil) return;

    NSRange anchor = btMacNoteAnchorRange(ts, ts.length);
    NSRange para = [ts.string paragraphRangeForRange:anchor];
    if (para.location == NSNotFound || NSMaxRange(para) > ts.length) return;
    NSRange g = [lm glyphRangeForCharacterRange:para actualCharacterRange:NULL];
    if (g.length == 0) return;

    CGFloat pad = tc.lineFragmentPadding;
    CGFloat w = tc.size.width - 2 * pad;
    CGFloat h = btMacNoteHeightForWidth(w);
    CGFloat x = gTextView.textContainerInset.width + pad;

    // RECONCILE THE BAND. The height is measured from the container width, and
    // on the first render after a link opens that width is not yet final — the
    // band comes out taller than the bubble and leaves a gap. If what we
    // reserved no longer matches what we need, reserve again and let the layout
    // settle; the flag stops that becoming a loop.
    static BOOL reconciling = NO;
    CGFloat want = btMacNoteTopGap(ts, para) + h + btMacNoteShapeExtra() + kMacNoteGapBelow;
    if (!reconciling && fabs(want - gMacNoteBandH) > 1.0) {
        reconciling = YES;
        btMacInstallNote();
        reconciling = NO;
    }

    CGFloat y = btMacNoteStickerY(lm, tc, ts, para, g);

    if (btMacNotePill()) {
        // The pill sizes to its label (it carries the count now), never
        // narrower than the old fixed chip and never wider than the column.
        NSString *title = gMacNoteWho ?: @"Note";
        CGFloat tw = ceil([title sizeWithAttributes:@{NSFontAttributeName: btMacNoteWhoFont()}].width);
        CGFloat cw = tw + 2 * kMacNotePillPadX;
        if (cw < kMacNotePillMinW) cw = kMacNotePillMinW;
        if (cw > w) cw = w;
        gMacNoteView.frame = NSMakeRect(x, y, cw, kMacNotePill);
        NSView *chip = [gMacNoteView viewWithTag:901];
        chip.frame = gMacNoteView.bounds;
        // Cursor rects are cached against the frames they were built from, so a
        // moved sticker keeps pointing-hand areas where it USED to be until this
        // is called. Every layout ends here.
        [gMacNoteView.window invalidateCursorRectsForView:gMacNoteView];
        return;
    }

    gMacNoteView.frame = NSMakeRect(x, y, w, h + btMacNoteShapeExtra());
    gMacNoteCard.frame = gMacNoteView.bounds;
    CGPathRef outline = btMacCGPathCreate(btMacNoteBubblePath(w, h));
    gMacNoteCard.path = outline;   // the layer keeps its own reference
    CGPathRelease(outline);

    NSView *who  = [gMacNoteView viewWithTag:902];
    NSView *body = [gMacNoteView viewWithTag:903];
    NSView *hide = [gMacNoteView viewWithTag:904];
    NSView *del  = [gMacNoteView viewWithTag:905];
    NSButton *nxt = (NSButton *)[gMacNoteView viewWithTag:906];
    CGFloat whoW = w - 2 * kMacNotePad - (gMacNoteVerbs == kMacNoteVerbsOwn ? 1 : 2) * kMacNoteBtn;
    // The who row's box starts at the card's own padding — no "- 2" shim, which is
    // what used to make the stated 12 + 13 + 4 rhythm describe a card whose real top
    // padding was 10 and whose real who→body gap was 6.
    who.frame  = NSMakeRect(kMacNotePad, kMacNotePad, whoW, kMacNoteWho);
    // The fit runs HERE, where the label's real width is known: if the who
    // line cannot fit, the sender half is tail-truncated and the counts
    // survive whole (btMacFitWho).
    NSString *fitted = btMacFitWho(gMacNoteWho ?: @"Note from Friend", whoW, btMacNoteWhoFont());
    // FOUND, not cut — the iOS twin's reason, and its exact shape.
    NSRange counts = (gMacNoteNextable && nxt != nil && gMacNoteCounts != nil)
        ? [fitted rangeOfString:gMacNoteCounts options:NSBackwardsSearch]
        : NSMakeRange(NSNotFound, 0);
    if (counts.location == NSNotFound) {
        ((NSTextField *)who).stringValue = fitted;
        nxt.hidden = YES;
    } else {
        // The counts span is the next-tap's control, so it must LOOK
        // pressable: the accent colour over the app's own chrome, no new
        // words (the iOS twin paints identically).
        NSString *shown = fitted;
        NSRange lit = counts;
        NSDictionary *attrs = @{NSFontAttributeName: btMacNoteWhoFont()};
        NSMutableAttributedString *a = [[NSMutableAttributedString alloc]
            initWithString:shown
                attributes:@{NSFontAttributeName: btMacNoteWhoFont(),
                             NSForegroundColorAttributeName: btMacNoteColor(gMacNoteMuted)}];
        [a addAttribute:NSForegroundColorAttributeName value:btMacNoteColor(gMacNoteAccent) range:lit];
        ((NSTextField *)who).attributedStringValue = a;
        CGFloat pre = ceil([[shown substringToIndex:lit.location] sizeWithAttributes:attrs].width);
        CGFloat lw  = ceil([[shown substringWithRange:lit] sizeWithAttributes:attrs].width);
        CGFloat bx = kMacNotePad + pre - 6;
        if (bx < kMacNotePad - 6) bx = kMacNotePad - 6;
        CGFloat bw = lw + 16;
        if (bx + bw > kMacNotePad + whoW + 6) bw = kMacNotePad + whoW + 6 - bx;
        nxt.hidden = NO;
        nxt.frame = NSMakeRect(bx, 0, bw, kMacNotePad + kMacNoteWho + 2);
    }
    body.frame = NSMakeRect(kMacNotePad, kMacNotePad + kMacNoteWho + kMacNoteWhoGap,
                            w - 2 * kMacNotePad,
                            h - kMacNotePad - kMacNoteWho - kMacNoteWhoGap - kMacNotePad);
    hide.frame = NSMakeRect(w - 2 * kMacNoteBtn - 4, 3, kMacNoteBtn, kMacNoteBtn);
    del.frame  = NSMakeRect(w - kMacNoteBtn - 4, 3, kMacNoteBtn, kMacNoteBtn);
    [gMacNoteView.window invalidateCursorRectsForView:gMacNoteView];
}

// btMacNoteTopY is where the TOP of the sticker sits in the text view's content
// coordinates, or -1 when there is no note to worry about.
//
// Deliberately the same arithmetic btMacLayoutNote uses to place it: the scroll
// target and the sticker must not be able to disagree about where the note is.
static CGFloat btMacNoteTopY(void) {
    if (!btMacNotePresent() || gTextView == nil) return -1;
    NSLayoutManager *lm = gTextView.layoutManager;
    NSTextContainer *tc = gTextView.textContainer;
    NSTextStorage *ts = gTextView.textStorage;
    if (lm == nil || tc == nil || ts == nil || ts.length == 0) return -1;
    NSRange anchor = btMacNoteAnchorRange(ts, ts.length);
    NSRange para = [ts.string paragraphRangeForRange:anchor];
    if (para.location == NSNotFound || NSMaxRange(para) > ts.length) return -1;
    NSRange g = [lm glyphRangeForCharacterRange:para actualCharacterRange:NULL];
    if (g.length == 0) return -1;
    return btMacNoteStickerY(lm, tc, ts, para, g);
}

// btMacPlaceNoteAfterLayout re-places the sticker and the pills against a
// layout that has just completed (HBLayoutWatcher). Both, every time: the
// pills exist without a card (a minimized note drawn as its paragraph's pill),
// and a pill's paragraph can move while the card's does not, so no single
// view's frame can stand for the whole. Placing is cheap — frames on a
// handful of views — and re-entrancy is refused rather than reasoned about.
static void btMacPlaceNoteAfterLayout(void) {
    static BOOL placing = NO;
    if (placing || gTextView == nil || !btMacNotePresent()) return;
    placing = YES;
    if (gMacNoteView != nil) {
        if (getenv("BT_NOTE_GEOM")) {
            CGFloat want = btMacNoteTopY();
            if (want >= 0 && fabs(gMacNoteView.frame.origin.y - want) >= 0.5)
                fprintf(stderr, "[geom] after-layout: card y %.1f -> %.1f\n", gMacNoteView.frame.origin.y, want);
        }
        btMacLayoutNote();
    }
    btMacLayoutPillViews();
    placing = NO;
}

// btMacRefreshNote is the one entry point: reserve the band, build the sticker,
// place it. Every caller that changes the text, the note or the geometry ends
// here, so the three can never disagree about where the note is.
static void btMacRefreshNote(void) {
    if (gTextView == nil) return;
    btMacInstallNote();
    btMacEnsureNoteView();
    btMacEnsurePillViews();
    [gTextView.layoutManager ensureLayoutForTextContainer:gTextView.textContainer];
    btMacLayoutNote();
    btMacLayoutPillViews();
}

// The note the pane should draw, pushed from Go on every chapter render — so a
// light/dark flip restyles it and a navigation replaces it. Since S9 the push
// carries WHO beside the text (the app's chrome, composed in Go by
// appleStickerPush), and the refresh runs only when the pushed tuple changed
// — the iOS twin's compare, mirrored — so a presentation flip (suppression,
// minimize, a count moving) repaints the sticker alone while an unchanged
// push costs nothing. Colours alone never change without a body change (the
// theme variant is folded there), so they do not join the compare; the
// install's own btMacRefreshNote (btMacInstallPageLatched) restyles after
// every install exactly as before.
// The band-spec push — the iOS twin (bibleTextSetNoteBands) with Mac names.
typedef struct { int key; int verse; const char *label; } BTMacNoteBandSpecC;

void bibleTextMacSetNoteBands(const BTMacNoteBandSpecC *specs, int n) {
    if (n > kMacNoteMaxBands) n = kMacNoteMaxBands;
    NSMutableArray<NSDictionary *> *pack = [NSMutableArray arrayWithCapacity:(n > 0 ? n : 0)];
    for (int i = 0; i < n && specs != NULL; i++) {
        NSString *l = specs[i].label != NULL
            ? [NSString stringWithUTF8String:specs[i].label] : @"Note";
        [pack addObject:@{@"k": @(specs[i].key), @"v": @(specs[i].verse), @"l": l}];
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        BOOL changed = (int)pack.count != gMacNoteBandSpecCount;
        for (int i = 0; !changed && i < gMacNoteBandSpecCount; i++) {
            NSDictionary *d = pack[i];
            changed = [d[@"k"] intValue] != gMacNoteBandSpecs[i].key ||
                      [d[@"v"] intValue] != gMacNoteBandSpecs[i].verse ||
                      ![d[@"l"] isEqualToString:gMacNoteBandSpecs[i].label];
        }
        gMacNoteBandSpecCount = (int)pack.count;
        for (int i = 0; i < gMacNoteBandSpecCount; i++) {
            gMacNoteBandSpecs[i].key = [pack[i][@"k"] intValue];
            gMacNoteBandSpecs[i].verse = [pack[i][@"v"] intValue];
            gMacNoteBandSpecs[i].label = pack[i][@"l"];
        }
        if (changed) btMacRefreshNote();
    });
}

void bibleTextMacSetNote(const char *text, const char *who, int minimized, int nextable, int own, int anchorVerse,
                         double bgR, double bgG, double bgB,
                         double fgR, double fgG, double fgB,
                         double muR, double muG, double muB,
                         double acR, double acG, double acB,
                         double boR, double boG, double boB, int tail, int verbs,
                         const char *counts, int arrival, int arrivalVerse) {
    NSString *t = (text == NULL || *text == 0) ? nil : [NSString stringWithUTF8String:text];
    NSString *w = (who == NULL || *who == 0) ? nil : [NSString stringWithUTF8String:who];
    NSString *ct = (counts == NULL || *counts == 0) ? nil : [NSString stringWithUTF8String:counts];
    dispatch_async(dispatch_get_main_queue(), ^{
        BOOL changed = !btMacSameStr(t, gMacNoteText) || !btMacSameStr(w, gMacNoteWho) ||
                       gMacNoteMinimized != (minimized ? YES : NO) ||
                       gMacNoteNextable != (nextable ? YES : NO) ||
                       gMacNoteOwn != (own ? YES : NO) ||
                       gMacNoteAnchorVerse != anchorVerse ||
                       gMacNoteTail != (tail ? YES : NO) ||
                       gMacNoteVerbs != verbs ||
                       !btMacSameStr(ct, gMacNoteCounts) ||
                       gMacNoteArrival != arrival ||
                       gMacNoteArrivalVerse != arrivalVerse;
        gMacNoteText = t;
        gMacNoteWho = w;
        gMacNoteMinimized = minimized ? YES : NO;
        gMacNoteNextable = nextable ? YES : NO;
        gMacNoteOwn = own ? YES : NO;
        gMacNoteAnchorVerse = anchorVerse;

        gMacNoteTail = tail ? YES : NO;
        gMacNoteVerbs = verbs;
        gMacNoteCounts = ct;
        gMacNoteArrival = arrival;
        gMacNoteArrivalVerse = arrivalVerse;
        if (arrival != kMacArriveNothing) btMacClearTextReflow();

        gMacNoteShapeExtra = gMacNoteTail ? kMacNoteTail : 0;
        gMacNoteBg[0]=bgR; gMacNoteBg[1]=bgG; gMacNoteBg[2]=bgB;
        gMacNoteFg[0]=fgR; gMacNoteFg[1]=fgG; gMacNoteFg[2]=fgB;
        gMacNoteMuted[0]=muR; gMacNoteMuted[1]=muG; gMacNoteMuted[2]=muB;
        gMacNoteAccent[0]=acR; gMacNoteAccent[1]=acG; gMacNoteAccent[2]=acB;
        gMacNoteBorder[0]=boR; gMacNoteBorder[1]=boG; gMacNoteBorder[2]=boB;
        if (changed) btMacRefreshNote();
    });
}

// btMacTopOfView reads the verse at the top of the view and how far into it,
// in points, the top stands, FROM THE CLIP VIEW (bibleTextMacCaptureAnchor's
// reason: a hidden pane keeps it). *verse is 0 at the top of the text, with
// no text, or with no verse at the top.
static void btMacTopOfView(NSInteger *verse, CGFloat *delta) {
    *verse = 0;
    *delta = 0;
    if (gTextView == nil || gScroll == nil) return;
    NSTextView *tv = gTextView;
    NSTextStorage *ts = tv.textStorage;
    if (ts.length == 0) return;
    NSLayoutManager *lm = tv.layoutManager;
    CGFloat offY = gScroll.contentView.bounds.origin.y - tv.frame.origin.y;
    if (offY <= 0.5) return;
    CGFloat insetH = tv.textContainerInset.height;
    CGFloat tcY = offY - insetH + 2;
    if (tcY < 0) tcY = 0;
    NSUInteger gi = [lm glyphIndexForPoint:NSMakePoint(4, tcY) inTextContainer:tv.textContainer];
    NSUInteger ci = [lm characterIndexForGlyphAtIndex:gi];
    NSUInteger loc = 0;
    NSInteger v = btMacVerseAtIndex(ts, ci, &loc);
    if (v <= 0) return;
    NSRange g = [lm glyphRangeForCharacterRange:NSMakeRange(loc, 1) actualCharacterRange:NULL];
    NSRect rr = [lm boundingRectForGlyphRange:g inTextContainer:tv.textContainer];
    *verse = v;
    *delta = offY - (rr.origin.y + insetH);
}

// btMacPutTopOfView scrolls verse back to the top of the view, delta points
// into it, the inverse of btMacTopOfView. The caller holds the own-scroll
// latch.
static void btMacPutTopOfView(NSInteger verse, CGFloat delta) {
    if (gTextView == nil || gScroll == nil || verse <= 0) return;
    NSUInteger loc = btMacLocForVerse(gTextView.textStorage, verse);
    if (loc == NSNotFound) return;
    NSLayoutManager *lm = gTextView.layoutManager;
    NSRange g = [lm glyphRangeForCharacterRange:NSMakeRange(loc, 1) actualCharacterRange:NULL];
    NSRect rr = [lm boundingRectForGlyphRange:g inTextContainer:gTextView.textContainer];
    CGFloat y = rr.origin.y + gTextView.textContainerInset.height + delta + gTextView.frame.origin.y;
    CGFloat maxY = gTextView.frame.size.height - gScroll.contentView.bounds.size.height;
    if (maxY < 0) maxY = 0;
    if (y > maxY) y = maxY;
    if (y < 0) y = 0;
    [[gScroll contentView] scrollToPoint:NSMakePoint(btMacClipScrollX(), y)];
    [gScroll reflectScrolledClipView:gScroll.contentView];
}

static void btMacApplyFrame(double x, double y, double w, double h) {
    bibleTextMacEnsureTV();
    if (gScroll == nil) return;
    NSView *parent = gScroll.superview;
    if (parent == nil) return;
    CGFloat ph = parent.bounds.size.height;
    NSRect r = NSMakeRect(x, ph - y - h, w, h);
    BOOL changed = !NSEqualRects(r, gScroll.frame);
    if (getenv("BT_SCROLL_DEBUG"))
        fprintf(stderr, "[scroll] mac frame: %s (%.0f,%.0f %.0fx%.0f) armed=%d\n",
            changed ? "CHANGED" : "same", r.origin.x, r.origin.y, r.size.width, r.size.height, (int)gMacHasRestore);
    // KEEP THE READER'S PLACE THROUGH A CHANGE OF WIDTH. Setting the frame
    // wraps the text at the old insets first, AppKit moves the clip with that
    // wrap, and the insets put right below wrap it at the column again, with
    // the clip left where the passing wrap put it: a reader at Psalm 119:73,
    // 5,000 points down, was at verse 112 after a window narrowed from 1280
    // to 1000 points, and one at verse 121 at the end of the psalm. The verse
    // at the top and how far into it the top stands are read before and put
    // back after; a restore or an arrival re-asserted below still places
    // over them.
    CGFloat keepX = btMacClipScrollX();
    NSInteger keepVerse = 0;
    CGFloat keepDelta = 0;
    if (changed && fabs(r.size.width - gScroll.frame.size.width) >= 0.5) {
        btMacTopOfView(&keepVerse, &keepDelta);
        if (gMacNoteArrival == kMacArriveNothing && (!gMacHasRestore || gMacTextReflowAnchor.valid)) btMacKeepTextReflow();
    }
    gScroll.frame = r;
    btMacSyncDocumentSize(gScroll, gTextView);
    CGFloat unmagnifiedW = btMacUnmagnifiedContentSize(gScroll).width;
    BOOL insetChanged = btMacApplyInsets(unmagnifiedW); // recentre the reporter column at the new unmagnified width
    // The width the text has — the scroll view's unmagnified content, a legacy
    // scroller already taken off — chooses the page (reading_page_width.go).
    static CGFloat gMacReportedWidth = 0;
    if (fabs(unmagnifiedW - gMacReportedWidth) >= 0.5) {
        gMacReportedWidth = unmagnifiedW;
        btMacReadingWidthChanged((double)gMacReportedWidth);
    }
    btMacLayoutFollowBtn(); // the pill floats relative to the pane's bottom edge
    // The sticker's width and its reserved band both come from the container
    // width, so a resize has to redo both — not just move the view. Without
    // this a window drag left the bubble at its old width with the band still
    // sized for it, which is the gap the reconcile in btMacLayoutNote exists
    // to close.
    if (changed || insetChanged) btMacRefreshNote();
    if (gScroll.magnification > 1.001 && gTextView != nil) {
        CGFloat maxX = MAX(0, gTextView.frame.size.width - gScroll.contentView.bounds.size.width);
        CGFloat wantX = MIN(MAX(0, keepX), maxX);
        if (fabs(gScroll.contentView.bounds.origin.x - wantX) >= 0.5) {
            [gScroll.contentView scrollToPoint:NSMakePoint(wantX, gScroll.contentView.bounds.origin.y)];
            [gScroll reflectScrolledClipView:gScroll.contentView];
        }
    }
    if (!btMacPutTextReflow() && keepVerse > 0) btMacPutTopOfView(keepVerse, keepDelta);
    // SetHTML may have scrolled to the highlighted verse / restore target
    // while the overlay was still at its initial width; once the real frame
    // lands the text rewraps, so re-assert that position. Only when a
    // highlight or a pending restore is active — otherwise leave the reader's
    // scroll position untouched.
    if (changed && (gMacHighlightRange.location != NSNotFound || gMacHasRestore)) {
        // The restore stays armed across frame changes, as it does on iOS
        // and the Fyne pane: a resize burst can carry a superseded width,
        // and a restore disarmed on the first changed frame was re-applied
        // against a wrap the next frame then undid. What ends a restore is
        // the reader scrolling (btMacUserScrolled), which is also the only
        // event after which a resize should NOT return to the saved place.
        btMacReassertPlacement();
    }
}

void bibleTextMacTVSetFrame(double x, double y, double w, double h) {
    dispatch_async(dispatch_get_main_queue(), ^{
        // A frame change moves the clip (a clamp, a re-wrap, the restore
        // re-applied) — our scroll, not the reader's.
        gMacOwnScroll++;
        btMacApplyFrame(x, y, w, h);
        gMacOwnScroll--;
    });
}

void bibleTextMacTVShow(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gReadingSuppressed) return; // a modal is up; stay down until released
        bibleTextMacEnsureTV();
        if (gScroll == nil) return;
        gScroll.hidden = NO;
        [gScroll.superview addSubview:gScroll positioned:NSWindowAbove relativeTo:nil];
        btMacApplyFollowVisibility(); // pill returns with the verses (if still wanted)
    });
}

void bibleTextMacTVHide(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gScroll == nil) return;
        gScroll.hidden = YES;
        btMacApplyFollowVisibility(); // pill never floats over search results / other views
    });
}

// bibleTextMacTVSuppress hides the overlay and latches it down so that any
// stray bibleTextMacTVShow from a layout pass behind a modal is ignored.
void bibleTextMacTVSuppress(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gReadingSuppressed = YES;
        if (gScroll == nil) return;
        gScroll.hidden = YES;
        btMacApplyFollowVisibility(); // pill goes down with the overlay behind modals
    });
}

// bibleTextMacTVUnsuppress clears the latch. It does not show the overlay on its
// own — the caller decides whether to show (reading) or keep hidden (search).
void bibleTextMacTVUnsuppress(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gReadingSuppressed = NO;
    });
}

// --- Share -----------------------------------------------------------------
// Present the macOS share sheet (NSSharingServicePicker) anchored at the current
// selection, so "Share with citation" / "Share as image" reach Messages, Mail,
// Notes, AirDrop, etc. — the same destinations Copy/Share would.
static NSRect bibleTextMacSelectionRect(void) {
    if (gTextView == nil) return NSZeroRect;
    NSRange sel = gTextView.selectedRange;
    if (sel.length == 0) {
        NSRect b = gTextView.visibleRect;
        return NSMakeRect(NSMidX(b), NSMidY(b), 1, 1);
    }
    NSLayoutManager *lm = gTextView.layoutManager;
    NSRange g = [lm glyphRangeForCharacterRange:sel actualCharacterRange:NULL];
    NSRect r = [lm boundingRectForGlyphRange:g inTextContainer:gTextView.textContainer];
    r.origin.x += gTextView.textContainerInset.width;
    r.origin.y += gTextView.textContainerInset.height;
    return r;
}

void bibleTextShareText(const char *text) {
    if (text == NULL) return;
    NSString *s = [NSString stringWithUTF8String:text];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gTextView == nil || s.length == 0) return;
        NSSharingServicePicker *p = [[NSSharingServicePicker alloc] initWithItems:@[s]];
        [p showRelativeToRect:bibleTextMacSelectionRect() ofView:gTextView preferredEdge:NSMaxYEdge];
    });
}

// btMacCanvasView is the view the Fyne canvas fills: the content view of the
// reading view's window, or of the first visible window before the reading
// view exists.
static NSView *btMacCanvasView(void) {
    NSWindow *win = gTextView.window;
    if (win == nil) {
        for (NSWindow *w in NSApp.windows) {
            if (w.isVisible && w.contentView != nil) { win = w; break; }
        }
    }
    return win.contentView;
}

// bibleTextShareTextAt presents the picker beside a rectangle of the canvas,
// the verse-of-the-day card's Share icon, given in Fyne's coordinates
// (top-left origin, points), from the content view the canvas fills, which
// is on screen while the reading view is hidden under the card. Anchored to
// the hidden reading view (bibleTextShareText), AppKit showed no picker at
// all and the share was lost without a word. The content view is not
// flipped, so y is measured from its bottom; the picker hangs below the
// icon, as it hangs below a selection.
void bibleTextShareTextAt(const char *text, double x, double y, double w, double h) {
    if (text == NULL) return;
    NSString *s = [NSString stringWithUTF8String:text];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSView *cv = btMacCanvasView();
        if (cv == nil || s.length == 0) return;
        NSRect r = NSMakeRect(x, cv.isFlipped ? y : cv.bounds.size.height - y - h, w, h);
        NSSharingServicePicker *p = [[NSSharingServicePicker alloc] initWithItems:@[s]];
        [p showRelativeToRect:r ofView:cv preferredEdge:NSMinYEdge];
    });
}

// bibleTextShareTextAtWords is Share with note's share, the iOS twin's
// reasoning: its message is handed over before the note it kept is put on
// the page, and the re-import that puts it there sets the note's card above
// the passage. Presented at once beside the selection, the picker's arrow
// pointed into the new card, the card's height above the words, with its
// body over the verse. So the picker waits for the re-import and is shown
// beside the selected words as the re-imported text holds them: at UTF-16
// units after the start of verse's number, len long, the place the pane's
// lead measured (the card's band is paragraph spacing and moves no
// character), 0.35 s after the import. Should no import come, it is shown a
// second after the share, beside the selection, which then still stands.
static void btMacPresentWordsShare(NSUInteger token) {
    if (token != gMacWordsShareToken || gMacWordsShareText == nil) return;
    NSString *s = gMacWordsShareText;
    gMacWordsShareText = nil;
    if (gTextView == nil) return;
    NSRect r = bibleTextMacSelectionRect();
    NSTextStorage *ts = gTextView.textStorage;
    NSUInteger loc = gMacWordsShareVerse > 0 ? btMacLocForVerse(ts, gMacWordsShareVerse) : NSNotFound;
    NSUInteger start = loc == NSNotFound ? NSNotFound : loc + (NSUInteger)MAX(gMacWordsShareAt, 0);
    if (start != NSNotFound && start < ts.length) {
        NSUInteger n = MIN((NSUInteger)MAX(gMacWordsShareLen, 1), ts.length - start);
        NSLayoutManager *lm = gTextView.layoutManager;
        NSRange g = [lm glyphRangeForCharacterRange:NSMakeRange(start, n) actualCharacterRange:NULL];
        NSRect w = [lm boundingRectForGlyphRange:g inTextContainer:gTextView.textContainer];
        if (!NSIsEmptyRect(w)) {
            w.origin.x += gTextView.textContainerInset.width;
            w.origin.y += gTextView.textContainerInset.height;
            r = w;
        }
    }
    NSSharingServicePicker *p = [[NSSharingServicePicker alloc] initWithItems:@[s]];
    [p showRelativeToRect:r ofView:gTextView preferredEdge:NSMaxYEdge];
}

void bibleTextShareTextAtWords(const char *text, int verse, int at, int len) {
    if (text == NULL) return;
    NSString *s = [NSString stringWithUTF8String:text];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gTextView == nil || s.length == 0) return;
        gMacWordsShareText = s;
        gMacWordsShareVerse = verse;
        gMacWordsShareAt = at;
        gMacWordsShareLen = len;
        NSUInteger token = ++gMacWordsShareToken;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.0 * NSEC_PER_SEC)),
                       dispatch_get_main_queue(), ^{ btMacPresentWordsShare(token); });
    });
}

void bibleTextShareImageFile(const char *path) {
    if (path == NULL) return;
    NSString *p = [NSString stringWithUTF8String:path];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gTextView == nil) return;
        NSImage *img = [[NSImage alloc] initWithContentsOfFile:p];
        NSArray *items = img ? @[img] : @[[NSURL fileURLWithPath:p]];
        NSSharingServicePicker *sp = [[NSSharingServicePicker alloc] initWithItems:items];
        [sp showRelativeToRect:bibleTextMacSelectionRect() ofView:gTextView preferredEdge:NSMaxYEdge];
    });
}

// --- Reading-position capture / restore (Go bridge) -------------------------

// bibleTextMacCaptureAnchor reads the current scroll position as a verse anchor
// (top-visible verse + within-verse delta) plus a whole-chapter fraction
// fallback. Synchronous on the main thread; safe to call during shutdown (it
// null-checks the view and returns a zero anchor when the view is gone).
BTAnchor bibleTextMacCaptureAnchor(void) {
    __block BTAnchor out = {0, 0, 0, 0};
    dispatch_block_t block = ^{
        if (gTextView == nil || gScroll == nil) return;
        NSTextView *tv = gTextView;
        NSLayoutManager *lm = tv.layoutManager;
        NSTextStorage *ts = tv.textStorage;
        if (ts.length == 0) return;
        out.ok = 1; // the live scroll was readable (even if it's at the top)
        // FROM THE CLIP VIEW, NOT visibleRect. AppKit answers NSZeroRect for
        // the visibleRect of a view that is effectively hidden, and this pane
        // is hidden whenever a sheet is up (bibleTextMacTVSuppress) and on the
        // Books and Search tabs. A same-chapter re-render captured there read
        // "the top", armed nothing, and the import pinned the reader to verse
        // 1 — a light/dark switch made with Settings open, or made on Books
        // before going back to Read — and the reading-state flush, which asks
        // the same question, would save the top for a window closed from
        // there. The clip view's bounds are the scroll itself, and a hidden
        // scroll view keeps them; less the text view's frame origin they are
        // the number visibleRect gives a shown pane, and the clip's height is
        // the viewport the restore measures against (btMacScrollTVLatched).
        // The iOS twin reads contentOffset, which a hidden view keeps too.
        NSClipView *clip = gScroll.contentView;
        CGFloat offY = clip.bounds.origin.y - tv.frame.origin.y;
        if (offY <= 0.5) return; // at the top → zero anchor
        CGFloat insetH = tv.textContainerInset.height;
        CGFloat docH = [lm usedRectForTextContainer:tv.textContainer].size.height + insetH * 2;
        CGFloat viewH = clip.bounds.size.height;
        CGFloat scrollable = docH - viewH;
        if (scrollable > 1) {
            CGFloat f = offY / scrollable;
            if (f < 0) f = 0;
            if (f > 1) f = 1;
            out.frac = f;
        }
        NSInteger verse = 0;
        CGFloat delta = 0;
        btMacTopOfView(&verse, &delta);
        if (verse <= 0) return;
        out.verse = (int)verse;
        out.delta = delta;
    };
    // AppKit is main-thread-only, so this read must run on main. We deliberately do NOT
    // dispatch_sync to the main queue when off-main: Fyne runs the OnStopped reading-state
    // flush off the main thread during shutdown (runOnMainWithWait executes the callback
    // inline once the main func-queue is drained), and by then the main run loop is gone —
    // a dispatch_sync(main) would block forever and hang the process on quit. So read only
    // when already on main; otherwise return a zero anchor (ok=0) and let captureSnapshot
    // keep the previously-saved one. The normal window-close flush (SetCloseIntercept) runs
    // on the main thread, so it still records the exact scroll position.
    if ([NSThread isMainThread]) block();
    return out;
}

// bibleTextMacArmRestore stashes a one-shot scroll target consumed by
// bibleTextMacScrollTV on the next layout. verse<=0 && frac<=0 disarms.
void bibleTextMacArmRestore(int verse, double delta, double frac) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (verse <= 0 && frac <= 0) {
            gMacHasRestore = NO;
            gMacRestoreVerse = 0; gMacRestoreDelta = 0; gMacRestoreFrac = 0;
            return;
        }
        gMacRestoreVerse = verse;
        gMacRestoreDelta = delta;
        gMacRestoreFrac = frac;
        gMacHasRestore = YES;
    });
}
*/
import "C"

import (
	"fmt"
	"image/color"
	"sync"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// readingScrollArea (macOS) returns a transparent host that reserves the
// reading rectangle; the native NSTextView paints the verses on top. A
// parchment rectangle sits behind it (the text view's background is clear).
func readingScrollArea(state *AppState, verses []Verse, pal palette) fyne.CanvasObject {
	// The Windows/Linux surface, when something asks for it. Default is the
	// build-tag constant — FALSE here — so the shipping macOS path below is
	// byte-identical and no release build can reach this branch.
	//
	// It exists because the two reading surfaces are mutually exclusive per
	// platform, so a single platform build exposes only one of them. The
	// verses on macOS are drawn by a native NSTextView above the canvas: there
	// is no Fyne text in the tree, so "can the reader SEE the verses" cannot be
	// asked here at all, and a host-side view test can check only the alternate
	// surface. This is also the seam behind a separate
	// dev mode: macOS following the Windows/Linux paths.
	if useStyledPane() {
		return styledReadingScrollArea(state, verses, pal)
	}

	// The NSTextView floats above the Fyne canvas, so any Fyne popup (the
	// chapter picker) would render behind it. Let shared code hide/show the
	// overlay around such popups — showChapterPicker calls these.
	state.hideReadingOverlay = func() { C.bibleTextMacTVSuppress() }
	// Restore only the overlay that belongs to the view on screen — the reading
	// text on Read, nothing over search results or the Books and Search tabs —
	// by the rule the iOS and Android panes use (restoreNativeReadingOverlay).
	state.showReadingOverlay = func() {
		restoreNativeReadingOverlay(state, func() { C.bibleTextMacTVUnsuppress() }, notifyReadingOverlay)
	}

	if len(verses) == 0 {
		msg := widget.NewLabel("No verses are available for this chapter yet.")
		msg.Wrapping = fyne.TextWrapWord
		hideNativeReadingOverlayMac()
		return surface(container.NewPadded(msg), pal.Surface, pal.Border, fyne.Size{})
	}

	host := newMacReadingHost(state, verses)

	// Flat parchment reading surface (matches iOS): the NSTextView floats over this
	// pal.Background rectangle (it has drawsBackground=NO) with no bordered card.
	paper := canvas.NewRectangle(pal.Background)
	return container.NewStack(paper, host)
}

// setReadingOverlayVisible shows/hides the NSTextView (called from
// buildReadingPane when switching between reading and search results).
func setReadingOverlayVisible(visible bool) {
	// When the styled pane is the reading surface (the mimic dev mode, or a test
	// pinning the seam), there is no native overlay to show or hide — and the
	// show path MUST not run: bibleTextMacTVShow → bibleTextMacEnsureTV would
	// CREATE an empty native scroll view floating over the canvas. Matches
	// reading_fyne.go's no-op. Release darwin: useStyledPane() is the false
	// platform constant, so this branch is dead and the path is byte-identical.
	if useStyledPane() {
		return
	}
	// A pane holding the other palette's chapter stays down, whatever asks for
	// it: after a light/dark change made on the Books or Search tab nothing has
	// re-pushed the chapter, and the NSTextView draws its ink straight over the
	// Fyne paper (drawsBackground=NO), so showing it would put the old
	// palette's verses on the new page. The Read tab's own build re-pushes —
	// the body fingerprint folds in the variant — and shows the pane itself
	// once the new chapter is queued (newMacReadingHost): a rebuild's early
	// show is refused, and the push's show, later in the same main-queue
	// drain, reveals the new chapter.
	//
	// So on macOS every light/dark rebuild on Read now imports into a HIDDEN
	// pane — hide, import, show, in one drain — which is the launch path, not
	// the shown pane every other rebuild imports into. The reader's place
	// survives it because the same-chapter capture reads the clip view, which
	// a hidden pane keeps (bibleTextMacCaptureAnchor); read from visibleRect,
	// as it once was, a hidden pane answered "the top". docs/VISUAL_TESTS.md
	// asks for the switch on Read mid-chapter, with and without a sheet.
	if visible && nativePaneStale(macPanePushed, macPaneDark, isDark()) {
		visible = false
	}
	if visible {
		C.bibleTextMacTVShow()
	} else {
		C.bibleTextMacTVHide()
	}
}

// macPanePushed and macPaneDark are what the NSTextView holds: whether it has
// been given a chapter, and in which palette (setReadingOverlayVisible,
// nativePaneStale). Written with lastPushedBodyFP, on the UI goroutine.
var macPanePushed, macPaneDark bool

func hideNativeReadingOverlayMac() { C.bibleTextMacTVHide() }

// nativeShareText / nativeShareImage present the macOS share sheet for the
// selection-menu Share actions (see share.go). Under the platform-mimic dev
// mode they take the Linux bodies instead, which are also the Windows Share
// sheet's fallback (share_fallback.go: clipboard + the confirmation sheet
// (share_sheet_desktop.go), save-to-Downloads + file-manager reveal + the
// same sheet), so that share UX can be eyeballed here; the Windows Share
// sheet itself is not mimicked. devMimicTarget() is a
// constant "" in release builds (dev_mimic_off.go) — the branch is dead code.
// Each platform's share mechanism is recorded in docs/PLATFORM_MATRIX.md, Sharing.
func nativeShareText(s string) {
	if devMimicTarget() != "" {
		fallbackShareText(s)
		return
	}
	c := C.CString(s)
	defer C.free(unsafe.Pointer(c))
	// The verse-of-the-day card's share presents beside its icon, and Share
	// with note's beside the selected words once the page shows its note; a
	// selection's share stays at the selection (shareAnchor, share.go).
	if at, ok := shareAnchorNow(); ok {
		if at.verse > 0 {
			C.bibleTextShareTextAtWords(c, C.int(at.verse), C.int(at.wordsAt), C.int(at.wordsLen))
			return
		}
		C.bibleTextShareTextAt(c, C.double(at.x), C.double(at.y), C.double(at.w), C.double(at.h))
		return
	}
	C.bibleTextShareText(c)
}

// A card gone from the temp folder between the preview drawing it and the
// tap is not handed to the picker, which was given its address as a file
// that is not there; the reader is told, as on iOS and Android
// (shareCardGone).
// Each platform's share mechanism is recorded in docs/PLATFORM_MATRIX.md, Sharing.
func nativeShareImage(path string) {
	if devMimicTarget() != "" {
		fallbackShareImage(path)
		return
	}
	if shareCardGone(path) {
		return
	}
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	C.bibleTextShareImageFile(c)
}

// macReadingHost is the transparent Fyne widget that tracks the reading
// rectangle and pushes it to the NSScrollView frame.
type macReadingHost struct {
	widget.BaseWidget
	state *AppState
}

// macCurrentHost guards stale deferred re-pins after a window rebuild.
var macCurrentHost *macReadingHost

// syncNativeAIMenu mirrors the Settings → Assistant choice ("None" = off) into
// the native selection menu's AI gate (gBTAIEnabled in the C preamble), so the
// "Study with AI" submenu appears or disappears with the setting.
func syncNativeAIMenu(state *AppState) {
	on := C.int(0)
	if aiFeaturesEnabled(state) {
		on = 1
	}
	C.btMacSetAIEnabled(on)
	askOn := C.int(0)
	if askQuestionEnabled {
		askOn = 1
	}
	C.btMacSetAskEnabled(askOn)
}

// lastPushedBookChapter is the "book|chapter" held by the NSTextView — distinct
// from lastPushedBodyFP (which also folds in theme/red-letter/data identity), so
// a genuine chapter change (pin to top) is distinguishable from a same-chapter
// re-render (preserve the reader's scroll). Mirrors the iOS and Android twins;
// the combined lastPushedChapterFP is Android's alone now.
var lastPushedBookChapter string

func macOpticalZoomEnabled() bool {
	return nextRelease
}

func syncNativeOpticalZoom() {
	if macOpticalZoomEnabled() {
		C.btMacSetOpticalZoomEnabled(1)
	} else {
		C.btMacSetOpticalZoomEnabled(0)
	}
}

func newMacReadingHost(state *AppState, verses []Verse) *macReadingHost {
	syncNativeOpticalZoom()
	// Keep the contextual menu's note verb in step with the setting.
	on := C.int(0)
	if notesFeatureOn(state) {
		on = 1
	}
	C.btMacSetNotesEnabled(on)
	// Before the SetHTML below, so the sticker's globals are already current when
	// the apply block installs the band. Both hop through the main queue, which
	// is FIFO, so this ordering holds.
	pushNoteToPane(state)

	// BEFORE the first import. The sweep that installs the reading face asks
	// CoreText for it by name, and a face registered after an import is of no
	// use to a sweep that has already run.
	registerAppleReadingFonts()

	h := &macReadingHost{state: state}
	h.ExtendBaseWidget(h)
	macCurrentHost = h
	// The leading, chosen rather than inherited from the numeral that happens to
	// open each paragraph (reading_face_scale.go).
	// THE PAGE, from the spec (reading_page.go), at the width this pane last
	// reported. reporterLayout, which the stylesheet and the body fingerprint
	// read, answers from the same width. The measure is em-based (27.5 × the
	// reference size), so Large/XL widen the column and keep its character
	// count at the reporter's ~59.
	page := currentReadingPage()
	pageChanged := readingPagePushedValid && readingPagePushed != page.Kind
	markReadingPagePushed(page.Kind)
	C.bibleTextMacSetReadingLinePitch(C.double(page.PitchEm))
	C.bibleTextMacSetReadingSideMin(C.double(readingPageSideMin))
	if page.Book() {
		// The REFERENCE size, not the size the face is set at — see the iOS
		// twin in pushChapterHTML and reading_face_scale.go. The measure is
		// geometry: it must not move when the face does.
		C.bibleTextMacSetReadingMeasure(C.double(page.Measure))
		// The same ~1.5em the em+en pair used to draw, as a paragraph
		// attribute so it cannot be copied out as text. Without it this pane
		// shows no paragraph boundary at all, because the reporter stylesheet
		// separates paragraphs by indent alone. An em of the type as it is SET,
		// unlike the measure above — see the iOS twin.
		C.bibleTextMacSetReporterIndent(C.double(reporterIndentEm * readingGlyphPx()))
	} else {
		C.bibleTextMacSetReadingMeasure(0)
		C.bibleTextMacSetReporterIndent(0)
	}
	syncNativeAIMenu(state) // the menu gate must match the setting before any selection
	// TWO fingerprints, because the two changes cost different things to apply —
	// the body only by a rebuild + re-import, the wash by one attribute over a
	// known range of the string already on screen (chapterBodyFingerprint,
	// reading.go). The iOS twin (pushChapterHTML) splits identically.
	body := chapterBodyFingerprint(state)
	tintFP := chapterTint(state).fingerprint()
	bc := fmt.Sprintf("%s|%d", state.CurrentBook, state.CurrentChapter)
	// Same-chapter RE-render — the fingerprint changed but the book+chapter did
	// not (a light/dark flip, red-letter toggle, or background data swap). The
	// SetHTML below replaces the text view's content, which snaps the scroll to
	// the TOP; capture the reader's live position first and arm it as a one-shot
	// restore, exactly as the iOS twin does (pushChapterHTML). Without this a
	// system dark→light switch yanked a mid-chapter desktop reader to the top —
	// and the next flush then persisted that top-of-chapter position.
	//
	// The BODY fingerprint, not the whole render's: a wash-only change no longer
	// replaces the text view's content, so there is no scroll snap to pre-empt.
	// A DECLARED ARRIVAL OUTRANKS "STAY WHERE YOU WERE". The capture below exists
	// for re-renders the reader did not ask to move on — a theme flip, a
	// presentation change — and forceReposition says this render IS one they
	// asked for. Without the clause, tapping a link to the chapter already on
	// screen captured the reader's current position into state.restore, and
	// bibleTextScrollReadingTV checks restore BEFORE the highlight: the wash
	// landed on the shared verse and the viewport stayed where it started. That
	// scroll order is justified by the invariant "the explicit arrivals clear the
	// restore", which this block was quietly breaking.
	//
	// The body fingerprint folds the version and the note plan, so a same-chapter
	// arrival changes it whenever the link switches translation OR changes which
	// note is open — which is most arrivals worth making.
	//
	// reading_android.go has carried this clause and its reasoning all along.
	if shouldCaptureScrollRestore(state, bc == lastPushedBookChapter, body != lastPushedBodyFP, state.forceReposition) {
		if v, d, f, ok := captureReadingAnchor(); ok && (v > 0 || f > 0) {
			state.restore = &restoreAnchor{
				Book:    state.CurrentBook,
				Chapter: state.CurrentChapter,
				Verse:   v,
				Delta:   d,
				Frac:    f,
				Reflow:  true,
			}
		}
	}
	// Arm any pending one-shot scroll restore for this chapter (reopening where
	// the reader left off, or the position just captured above) before pushing
	// the text, so bibleTextMacScrollTV lands on the saved position rather than
	// the top. A normal push disarms it.
	armPendingRestore(state)
	// Skip the HTML rebuild + NSAttributedString re-import when the NSTextView
	// already holds this chapter's TEXT (mirrors the iOS gate in
	// pushChapterHTML); a pending scroll restore forces the push. SetHTML consumes
	// the C string synchronously, so freeing right after the call is safe.
	//
	// THE WASH IS NOT A REASON TO REBUILD — a wash-only change is a live range
	// mutation on the attributed string already on screen. See pushChapterHTML.
	// Nor is forceReposition: "place the view" is a scroll
	// (bibleTextMacScrollToHighlight), not a re-import, and treating it as one made
	// the fast path unreachable for every mark that ARRIVES.
	if state.restore != nil || body != lastPushedBodyFP {
		// Read BEFORE lastPushedBookChapter moves — see the iOS twin: a
		// same-chapter re-render may carry a live narration wash across its own
		// re-import, a chapter change must not.
		sameChapter := C.int(0)
		if bc == lastPushedBookChapter {
			sameChapter = 1
		}
		preserveSelection := C.int(0)
		if macSelectionCarryWanted(sameChapter != 0, pageChanged, state.forceReposition) &&
			readingReflowWanted(sameChapter != 0, state.forceReposition, state.restore) {
			preserveSelection = 1
		}
		state.forceReposition = false
		lastPushedBodyFP = body
		lastPushedTintFP = tintFP
		lastPushedBookChapter = bc
		// The palette the HTML below is built in (state.pal asks isDark), so a
		// later show can tell a pane left in the palette just left.
		macPanePushed, macPaneDark = true, isDark()
		// The model FIRST and unpainted: the HTML below carries this very wash.
		setNativeTint(state, verses)
		// Announce the push: the same-chapter answer above, plus the generation
		// that tells a landed chapter from a failed import (gBodyGenPending),
		// returned for the push to carry.
		gen := C.bibleTextMacBeginChapterPush(sameChapter)
		html := buildChapterHTML(state, verses)
		c := C.CString(html)
		// The page shown if this HTML will not import, built from the same
		// HTML (reading_apple_fallback.go). The pane copies the text and the
		// runs before the call returns; the runs are Go memory that holds no
		// pointer.
		fb := appleFallbackPageOf(html)
		fbText := C.CString(fb.text)
		runs := fb.flatRuns()
		var fbRuns *C.int
		if len(runs) > 0 {
			fbRuns = (*C.int)(unsafe.Pointer(&runs[0]))
		}
		if devFailImportsRequested() {
			C.bibleTextMacFailImports(1)
		}
		// The chapter first: the pane keys the page it installs with it, the
		// imported one or the fallback, and the selection menu hands it back
		// with every selection (selSpan.book).
		cb := C.CString(state.CurrentBook)
		C.bibleTextMacPreserveSelectionForPush(gen, preserveSelection, cb, C.int(state.CurrentChapter))
		C.bibleTextMacTVSetChapter(cb, C.int(state.CurrentChapter))
		C.free(unsafe.Pointer(cb))
		C.bibleTextMacTVSetHTML(c, fbText, fbRuns, C.int(len(fb.runs)), cFallbackStyle(appleFallbackStyleFor(state)), gen)
		C.free(unsafe.Pointer(fbText))
		C.free(unsafe.Pointer(c))
	} else {
		if tintFP != lastPushedTintFP {
			lastPushedTintFP = tintFP
			applyNativeTint(state, verses)
		}
		if state.forceReposition {
			state.forceReposition = false
			C.bibleTextMacScrollToHighlight()
		}
	}
	// Keep the floating "Follow narration" pill styled for the current palette
	// (this build runs on every theme flip made with the reading view built; a
	// flip made on the Books or Search tab reaches here when Read is built
	// again, and setReadingOverlayVisible keeps the pane down until then).
	pushFollowButtonColors(state.pal())
	// Push the frame so the (possibly already-populated) text view shows.
	C.bibleTextMacTVShow()
	return h
}

// Only a same-chapter page reflow carries selection; explicit navigation owns
// its own placement, and changed text is rejected by the native install guard.
func macSelectionCarryWanted(sameChapter, pageChanged, explicitArrival bool) bool {
	return sameChapter && pageChanged && !explicitArrival
}

// captureReadingAnchor / armReadingRestore bridge the reading-position restore
// (reading_state.go) to the native NSTextView scroll machinery.
//
// The styled pane delegates first — the same two-line delegation
// reading_scroll_fyne.go carries. Unconditionally safe in release:
// styledScroll/styledPane are only ever assigned inside styledReadingScrollArea
// (reading_styled_area.go), which release macOS never builds, so
// styledAnchorActive() is constant-false there and the C machinery is reached
// exactly as before. Under the mimic dev mode it is what keeps position
// persistence and history restore alive — without it flushReadingState would
// read the dead NSTextView and silently save nothing.
func captureReadingAnchor() (verse int, delta, frac float64, ok bool) {
	if styledAnchorActive() {
		return captureStyledAnchor()
	}
	a := C.bibleTextMacCaptureAnchor()
	return int(a.verse), float64(a.delta), float64(a.frac), a.ok != 0
}

func armReadingRestore(verse int, delta, frac float64) {
	if styledAnchorActive() {
		armStyledRestore(verse, delta, frac)
		return
	}
	C.bibleTextMacArmRestore(C.int(verse), C.double(delta), C.double(frac))
}

// pushNoteToPane hands the native sticker its text, its WHO line, its
// presentation and the live palette — the macOS twin of the iOS function of
// the same name, called on every chapter render so a light/dark flip restyles
// it and a navigation replaces it.
//
// macOwnFlag is 1 when the live note is one the reader WROTE — the sticker uses
// it to choose the closing control's mark (a bin deletes, ✕ dismisses).
func macOwnFlag(state *AppState) C.int {
	if isOwnLiveNote(state) {
		return 1
	}
	return 0
}

// SINCE S9 THE PUSH IS THE FULL TUPLE (appleStickerPush, notes_plan.go),
// exactly as the iOS twin: the bubble's body is the sender's words ALONE, and
// everything the app says — the byline, "· 1 of 3 in this chapter", "· 2 not
// shown here", the pill's count, the unplaced-only sentence — rides in the
// WHO parameter, the sticker's own chrome. This closes S8's recorded identity
// gap (the count used to ride inside the sender's bubble in the sender's
// style) with the tuple change S9 exists for. The pushed pill
// flag folds the plan's derived suppression, so a foreign mark stands the
// sticker down to the pill and releases it — rendered by the native side's
// own compare-and-refresh (bibleTextMacSetNote), never by a chapter
// re-import.
func pushNoteToPane(state *AppState) {
	pal := state.pal()
	// THE SHARED VALUE, not a second composition beside iOS's.
	var verses []Verse
	if state.Bible != nil {
		verses = state.Bible.GetChapter(state.CurrentBook, state.CurrentChapter)
	}
	c := chapterNoteChrome(state, buildChapterPlan(state, appPrefs(), state.Bible), verses)
	text, who, pill, next := c.Text, c.Who, c.Pill, c.Next
	// "Does this card point at a passage" — decided once, in Go, and pushed.
	macTailFlag := C.int(0)
	if c.hasTail() {
		macTailFlag = 1
	}
	// WHICH CONTROLS, decided once (the iOS twin's reason).
	macVerbSet := C.int(c.verbs())
	// The substring of the who line that is a control (the iOS twin's reason).
	macCounts := C.CString(c.Counts)
	defer C.free(unsafe.Pointer(macCounts))

	// The band specs (the iOS twin's push, with Mac names): labels composed
	// here, empty in production until the gate flips, pushed unconditionally so
	// an empty push clears stale pills.
	macSpecs := make([]C.BTMacNoteBandSpecC, 0, len(c.Bands))
	var macSpecFrees []*C.char
	for _, b := range c.Bands {
		l := C.CString(stickerPillWho(b.Count, b.Unplaced))
		macSpecFrees = append(macSpecFrees, l)
		macSpecs = append(macSpecs, C.BTMacNoteBandSpecC{
			key: C.int(b.Key), verse: C.int(b.Verse), label: l,
		})
	}
	if len(macSpecs) > 0 {
		C.bibleTextMacSetNoteBands(&macSpecs[0], C.int(len(macSpecs)))
	} else {
		C.bibleTextMacSetNoteBands(nil, 0)
	}
	for _, f := range macSpecFrees {
		C.free(unsafe.Pointer(f))
	}
	// WHERE THE VIEW GOES (the iOS twin's reason).
	macArrival := C.int(c.Arrival)
	macArrivalVerse := C.int(c.ArrivalVerse)
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	cWho := C.CString(who)
	defer C.free(unsafe.Pointer(cWho))
	min := C.int(0)
	if pill {
		min = 1
	}
	nx := C.int(0)
	if next {
		nx = 1
	}
	f := func(c color.NRGBA) (C.double, C.double, C.double) {
		return C.double(float64(c.R) / 255), C.double(float64(c.G) / 255), C.double(float64(c.B) / 255)
	}
	bgR, bgG, bgB := f(pal.SurfaceAlt)
	fgR, fgG, fgB := f(pal.Text)
	muR, muG, muB := f(pal.TextMuted)
	acR, acG, acB := f(pal.Accent)
	boR, boG, boB := f(pal.Border)
	// The note's OWN verse, not the highlight's — minimizing clears the
	// highlight, and a sticker without an anchor parks at the top of the
	// chapter (an unplaced-only chapter pushes verse 0 on purpose: the top is
	// the only honest place for notes with no verses here). As the page draws
	// it (c.Anchor, drawnNoteAnchor): a verse this edition omits hangs the
	// card above the verse after the hole.
	C.bibleTextMacSetNote(cText, cWho, min, nx, macOwnFlag(state), C.int(c.Anchor),
		bgR, bgG, bgB, fgR, fgG, fgB, muR, muG, muB, acR, acG, acB, boR, boG, boB,
		macTailFlag, macVerbSet, macCounts, macArrival, macArrivalVerse)
}

// setNativeTint / applyNativeTint hand the chapter's wash model
// (reading_tint_apple.go) to the NSTextView — the macOS half of the pair, kept
// name-for-name with the iOS one so the audio controller and the push gate call
// the same thing on both panes.
//
//   - setNativeTint records the model and paints nothing, because the HTML about
//     to be imported already carries the wash.
//   - applyNativeTint paints it onto the attributed string already on screen: no
//     buildChapterHTML, no re-import, no re-assertion of the scroll position.
//
// Passing &runs[0] is within the cgo pointer rules — the C side copies into its
// own fixed table before returning and never retains the Go memory.
func setNativeTint(state *AppState, verses []Verse) { pushNativeTint(state, verses, 0) }

func applyNativeTint(state *AppState, verses []Verse) { pushNativeTint(state, verses, 1) }

// nativeScrollToHighlight places the view on the current wash without touching
// the text — the "place the view" half of forceReposition, spelled as a scroll
// (reading_tint_apple.go). Named identically on both Apple panes so the shared
// in-place note refresh (notes_refresh_apple.go) can honour a placement without
// knowing which overlay it is talking to.
func nativeScrollToHighlight() { C.bibleTextMacScrollToHighlight() }

func pushNativeTint(state *AppState, verses []Verse, repaint C.int) {
	runs := nativeTintRuns(state, verses)
	if len(runs) == 0 {
		C.bibleTextMacSetTintRuns(nil, 0, repaint)
		return
	}
	c := make([]C.BTTintRun, len(runs))
	for i, r := range runs {
		c[i] = C.BTTintRun{
			lo: C.int(r.Lo), hi: C.int(r.Hi),
			r: C.double(float64(r.Wash.R) / 255), g: C.double(float64(r.Wash.G) / 255),
			b: C.double(float64(r.Wash.B) / 255), a: C.double(float64(r.Wash.A) / 255),
		}
	}
	C.bibleTextMacSetTintRuns(&c[0], C.int(len(c)), repaint)
}

// readAlongHighlight tints the row being narrated — Go's three-state int passed
// through: readAlongNone clears, readAlongTitle is the Psalm's title, n >= 1 is
// verse n — and follow-scrolls it into view; readAlongClear removes the tint. Both run on the macOS main thread — the
// audio time-observer's main queue, or the Fyne UI goroutine (which is that thread).
//
// When the styled pane is the reading surface (the mimic dev mode) the wash is
// forwarded to the styled helpers on the UI goroutine, exactly as
// readalong_other.go does on Windows/Linux — the C calls below would paint an
// invisible native view while the styled pane showed nothing. Release darwin:
// useStyledPane() is the false platform constant; the branch is dead.
func readAlongHighlight(verse int, follow bool) {
	if useStyledPane() {
		fyne.Do(func() { styledReadAlongApply(verse, follow) })
		return
	}
	f := C.int(0)
	if follow {
		f = 1
	}
	C.bibleTextMacHighlightVerse(C.int(verse), f)
}
func readAlongClear() {
	if useStyledPane() {
		fyne.Do(styledReadAlongClearTint)
		return
	}
	C.bibleTextMacReadAlongClear()
}

// readAlongFollowButton shows/hides the native floating "Follow narration" pill
// over the reading pane (audio_controller drives it around follow suspension).
func readAlongFollowButton(show bool) {
	if useStyledPane() {
		fyne.Do(func() { styledReadAlongSetPill(show) })
		return
	}
	s := C.int(0)
	if show {
		s = 1
	}
	C.bibleTextMacFollowButton(s)
}

// pushFollowButtonColors styles the pill from the app palette (accent ground,
// accent-text label). Called on every reading-view build so theme flips restyle it.
func pushFollowButtonColors(p palette) {
	C.bibleTextMacSetFollowButtonColors(
		C.double(float64(p.Accent.R)/255), C.double(float64(p.Accent.G)/255), C.double(float64(p.Accent.B)/255),
		C.double(float64(p.AccentText.R)/255), C.double(float64(p.AccentText.G)/255), C.double(float64(p.AccentText.B)/255))
}

// captureLastTouch / armReadingMarker are the initial-touch ("where I left off")
// bridge — an iOS-only feature (it needs touch). Desktop has no touch gesture and
// no marker, so these are inert here: nothing is recorded, nothing is drawn.
func captureLastTouch() (verse int, delta float64, ok bool) { return 0, 0, false }

func armReadingMarker(verse int, r, g, b float64) {}

func (h *macReadingHost) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (h *macReadingHost) Resize(size fyne.Size) {
	h.BaseWidget.Resize(size)
	h.pushFrame()
}

func (h *macReadingHost) Move(p fyne.Position) {
	h.BaseWidget.Move(p)
	h.pushFrame()
}

// pushFrame projects the host's absolute canvas rect to the NSScrollView frame,
// immediately and again on the next tick once the layout settles.
//
// The trailing re-assert is ONE shared timer, not one per call: a layout pass
// is a burst of Resize+Move, and only the LAST geometry is worth re-asserting
// — every earlier tick would push a frame already superseded. The single
// timer also matters to the race detector: under the TEST driver, fyne.Do
// from a goroutine runs inline on that goroutine, so a burst's timers all
// firing ~60ms later used to walk the object tree concurrently
// (AbsolutePositionForObject → Fyne's renderer cache), a race the real
// drivers never see because they serialize fyne.Do onto the main thread.
// macFrameMu covers the timer handle AND the walk itself, so a re-assert
// mid-fire cannot overlap the immediate push of the next burst either.
var (
	macFrameMu    sync.Mutex
	macFrameTimer *time.Timer
)

func (h *macReadingHost) pushFrame() {
	setMacFrameFromObject(h)
	if _, real := fyne.CurrentApp().Driver().(desktop.Driver); !real {
		// The TEST driver: there is no visible native pane to re-assert for,
		// and a timer's fyne.Do runs on the timer's own goroutine there — an
		// off-main tree walk the harness's walks can race with. The immediate
		// push above (same goroutine as the test) is the whole job.
		return
	}
	macFrameMu.Lock()
	defer macFrameMu.Unlock()
	if macFrameTimer != nil {
		macFrameTimer.Reset(60 * time.Millisecond)
		return
	}
	macFrameTimer = time.AfterFunc(60*time.Millisecond, func() {
		fyne.Do(func() {
			// The CURRENT host, not a captured one: the timer is shared, and
			// by fire time a rebuild may have swapped hosts under it.
			if h := macCurrentHost; h != nil {
				setMacFrameFromObject(h)
			}
		})
	})
}

func setMacFrameFromObject(h *macReadingHost) {
	macFrameMu.Lock()
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(h)
	macFrameMu.Unlock()
	sz := h.Size()
	if sz.Width <= 0 || sz.Height <= 0 {
		return
	}
	C.bibleTextMacTVSetFrame(
		C.double(pos.X), C.double(pos.Y),
		C.double(sz.Width), C.double(sz.Height),
	)
}

// cFallbackStyle is the fallback page's style as the pane reads it, the
// colours as 0..1 components.
func cFallbackStyle(s appleFallbackStyle) C.BTFallbackStyle {
	return C.BTFallbackStyle{
		bodyPt:    C.double(s.bodyPt),
		numeralPt: C.double(s.numeralPt),
		inkR:      C.double(float64(s.ink.R) / 255),
		inkG:      C.double(float64(s.ink.G) / 255),
		inkB:      C.double(float64(s.ink.B) / 255),
		numR:      C.double(float64(s.numeral.R) / 255),
		numG:      C.double(float64(s.numeral.G) / 255),
		numB:      C.double(float64(s.numeral.B) / 255),
	}
}
