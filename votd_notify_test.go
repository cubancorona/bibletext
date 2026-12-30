package bibletext

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

type fakeVOTDNotifyBackend struct {
	isSupported    bool
	isBundleReady  bool
	authStatus     votdNotifyAuthStatus
	delegates      int
	requestCalls   int
	refreshCalls   int
	cancelCalls    int
	lastPlanned    []votdScheduledNotification
}

func (f *fakeVOTDNotifyBackend) supported() bool   { return f.isSupported }
func (f *fakeVOTDNotifyBackend) bundleReady() bool { return f.isBundleReady }
func (f *fakeVOTDNotifyBackend) installDelegate()  { f.delegates++ }
func (f *fakeVOTDNotifyBackend) requestAndApply(items []votdScheduledNotification, done func(votdNotifyAuthStatus)) {
	f.requestCalls++
	if f.authStatus == votdNotifyAuthorized {
		f.lastPlanned = append([]votdScheduledNotification(nil), items...)
	}
	if done != nil {
		done(f.authStatus)
	}
}
func (f *fakeVOTDNotifyBackend) refreshIfAuthorized(items []votdScheduledNotification) {
	f.refreshCalls++
	if f.authStatus == votdNotifyAuthorized {
		f.lastPlanned = append([]votdScheduledNotification(nil), items...)
	}
}
func (f *fakeVOTDNotifyBackend) cancelAll() {
	f.cancelCalls++
	f.lastPlanned = nil
}

func votdNotifyFixtureState() *AppState {
	bd := &BibleData{
		Books: []string{"John", "Romans"},
		Verses: map[string]map[int][]Verse{
			"John": {
				3: {
					{BookName: "John", Chapter: 3, Verse: 16, Text: "For God so loved the world, that he gave his only born Son."},
					{BookName: "John", Chapter: 3, Verse: 17, Text: "For God didn’t send his Son into the world to judge the world."},
				},
				14: {
					{BookName: "John", Chapter: 14, Verse: 6, Text: "Jesus said to him, “I am the way, the truth, and the life."},
				},
			},
			"Romans": {
				3: {
					{BookName: "Romans", Chapter: 3, Verse: 23, Text: "for all have sinned, and fall short of the glory of God;"},
					{BookName: "Romans", Chapter: 3, Verse: 24, Text: "being justified freely by his grace"},
				},
			},
		},
	}
	return &AppState{
		CurrentVersion: "web",
		Bible:          bd,
		loadPhase:      loadReady,
	}
}

func TestVOTDNotificationTimeRoundTrip(t *testing.T) {
	for _, label := range votdNotifyTimeChoices() {
		mins, ok := parseVOTDNotifyTime(label)
		if !ok {
			t.Fatalf("parseVOTDNotifyTime(%q) failed", label)
		}
		if got := formatVOTDNotifyTime(mins); got != label {
			t.Fatalf("round-trip %q -> %d -> %q", label, mins, got)
		}
	}
	if got := formatVOTDNotifyTime(defaultVOTDNotifyMinutes); got != "8:00 AM" {
		t.Fatalf("default time = %q, want 8:00 AM", got)
	}
}

func TestVOTDNotificationPlanUsesCivilDatesAndBluebookEllipses(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	prevLocal := time.Local
	time.Local = london
	t.Cleanup(func() { time.Local = prevLocal })

	st := votdNotifyFixtureState()

	// Before 8:00 AM on the spring DST change weekend (Saturday 28 March 2026):
	// day 0 is today (28 March), day 1 is Sunday 29 March (BST clock jump), and
	// all 14 consecutive civil dates are distinct with zero skipped or repeated dates.
	morning := time.Date(2026, time.March, 28, 7, 15, 0, 0, london)
	plan := buildVOTDNotificationPlan(st, morning, 8*60+30)
	if len(plan) != votdNotifyHorizonDays {
		t.Fatalf("plan length = %d, want %d", len(plan), votdNotifyHorizonDays)
	}
	if plan[0].Year != 2026 || plan[0].Month != 3 || plan[0].Day != 28 || plan[0].Hour != 8 || plan[0].Minute != 30 {
		t.Fatalf("first morning slot = %+v, want 2026-03-28 08:30", plan[0])
	}
	if plan[1].Year != 2026 || plan[1].Month != 3 || plan[1].Day != 29 {
		t.Fatalf("second slot across spring DST = %+v, want 2026-03-29", plan[1])
	}
	for i := 0; i < len(plan); i++ {
		if strings.Contains(plan[i].Body, "…") {
			t.Errorf("slot %d (%s) uses single-glyph ellipsis instead of Bluebook spaced periods: %q",
				i, plan[i].ID, plan[i].Body)
		}
		if !strings.HasSuffix(plan[i].Subtitle, "(WEB)") {
			t.Errorf("slot %d subtitle %q missing translation abbreviation", i, plan[i].Subtitle)
		}
		if i > 0 {
			prev := time.Date(plan[i-1].Year, time.Month(plan[i-1].Month), plan[i-1].Day, 12, 0, 0, 0, time.UTC)
			curr := time.Date(plan[i].Year, time.Month(plan[i].Month), plan[i].Day, 12, 0, 0, 0, time.UTC)
			if verseOfDayNumber(curr)-verseOfDayNumber(prev) != 1 {
				t.Errorf("non-consecutive civil dates between %s and %s", plan[i-1].ID, plan[i].ID)
			}
		}
	}

	// After 8:30 AM on the same day: day 0 advances to tomorrow (29 March).
	evening := time.Date(2026, time.March, 28, 21, 0, 0, 0, london)
	afterPlan := buildVOTDNotificationPlan(st, evening, 8*60+30)
	if len(afterPlan) != votdNotifyHorizonDays || afterPlan[0].Day != 29 {
		t.Fatalf("evening plan first day = %+v, want 2026-03-29", afterPlan[0])
	}

	// Notification body framing balances orphan quotes and frames mid-sentence fragments with spaced periods.
	frag := dayVerse{
		Book: "Romans", Chapter: 3, Lo: 23, Hi: 23,
		Verses: []Verse{{BookName: "Romans", Chapter: 3, Verse: 23, Text: "for all have sinned, and fall short of the glory of God;"}},
	}
	if got, want := votdNotificationBody(frag), ". . . for all have sinned, and fall short of the glory of God . . ."; got != want {
		t.Errorf("votdNotificationBody(frag) = %q, want %q", got, want)
	}
	speech := dayVerse{
		Book: "John", Chapter: 14, Lo: 6, Hi: 6,
		Verses: []Verse{{BookName: "John", Chapter: 14, Verse: 6, Text: "“I am the way, the truth, and the life."}},
	}
	if got, want := votdNotificationBody(speech), "“I am the way, the truth, and the life.”"; got != want {
		t.Errorf("votdNotificationBody(speech) = %q, want %q", got, want)
	}
}

