//go:build !darwin

package bibletext

type stubVOTDNotifyPlatform struct{}

func defaultVOTDNotifyPlatform() votdNotificationPlatform {
	return stubVOTDNotifyPlatform{}
}

func (stubVOTDNotifyPlatform) supported() bool   { return false }
func (stubVOTDNotifyPlatform) bundleReady() bool { return false }
func (stubVOTDNotifyPlatform) installDelegate()  {}
func (stubVOTDNotifyPlatform) requestAndApply(_ []votdScheduledNotification, done func(votdNotifyAuthStatus)) {
	if done != nil {
		done(votdNotifyDenied)
	}
}
func (stubVOTDNotifyPlatform) refreshIfAuthorized([]votdScheduledNotification) {}
func (stubVOTDNotifyPlatform) cancelAll()                                      {}
