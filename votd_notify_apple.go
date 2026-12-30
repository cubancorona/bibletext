//go:build darwin

package bibletext

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UserNotifications

#import <Foundation/Foundation.h>
#import <UserNotifications/UserNotifications.h>
#include <stdlib.h>

extern void bibleTextVOTDNotificationTapped(int year, int month, int day);
extern void bibleTextVOTDAuthCompleted(int token, int status);

typedef struct {
    const char *ident;
    const char *title;
    const char *subtitle;
    const char *body;
    int year;
    int month;
    int day;
    int hour;
    int minute;
} BTVOTDNotificationSpec;

// UNUserNotificationCenter.currentNotificationCenter throws an Objective-C
// exception on macOS when invoked from a bare CLI executable outside an .app
// bundle (go test, go run). Guarding on both CFBundleIdentifier and an .app
// bundle path keeps unbundled runs crash-free while allowing packaged iOS,
// iPadOS, and macOS .app bundles to schedule and receive notifications.
static int btVOTDBundleReady(void) {
    @autoreleasepool {
        NSBundle *main = [NSBundle mainBundle];
        if (main == nil) return 0;
        NSString *bid = [main bundleIdentifier];
        NSString *path = [main bundlePath];
        if (bid == nil || bid.length == 0 || path == nil) return 0;
        return [[path.pathExtension lowercaseString] isEqualToString:@"app"] ? 1 : 0;
    }
}

static UNUserNotificationCenter *btVOTDCenter(void) {
    if (!btVOTDBundleReady()) return nil;
    @try {
        return [UNUserNotificationCenter currentNotificationCenter];
    } @catch (NSException *ex) {
        return nil;
    }
}

@interface BTVOTDNotificationDelegate : NSObject <UNUserNotificationCenterDelegate>
@property (nonatomic, weak) id<UNUserNotificationCenterDelegate> previousDelegate;
@end

@implementation BTVOTDNotificationDelegate

- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions options))completionHandler {
    NSString *ident = notification.request.identifier ?: @"";
    if ([ident hasPrefix:@"uk.co.bibletext.votd."]) {
        completionHandler(UNNotificationPresentationOptionBanner |
                          UNNotificationPresentationOptionList |
                          UNNotificationPresentationOptionSound);
        return;
    }
    id<UNUserNotificationCenterDelegate> prev = self.previousDelegate;
    if (prev != nil && prev != self &&
        [prev respondsToSelector:@selector(userNotificationCenter:willPresentNotification:withCompletionHandler:)]) {
        [prev userNotificationCenter:center willPresentNotification:notification withCompletionHandler:completionHandler];
        return;
    }
    completionHandler(UNNotificationPresentationOptionNone);
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)center
didReceiveNotificationResponse:(UNNotificationResponse *)response
         withCompletionHandler:(void (^)(void))completionHandler {
    UNNotification *n = response.notification;
    NSString *ident = n.request.identifier ?: @"";
    if ([ident hasPrefix:@"uk.co.bibletext.votd."]) {
        NSDictionary *info = n.request.content.userInfo;
        int y = [info[@"votd_year"] intValue];
        int m = [info[@"votd_month"] intValue];
        int d = [info[@"votd_day"] intValue];
        bibleTextVOTDNotificationTapped(y, m, d);
        completionHandler();
        return;
    }
    id<UNUserNotificationCenterDelegate> prev = self.previousDelegate;
    if (prev != nil && prev != self &&
        [prev respondsToSelector:@selector(userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:)]) {
        [prev userNotificationCenter:center didReceiveNotificationResponse:response withCompletionHandler:completionHandler];
        return;
    }
    completionHandler();
}

@end

static BTVOTDNotificationDelegate *gBTVOTDDelegate = nil;

static void btVOTDInstallDelegate(void) {
    UNUserNotificationCenter *center = btVOTDCenter();
    if (center == nil) return;
    dispatch_block_t install = ^{
        if (gBTVOTDDelegate == nil) {
            gBTVOTDDelegate = [BTVOTDNotificationDelegate new];
        }
        if (center.delegate != gBTVOTDDelegate) {
            gBTVOTDDelegate.previousDelegate = center.delegate;
            center.delegate = gBTVOTDDelegate;
        }
    };
    if ([NSThread isMainThread]) install();
    else dispatch_async(dispatch_get_main_queue(), install);
}

