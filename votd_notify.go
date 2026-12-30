package bibletext

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
)

const (
	prefVOTDNotifyEnabled = "votd.notify.enabled"
	prefVOTDNotifyMinutes = "votd.notify.minutes"

	defaultVOTDNotifyMinutes = 8 * 60 // 8:00 AM local civil time
	votdNotifyHorizonDays    = 14     // rolling two-week window (well within Apple's 64-request cap)
	votdNotifyIDPrefix       = "uk.co.bibletext.votd."
)

type votdNotifyAuthStatus int

const (
	votdNotifyDenied votdNotifyAuthStatus = iota
	votdNotifyAuthorized
	votdNotifyUnbundled
)

// votdScheduledNotification is one calendar-anchored daily Verse-of-the-Day
// delivery. Carrying the full civil date (Year, Month, Day, Hour, Minute) on
// each non-repeating calendar trigger lets the OS deliver each upcoming day's
// actual rotated passage offline without waking a background daemon or server.
type votdScheduledNotification struct {
	ID       string
	Title    string
	Subtitle string
	Body     string
	Year     int
	Month    int
	Day      int
	Hour     int
	Minute   int
}

type votdNotificationPlatform interface {
	supported() bool
	bundleReady() bool
	installDelegate()
	requestAndApply(items []votdScheduledNotification, done func(votdNotifyAuthStatus))
	refreshIfAuthorized(items []votdScheduledNotification)
	cancelAll()
}

var votdNotifyBackend votdNotificationPlatform = defaultVOTDNotifyPlatform()

// votdNotificationsOffered reports whether Settings should show the Verse of
// the Day daily notification section. Gated behind nextRelease (docs/NEXT.md)
// and shown only on platforms with a real local-notification backend.
func votdNotificationsOffered() bool {
	return nextRelease && votdNotifyBackend != nil && votdNotifyBackend.supported()
}

func votdNotifyEnabled() bool {
	if app := fyne.CurrentApp(); app != nil {
		return app.Preferences().BoolWithFallback(prefVOTDNotifyEnabled, false)
	}
	return false
}

func setVOTDNotifyEnabled(v bool) {
	if app := fyne.CurrentApp(); app != nil {
		app.Preferences().SetBool(prefVOTDNotifyEnabled, v)
	}
}

func clampVOTDNotifyMinutes(m int) int {
	if m < 0 || m >= 24*60 {
		return defaultVOTDNotifyMinutes
	}
	return m
}

func votdNotifyMinutes() int {
	if app := fyne.CurrentApp(); app != nil {
		return clampVOTDNotifyMinutes(app.Preferences().IntWithFallback(prefVOTDNotifyMinutes, defaultVOTDNotifyMinutes))
	}
	return defaultVOTDNotifyMinutes
}

func setVOTDNotifyMinutes(m int) {
	if app := fyne.CurrentApp(); app != nil {
		app.Preferences().SetInt(prefVOTDNotifyMinutes, clampVOTDNotifyMinutes(m))
	}
}

// formatVOTDNotifyTime formats minutes-from-midnight as "8:00 AM" / "8:30 PM".
func formatVOTDNotifyTime(minutes int) string {
	minutes = clampVOTDNotifyMinutes(minutes)
	h24, min := minutes/60, minutes%60
	ampm := "AM"
	if h24 >= 12 {
		ampm = "PM"
	}
	h12 := h24 % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%d:%02d %s", h12, min, ampm)
}

// parseVOTDNotifyTime parses a "8:00 AM" / "8:30 PM" choice back into minutes.
func parseVOTDNotifyTime(label string) (int, bool) {
	var h12, min int
	var ampm string
	n, err := fmt.Sscanf(strings.TrimSpace(label), "%d:%d %s", &h12, &min, &ampm)
	if err != nil || n != 3 || h12 < 1 || h12 > 12 || min < 0 || min >= 60 {
		return 0, false
	}
	ampm = strings.ToUpper(ampm)
	if ampm != "AM" && ampm != "PM" {
		return 0, false
	}
	h24 := h12 % 12
	if ampm == "PM" {
		h24 += 12
	}
	return h24*60 + min, true
}

