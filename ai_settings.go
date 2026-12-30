package bibletext

// The AI settings sheet (bring-your-own-key). It stays deliberately calm: choose
// one assistant, see and edit just that assistant's key, test it, save. The key
// area swaps to whichever provider is selected, so there's never a wall of four
// password fields. Reachable any time from the header gear, including after a key
// is already set. Keys live in the on-device key store (ai_keystore.go).

import (
	"context"
	"fmt"
	"image/color"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// settingsTapOutsideCloses gates the sheet's tap-anywhere-outside dismissal.
// The choice is deliberate: accidental closes while scrolling outweighed
// the convenience, so the sheet is MODAL for now — the ✕ is the close verb,
// and a tap or drag that misses the card does nothing. The whole outside-tap
// arrangement stays behind this constant, one flip from returning: the
// non-modal popup, the innerSize/fitSheet dance that keeps Fyne's
// isInsideContent boundary honest, and the watchdog that catches Fyne's
// built-in outside-tap Hide (which never calls done()). The watchdog itself
// still runs in both modes — a rebuild's drain also closes the popup without
// done(), whichever kind it is.
const settingsTapOutsideCloses = false

// aiKeyTestRun is Test key's request, a seam like aiSearchGenerate so a host
// test can hold it and watch the wait it shows.
var aiKeyTestRun = func(ctx context.Context, info providerInfo, store *keyStore, key string) error {
	_, err := info.New(store, key).generate(ctx, "Reply with the single word: OK")
	return err
}

// aiSettingsListModels is the model picker's live list, fetched whenever the
// key area renders with a key; a seam, so a host test can open the sheet with
// a key saved and reach no provider.
var aiSettingsListModels = func(ctx context.Context, info providerInfo, key string) ([]discoveredModel, error) {
	return info.ListModels(ctx, key)
}

// showAISettings opens the sheet as the reader opens it. A Test key line a
// closed sheet showed is forgotten first, so the sheet never opens on a stale
// verdict; the light/dark reopen calls openAISettings directly and keeps it
// (key_test_progress.go).
func showAISettings(state *AppState) {
	forgetKeyTests(state)
	openAISettings(state)
}

// openAISettings builds and shows the sheet, and registers itself as the
// sheet's reopen.
func openAISettings(state *AppState) {
	if state == nil || state.window == nil {
		return
	}
	cnv := state.window.Canvas()
	if cnv == nil {
		return
	}
	pal := state.pal()
	store := state.keys()

	// The only sheet controls that affect the reading pane are the red-letter
	// toggle, the text-size choice and the footnotes toggle. Capture them now
	// so closing the sheet re-renders ONLY when one actually changed —
	// refreshing unconditionally rebuilds the reading pane (re-pinning the
	// native text overlay) and flickers the screen for an AI-key-only change.
	redLetterAtOpen := redLetterEnabled()
	textSizeAtOpen := readingTextSizeID()
	footnotesAtOpen := footnotesEnabled()
	// Choosing "None" (or leaving it) changes which whole surfaces exist — the
	// Search-tab Find toggle, the native selection menus — so closing the sheet
	// after that change rebuilds the window rather than just re-rendering verses.
	aiOnAtOpen := store.aiEnabled()
	// Whether AI is USABLE — an assistant is selected AND its key is present.
	// aiEnabled alone misses the common case: a provider is already selected
	// (Gemini is the default) but has no key, so Find shows "Find needs your
	// own AI key"; pasting a key, or switching to a provider that already has
	// one, leaves aiEnabled unchanged and used to leave that stale panel up
	// until the reader navigated away and back.
	aiKeyAtOpen := hasAIKey(state)
	// The notes switch changes surface EXISTENCE the same way the assistant
	// choice does: the sidebar/Search-tab mode row gates its notes bubble on
	// notesFeatureOn at BUILD time, and searchModeOf validates a leftover Notes
	// mode against the switch — so flipping it needs the same close-out rebuild
	// the AI radio gets, or the dead "Search your notes…" field and the lit
	// bubble sit over keyword results until a tab switch happens to rebuild.
	notesOnAtOpen := notesFeatureOn(state)
	// If a full rebuild happens while the sheet is open (theme-variant flip,
	// tablet rotation), the new window was already built from live prefs —
	// done()'s own delta rebuild/refresh would be a duplicate window swap.
	rebuildGenAtOpen := windowRebuildGen

	if state.hideReadingOverlay != nil {
		state.hideReadingOverlay()
	}
	restore := func() {
		if state.showReadingOverlay != nil {
			state.showReadingOverlay()
		}
	}

	providers := aiProviders()
	nameToID := map[string]string{}
	idToName := map[string]string{}
	// "None" leads the assistant picker: choosing it turns every AI feature off
	// (no Study-with-AI selection menu, no Find search, no key fields) while
	// keeping any saved keys, so picking a provider again restores the old setup.
	const noAssistantName = "None"
	names := make([]string, 0, len(providers)+1)
	names = append(names, noAssistantName)
	for _, p := range providers {
		names = append(names, p.Name)
		nameToID[p.Name] = p.ID
		idToName[p.ID] = p.Name
	}

	// fitSheet re-measures and re-sizes the sheet; assigned once the popup exists
	// (see the sizing block at the end of this function). Declared this early so
	// the key rows built below can ask for it when their status line changes
	// height.
	var popup *widget.PopUp
	var fitSheet func()
	closed := false

	// keyArea shows only the selected provider's key + status; it rebuilds when the
	// picker changes. Everything auto-saves straight to the on-device store — there
	// is no Save/Cancel — so there's no pending-edits buffer to flush.
	keyArea := container.NewStack()
	// renderGen invalidates in-flight async work (the model-list fetch) when the
	// key area re-renders for another provider — a slow response for Gemini must
	// never repopulate the dropdown now showing Anthropic.
	renderGen := 0
	var renderKey func(id string)
	renderKey = func(id string) {
		info, ok := providerByID(id)
		if !ok {
			return
		}
		renderGen++
		gen := renderGen
		// Assigned below with the model dropdown; the key field calls it so
		// pasting a key populates the model list immediately.
		var fetchModels func()

		// The "Get a key" link rides the status row, right-aligned — the same
		// place it sits in the Translations section. The field itself is a
		// settingsRow ("Key | field"), so its label comes from geometry, not
		// font styling.
		var link fyne.CanvasObject = layout.NewSpacer()
		if u, err := url.Parse(info.KeyURL); err == nil {
			link = newOutboundLink("Get a key", u)
		}

		entry := widget.NewPasswordEntry()
		entry.SetPlaceHolder("Paste your " + info.Name + " key")
		entry.SetText(store.apiKey(id))

		// status + the Clear button are kept in step with what's in the field and
		// what's saved by refreshStatus (defined below, once the button exists).
		// A statusLine rather than a canvas.Text: it breaks between words
		// where the row is narrower than the text (status_line.go).
		status := newStatusLine(12)

		// THE SAME STATUS VOICE THE API.BIBLE KEY USES (bible_key_settings.go).
		// This was a plain Label, which renders at BODY size, so the identical
		// event — a key was tested and works — appeared in two different sizes
		// and two different wordings in one sheet, a few hundred points apart,
		// which reads as a mismatch with both on screen at once. A test result
		// is a status, not a headline, and both now say so the same way.
		result := widget.NewRichText()
		result.Wrapping = fyne.TextWrapWord
		result.Hide()
		resultExtras := container.NewVBox()
		resultExtras.Hide()
		var runKeyTest func(aiSpeedChoice)
		// Assigned with the Model row below: it re-reads the store's model
		// choice into the row after a change made outside the picker.
		var syncModelChoice func()
		setResult := func(text string) {
			result.Segments = []widget.RichTextSegment{&widget.TextSegment{
				Text:  text,
				Style: widget.RichTextStyle{SizeName: theme.SizeNameCaptionText},
			}}
			result.Refresh()
		}
		// The test's wait: "Testing…", and under it, once the request has
		// said, the model it is sending to (ai_model_in_use.go) — a model the
		// resolver may have had to replace, which the picker above cannot
		// know yet — muted, like the model caption.
		setTesting := func(m aiModelInUse) {
			resultExtras.Hide()
			segs := []widget.RichTextSegment{&widget.TextSegment{
				Text:  "Testing…",
				Style: widget.RichTextStyle{SizeName: theme.SizeNameCaptionText},
			}}
			if l := m.label(); l != "" {
				segs = append(segs, &widget.TextSegment{
					Text:  l,
					Style: widget.RichTextStyle{SizeName: theme.SizeNameCaptionText, ColorName: colorNameMuted},
				})
			}
			result.Segments = segs
			result.Refresh()
		}
		// The line is painted from the test's progress on state
		// (key_test_progress.go), so a sheet a light/dark reopen brings back
		// shows the wait of a test still running and the verdict of one that
		// landed meanwhile, and a test tapped again before the last one
		// answered owns the line: the older test's model and verdict are
		// dropped, not painted over the newer wait. A test of another
		// provider's key is not this row's.
		slot := state.keyTest(keyTestAI)
		var timeoutControl *aiSpeedControl
		slot.attach(func() {
			timeoutControl.close()
			timeoutControl = nil
			resultExtras.Objects = nil
			resultExtras.Hide()
			t := slot.test
			if syncModelChoice != nil {
				syncModelChoice()
			}
			if t == nil || t.provider != info.ID {
				result.Hide()
				return
			}
			result.Show()
			if t.running {
				setTesting(t.model)
			} else {
				text := t.text
				if p := t.failure; p != nil {
					timeoutControl = makeAISpeedControl(state, func(choice aiSpeedChoice) {
						// The action pins the economy model in the store;
						// the Model row on this sheet must show it at once.
						if syncModelChoice != nil {
							syncModelChoice()
						}
						runKeyTest(choice)
					}, true)
					timeoutControl.active = func() bool { return slot.test == t && gen == renderGen && sheetShowing(state, popup) }
					faster := timeoutControl.timeoutSwitch(*p)
					// Read with the offer as this paint finds it, so a
					// timeout names the faster model only beside its action.
					text = "✗ " + p.shown(faster != nil)
					if p.detail != "" {
						resultExtras.Add(aiErrorDetail(*p))
					}
					if link := aiBillingLink(*p); link != nil {
						resultExtras.Add(link)
					}
					if faster != nil {
						resultExtras.Add(faster)
					}
					if len(resultExtras.Objects) != 0 {
						resultExtras.Show()
					}
				}
				setResult(text)
				if fitSheet != nil && resultExtras.Visible() {
					fitSheet()
					fitSheet()
				}
			}
		})
		runKeyTest = func(choice aiSpeedChoice) {
			key := strings.TrimSpace(entry.Text)
			if key == "" {
				slot.begin(info.ID, false, "Paste a key first.")
				return
			}
			t := slot.begin(info.ID, true, "")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), aiProbeBudget)
				defer cancel()
				ctx = withAISpeedChoice(ctx, choice)
				ctx = showAIModelOnUI(ctx, func(m aiModelInUse) { slot.report(t, m) })
				err := aiKeyTestRun(ctx, info, store, key)
				err = withAIErrorProvider(err, info)
				fyne.Do(func() {
					if err != nil {
						slot.finishAIError(t, err)
					} else {
						slot.finish(t, "✓ Key works.\nStudy with AI and Find are ready.")
					}
				})
			}()
		}
		testBtn := widget.NewButtonWithIcon("Test key", theme.MediaPlayIcon(), func() { runKeyTest(aiSpeedChoice{}) })
		// Leading icon + bold label so the action reads as tappable alongside Paste
		// and Clear on the same row.

		// API keys are pasted, not typed — a one-tap Paste avoids fighting the
		// on-screen keyboard (which otherwise covers this field on a phone).
		pasteBtn := widget.NewButtonWithIcon("Paste", theme.ContentPasteIcon(), func() {
			if state.window == nil {
				return
			}
			clip := state.window.Clipboard()
			if clip == nil {
				return
			}
			if v := strings.TrimSpace(clip.Content()); v != "" {
				entry.SetText(v) // fires OnChanged, which auto-saves the key
			}
		})

		// Clear empties the field, which (auto-save) removes the stored key. The X
		// icon makes the intent obvious.
		clearBtn := widget.NewButtonWithIcon("Clear", theme.ContentClearIcon(), func() {
			entry.SetText("") // fires OnChanged → clears the saved key
		})

		saveOK := true
		var refreshStatus func()
		statusRow := newKeyStatusRow(status, func() {
			store.dismissKeyNotRestored(info.ID)
			refreshStatus()
		})
		refreshStatus = func() {
			savedLabel := "✓ Saved on this device."
			if store.keyInSecureStore(info.ID) {
				savedLabel = "✓ Saved in the " + store.secureStoreName() + "."
			}
			var text string
			var col color.Color
			notRestored := false
			if strings.TrimSpace(entry.Text) != "" {
				if saveOK {
					text, col = savedLabel, pal.Accent
				} else {
					text, col = "Couldn't save this key securely. Please try again.", theme.Color(theme.ColorNameError)
				}
				clearBtn.Enable()
			} else if !saveOK {
				// The Clear tapped but the credential-store delete FAILED: say
				// so — a reader who believes a key is gone when it isn't has a
				// false sense of removal.
				text, col = "Couldn't remove the stored key. Please try again.", theme.Color(theme.ColorNameError)
				clearBtn.Enable()
			} else {
				text, col = info.KeyHint, pal.TextMuted
				// A key this field held that a restore did not bring back is
				// said in the place of the hint for getting one (decision 13),
				// until the reader dismisses it with its ✕.
				if store.keyNotRestoredShown(info.ID) {
					text, col = keyNotRestoredLine, pal.Text
					notRestored = true
				}
				clearBtn.Disable()
			}
			// A status that now takes a line more or less changes the
			// sheet's height, and so can the ✕ coming or going; re-measure
			// it, twice for the wrapping reason applyAssistant gives.
			changed := status.set(text, col)
			if statusRow.showClose(notRestored) {
				changed = true
			}
			if changed && fitSheet != nil {
				fitSheet()
				fitSheet()
			}

		}
		// Auto-save: every edit writes straight to the on-device key store. A new
		// key also (re-)fetches the provider's model list for the dropdown below.
		entry.OnChanged = func(s string) {
			saveOK = store.setAPIKey(id, strings.TrimSpace(s))
			refreshStatus()
			if fetchModels != nil {
				fetchModels()
			}
		}
		refreshStatus()

		// Model picker (a dropdown — nothing to mistype). "Recommended" pins
		// nothing: it uses the model currently in effect — the built-in default,
		// or the self-healed replacement if the provider retired it — and keeps
		// healing itself (ai_model_resolve.go). The other choices are the
		// provider's OWN current model list, fetched live with the user's key
		// whenever this area renders or a key is pasted — so new models appear as
		// soon as the provider publishes them, with no app update.
		// Keep the full Recommended model id in the wrapping caption.
		const recommended = "Recommended"
		modelCaption := caption("").(*widget.RichText)

		// Until (or unless) the live list arrives, the choices are Recommended
		// plus any model already pinned, so the control is honest offline too.
		options := []string{recommended}
		selected := recommended
		if ov := store.overrideModel(id); ov != "" {
			options = append(options, ov)
			selected = ov
		}

		// The model control is a button that opens a MODAL picker (title + ✕ +
		// a scrollable list), NOT a raw widget.Select: with ~20 live models the
		// Select's popup fills the entire phone screen, leaving no visible
		// "outside" to tap and no way to back out without picking something
		// on iPhone. The modal matches the app's chapter-picker
		// convention and always shows an explicit close.
		var pickerPop *widget.PopUp
		var refreshModelPicker func()
		modelBtn := newSettingsPickerRow(state, "Model", selected)
		effortBtn := newSettingsPickerRow(state, "Reasoning effort", recommended)
		modelRows := modelSettingsRows(modelBtn, effortBtn)
		rows := modelRows.Layout.(*modelSettingsLayout)
		var liveModels []discoveredModel
		checkedDocs := make(map[string]bool)
		var refreshEffort func()
		refreshEffort = func() {
			prevRowsH := modelRows.MinSize().Height
			model := activeModelFor(store, id)
			target := effortDocumentTarget(store.prefs, id, model, liveModels)
			lookup := lookupEffortDocument
			if target != "" && !checkedDocs[model+"|"+target] && lookup != nil {
				checkedDocs[model+"|"+target] = true
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
					defer cancel()
					doc := lookup(ctx, id, target)
					fyne.Do(func() {
						if closed || renderGen != gen || doc.Levels == nil ||
							effortDocumentTarget(store.prefs, id, model, liveModels) != target {
							return
						}
						doc.save(store.prefs, id, model, target)
						if activeModelFor(store, id) == model {
							refreshEffort()
						}
					})
				}()
			}
			levels := modelEffortChoices(store.prefs, id, model)
			show := len(levels) != 0
			rows.effortLabel.SetText(effortSettingLabel(levels))
			changed := show != rows.effort.Visible()
			savedEffort := aiReasoningEffort(store.prefs, id, model)
			if show {
				rows.effort.Show()
				rows.effortLabel.Show()
				effortBtn.SetText(effortDisplayName(savedEffort))
			} else {
				rows.effort.Hide()
				rows.effortLabel.Hide()
			}
			effectiveDefault := store.resolvedModel(id)
			if effectiveDefault == "" {
				effectiveDefault = info.Model
			}
			cat := readEffortCatalog(store.prefs, id)
			defLvls := modelEffortChoices(store.prefs, id, effectiveDefault)
			defEff := verifiedDefaultEffort(store.prefs, id, effectiveDefault, cat, defLvls)
			actEff := verifiedDefaultEffort(store.prefs, id, model, cat, levels)
			segment := modelCaption.Segments[0].(*widget.TextSegment)
			note := modelRecommendedCaption(effectiveDefault, model, savedEffort, defEff, actEff)
			if segment.Text != note {
				segment.Text = note
				modelCaption.Refresh()
				changed = true
			}
			modelRows.Refresh()
			if (changed || modelRows.MinSize().Height != prevRowsH) && fitSheet != nil {
				fitSheet()
				fitSheet()
			}
		}

		applyChoice := func(sel string) {
			if sel == recommended {
				store.setOverrideModel(id, "")
			} else if sel != "" {
				store.setOverrideModel(id, sel)
			}
			selected = sel
			modelBtn.SetText(sel)
			refreshEffort()
		}
		// A model pinned outside the picker (the Test key verdict's
		// faster-model action) is read back from the store: the row shows
		// it, and the picker offers it even before the live list lands.
		syncModelChoice = func() {
			sel := recommended
			if ov := store.overrideModel(id); ov != "" {
				sel = ov
				if !containsExact(options, ov) {
					options = append(options, ov)
				}
			}
			selected = sel
			modelBtn.SetText(sel)
			refreshEffort()
			if refreshModelPicker != nil {
				refreshModelPicker()
			}
		}
		closePicker := func() {
			if pickerPop != nil {
				pickerPop.Hide()
				pickerPop = nil
			}
			refreshModelPicker = nil
		}
		openPicker := func(name string, choices func() []string, current func() string, choose func(string)) {
			const rowHeight = 44 // touch-sized rows, like the mobile book list
			list := widget.NewList(
				func() int { return len(choices()) },
				func() fyne.CanvasObject {
					l := canvas.NewText("", pal.Text)
					l.TextSize = 14
					check := widget.NewIcon(theme.NewPrimaryThemedResource(theme.ConfirmIcon()))
					check.Hide()
					textCell := container.New(&pickerItemTextLayout{text: l, check: check}, l)
					row := container.NewBorder(nil, nil, nil, container.NewCenter(check), textCell)
					// A uniformly sized template lets the list find visible rows
					// directly even for accounts with hundreds of models.
					return container.NewPadded(row, spacer(rowHeight-2*theme.Padding()))
				},
				func(i widget.ListItemID, o fyne.CanvasObject) {
					if i < 0 || i >= len(choices()) {
						return
					}
					row := o.(*fyne.Container).Objects[0].(*fyne.Container)
					textCell := row.Objects[0].(*fyne.Container)
					lay := textCell.Layout.(*pickerItemTextLayout)
					l := textCell.Objects[0].(*canvas.Text)
					check := row.Objects[1].(*fyne.Container).Objects[0].(*widget.Icon)
					lay.full = choices()[i]
					if choices()[i] == current() {
						l.Color = pal.Accent
						l.TextStyle = fyne.TextStyle{Bold: true}
						check.Show()
					} else {
						l.Color = pal.Text
						l.TextStyle = fyne.TextStyle{}
						check.Hide()
					}
					lay.Layout(textCell.Objects, textCell.Size())
					l.Refresh()
					row.Refresh()
				})
			list.OnSelected = func(i widget.ListItemID) {
				if i < 0 || i >= len(choices()) {
					return
				}
				choose(choices()[i])
				closePicker()
			}
			title := canvas.NewText(name, pal.Text)
			title.TextSize = 18
			title.TextStyle = fyne.TextStyle{Bold: true}
			x := widget.NewButtonWithIcon("", theme.CancelIcon(), closePicker)
			x.Importance = widget.LowImportance
			hdr := container.NewVBox(container.NewBorder(nil, nil, container.NewCenter(title), x), widget.NewSeparator())
			card := surface(container.NewBorder(hdr, nil, nil, nil, list), pal.SurfaceAlt, pal.Border, fyne.Size{})

			pickerPop = widget.NewModalPopUp(card, cnv)
			pickerPop.Show()
			// Size to the content but ALWAYS leave a margin, so it reads as a
			// sheet floating over the settings — never a full-screen takeover.
			// On a desktop window it is also kept below the header with the
			// gap every desktop sheet keeps (headerClearance): capped by the
			// margin alone, a list too long for the window centred to a top
			// edge 70pt down, inside the header, at every window height. It is
			// sized again when the window changes size, as Settings under it
			// is (sheet_refit.go).
			pop := pickerPop
			fitPicker := func() {
				cs := cnv.Size()
				w := min(cs.Width-48, 420)
				// The list reports only its minimum viewport. Replace that with
				// the height of all rows and the gaps Fyne places between them.
				n := list.Length()
				gap := list.Theme().Size(theme.SizeNamePadding)
				fullList := float32(n)*list.CreateItem().MinSize().Height + float32(max(0, n-1))*gap
				whole := pop.MinSize().Height - list.MinSize().Height + fullList
				h := min(sheetMostHeight(state, cnv)-2*sheetBottomMargin, whole)
				h = clearOfHeader(h, cs.Height, headerClearance(state))
				pop.Resize(fyne.NewSize(w, h))
				coverHeaderUnlessClear(state, pop, whole)
			}
			fitPicker()
			if name == "Model" {
				refreshModelPicker = func() {
					list.Refresh()
					fitPicker()
				}
			}
			registerSheetRefit(state, pop, fitPicker)
			for i, o := range choices() {
				if o == current() {
					list.ScrollTo(widget.ListItemID(i))
					break
				}
			}
		}

		modelBtn.OnTapped = func() {
			openPicker("Model", func() []string { return options }, func() string { return selected }, applyChoice)
		}
		effortBtn.OnTapped = func() {
			model := activeModelFor(store, id)
			levels := modelEffortChoices(store.prefs, id, model)
			if len(levels) == 0 {
				refreshEffort()
				return
			}
			choices := []string{recommended}
			values := map[string]string{recommended: ""}
			for _, level := range levels {
				label := effortDisplayName(level)
				choices = append(choices, label)
				values[label] = level
			}
			current := func() string { return effortDisplayName(aiReasoningEffort(store.prefs, id, model)) }
			openPicker(effortSettingLabel(levels), func() []string { return choices }, current, func(choice string) {
				if value, ok := values[choice]; ok && activeModelFor(store, id) == model {
					setAIReasoningEffort(store.prefs, id, model, value)
					if state.aiSearchChoice.provider == id && state.aiSearchChoice.model == model {
						state.aiSearchChoice = aiSpeedChoice{}
					}
				}
				refreshEffort()
			})
		}
		refreshEffort()

		// fetchModels populates the dropdown from the provider's live list. Guards:
		//   • fetchedKey — only refetch when the key CHANGES (set on success, and
		//     reset on failure so a transient blip/rate-limit doesn't latch the
		//     dropdown to [Recommended] with no retry);
		//   • fetchSeq — only the most recently STARTED fetch may apply, so a slow
		//     response for an old key can't overwrite a newer key's list;
		//   • gen — a fetch for a different provider render never applies.
		// A short debounce coalesces the per-keystroke burst when a key is typed
		// (rather than pasted), so we don't fire dozens of doomed partial-key
		// requests that could trip the provider's rate limit.
		fetchedKey, fetchSeq := "", 0
		var debounce *time.Timer
		doFetch := func() {
			key := strings.TrimSpace(providerAPIKey(store, id))
			if key == "" || info.ListModels == nil || key == fetchedKey {
				return
			}
			fetchSeq++
			seq := fetchSeq
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), aiProbeBudget)
				defer cancel()
				models, err := aiSettingsListModels(ctx, info, key)
				ids := dropdownModelIDs(models, info.ExtraModelExclude, modelFamilyOf(info.Model))
				fyne.Do(func() {
					if closed || gen != renderGen || seq != fetchSeq || key != strings.TrimSpace(providerAPIKey(store, id)) {
						return // superseded by a newer render or a newer fetch
					}
					if err != nil || len(ids) == 0 {
						fetchedKey = "" // let the next paste/keystroke retry
						return
					}
					fetchedKey = key
					liveModels = models
					checkedDocs = make(map[string]bool)
					rememberModelEfforts(store.prefs, id, models)
					opts := []string{recommended}
					cur := store.overrideModel(id)
					if cur != "" && !containsExact(ids, cur) {
						opts = append(opts, cur) // a pin the provider no longer lists stays visible
					}
					opts = append(opts, ids...)
					options = opts
					syncModelChoice()
				})
			}()
		}
		fetchModels = func() {
			if debounce != nil {
				debounce.Stop()
			}
			debounce = time.AfterFunc(400*time.Millisecond, func() { fyne.Do(doFetch) })
		}
		doFetch() // initial populate immediately (no key change to debounce)

		keyArea.Objects = []fyne.CanvasObject{
			container.NewVBox(
				widget.NewSeparator(),
				// Named, not a bare "Key": once the provider list has scrolled
				// away the row must still say WHOSE key this is.
				// The link rides THIS row, top-right of the box — "Get a key" is
				// what you need BEFORE you have one, so it belongs at the start
				// of the section rather than below the field, the buttons and
				// the status. It also stops it competing with the status line,
				// whose text varies with state.
				container.NewBorder(nil, nil, container.NewCenter(widget.NewLabel(providerKeyLabel(info))), link),
				// The field gets its OWN full-width line under that label: an API
				// key is long, and sharing a row with the label left it a stub.
				inputFrame(withCaret(state, entry), pal.Border),
				// Paste + Clear + Test on one row; the result label gets its OWN
				// full-width row below. It must NOT share the row as a Border
				// center: on a phone the three buttons leave only a sliver of
				// width, and a word-wrapped label in that sliver wraps at a few
				// characters per line and balloons the row into a tall text
				// column (reproduced on iPhone with the long model-gone
				// message). Hidden until a test runs, so the sheet only grows by
				// a line or two when there's something to say.
				// PASTE, TEST, CLEAR — the same order as the API.Bible key field
				// below (bible_key_settings.go). It was Paste, Clear, Test here,
				// which put the one destructive control between the two a reader
				// reaches for most: a mis-tap aimed at either neighbour wiped the
				// key. Clear sits at the end on both now, and the two fields no
				// longer teach different muscle memory for the same three verbs
				// in one sheet. Where the card is too narrow for all three,
				// Clear goes onto a line of its own under Paste
				// (key_actions_row.go).
				keyActionsRow(pasteBtn, testBtn, clearBtn),
				// Status now has the row to itself — the link moved up to the
				// label row, so a long hint has the full width to be read in —
				// but for the ✕ of a key a restore did not bring back.
				statusRow.row,
				result,
				resultExtras,
				widget.NewSeparator(),
				modelRows,
				modelCaption,
			),
		}
		keyArea.Refresh()
	}

	// applyAssistant re-renders the sheet's key/disclosure area for the current
	// choice and mirrors it into the native selection menus immediately (so the
	// Study-with-AI submenu appears/disappears without waiting for the sheet to
	// close). Assigned below, once the disclosure widget exists; the radio callback
	// only persists the choice and delegates here.
	var applyAssistant func()
	active := widget.NewRadioGroup(names, func(name string) {
		if name == noAssistantName {
			hadFind := state.aiSearchActive
			store.setAIEnabled(false) // auto-save; keys are kept
			// Drop any live Find context (an open results pane, an in-flight
			// query) so no stale AI state — IsSearching, the back-to-results
			// label, a late error — survives the switch to "None".
			clearAISearchContext(state)
			// The teardown just emptied the results context that owned the
			// reading pane, so it repaints the pane ITSELF rather than leaning
			// on done()'s open-vs-close delta — which nets to zero on a
			// None→provider round trip inside one sheet session and repaints
			// nothing, leaving the dead Find results (or, on the native panes,
			// the reading text over the still-mounted results host) on screen
			// until the next navigation. A mid-flight verb that mutates
			// projection-driving state carries its own repaint.
			if hadFind {
				state.refresh()
			}
		} else if id, ok := nameToID[name]; ok {
			store.setAIEnabled(true)
			store.setActiveProvider(id) // auto-save
		}
		if applyAssistant != nil {
			applyAssistant()
		}
	})
	active.Required = true

	// --- Chrome. A compact sheet: a small title + ✕, then the form. There is no
	// Done button — every change auto-saves, so the ✕ or a tap anywhere outside the
	// card dismisses it. done() runs the cleanup either way (re-show the native
	// reading overlay + re-render so a red-letter toggle takes effect).
	done := func() {
		if closed {
			return
		}
		if os.Getenv("BT_SHEET_DEBUG") != "" {
			fmt.Fprintf(os.Stderr, "[sheet] done() closing\n")
		}
		closed = true
		if popup != nil {
			popup.Hide()
		}
		restore()
		// A Test key still running reports to no one from here; the next
		// sheet opens with no line (key_test_progress.go).
		forgetKeyTests(state)
		if windowRebuildGen != rebuildGenAtOpen {
			return // a rebuild drained us; it already built from live prefs
		}
		if aiSurfacesChanged(aiOnAtOpen, aiKeyAtOpen, store.aiEnabled(), hasAIKey(state)) ||
			notesFeatureOn(state) != notesOnAtOpen {
			rebuildWindow(state)
		} else if redLetterEnabled() != redLetterAtOpen || readingTextSizeID() != textSizeAtOpen ||
			footnotesEnabled() != footnotesAtOpen {
			state.refreshReadingOnly() // red-letter / text size / footnotes changed → re-render the verses
		}
	}

	title := canvas.NewText("Settings", pal.Text)
	title.TextStyle = fyne.TextStyle{Bold: true}
	title.TextSize = 22
	closeBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), done)
	closeBtn.Importance = widget.LowImportance
	header := container.NewBorder(nil, nil, container.NewCenter(title), container.NewCenter(closeBtn))

	redLetter := newWrapCheck("Show the words of King Jesus in red", nil)
	redLetter.SetChecked(redLetterEnabled())
	redLetter.OnChanged = func(b bool) { setRedLetterEnabled(b) }

	// Shared notes. Turning them OFF asks what to do with the ones already
	// received rather than deciding for the reader: a note is somebody else's
	// message, and silently binning a stack of them is not a switch's business.
	notes := newWrapCheck("Show notes people share with you", nil)
	notes.SetChecked(notesEnabled())
	notes.OnChanged = func(on bool) {
		if on {
			// turnNotesOn, not a bare setNotesEnabled: the off-route's derive
			// cleared the mirror, so switching back on must re-project the
			// chapter's stored note NOW — or the refresh pushes an empty
			// mirror and the note stays invisible (Apple) or unwashed (the
			// banner platforms) until the next navigation.
			turnNotesOn(state)
			state.refresh()
			return
		}
		// Nothing saved yet — no question worth asking. turnNotesOff, not a
		// bare setNotesEnabled: the switch also puts out the mark the live
		// note owns, or the note's tint outlives the feature (X4).
		if storedNoteCount(appPrefs()) == 0 {
			turnNotesOff(state)
			state.refresh()
			return
		}
		promptKeepOrDeleteNotes(state, func() {
			turnNotesOff(state)
			state.refresh()
		}, func() {
			notes.SetChecked(true) // cancelled: put the switch back
		})
	}
	notesNote := widget.NewRichText(&widget.TextSegment{
		Text: "A shared link still opens the passage in BibleText when notes are off — only the message is left out. " +
			notesLinkOptOutSentence(runtime.GOOS),
		Style: widget.RichTextStyle{ColorName: colorNameMuted, SizeName: theme.SizeNameCaptionText},
	})
	notesNote.Wrapping = fyne.TextWrapWord

	// Delete all notes: a plain, always-reachable way to clear the lot. Without
	// it the ONLY route to deletion was the off-switch's keep-or-delete question,
	// so a reader who wanted the messages gone but the feature ON had nowhere to
	// go. Destructive importance, and it asks first. Disabled
	// when there is nothing stored, so the row never offers a no-op.
	// Deliberately NOT DangerImportance: a filled red button shouts at a reader
	// who is only passing through Settings, and the weight belongs on the
	// confirmation (whose "Delete them" IS danger-marked), not on the way in,
	// where it simply reads as too loud. The trash icon + bold label mark it as
	// an action alongside the Paste / Test / Clear buttons above.
	deleteNotesBtn := widget.NewButtonWithIcon("Delete all notes", theme.DeleteIcon(), nil)
	// The count sits beside the verb and is its own tappable: it says how much
	// "all" is before you commit to it, and it doubles as the way TO the notes —
	// a reader deciding whether to bin them wants to look first. It is a separate
	// widget rather than part of the button label because a Fyne button has no
	// tappable sub-region, and because the two actions are opposites: one reads,
	// one destroys.
	notesCount := newNotesCountLink(state, nil) // onTapped assigned below, once done() exists
	refreshDeleteNotes := func() {
		n := storedNoteCount(appPrefs())
		notesCount.setCount(n)
		if n == 0 {
			deleteNotesBtn.Disable()
		} else {
			deleteNotesBtn.Enable()
		}
	}
	deleteNotesBtn.OnTapped = func() {
		promptDeleteAllNotes(state, func() {
			refreshDeleteNotes()
			state.refresh()
		})
	}
	// Opening the list means leaving Settings, so close the sheet first — the
	// list is behind this sheet, and navigating under an open modal would put the
	// reader somewhere they cannot see.
	notesCount.onTapped = func() {
		done()
		showNotesList(state)
	}
	refreshDeleteNotes()
	deleteNotesRow := container.NewCenter(container.NewHBox(deleteNotesBtn, notesCount))

	// Scripture text size — the app can't inherit the phone's Larger Text setting
	// (Fyne renders its own canvas), so this is the reader's size control. Radio
	// rows (not a slider): three named steps are easier to hit and to reason about.
	sizeLabels := make([]string, len(textSizeOptions))
	labelToID := map[string]string{}
	currentLabel := ""
	for i, o := range textSizeOptions {
		sizeLabels[i] = o.Label
		labelToID[o.Label] = o.ID
		if o.ID == readingTextSizeID() {
			currentLabel = o.Label
		}
	}
	textSize := widget.NewRadioGroup(sizeLabels, func(sel string) {
		if id, ok := labelToID[sel]; ok && sel != "" {
			setReadingTextSizeID(id)
		}
	})
	textSize.Horizontal = true
	textSize.Required = true
	// Three named steps side by side, but only where three fit. A horizontal
	// RadioGroup divides its width into equal cells and does not shorten labels,
	// so on a phone — where the body is ~340pt and this row wants ~382pt — the
	// last option loses its end ("Extra l"). Stacking is the honest answer at that
	// width; the sheet scrolls now, so the extra height costs nothing.
	//
	// What is left for the options is the sheet body MINUS the group card's own
	// frame and MINUS the row's label beside them — measure all three rather
	// than guessing at a screen width, or the row clips again the first time a
	// label or a card inset changes.
	textSizeLabel := widget.NewLabel("Text size")
	if avail := aiPanelSize(cnv.Size()).Width - sheetChromeWidth -
		settingsCardChromeWidth - textSizeLabel.MinSize().Width; textSize.MinSize().Width > avail {
		textSize.Horizontal = false
		textSize.Refresh()
	}
	textSize.SetSelected(currentLabel)
	// Row shape: label left, the sizes filling the rest of the row.
	textSizeRow := container.NewBorder(nil, nil, textSizeLabel, nil, textSize)

	// In-app disclosure of where AI prompts go, shown right under the key field
	// (Guideline 5.1.2 — be transparent before user content leaves the device). It
	// mirrors the privacy policy and links to it. Keep the supporting note at
	// caption size so it does not compete with the settings controls.
	aiNote := widget.NewRichText(&widget.TextSegment{
		Text: "When you use AI study, your Find search or selected passage and study action, including any question you enter, are sent directly to the provider you choose, authenticated with your key. " +
			"The provider may associate and retain the request under your account terms.",
		Style: widget.RichTextStyle{ColorName: colorNameMuted, SizeName: theme.SizeNameCaptionText},
	})
	aiNote.Wrapping = fyne.TextWrapWord
	aiDisclosure := container.NewVBox(aiNote)
	// Deep-link the policy itself — the site ROOT is the download landing page
	// since 2026-07 (the policy moved to privacy.html when the site gained a
	// download page; keep this in sync with gh-pages).
	if u, err := url.Parse(product.SiteBase + "/privacy.html"); err == nil {
		aiDisclosure.Add(container.NewHBox(newOutboundLink("Privacy Policy", u), layout.NewSpacer()))
	}

	var card *fyne.Container // assigned below, before the popup shows

	// The Translations section (the reader's own API.Bible key). Its area
	// grows when a test result appears or the key arrives, so it re-measures
	// the sheet the same way the assistant flip does.
	bibleKeys, bibleKeysFooter := bibleKeySection(state, pal, func() {
		if fitSheet != nil {
			fitSheet()
			fitSheet()
		}
	})
	applyAssistant = func() {
		// Mirror the choice into the native selection menus right away, so the
		// Study-with-AI submenu is gone (or back) on the very next selection.
		syncNativeAIMenu(state)
		if store.aiEnabled() {
			renderKey(store.activeProvider())
			aiDisclosure.Show()
		} else {
			keyArea.Objects = []fyne.CanvasObject{caption(
				"AI features are off — text selection keeps Cross-references and Share, " +
					"and Search keeps keyword search. Choose an assistant to bring them back.")}
			keyArea.Refresh()
			aiDisclosure.Hide()
		}
		// The card's height changes between the one-line hint (None) and the full
		// key+model form — and fyne's PopUp uses its Resize-time innerSize both to
		// paint and as the tap-outside-to-dismiss boundary. Without re-measuring,
		// a mid-sheet flip leaves that boundary stale: taps on the grown card
		// phantom-dismiss the sheet mid-key-entry (grow case), or a dead band
		// below the shrunken card swallows outside-taps (shrink case).
		//
		// Resize twice: a wrapping RichText that was hidden (the disclosure on a
		// None-state open) reports a single-line MinSize until it has been laid
		// out at its real width — which the FIRST Resize's layout pass does — so
		// only the second measurement is wrap-accurate on the grow flip.
		if fitSheet != nil {
			fitSheet()
			fitSheet()
		}
	}
	// Set the radio's visual selection WITHOUT firing its OnChanged (which would
	// call applyAssistant → renderKey → a live model-list fetch), then render once
	// explicitly. SetSelected here would double the initial fetch on every sheet
	// open (the callback's render is discarded by the gen guard, but the HTTP
	// request still fires) — the single most common path, so worth avoiding.
	if store.aiEnabled() {
		active.Selected = idToName[store.activeProvider()]
	} else {
		active.Selected = noAssistantName
	}
	active.Refresh()
	applyAssistant() // single initial render → single model-list fetch

	// Assistant + key first so the key field sits high in the sheet — on a phone
	// the soft keyboard covers the lower half, and this keeps the field above it.
	// Each group is a section label + its controls, separated by a fixed
	// breathing gap: one quiet, repeating rhythm rather than boxes-in-boxes.
	// Grouped-list assembly: each section is header → inset card of rows →
	// footnote below the card. The cards are what make the sheet legible
	// from afar.
	form := container.NewVBox()
	if footnoteSectionSupported() {
		// TRANSLATORS' FOOTNOTES leads the sheet: the setting is on screen
		// the moment Settings opens, no scrolling — the feature is under
		// active evaluation, this checkbox is its ONE control (no toggle in
		// the reading-pane chrome, by design), and the switch should be the
		// easiest thing in the app to find. The caption below says plainly
		// what the notes are and are not (docs/FOOTNOTES.md §3). Off by
		// default.
		fnCheck := newWrapCheck("Show the translators' footnotes", nil)
		fnCheck.SetChecked(footnotesEnabled())
		fnCheck.OnChanged = func(b bool) { setFootnotesEnabled(b) }
		fnNote := widget.NewRichText(&widget.TextSegment{
			Text: "Notes from the translators about wording and manuscripts. " +
				"They are not part of the Scripture text.",
			Style: widget.RichTextStyle{ColorName: colorNameMuted, SizeName: theme.SizeNameCaptionText},
		})
		fnNote.Wrapping = fyne.TextWrapWord
		form.Add(sectionLabel("TRANSLATORS' FOOTNOTES", pal))
		form.Add(settingsGroup(pal, fnCheck))
		form.Add(fnNote)
		form.Add(sheetGapAfterCaption())
	}
	form.Add(sectionLabel("ASSISTANT", pal))
	form.Add(settingsGroup(pal, active, keyArea))
	form.Add(aiDisclosure)
	form.Add(sheetGapAfterCaption())
	form.Add(sectionLabel("TRANSLATIONS", pal))
	form.Add(settingsGroup(pal, bibleKeys))
	form.Add(bibleKeysFooter)
	form.Add(sheetGapAfterCaption())
	form.Add(sectionLabel("READING", pal))
	form.Add(settingsGroup(pal, textSizeRow))
	form.Add(sheetGap())
	form.Add(sectionLabel("SHARED NOTES", pal))
	form.Add(settingsGroup(pal, notes, widget.NewSeparator(), deleteNotesRow))
	form.Add(notesNote)
	if votdNotificationsOffered() {
		const votdDefaultCaption = "Delivers one notification each day on this device with today's passage."
		votdNote := widget.NewRichText(&widget.TextSegment{
			Text:  votdDefaultCaption,
			Style: widget.RichTextStyle{ColorName: colorNameMuted, SizeName: theme.SizeNameCaptionText},
		})
		votdNote.Wrapping = fyne.TextWrapWord
		setVOTDCaption := func(msg string) {
			votdNote.Segments = []widget.RichTextSegment{&widget.TextSegment{
				Text:  msg,
				Style: widget.RichTextStyle{ColorName: colorNameMuted, SizeName: theme.SizeNameCaptionText},
			}}
			votdNote.Refresh()
			if fitSheet != nil {
				fitSheet()
				fitSheet()
			}
		}

		var updatingVOTDCheck bool
		votdCheck := newWrapCheck("Daily verse notification", nil)
		votdCheck.SetChecked(votdNotifyEnabled())

		votdTimeRow := newSettingsPickerRow(state, "Delivery time", formatVOTDNotifyTime(votdNotifyMinutes()))
		applyVOTDResult := func(status votdNotifyAuthStatus) {
			switch status {
			case votdNotifyAuthorized:
				setVOTDCaption(votdDefaultCaption)
			case votdNotifyUnbundled:
				updatingVOTDCheck = true
				votdCheck.SetChecked(false)
				updatingVOTDCheck = false
				setVOTDCaption("Run the packaged BibleText app bundle to enable notifications on macOS.")
			default:
				updatingVOTDCheck = true
				votdCheck.SetChecked(false)
				updatingVOTDCheck = false
				setVOTDCaption("Notifications are turned off for BibleText in System Settings.")
			}
		}

		votdCheck.OnChanged = func(on bool) {
			if updatingVOTDCheck {
				return
			}
			if !on {
				disableVOTDNotifications()
				setVOTDCaption(votdDefaultCaption)
				return
			}
			enableVOTDNotificationsInteractive(state, applyVOTDResult)
		}

		votdTimeChoices := votdNotifyTimeChoices()
		votdTimeRow.OnTapped = func() {
			showSettingsChoicePicker(state, cnv, pal, "Delivery time",
				func() []string { return votdTimeChoices },
				func() string { return formatVOTDNotifyTime(votdNotifyMinutes()) },
				func(chosen string) {
					mins, ok := parseVOTDNotifyTime(chosen)
					if !ok {
						return
					}
					setVOTDNotifyMinutes(mins)
					votdTimeRow.SetText(formatVOTDNotifyTime(mins))
					if votdCheck.Checked {
						enableVOTDNotificationsInteractive(state, applyVOTDResult)
					}
				})
		}

		form.Add(sheetGapAfterCaption())
		form.Add(sectionLabel("VERSE OF THE DAY", pal))
		form.Add(settingsGroup(pal, votdCheck, widget.NewSeparator(), votdTimeRow))
		form.Add(votdNote)
	}
	if redLetterSupported() {
		// His words close the sheet — a standing layout choice: the
		// last thing the reader sees before returning to the text. Under its own
		// header so nothing floats unlabelled.
		//
		// The header names Him in full and the setting beneath it names Him as
		// King. The two are deliberately not the same phrase:
		// the header is the formal identification, the line the reader actually
		// acts on is the confession.
		form.Add(sheetGapAfterCaption())
		form.Add(sectionLabel("WORDS OF JESUS CHRIST OF NAZARETH", pal))
		form.Add(settingsGroup(pal, redLetter))
	}

	hintCopy := "Changes save automatically."
	if settingsTapOutsideCloses {
		hintCopy = "Changes save automatically — tap outside to close."
	}
	hint := canvas.NewText(hintCopy, pal.TextMuted)
	hint.TextSize = 11
	// A small, humble link home, riding under the hint in the
	// sheet's non-scrolling foot: the site is where the download links, the
	// support page and the web reader live, and Settings is the one place a
	// reader goes looking for "about this app". A Hyperlink at the hint's own
	// size, centered, no heading, no icon — chrome, not content.
	site := externalLink(productSiteHost, &url.URL{Scheme: "https", Host: productSiteHost, Path: "/"})
	siteRow := container.NewCenter(container.NewThemeOverride(site, compactTheme{Theme: state.theme, text: 11}))

	// The settings body scrolls; the title bar and the closing hint do not. A sheet
	// with a scrolling middle keeps the ✕ reachable no matter how long the body
	// grows, which is the failure this replaced: the sheet used to be exactly as
	// tall as its content, so a new section pushed the bottom of it off the screen
	// with no way to reach what was cut off. See sheet_fit.go.
	//
	// The scroll only engages when the content genuinely does not fit — under the
	// cap the sheet is its natural height and looks exactly as it always did.
	// squeezeWidthLayout, not the bare form: a scroll widens its content to the
	// content's MinSize and clips the overflow sideways, with no horizontal bar to
	// reach it. See sheet_fit.go.
	//
	// No rule above the hint, on any platform; the title keeps the one under
	// it.
	formBody := container.New(squeezeWidthLayout{}, form)
	formScroll := container.NewVScroll(formBody)
	inner := container.NewBorder(
		container.NewVBox(header, widget.NewSeparator()),
		container.NewPadded(container.NewVBox(hint, siteRow)),
		nil, nil,
		formScroll,
	)
	// NO THEME OVERRIDE AROUND THE SHEET. There was one, compactTheme at 18 —
	// the size the app theme already gives, so it changed nothing it was meant
	// to — and it cost the API.Bible status line its full stop. An override
	// gives its subtree font caches of its own, and Fyne measures a text
	// through the app's cache but draws it through the override's. A
	// character neither UI face has (the ✓ that opens the status lines) is
	// taken from a system font, and each cache picks that font by whatever it
	// has already loaded for other characters: once the header's translation
	// name had drawn its ▾, the app's cache measured the ✓ 3.6pt narrower than
	// the sheet's drew it, and a text is painted into a texture exactly as
	// wide as it measured, so the line lost its last 3.6pt. Without the
	// override the sheet's text is measured and drawn through the same cache.
	// A size for part of the sheet belongs on that part (the site link), where
	// it holds no such character.

	// A CARD-sized sheet at a fixed width, taking its height from the content but
	// NEVER taller than the screen. The fixed width keeps the popup's overlay-
	// background rectangle only as big as the card (hidden behind the surface
	// fill), so it never shows as a white wall.
	ps := aiPanelSize(cnv.Size())
	// The sheet steps DOWN to Background now that the group cards took SurfaceAlt,
	// so the cards still read as raised containers instead of dissolving into the
	// sheet. It is the same pairing the reading screen already uses — a SurfaceAlt
	// history bar on the Background ground — which is what makes Settings look
	// like the rest of the app rather than a place with its own colour rules.
	card = container.New(fixedWidthLayout{width: ps.Width},
		surface(inner, pal.Background, pal.Border, fyne.Size{}))

	// Which popup this is decides how it closes (settingsTapOutsideCloses):
	//
	// MODAL (the current choice): a dim scrim behind the card, the ✕ is the
	// close verb, and a tap or scroll-drag that misses the card does NOTHING —
	// the accidental dismiss-while-scrolling this replaced cannot
	// happen, because Fyne's modal popup swallows outside events instead of
	// closing on them.
	//
	// NON-modal (gated off): leaves the reading page visible (undimmed) behind
	// it and dismisses on a tap OUTSIDE the card. Resize it to the card's size
	// FIRST — Fyne gates the tap-to-dismiss on PopUp.isInsideContent, which
	// reads innerSize, and without an explicit Resize innerSize stays zero so
	// EVERY tap (even on the card) counts as "outside" and closes the sheet.
	// (Same as the Goto picker's popup.) The Resize-before-show below runs in
	// both modes; it is load-bearing only in this one.
	if settingsTapOutsideCloses {
		popup = widget.NewPopUp(card, cnv)
	} else {
		popup = widget.NewModalPopUp(card, cnv)
	}
	x := (cnv.Size().Width - ps.Width) / 2
	if x < 0 {
		x = 0
	}
	y := float32(28)
	if pos, _ := sheetArea(cnv); pos.Y > 0 {
		y = pos.Y + 16
	}

	// Re-measured rather than computed once: the sheet's height changes while it is
	// open (assistant ↔ None swaps the whole key form in and out), and the reader's
	// text-size choice changes it too.
	fitSheet = func() {
		if popup == nil || card == nil {
			return
		}
		pos, sz := sheetArea(cnv)
		// On a desktop window the cap also keeps the centred sheet below the
		// header (headerClearance).
		h := scrollingSheetHeight(
			popup.MinSize().Height,
			formScroll.MinSize().Height,
			formBody.MinSize().Height,
			clearOfHeader(sheetMaxHeight(cnv.Size().Height, pos.Y, sz.Height, y),
				cnv.Size().Height, headerClearance(state)),
		)
		popup.Resize(fyne.NewSize(card.MinSize().Width, h))
	}
	// Twice, for the wrapping-RichText reason applyAssistant documents: the two
	// disclosure paragraphs report a single line until a layout pass has run them
	// at their real width, and the first Resize is what runs it.
	fitSheet()
	fitSheet()
	popup.ShowAtPosition(fyne.NewPos(x, y))
	// A light/dark rebuild drains the sheet; it comes back at its top. Nothing
	// is lost by that: every control here saves as it changes, and the rebuild
	// was built from the saved values, so the new sheet's at-open snapshot
	// above is the right baseline for its own close (sheet_reopen.go); a Test
	// key's wait or verdict is held on state and comes back with the sheet
	// (key_test_progress.go). The model picker opened over it registers
	// nothing — see there.
	registerSheetReopen(state, popup, func() { openAISettings(state) })
	// And sized again, as above, whenever a desktop window changes size
	// (sheet_refit.go).
	registerSheetRefit(state, popup, func() {
		fitSheet()
		fitSheet()
	})

	// done() (overlay-restore cleanup) is called directly by the ✕. An outside-tap close
	// goes through Fyne's built-in PopUp.Hide, which does NOT call done() — and a PopUp
	// subclass can't intercept it (PopUp.Show registers the embedded *PopUp, so a Tapped
	// override is never dispatched). So poll until the popup is gone by ANY route, then run
	// done(); its `closed` guard keeps the ✕ path idempotent. (Same approach as Goto.)
	// onOverlayStack: belt-and-braces. rebuildWindow's overlay drain HIDES
	// *widget.PopUp overlays (reading.go), which flips Visible() false — so
	// this membership check is redundant on that path and stays only as
	// defense against any future bare OverlayStack.Remove eviction, which
	// never runs PopUp.Hide and would otherwise leave this watchdog polling
	// for the life of the process.
	onOverlayStack := func() bool {
		for _, o := range cnv.Overlays().List() {
			if o == popup {
				return true
			}
		}
		return false
	}
	var watchDismiss func()
	watchDismiss = func() {
		if os.Getenv("BT_SHEET_DEBUG") != "" && popup != nil {
			fmt.Fprintf(os.Stderr, "[sheet] watch: visible=%v onStack=%v top=%v\n",
				popup.Visible(), onOverlayStack(), cnv.Overlays().Top() != nil)
		}
		if popup == nil || !popup.Visible() || !onOverlayStack() {
			// Skip the close-out when ANOTHER overlay owns the canvas by the
			// time this poll fires (the reader reopened a sheet within one
			// tick of a drain): done()'s restore would un-suppress the native
			// reading view OVER the new modal.
			if cnv.Overlays().Top() == nil {
				done()
			}
			return
		}
		time.AfterFunc(150*time.Millisecond, func() { fyne.Do(watchDismiss) })
	}
	// NOT UNDER THE TEST DRIVER. This watchdog exists for a dismissal route
	// only a real driver has — Fyne's built-in outside-tap PopUp.Hide, which
	// never calls done(). Under the test driver a timer's fyne.Do runs on the
	// TIMER's own goroutine (DoFromGoroutine → EnsureNotMain), so this poll
	// walks cnv.Overlays() concurrently with whatever the test itself is
	// tapping. CI caught it on linux: OverlayStack.Remove writing under
	// PopUp.Hide from the test goroutine, against this function's read.
	//
	// Tests dismiss the sheet through the ✕, which calls done() directly, so
	// nothing here is lost — the same reasoning, and the same driver check, as
	// macReadingHost.pushFrame (reading_macos.go).
	if _, real := fyne.CurrentApp().Driver().(desktop.Driver); !real {
		return
	}
	time.AfterFunc(150*time.Millisecond, func() { fyne.Do(watchDismiss) })
}