static NSArray<UNNotificationRequest *> *btVOTDBuildRequests(const BTVOTDNotificationSpec *specs, int count) {
    if (specs == NULL || count <= 0) return @[];
    NSMutableArray<UNNotificationRequest *> *out = [NSMutableArray arrayWithCapacity:(NSUInteger)count];
    for (int i = 0; i < count; i++) {
        NSString *ident = [NSString stringWithUTF8String:specs[i].ident];
        NSString *title = [NSString stringWithUTF8String:specs[i].title];
        NSString *sub   = [NSString stringWithUTF8String:specs[i].subtitle];
        NSString *body  = [NSString stringWithUTF8String:specs[i].body];
        if (ident.length == 0 || body.length == 0) continue;

        UNMutableNotificationContent *content = [UNMutableNotificationContent new];
        content.title = title;
        if (sub.length > 0) content.subtitle = sub;
        content.body = body;
        content.sound = [UNNotificationSound defaultSound];
        content.userInfo = @{
            @"votd_year":  @(specs[i].year),
            @"votd_month": @(specs[i].month),
            @"votd_day":   @(specs[i].day),
        };

        NSDateComponents *dc = [NSDateComponents new];
        dc.year   = specs[i].year;
        dc.month  = specs[i].month;
        dc.day    = specs[i].day;
        dc.hour   = specs[i].hour;
        dc.minute = specs[i].minute;
        dc.second = 0;

        UNCalendarNotificationTrigger *trigger =
            [UNCalendarNotificationTrigger triggerWithDateMatchingComponents:dc repeats:NO];
        UNNotificationRequest *req =
            [UNNotificationRequest requestWithIdentifier:ident content:content trigger:trigger];
        [out addObject:req];
    }
    return out;
}

static void btVOTDReplacePendingRequests(UNUserNotificationCenter *center, NSArray<UNNotificationRequest *> *requests) {
    if (center == nil) return;
    [center getPendingNotificationRequestsWithCompletionHandler:^(NSArray<UNNotificationRequest *> *pending) {
        NSMutableArray<NSString *> *toRemove = [NSMutableArray array];
        for (UNNotificationRequest *r in pending) {
            if ([r.identifier hasPrefix:@"uk.co.bibletext.votd."]) {
                [toRemove addObject:r.identifier];
            }
        }
        if (toRemove.count > 0) {
            [center removePendingNotificationRequestsWithIdentifiers:toRemove];
        }
        for (UNNotificationRequest *req in requests) {
            [center addNotificationRequest:req withCompletionHandler:nil];
        }
    }];
}

static void btVOTDRequestAndApply(const BTVOTDNotificationSpec *specs, int count, int token) {
    @autoreleasepool {
        UNUserNotificationCenter *center = btVOTDCenter();
        if (center == nil) {
            bibleTextVOTDAuthCompleted(token, 2); // unbundled
            return;
        }
        btVOTDInstallDelegate();
        NSArray<UNNotificationRequest *> *requests = btVOTDBuildRequests(specs, count);
        UNAuthorizationOptions opts = UNAuthorizationOptionAlert | UNAuthorizationOptionSound;
        [center requestAuthorizationWithOptions:opts completionHandler:^(BOOL granted, NSError *err) {
            if (!granted || err != nil) {
                bibleTextVOTDAuthCompleted(token, 0);
                return;
            }
            btVOTDReplacePendingRequests(center, requests);
            bibleTextVOTDAuthCompleted(token, 1);
        }];
    }
}

static void btVOTDRefreshIfAuthorized(const BTVOTDNotificationSpec *specs, int count) {
    @autoreleasepool {
        UNUserNotificationCenter *center = btVOTDCenter();
        if (center == nil) return;
        btVOTDInstallDelegate();
        NSArray<UNNotificationRequest *> *requests = btVOTDBuildRequests(specs, count);
        [center getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
            UNAuthorizationStatus st = settings.authorizationStatus;
            BOOL ok = (st == UNAuthorizationStatusAuthorized || st == UNAuthorizationStatusProvisional);
            #if TARGET_OS_IOS
            if (@available(iOS 14.0, *)) {
                if (st == UNAuthorizationStatusEphemeral) ok = YES;
            }
            #endif
            if (ok) {
                btVOTDReplacePendingRequests(center, requests);
            }
        }];
    }
}