// votdNotifyTimeChoices lists half-hour delivery slots from 5:00 AM to 10:00 PM.
func votdNotifyTimeChoices() []string {
	var out []string
	for m := 5 * 60; m <= 22*60; m += 30 {
		out = append(out, formatVOTDNotifyTime(m))
	}
	return out
}

func votdNotificationSubtitle(state *AppState, d dayVerse) string {
	ref := d.reference()
	if state != nil {
		if abbrev := strings.TrimSpace(state.currentVersion().Abbrev); abbrev != "" {
			return fmt.Sprintf("%s (%s)", ref, abbrev)
		}
	}
	return ref
}

// votdNotificationBody formats a passage for an OS notification banner: verse
// lines collapsed cleanly into flowing prose, mid-sentence fragments framed
// with Bluebook spaced periods, and orphan speech marks balanced.
func votdNotificationBody(d dayVerse) string {
	collapsed := strings.Join(strings.Fields(d.text()), " ")
	if collapsed == "" {
		return ""
	}
	return balanceCardMarks(fragmentFrame(collapsed))
}

// buildVOTDNotificationPlan builds the next votdNotifyHorizonDays daily
// notifications from now in the reader's local civil time zone. If today's
// chosen time is still ahead of now, day 0 is today; otherwise day 0 is tomorrow.
func buildVOTDNotificationPlan(state *AppState, now time.Time, minutes int) []votdScheduledNotification {
	if state == nil || state.Bible == nil {
		return nil
	}
	minutes = clampVOTDNotifyMinutes(minutes)
	hour, min := minutes/60, minutes%60

	local := now.In(time.Local)
	loc := local.Location()
	y, m, d := local.Date()
	todayFire := time.Date(y, m, d, hour, min, 0, 0, loc)
	startOffset := 0
	if !local.Before(todayFire) {
		startOffset = 1
	}

	out := make([]votdScheduledNotification, 0, votdNotifyHorizonDays)
	for i := 0; i < votdNotifyHorizonDays; i++ {
		target := time.Date(y, m, d+startOffset+i, hour, min, 0, 0, loc)
		ty, tm, td := target.Date()
		dv, ok := verseOfTheDayAt(state, verseOfDayNumber(target))
		if !ok {
			continue
		}
		body := votdNotificationBody(dv)
		if body == "" {
			continue
		}
		out = append(out, votdScheduledNotification{
			ID:       fmt.Sprintf("%s%04d-%02d-%02d", votdNotifyIDPrefix, ty, int(tm), td),
			Title:    "Verse of the day",
			Subtitle: votdNotificationSubtitle(state, dv),
			Body:     body,
			Year:     ty,
			Month:    int(tm),
			Day:      td,
			Hour:     hour,
			Minute:   min,
		})
	}
	return out
}

// installVOTDNotificationsAtLaunch wires the OS notification-response delegate
// early at launch when daily notifications are enabled behind nextRelease, so a
// cold-start tap on a delivered notification reaches the app. Readers who have
// never opted in do not wake the notification center at all.
func installVOTDNotificationsAtLaunch() {
	if !votdNotificationsOffered() || !votdNotifyEnabled() {
		return
	}
	votdNotifyBackend.installDelegate()
}

// syncVOTDNotifications silently tops up the rolling 14-day schedule when daily
// notifications are enabled and already authorized (launch, foreground return,
// and translation switch). Never prompts for permission on its own.
func syncVOTDNotifications(state *AppState) {
	if !votdNotificationsOffered() || !votdNotifyEnabled() || state == nil || state.Bible == nil {
		return
	}
	votdNotifyBackend.installDelegate()
	plan := buildVOTDNotificationPlan(state, verseOfDayNow(), votdNotifyMinutes())
	if len(plan) == 0 {
		return
	}
	votdNotifyBackend.refreshIfAuthorized(plan)
}