// aiSurfacesChanged reports whether closing the settings sheet must rebuild the
// window, given what was true when it opened and what is true now.
//
// Two independent reasons, and the second is the one that is easy to miss:
//   - the assistant came or went ("None" ↔ a provider), so whole surfaces —
//     the Search-tab Find toggle, the native selection menus — appear or
//     disappear; or
//   - AI became usable or unusable because a KEY arrived or left. A provider is
//     selected by default, so aiEnabled() is already true while Find is showing
//     "Find needs your own AI key". Pasting a key (or switching to a provider
//     that already has one) changes nothing about aiEnabled, so without this
//     half the stale set-up panel survived until the reader navigated away and
//     back.
func aiSurfacesChanged(enabledAtOpen, keyAtOpen, enabledNow, keyNow bool) bool {
	return enabledAtOpen != enabledNow || keyAtOpen != keyNow
}

// sheetGap is the fixed breathing room between settings sections — one
// consistent rhythm, in place of separators or nested boxes.
// Section spacing. The sheet separates sections by a constant amount of VISIBLE
// space, which is not the same thing as a constant spacer. A caption widget
// carries its own trailing padding; a card ends at its border with none. Giving
// both the same 16pt spacer rendered 42pt of air after a captioned section
// against 34pt after the one bare card, which reads as an uneven rhythm down
// the sheet even though every spacer was identical.
//
// The two figures below were measured off a 3x simulator screenshot, in points:
// sectionGapInherent is what the sheet already spends either side of the spacer
// (the VBox padding plus the section label's own ink offset), and
// captionTrailingPad is the caption widget's bottom padding on top of that.
const (
	sectionGapVisible  = 33 // rendered gap every section transition should show
	sectionGapInherent = 18
	captionTrailingPad = 8
)