static void btVOTDCancelAll(void) {
    @autoreleasepool {
        UNUserNotificationCenter *center = btVOTDCenter();
        if (center == nil) return;
        [center getPendingNotificationRequestsWithCompletionHandler:^(NSArray<UNNotificationRequest *> *pending) {
            NSMutableArray<NSString *> *toRemove = [NSMutableArray array];
            for (UNNotificationRequest *r in pending) {
                if ([r.identifier hasPrefix:@"uk.co.bibletext.votd."]) {
                    [toRemove addObject:r.identifier];
                }
            }
            if (toRemove.count > 0) {
                [center removePendingNotificationRequestsWithIdentifiers:toRemove];
            }
        }];
    }
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

type appleVOTDNotifyPlatform struct{}

func defaultVOTDNotifyPlatform() votdNotificationPlatform {
	return appleVOTDNotifyPlatform{}
}

func (appleVOTDNotifyPlatform) supported() bool {
	return true
}

func (appleVOTDNotifyPlatform) bundleReady() bool {
	return C.btVOTDBundleReady() != 0
}

func (appleVOTDNotifyPlatform) installDelegate() {
	C.btVOTDInstallDelegate()
}

var (
	appleVOTDAuthMu      sync.Mutex
	appleVOTDAuthSeq     int
	appleVOTDAuthPending = map[int]func(votdNotifyAuthStatus){}
)

func completeAppleVOTDAuth(token int, status votdNotifyAuthStatus) {
	appleVOTDAuthMu.Lock()
	cb := appleVOTDAuthPending[token]
	delete(appleVOTDAuthPending, token)
	appleVOTDAuthMu.Unlock()
	if cb != nil {
		cb(status)
	}
}

func withCVOTDSpecs(items []votdScheduledNotification, fn func(*C.BTVOTDNotificationSpec, C.int)) {
	if len(items) == 0 {
		fn(nil, 0)
		return
	}
	cSpecs := make([]C.BTVOTDNotificationSpec, len(items))
	var ptrs []unsafe.Pointer
	alloc := func(s string) *C.char {
		p := C.CString(s)
		ptrs = append(ptrs, unsafe.Pointer(p))
		return p
	}
	defer func() {
		for _, p := range ptrs {
			C.free(p)
		}
	}()
	for i, it := range items {
		cSpecs[i] = C.BTVOTDNotificationSpec{
			ident:    alloc(it.ID),
			title:    alloc(it.Title),
			subtitle: alloc(it.Subtitle),
			body:     alloc(it.Body),
			year:     C.int(it.Year),
			month:    C.int(it.Month),
			day:      C.int(it.Day),
			hour:     C.int(it.Hour),
			minute:   C.int(it.Minute),
		}
	}
	fn(&cSpecs[0], C.int(len(cSpecs)))
}

func (appleVOTDNotifyPlatform) requestAndApply(items []votdScheduledNotification, done func(votdNotifyAuthStatus)) {
	appleVOTDAuthMu.Lock()
	appleVOTDAuthSeq++
	token := appleVOTDAuthSeq
	if done != nil {
		appleVOTDAuthPending[token] = done
	}
	appleVOTDAuthMu.Unlock()

	withCVOTDSpecs(items, func(ptr *C.BTVOTDNotificationSpec, n C.int) {
		C.btVOTDRequestAndApply(ptr, n, C.int(token))
	})
}

func (appleVOTDNotifyPlatform) refreshIfAuthorized(items []votdScheduledNotification) {
	withCVOTDSpecs(items, func(ptr *C.BTVOTDNotificationSpec, n C.int) {
		C.btVOTDRefreshIfAuthorized(ptr, n)
	})
}

func (appleVOTDNotifyPlatform) cancelAll() {
	C.btVOTDCancelAll()
}