func TestVOTDNotificationSettingsAndTapFlow(t *testing.T) {
	th := coverApp(t, false)

	fake := &fakeVOTDNotifyBackend{
		isSupported:   true,
		isBundleReady: true,
		authStatus:    votdNotifyAuthorized,
	}
	prevBackend := votdNotifyBackend
	votdNotifyBackend = fake
	t.Cleanup(func() { votdNotifyBackend = prevBackend })

	if got := votdNotificationsOffered(); got != nextRelease {
		t.Fatalf("votdNotificationsOffered() = %v, want nextRelease (%v)", got, nextRelease)
	}

	st := votdNotifyFixtureState()
	win := test.NewWindow(widget.NewLabel("Reading"))
	t.Cleanup(win.Close)
	win.Resize(fyne.NewSize(900, 760))
	st.app = fyne.CurrentApp()
	st.window = win
	st.theme = th
	st.aiKeys = newKeyStoreWith(newFakePrefs())
	votdSynchronousRemeasure(t)

	prevActive := activeAIState
	activeAIState = st
	t.Cleanup(func() { activeAIState = prevActive })

	showAISettings(st)
	overlays := win.Canvas().Overlays().List()
	if len(overlays) == 0 {
		t.Fatal("Settings sheet did not open")
	}
	sheet := overlays[len(overlays)-1]

	hasSection := false
	var check *wrapCheck
	walkTree(sheet, func(o fyne.CanvasObject) {
		if tx, ok := o.(*canvas.Text); ok && tx.Text == "VERSE OF THE DAY" {
			hasSection = true
		}
		if c, ok := o.(*wrapCheck); ok && c.Text == "Daily verse notification" {
			check = c
		}
	})

	if !nextRelease {
		if hasSection || check != nil {
			t.Fatal("shipping build (!next) must not expose VERSE OF THE DAY notification settings")
		}
		deliverVOTDNotificationTap(2026, 12, 14)
		if len(win.Canvas().Overlays().List()) != len(overlays) {
			t.Fatal("shipping build (!next) must ignore VOTD notification tap callbacks")
		}
		return
	}

	if !hasSection || check == nil {
		t.Fatal("next build must expose VERSE OF THE DAY daily notification toggle in Settings")
	}
	if check.Checked || fake.requestCalls != 0 {
		t.Fatal("daily verse notification must be opt-in (off by default with zero permission requests)")
	}

	// Opting in requests authorization and schedules the 14-day calendar window.
	check.SetChecked(true)
	if !votdNotifyEnabled() || fake.requestCalls != 1 || len(fake.lastPlanned) != votdNotifyHorizonDays {
		t.Fatalf("opting in failed: enabled=%v requests=%d planned=%d",
			votdNotifyEnabled(), fake.requestCalls, len(fake.lastPlanned))
	}

	// If OS permission is later denied, toggling on rolls back cleanly and shows the System Settings note.
	check.SetChecked(false)
	if votdNotifyEnabled() || fake.cancelCalls != 1 {
		t.Fatalf("disabling did not cancel pending notifications: enabled=%v cancels=%d",
			votdNotifyEnabled(), fake.cancelCalls)
	}
	fake.authStatus = votdNotifyDenied
	check.SetChecked(true)
	if check.Checked || votdNotifyEnabled() {
		t.Fatal("denied permission left Daily verse notification checked")
	}
	if !treeHasText(sheet, "Notifications are turned off for BibleText in System Settings.") {
		t.Fatal("denied permission did not display System Settings explanation")
	}

	// Tapping a delivered notification opens the Verse of the Day card for that civil date.
	if st.dismissSheet != nil {
		st.dismissSheet()
	}
	deliverVOTDNotificationTap(2026, 12, 14)
	top := win.Canvas().Overlays().Top()
	if top == nil || !treeHasText(top, "Verse of the day") {
		t.Fatal("tapping a delivered VOTD notification did not open the Verse of the day card")
	}
}