// sheetGap separates a section that ends at a CARD from the next section label.
func sheetGap() fyne.CanvasObject {
	return sheetGapOf(sectionGapVisible - sectionGapInherent)
}

// sheetGapAfterCaption separates a section that ends in a CAPTION. It is
// shorter than sheetGap by exactly the caption's own trailing padding, so the
// two render the same sectionGapVisible.
func sheetGapAfterCaption() fyne.CanvasObject {
	return sheetGapOf(sectionGapVisible - sectionGapInherent - captionTrailingPad)
}

func sheetGapOf(h float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(1, h))
	return r
}

// settingsCardChromeWidth is what a group card spends on its own frame — the
// surface's border plus the padding inside it, both edges — so a row can work
// out what width is really left for its control. The sheet's own frame is
// sheetChromeWidth (sheet_fit.go); a row inside a card pays both.
const settingsCardChromeWidth = 14

// settingsGroup is one grouped-list inset card: a section's rows on their own
// surface under the small-caps header. THIS is what makes the sheet read from
// afar — labels read as labels because of containment and row geometry, not
// font weight (three rounds of tuning boldness proved the point).
func settingsGroup(pal palette, rows ...fyne.CanvasObject) fyne.CanvasObject {
	// SurfaceAlt, the history bar's colour — NOT Surface. Surface is the reading
	// paper, and it is within one unit per channel of Input (253,252,248 against
	// 252,251,247 in light mode), so a card painted with it is indistinguishable
	// from a text field: the eye reads every group as an enormous empty input.
	// The result reads as abrasive and not as a card at all — it is taken for a
	// text box, which is exactly the confusion those two near-identical values
	// produce.
	return surface(container.NewVBox(rows...), pal.SurfaceAlt, pal.Border, fyne.Size{})
}

