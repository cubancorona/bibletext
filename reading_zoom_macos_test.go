//go:build darwin && !ios

package bibletext

import (
	"strings"
	"testing"
)

func macReadingZoomProgram(t *testing.T) string {
	t.Helper()
	native := readNativeSource(t, "reading_macos.go")
	section := func(begin, end string) string {
		start := strings.Index(native, begin+"\n")
		if start < 0 {
			t.Fatal("native zoom section is missing: " + begin)
		}
		length := strings.Index(native[start:], end)
		if length < 0 {
			t.Fatal("native zoom section has no end: " + begin)
		}
		return native[start : start+length]
	}

	var src strings.Builder
	src.WriteString(`#import <AppKit/AppKit.h>
#include <math.h>
#include <string.h>
static NSScrollView *gScroll = nil;
static NSTextView *gTextView = nil;
static BOOL gReadingSuppressed = NO;
`)
	src.WriteString(section("// BEGIN MAC GEOMETRY SCROLL OWNERSHIP", "// END MAC GEOMETRY SCROLL OWNERSHIP"))
	src.WriteString(`
@interface HBReadingScrollView (BTZoom) <NSMenuItemValidation>
- (void)btSmartMagnifyAtWindowPoint:(NSPoint)winPt animated:(BOOL)animated;
- (void)btZoomActualSize:(id)sender;
- (void)btZoomIn:(id)sender;
- (void)btZoomOut:(id)sender;
@end
@interface HBReadingTextView : NSTextView
@end
@implementation HBReadingTextView
`)
	src.WriteString(section("// BEGIN MAC TEXT GEOMETRY SCROLL OWNERSHIP", "// END MAC TEXT GEOMETRY SCROLL OWNERSHIP"))
	src.WriteString(`
- (void)smartMagnifyWithEvent:(NSEvent *)event {
    NSScrollView *sv = self.enclosingScrollView;
    if ([sv isKindOfClass:[HBReadingScrollView class]]) {
        [(HBReadingScrollView *)sv btSmartMagnifyAtWindowPoint:event.locationInWindow animated:NO];
        return;
    }
    [super smartMagnifyWithEvent:event];
}
@end
`)
	src.WriteString(section("// BEGIN MAC TEXT REFLOW ANCHOR", "// END MAC TEXT REFLOW ANCHOR"))
	src.WriteString("\n")
	src.WriteString(section("// BEGIN MAC OPTICAL ZOOM", "// END MAC OPTICAL ZOOM"))
	src.WriteString(`
static BOOL gMacHasRestore = NO;
static int gMacNoteArrival = 0, gMacNoteArrivalVerse = 0;
static unsigned gMacScrollSettleGen = 0;
static BOOL gReadAlongActive = NO, gReadAlongOwnScroll = NO, gReadAlongUserLatch = NO;
static int readAlongUserCalls = 0, userScrollCalls = 0;
static void bibleTextReadAlongUserScrolled(void) { readAlongUserCalls++; }
static void btMacUserScrolled(void) { userScrollCalls++; gMacHasRestore = NO; btMacClearTextReflow(); }
`)
	src.WriteString(nativeFunctionSource(t, "reading_macos.go", "static BOOL btMacReadingOriginMoved(NSClipView *clip, NSRect *lastBounds) {"))
	src.WriteString("\n}\n")
	src.WriteString(`
static NSArray<NSValue *> *LineRanges(NSTextView *tv) {
    NSLayoutManager *lm = tv.layoutManager;
    [lm ensureLayoutForTextContainer:tv.textContainer];
    NSMutableArray<NSValue *> *out = [NSMutableArray array];
    NSUInteger n = lm.numberOfGlyphs;
    NSUInteger g = 0;
    while (g < n) {
        NSRange r = NSMakeRange(0, 0);
        [lm lineFragmentRectForGlyphAtIndex:g effectiveRange:&r];
        if (r.length == 0) break;
        [out addObject:[NSValue valueWithRange:r]];
        g = NSMaxRange(r);
    }
    return out;
}

static NSEvent *KeyEquiv(NSString *chars, NSEventModifierFlags mods) {
    return [NSEvent keyEventWithType:NSEventTypeKeyDown
                            location:NSMakePoint(200, 200)
                       modifierFlags:mods
                           timestamp:0
                        windowNumber:0
                             context:nil
                          characters:chars
         charactersIgnoringModifiers:chars
                           isARepeat:NO
                             keyCode:0];
}

int main(void) { @autoreleasepool {
    [NSApplication sharedApplication];
    NSWindow *win = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 960, 640)
                                                styleMask:NSWindowStyleMaskTitled
                                                  backing:NSBackingStoreBuffered
                                                    defer:NO];
    HBReadingScrollView *sv = [[HBReadingScrollView alloc] initWithFrame:NSMakeRect(0, 0, 900, 600)];
    sv.borderType = NSNoBorder;
    sv.hasVerticalScroller = YES;
    sv.hasHorizontalScroller = NO;
    sv.autohidesScrollers = YES;
    sv.allowsMagnification = gMacOpticalZoomEnabled;
    sv.minMagnification = kBTMacMinMagnification;
    sv.maxMagnification = kBTMacMaxMagnification;
    [win.contentView addSubview:sv];

    NSSize cs = btMacUnmagnifiedContentSize(sv);
    if (cs.width < 880) return 1;
    HBReadingTextView *tv = [[HBReadingTextView alloc] initWithFrame:NSMakeRect(0, 0, cs.width, cs.height)];
    tv.editable = NO;
    tv.selectable = YES;
    tv.minSize = cs;
    tv.maxSize = NSMakeSize(CGFLOAT_MAX, CGFLOAT_MAX);
    tv.verticallyResizable = YES;
    tv.horizontallyResizable = NO;
    tv.autoresizingMask = NSViewNotSizable;
    tv.textContainerInset = NSMakeSize(140, 14);
    tv.textContainer.containerSize = NSMakeSize(cs.width, CGFLOAT_MAX);
    tv.textContainer.widthTracksTextView = YES;
    sv.documentView = tv;
    sv.hidden = NO;

    gScroll = sv;
    gTextView = tv;

    sv.contentView.postsBoundsChangedNotifications = YES;
    sv.contentView.postsFrameChangedNotifications = YES;
    __block NSRect lastClipBounds = sv.contentView.bounds;
    id obsFrame = [[NSNotificationCenter defaultCenter]
        addObserverForName:NSViewFrameDidChangeNotification
                    object:sv.contentView queue:nil usingBlock:^(NSNotification *n) {
        lastClipBounds.size = sv.contentView.bounds.size;
        if (gMacOwnScroll > 0) {
            lastClipBounds.origin = sv.contentView.bounds.origin;
        }
    }];
    id obsBounds = [[NSNotificationCenter defaultCenter]
        addObserverForName:NSViewBoundsDidChangeNotification
                    object:sv.contentView queue:nil usingBlock:^(NSNotification *n) {
        if (!btMacReadingOriginMoved(sv.contentView, &lastClipBounds)) return;
        if (gReadAlongActive && !gReadAlongOwnScroll && gMacOwnScroll == 0 && !gReadAlongUserLatch) {
            gReadAlongUserLatch = YES;
            bibleTextReadAlongUserScrolled();
        }
        if (gMacOwnScroll == 0 && !gReadAlongOwnScroll) btMacUserScrolled();
    }];
    id obsEndMag = [[NSNotificationCenter defaultCenter]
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

    NSMutableString *chapter = [NSMutableString string];
    for (int i = 1; i <= 80; i++) {
        [chapter appendFormat:@"%d In the beginning was the Word, and the Word was with God, and the light shines in the darkness. ", i];
    }
    [tv.textStorage setAttributedString:[[NSAttributedString alloc]
        initWithString:chapter
            attributes:@{NSFontAttributeName: [NSFont systemFontOfSize:18]}]];
    [tv.layoutManager ensureLayoutForTextContainer:tv.textContainer];
    CGFloat usedH = ceil([tv.layoutManager usedRectForTextContainer:tv.textContainer].size.height + 28);
    if (tv.frame.size.height < usedH) [tv setFrameSize:NSMakeSize(cs.width, usedH)];

    NSArray<NSValue *> *baselineLines = LineRanges(tv);
    if (baselineLines.count < 20) return 2;

    // 0. Shipping builds default to gMacOpticalZoomEnabled == NO: pinch magnification,
    //    smart-magnify, and Cmd+ / Cmd- / Cmd+0 are completely inert until gated on.
    if (gMacOpticalZoomEnabled || sv.allowsMagnification) return 90;
    [sv btSmartMagnifyAtWindowPoint:NSMakePoint(450, 220) animated:NO];
    if (fabs(sv.magnification - 1.0) > 0.001) return 91;
    if ([sv performKeyEquivalent:KeyEquiv(@"=", NSEventModifierFlagCommand)]) return 92;
    if ([sv performKeyEquivalent:KeyEquiv(@"0", NSEventModifierFlagCommand)]) return 93;
    NSMenuItem *probeIn = [[NSMenuItem alloc] initWithTitle:@"Zoom In" action:@selector(btZoomIn:) keyEquivalent:@"+"];
    if ([sv validateMenuItem:probeIn]) return 94;

    // Enable the next-release optical zoom gate and exercise the full gesture set.
    gMacOpticalZoomEnabled = YES;
    sv.allowsMagnification = YES;

    // 1. Optical zoom (1.8x and 2.8x) must keep unmagnified text width & every line wrap 100% identical,
    //    and must NOT trigger read-along user-scroll cancellation.
    gReadAlongActive = YES;
    [sv setMagnification:1.8 centeredAtPoint:NSMakePoint(450, 220)];
    if (fabs(sv.magnification - 1.8) > 0.01) return 3;
    if (fabs(tv.frame.size.width - cs.width) > 0.5) return 4;
    if (fabs(btMacUnmagnifiedContentSize(sv).width - cs.width) > 0.5) return 5;
    if (![LineRanges(tv) isEqualToArray:baselineLines]) return 6;
    if (!sv.hasHorizontalScroller) return 7;
    if (readAlongUserCalls != 0 || userScrollCalls != 0 || gMacOwnScroll != 0) return 8;

    [sv setMagnification:2.8 centeredAtPoint:NSMakePoint(450, 220)];
    if (fabs(tv.frame.size.width - cs.width) > 0.5 || ![LineRanges(tv) isEqualToArray:baselineLines]) return 9;

    // 2. Cmd+0 resets immediately to 1.0x, hides horizontal scroller, and zeroes origin.x.
    if (![sv performKeyEquivalent:KeyEquiv(@"0", NSEventModifierFlagCommand)]) return 10;
    if (fabs(sv.magnification - 1.0) > 0.001) return 11;
    if (sv.hasHorizontalScroller || fabs(sv.contentView.bounds.origin.x) > 0.5) return 12;
    if (![LineRanges(tv) isEqualToArray:baselineLines]) return 13;

    // 3. Cmd+= and Cmd++ step zoom up; Cmd+- steps zoom down and snaps <1.03x cleanly to 1.0x.
    if (![sv performKeyEquivalent:KeyEquiv(@"=", NSEventModifierFlagCommand)]) return 14;
    if (fabs(sv.magnification - 1.25) > 0.01) return 15;
    if (![sv performKeyEquivalent:KeyEquiv(@"+", NSEventModifierFlagCommand | NSEventModifierFlagShift)]) return 16;
    if (fabs(sv.magnification - 1.5625) > 0.01) return 17;
    if (![sv performKeyEquivalent:KeyEquiv(@"-", NSEventModifierFlagCommand)]) return 18;
    if (fabs(sv.magnification - 1.25) > 0.01) return 19;
    if (![sv performKeyEquivalent:KeyEquiv(@"-", NSEventModifierFlagCommand)]) return 20;
    if (fabs(sv.magnification - 1.0) > 0.001 || sv.hasHorizontalScroller) return 21;

    // 4. Two-finger double-tap (smartMagnify) toggles 1.0x -> 1.5x -> 1.0x without reflow.
    [sv btSmartMagnifyAtWindowPoint:NSMakePoint(450, 300) animated:NO];
    if (fabs(sv.magnification - 1.5) > 0.01 || ![LineRanges(tv) isEqualToArray:baselineLines]) return 22;
    [sv btSmartMagnifyAtWindowPoint:NSMakePoint(450, 300) animated:NO];
    if (fabs(sv.magnification - 1.0) > 0.001 || sv.hasHorizontalScroller) return 23;

    // 5. End-of-pinch near 1.0x (1.02x) snaps cleanly to exact 1.0x.
    [sv setMagnification:1.02 centeredAtPoint:NSMakePoint(450, 200)];
    [[NSNotificationCenter defaultCenter] postNotificationName:NSScrollViewDidEndLiveMagnifyNotification object:sv];
    if (fabs(sv.magnification - 1.0) > 0.001 || sv.hasHorizontalScroller || fabs(sv.contentView.bounds.origin.x) > 0.5) return 24;

    // 6. Menu item validation & modal suppression guard.
    NSMenuItem *mActual = [[NSMenuItem alloc] initWithTitle:@"Actual Size" action:@selector(btZoomActualSize:) keyEquivalent:@"0"];
    NSMenuItem *mIn     = [[NSMenuItem alloc] initWithTitle:@"Zoom In" action:@selector(btZoomIn:) keyEquivalent:@"+"];
    NSMenuItem *mOut    = [[NSMenuItem alloc] initWithTitle:@"Zoom Out" action:@selector(btZoomOut:) keyEquivalent:@"-"];
    if ([sv validateMenuItem:mActual] || [sv validateMenuItem:mOut] || ![sv validateMenuItem:mIn]) return 25;
    [sv btZoomIn:nil];
    if (![sv validateMenuItem:mActual] || ![sv validateMenuItem:mOut]) return 26;
    gReadingSuppressed = YES;
    if ([sv validateMenuItem:mActual] || [sv validateMenuItem:mIn]) return 27;
    if ([sv performKeyEquivalent:KeyEquiv(@"0", NSEventModifierFlagCommand)]) return 28;
    if (fabs(sv.magnification - 1.25) > 0.01) return 29;
    gReadingSuppressed = NO;
    [sv btZoomActualSize:nil];
    if (fabs(sv.magnification - 1.0) > 0.001) return 30;

    // 7. Window resize while zoomed updates unmagnified document width cleanly while preserving zoom factor.
    [sv setMagnification:2.0 centeredAtPoint:NSMakePoint(450, 200)];
    [sv setFrameSize:NSMakeSize(720, 600)];
    btMacSyncDocumentSize(sv, tv);
    NSSize cs2 = btMacUnmagnifiedContentSize(sv);
    if (fabs(sv.magnification - 2.0) > 0.01 || fabs(tv.frame.size.width - cs2.width) > 0.5 || cs2.width < 700) return 31;

    // 8. Genuine unowned reader panning while zoomed still notifies read-along / user-scroll normally.
    if (readAlongUserCalls != 0 || userScrollCalls != 0) return 32;
    NSRect beforeScroll = sv.contentView.bounds;
    [sv.contentView scrollToPoint:NSMakePoint(beforeScroll.origin.x, beforeScroll.origin.y + 40)];
    [sv reflectScrolledClipView:sv.contentView];
    if (readAlongUserCalls != 1 || userScrollCalls != 1) return 33;

    [[NSNotificationCenter defaultCenter] removeObserver:obsFrame];
    [[NSNotificationCenter defaultCenter] removeObserver:obsBounds];
    [[NSNotificationCenter defaultCenter] removeObserver:obsEndMag];
    return 0;
} }
`)
	return src.String()
}

func TestMacReadingOpticalZoomAndResetGestures(t *testing.T) {
	runMacNativeProgram(t, "macOS optical pinch-zoom and reset gestures", macReadingZoomProgram(t))
}

func TestMacOpticalZoomFollowsNextReleaseGate(t *testing.T) {
	if got := macOpticalZoomEnabled(); got != nextRelease {
		t.Fatalf("macOpticalZoomEnabled() = %v, want nextRelease (%v)", got, nextRelease)
	}
}
