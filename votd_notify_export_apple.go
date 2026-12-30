//go:build darwin

package bibletext

// The native→Go callbacks for Apple UserNotifications (iOS, iPadOS, and macOS).
// Separate file with an empty cgo preamble per the //export rule.

import "C"

//export bibleTextVOTDNotificationTapped
func bibleTextVOTDNotificationTapped(year, month, day C.int) {
	deliverVOTDNotificationTap(int(year), int(month), int(day))
}

//export bibleTextVOTDAuthCompleted
func bibleTextVOTDAuthCompleted(token C.int, status C.int) {
	completeAppleVOTDAuth(int(token), votdNotifyAuthStatus(status))
}