// providerKeyLabel names the key row for a provider: the product alone
// ("Gemini key"), since the vendor parenthetical in the picker above already
// said whose it is and a long label squeezes the field beside it.
func providerKeyLabel(info providerInfo) string {
	name := info.ShortName
	if name == "" {
		name = info.Name
	}
	return name + " key"
}

// effortPhrase formats a verified wire effort or numeric thinking budget for
// the Recommended caption: named levels append " effort" ("High effort"),
// while numeric token budgets already carry their unit ("16,384 tokens").
func effortPhrase(effort string) string {
	if effort == "" {
		return ""
	}
	if strings.EqualFold(effort, "none") {
		return "No reasoning"
	}
	label := effortDisplayName(effort)
	if _, err := strconv.Atoi(effort); err == nil {
		return label
	}
	return label + " effort"
}

func modelRecommendedCaption(effectiveDefault, model, savedEffort, defEff, actEff string) string {
	const prefix = "Recommended keeps itself current automatically — "
	if model == effectiveDefault && defEff != "" {
		return prefix + effectiveDefault + " · " + effortPhrase(defEff) + " today."
	}
	if model != effectiveDefault && savedEffort == "" && actEff != "" {
		if defEff != "" {
			return prefix + effectiveDefault + " · " + effortPhrase(defEff) + " today (" + effortPhrase(actEff) + " on " + model + ")."
		}
		return prefix + effectiveDefault + " today (" + effortPhrase(actEff) + " on " + model + ")."
	}
	if defEff != "" {
		return prefix + effectiveDefault + " · " + effortPhrase(defEff) + " today."
	}
	return prefix + effectiveDefault + " today."
}