// enableVOTDNotificationsInteractive requests OS notification permission when
// the reader turns on Daily verse notification (or changes the delivery time
// while enabled) and installs the rolling 14-day schedule.
func enableVOTDNotificationsInteractive(state *AppState, onResult func(votdNotifyAuthStatus)) {
	if !votdNotificationsOffered() {
		if onResult != nil {
			onResult(votdNotifyDenied)
		}
		return
	}
	if !votdNotifyBackend.bundleReady() {
		setVOTDNotifyEnabled(false)
		if onResult != nil {
			onResult(votdNotifyUnbundled)
		}
		return
	}
	votdNotifyBackend.installDelegate()
	var plan []votdScheduledNotification
	if state != nil && state.Bible != nil {
		plan = buildVOTDNotificationPlan(state, verseOfDayNow(), votdNotifyMinutes())
	}
	votdNotifyBackend.requestAndApply(plan, func(status votdNotifyAuthStatus) {
		fyne.Do(func() {
			if status == votdNotifyAuthorized {
				setVOTDNotifyEnabled(true)
			} else {
				setVOTDNotifyEnabled(false)
			}
			if onResult != nil {
				onResult(status)
			}
		})
	})
}

func disableVOTDNotifications() {
	setVOTDNotifyEnabled(false)
	if votdNotificationsOffered() {
		votdNotifyBackend.cancelAll()
	}
}

type votdNotificationDate struct {
	Year, Month, Day int
}

var (
	votdTapMu      sync.Mutex
	pendingVOTDTap *votdNotificationDate
)

func openVOTDForNotificationDate(state *AppState, dt votdNotificationDate) {
	if state == nil || state.Bible == nil || state.window == nil {
		return
	}
	if state.dismissSheet != nil {
		state.dismissSheet()
	}
	var (
		dv dayVerse
		ok bool
	)
	if dt.Year > 0 && dt.Month >= 1 && dt.Month <= 12 && dt.Day >= 1 && dt.Day <= 31 {
		t := time.Date(dt.Year, time.Month(dt.Month), dt.Day, 12, 0, 0, 0, time.Local)
		dv, ok = verseOfTheDayAt(state, verseOfDayNumber(t))
	}
	if !ok {
		dv, ok = verseOfTheDay(state)
	}
	if ok {
		showVerseOfDayCard(state, dv)
	}
}

// deliverVOTDNotificationTap handles a user tap on a delivered Verse of the Day
// notification on warm or cold start.
func deliverVOTDNotificationTap(year, month, day int) {
	if !nextRelease {
		return
	}
	target := votdNotificationDate{Year: year, Month: month, Day: day}
	state := activeAIState
	if state == nil || state.loadPhase != loadReady {
		votdTapMu.Lock()
		pendingVOTDTap = &target
		votdTapMu.Unlock()
		return
	}
	fyne.Do(func() {
		if state.loadPhase != loadReady {
			votdTapMu.Lock()
			pendingVOTDTap = &target
			votdTapMu.Unlock()
			return
		}
		openVOTDForNotificationDate(state, target)
	})
}

// consumePendingVOTDNotification opens a cold-start Verse of the Day
// notification once the Bible has finished loading, unless a shared link took
// precedence during the same startup.
func consumePendingVOTDNotification(state *AppState) {
	votdTapMu.Lock()
	target := pendingVOTDTap
	pendingVOTDTap = nil
	votdTapMu.Unlock()
	if target == nil || !nextRelease || state == nil || state.loadPhase != loadReady {
		return
	}
	if state.pendingLink != nil || state.pendingLinkVersion != "" {
		return
	}
	openVOTDForNotificationDate(state, *target)
}