// compactTheme shrinks only the base text size of a subtree (applied via
// container.NewThemeOverride), delegating everything else to the app theme.
// Its callers pass the size they want: the site link at 11 and the notes
// list's capacity notice at 12, both under the 18pt base. Keep
// it around text the UI faces can draw entirely: an override also gives its
// subtree font caches of its own, so a character that has to come from a system
// font can be drawn wider than it was measured (see showAISettings).
type compactTheme struct {
	fyne.Theme
	text float32
}

func (c compactTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		return c.text
	}
	return c.Theme.Size(name)
}

// notesLinkOptOutSentence names where a reader turns link handling off, which
// is a different place on every platform — and for a while named the wrong one
// on two of them. The Settings sheet is shared code, so it told an Android
// reader to "use iOS Settings", which on Android is not a place. notes_setting.go
// had recorded the correct pair in a comment the whole time; the string simply
// never asked.
//
// Pure, and taking the platform rather than reading it, for the reason
// linkVersionUnavailable and linkDisplacedMessage are pure: a test can ask a
// function what every platform would be told, and cannot ask a widget.
//
// Desktop gets NOTHING rather than a guess. There is no per-app link toggle on
// macOS, Windows or Linux the way there is on the phones, and naming a
// plausible-sounding place a reader cannot find is worse than leaving the
// sentence at what is already true: the passage opens, the message does not.
func notesLinkOptOutSentence(goos string) string {
	switch goos {
	case "android":
		return "To stop links opening in the app at all, use Open by default in Android's app settings."
	case "ios":
		return "To stop links opening in the app at all, use iOS Settings."
	default:
		return ""
	}
}
