package main

// Page rendering. Every page is finished HTML — no client-side routing, no
// hydration, no framework. A shared link therefore paints scripture on the
// first response, which is the whole point: the recipient is usually on a phone
// tapping a link in a message.

import (
	"fmt"
	"html/template"
	"strings"
	"unicode/utf8"

	bibletext "github.com/cubancorona/bibletext"
)

// pageHead carries the OPTIONAL parts of the document — the head, and the
// footer's extra lines. Its zero value emits exactly what pageShell has always
// emitted, which is load-bearing: the public-domain trees must stay
// byte-identical whatever the notice pages or the licensed text add, and every
// field below is written only when non-empty.
type pageHead struct {
	// robots is the <meta name="robots"> content. Only the notice pages set it.
	robots string
	// appleBanner is the <meta name="apple-itunes-app"> content — Apple's Smart
	// App Banner, the ONE route from a web page into the app on iOS that needs
	// no change to the app (see openInApp in notice.go).
	appleBanner string
	// css/js are extra assets, linked AFTER reader.css and reader.js so the
	// notice pages inherit the whole reader and add to it. Paths are relative to
	// the site root; the shell prefixes them with the page's own "../" run.
	css []string
	js  []string
	// foot is HTML set at the very end of the shared footer, after the app link
	// and the platform row: a licensed edition's copyright notice and the date
	// its text was retrieved (licenceFoot, nkjv_text.go).
	foot string
	// description is the <meta name="description"> content where it differs
	// from og:description: a chapter's preview in the form text for a machine
	// takes (chapterDescription). Empty, the description is og:description.
	description string
}

// headFor is the optional part of a published edition's pages: nothing for a
// public-domain edition, and for a licensed one its stylesheet and the notice
// in the footer.
func headFor(v loadedVersion) pageHead {
	if v.licence == nil {
		return pageHead{}
	}
	return pageHead{css: []string{nkjvCSSName}, foot: licenceFoot(v.licence)}
}

// pageShell wraps body content in the common document. ogDesc is plain text.
func pageShell(title, ogTitle, ogDesc, canonical, body string, depth int) string {
	return pageShellHead(title, ogTitle, ogDesc, canonical, body, depth, pageHead{})
}

func pageShellHead(title, ogTitle, ogDesc, canonical, body string, depth int, head pageHead) string {
	up := strings.Repeat("../", depth)
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1">`)
	fmt.Fprintf(&b, `<title>%s</title>`, template.HTMLEscapeString(title))
	// Open Graph tags must be in the served HTML: link unfurlers (iMessage,
	// WhatsApp, Slack) do not run JavaScript, so a per-chapter preview is only
	// possible because every chapter is its own pre-rendered file.
	fmt.Fprintf(&b, `<meta property="og:title" content="%s">`, template.HTMLEscapeString(ogTitle))
	fmt.Fprintf(&b, `<meta property="og:description" content="%s">`, template.HTMLEscapeString(ogDesc))
	desc := ogDesc
	if head.description != "" {
		desc = head.description
	}
	fmt.Fprintf(&b, `<meta name="description" content="%s">`, template.HTMLEscapeString(desc))
	b.WriteString(`<meta property="og:type" content="article">`)
	b.WriteString(`<meta property="og:site_name" content="BibleText">`)
	if head.robots != "" {
		fmt.Fprintf(&b, `<meta name="robots" content="%s">`, template.HTMLEscapeString(head.robots))
	}
	if head.appleBanner != "" {
		fmt.Fprintf(&b, `<meta name="apple-itunes-app" content="%s">`, template.HTMLEscapeString(head.appleBanner))
	}
	if canonical != "" {
		fmt.Fprintf(&b, `<link rel="canonical" href="%s">`, template.HTMLEscapeString(canonical))
	}
	fmt.Fprintf(&b, `<link rel="stylesheet" href="%s%s">`, up, cssName)
	for _, extra := range head.css {
		fmt.Fprintf(&b, `<link rel="stylesheet" href="%s%s">`, up, extra)
	}
	b.WriteString(`</head><body>`)
	b.WriteString(body)
	// Footer is identical on every page: a quiet route to the app. The default
	// href is the all-platforms landing page, so it is correct with JS off; the
	// script only narrows it to the App Store on an Apple device.
	b.WriteString(`<footer class="foot"><a id="getapp" href="https://bibletext.co.uk/">Get the BibleText app</a>` +
		platformIcons + head.foot + `</footer>`)
	fmt.Fprintf(&b, `<script src="%s%s" defer></script>`, up, jsName)
	// Deferred scripts run in document order, so anything here runs AFTER
	// reader.js has finished — which is what lets notice.js assume the sender's
	// note is already on the page.
	for _, extra := range head.js {
		fmt.Fprintf(&b, `<script src="%s%s" defer></script>`, up, extra)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

// platformIcons is the row of platform marks under the footer link. Inline SVG
// rather than an icon font or image files: no extra request, no external host
// (the site has a strict no-dependency shape), and they inherit currentColor so
// one copy serves both themes. Every glyph is a simple silhouette drawn here,
// not a vendor logo asset.
const platformIcons = `<div class="plats">` +
	// Apple
	`<a href="https://apps.apple.com/app/id6784567351" title="iPhone, iPad and Mac" aria-label="Apple">` +
	`<svg viewBox="0 0 24 24" role="img"><path d="M16.4 12.8c0-2.2 1.8-3.3 1.9-3.3-1-1.5-2.6-1.7-3.2-1.7-1.4-.1-2.7.8-3.3.8-.7 0-1.7-.8-2.8-.8-1.5 0-2.8.8-3.6 2.1-1.5 2.6-.4 6.5 1.1 8.6.7 1 1.6 2.2 2.7 2.2 1.1 0 1.5-.7 2.8-.7 1.3 0 1.6.7 2.8.7 1.2 0 1.9-1 2.6-2.1.8-1.2 1.2-2.4 1.2-2.5 0 0-2.2-.9-2.2-3.3zM14.3 5.8c.6-.7 1-1.7.9-2.7-.9 0-2 .6-2.6 1.3-.6.6-1.1 1.7-.9 2.7 1 .1 2-.5 2.6-1.3z"/></svg></a>` +
	// Android
	`<a href="https://bibletext.co.uk/" title="Android" aria-label="Android">` +
	`<svg viewBox="0 0 24 24" role="img"><path d="M6 9.5v7.2c0 .5.4.9.9.9h.8v2.6c0 .7.6 1.3 1.3 1.3s1.3-.6 1.3-1.3v-2.6h3.4v2.6c0 .7.6 1.3 1.3 1.3s1.3-.6 1.3-1.3v-2.6h.8c.5 0 .9-.4.9-.9V9.5H6zm-1.6 0c-.7 0-1.3.6-1.3 1.3v4.8c0 .7.6 1.3 1.3 1.3s1.3-.6 1.3-1.3v-4.8c0-.7-.6-1.3-1.3-1.3zm15.2 0c-.7 0-1.3.6-1.3 1.3v4.8c0 .7.6 1.3 1.3 1.3s1.3-.6 1.3-1.3v-4.8c0-.7-.6-1.3-1.3-1.3zM15.6 3.6l.9-1.6c.1-.1 0-.3-.1-.4-.1-.1-.3 0-.4.1l-.9 1.6c-.8-.3-1.6-.5-2.5-.5h-.2c-.9 0-1.7.2-2.5.5l-.9-1.6c-.1-.1-.2-.2-.4-.1-.1.1-.2.2-.1.4l.9 1.6C7.6 4.6 6.3 6.3 6 8.4h12c-.3-2.1-1.6-3.8-2.4-4.8zM9.6 6.6c-.3 0-.5-.2-.5-.5s.2-.5.5-.5.5.2.5.5-.2.5-.5.5zm4.8 0c-.3 0-.5-.2-.5-.5s.2-.5.5-.5.5.2.5.5-.2.5-.5.5z"/></svg></a>` +
	// Windows
	`<a href="https://bibletext.co.uk/" title="Windows" aria-label="Windows">` +
	`<svg viewBox="0 0 24 24" role="img"><path d="M3 5.7l7.3-1v7H3v-6zM11.2 4.6L21 3.2v8.4h-9.8v-7zM3 13.6h7.3v7L3 19.6v-6zM11.2 13.6H21V22l-9.8-1.4v-7z"/></svg></a>` +
	// Linux — a plain Tux silhouette. Redrawn after the first attempt read as a
	// blob at 17px: at this size the shape has to carry head, beak and feet, and
	// nothing else survives.
	`<a href="https://bibletext.co.uk/" title="Linux" aria-label="Linux">` +
	`<svg viewBox="0 0 24 24" role="img"><path d="M12 2C10.1 2 8.6 3.5 8.6 5.4v2C7.1 8.8 6 11 6 13.5c0 1.9.6 3.6 1.7 4.8l-1.2 2.1c-.3.5.1 1.1.7 1.1h9.6c.6 0 1-.6.7-1.1l-1.2-2.1c1.1-1.2 1.7-2.9 1.7-4.8 0-2.5-1.1-4.7-2.6-6.1v-2C15.4 3.5 13.9 2 12 2zm-1.4 3c.4 0 .8.4.8 1s-.4 1-.8 1-.8-.4-.8-1 .4-1 .8-1zm2.8 0c.4 0 .8.4.8 1s-.4 1-.8 1-.8-.4-.8-1 .4-1 .8-1zM12 7.7c.9 0 1.7.5 1.7 1 0 .4-.8 1-1.7 1s-1.7-.6-1.7-1c0-.5.8-1 1.7-1z"/></svg></a>` +
	`</div>`

// renderChapter builds one chapter page — the unit of the whole site.
func renderChapter(v loadedVersion, all []loadedVersion, book, slug string, chapter, prev, next int) string {
	verses := v.bible.Verses[book][chapter]
	ref := fmt.Sprintf("%s %d", book, chapter)

	var b strings.Builder
	// .page: the chapter's column is the reading page (assets.go, .wrap.page).
	b.WriteString(`<div class="wrap page">`)
	b.WriteString(navBar(v, all, book, slug, chapter))
	// Heading row: title left, quiet prev/next arrows right — the app's shape.
	// Arrows only here; the labelled pager at the foot does the wordy version.
	b.WriteString(`<div class="chapbar">`)
	fmt.Fprintf(&b, `<h1 class="ref">%s</h1><div class="chapnav">`, template.HTMLEscapeString(ref))
	b.WriteString(arrowLink("&larr;", "prev", book, prev))
	b.WriteString(arrowLink("&rarr;", "next", book, next))
	b.WriteString(`</div></div>`)
	fmt.Fprintf(&b, `<p class="ver">%s</p>`, template.HTMLEscapeString(v.Name))
	b.WriteString(`<article class="text">`)
	b.WriteString(chapterBody(v.bible, v.ID, book, chapter, verses))
	b.WriteString(`</article>`)
	b.WriteString(chapterNotes(v.bible, book, chapter, verses))

	// Prev/next keep the reader moving without going back to an index.
	b.WriteString(`<nav class="pager">`)
	if prev > 0 {
		fmt.Fprintf(&b, `<a rel="prev" href="../%d/">&larr; %s %d</a>`, prev, template.HTMLEscapeString(book), prev)
	} else {
		b.WriteString(`<span></span>`)
	}
	if next > 0 {
		fmt.Fprintf(&b, `<a rel="next" href="../%d/">%s %d &rarr;</a>`, next, template.HTMLEscapeString(book), next)
	} else {
		b.WriteString(`<span></span>`)
	}
	b.WriteString(`</nav></div>`)

	title := fmt.Sprintf("%s — %s | BibleText", ref, v.Name)
	canonical := fmt.Sprintf("https://bibletext.co.uk/%s/%s/%d/", v.ID, slug, chapter)
	preview := chapterPreview(verses)
	head := headFor(v)
	head.description = chapterDescription(preview)
	return pageShellHead(title, fmt.Sprintf("%s (%s)", ref, v.Name), preview, canonical,
		b.String(), 3, head)
}

// chapterBody renders verses into paragraphs using the app's own rules: a join
// touching a poetic verse is a line break (PoeticJoin), authored "\n" inside a
// verse becomes <br>, and Christ's words get the red-letter class. Verse ids
// are what make #v16 work with no JavaScript at all.
//
// versionID is threaded all the way down because red letters are PER
// TRANSLATION: each edition has its own span table, and rendering one
// translation with another's marks is exactly the bug this argument fixed.
func chapterBody(bd *bibletext.BibleData, versionID, book string, chapter int, verses []bibletext.Verse) string {
	if len(verses) == 0 {
		// THE SENTENCE THAT USED TO BE HERE — "This chapter is not available in
		// this translation." — IS RETIRED, not moved. It was unreachable dead
		// code (writeVersion skipped zero-chapter books before it could get
		// here), and it could not have done the job anyway: it named neither the
		// book nor the translation and offered no way out, which is the dead end
		// docs/NKJV_FLOW.md's I1 forbids. renderNotice (notice.go) is now the one
		// place that idea lives, and it has the facts to say it properly — a
		// heading, the reason, and a link to a translation that carries the
		// passage. This branch stays only as a guard: a chapter that somehow
		// exists with no verses renders as an empty article rather than a lie.
		return ""
	}
	var b strings.Builder
	// The psalm's own title, above everything, where every app pane sets it.
	// It is Scripture's title for the psalm rather than a section heading,
	// so it is unnumbered and italic and never enters a verse — the separation
	// BibleData keeps between Superscriptions and Verse.Text is the whole
	// reason it can be drawn here at all. The stylesheet (.text p.pst) sets it
	// ragged, as every app pane but Android from API 35 sets it, and
	// unhyphenated, as the Windows and Linux pane sets it; the Apple panes and
	// Android hyphenate it. Both are known differences
	// (docs/READING_TYPOGRAPHY.md, "Justified prose").
	//
	// Only the Psalter has these, and after the acrostic lift Psalm 119 has
	// none: its ALEPH is a stanza heading now, so this simply does not fire
	// there. A nil BibleData yields an empty title and skips the line, which is
	// what keeps the existing chapterBody golden (chapter_tint_test.go) byte
	// identical.
	// Drawn as the panes draw it (Superscription.DrawnText): a title that
	// names the divine name sets it in small capitals, as the verses do.
	if title := strings.TrimSpace(bd.SuperscriptionFor(book, chapter).DrawnText()); title != "" {
		fmt.Fprintf(&b, `<p class="pst">%s</p>`, template.HTMLEscapeString(title))
	}
	// Paragraphs come from the APP's rule, not a web-specific one, so the page
	// breaks where the reading pane breaks. A paragraph that OPENS with a poetic
	// verse is marked .pm: the app skips its reporter indent and sets it ragged
	// rather than justified, because a psalm is lines, not prose.
	// Blocks, not paragraphs: the publisher's section headings stand among
	// them, in the places the publisher put them and the reading pane sets
	// them. A page that dropped them would be a different page from the app's.
	// The holes omitted verses leave, marked where the apps mark them
	// (verse_gaps.go). The page always carries its footnotes, so it always
	// marks them.
	gaps := bibletext.GapsBefore(versionID, book, chapter, verses)
	for _, blk := range bibletext.ChapterBlocks(bd, book, chapter, verses) {
		if blk.HeadingText != "" {
			fmt.Fprintf(&b, `<h2 class="sec">%s</h2>`,
				template.HTMLEscapeString(blk.HeadingText))
			continue
		}
		para := blk.Verses
		if len(para) == 0 {
			continue
		}
		if bibletext.VerseIsPoetic(para[0].Text) {
			b.WriteString(`<p class="pm">`)
		} else {
			b.WriteString(`<p>`)
		}
		b.WriteString(paragraphBody(versionID, book, para, gaps))
		b.WriteString(`</p>`)
	}
	return b.String()
}

// paragraphBody renders the verses of one paragraph, joining them the way the
// app does: a join touching a poetic verse is a line break, everything else is
// a space. An omitted verse's mark stands after the join and before the next
// verse's number, outside that verse's span — it is the hole's, not the
// verse's — with a body-size space after it, as the app panes write it.
func paragraphBody(versionID, book string, verses []bibletext.Verse, gaps map[int][]int) string {
	var b strings.Builder
	for i, v := range verses {
		if i > 0 {
			if bibletext.PoeticJoin(verses[i-1].Text, v.Text) {
				b.WriteString(`<br>`)
			} else {
				b.WriteByte(' ')
			}
		}
		for _, n := range gaps[v.Verse] {
			fmt.Fprintf(&b, `<span class="vg">%s</span> `, template.HTMLEscapeString(bibletext.VerseGapMark(n)))
		}
		fmt.Fprintf(&b, `<span class="v" id="v%d">`, v.Verse)
		// An ORDINARY space after the number, not a no-break one. The page can
		// afford to let a superscript sit at a line end; a reader copying a
		// verse out of the page cannot afford a character nobody typed, and a
		// no-break space pasted into a document is exactly that. The app's own
		// surfaces strip it on the way out (outbound_text.go); the page has no
		// such moment, so it must not put one there in the first place.
		fmt.Fprintf(&b, `<sup class="n"><a href="#v%d">%d</a></sup> `, v.Verse, v.Verse)
		// RUNS, not a whole-verse yes/no. This asked IsWordsOfChrist until the
		// app grew per-edition span tables and the page did not: a verse where
		// Christ answers somebody came out entirely red, the other speaker
		// included (John 4:9 reddened the Samaritan woman), and every
		// translation was painted with the WEB's marks because that question
		// takes no version. RedLetterRuns asks the edition's own table.
		//
		// The runs concatenate back to the verse exactly, so each is escaped and
		// emitted in turn. Escape first, then turn authored poem breaks into
		// real <br> — a bare "\n" is only whitespace in HTML and would flatten a
		// psalm to prose.
		for _, run := range bibletext.RedLetterRuns(versionID, v) {
			text := strings.ReplaceAll(template.HTMLEscapeString(run.Text), "\n", "<br>")
			if text == "" {
				continue
			}
			if run.Italic {
				// The translators' supplied words, as the edition discloses
				// them. Inside the red span where the two overlap, so a
				// supplied word in Christ's words stays red AND italic.
				text = "<i>" + text + "</i>"
			}
			if run.Red {
				fmt.Fprintf(&b, `<span class="wj">%s</span>`, text)
			} else {
				b.WriteString(text)
			}
		}
		b.WriteString(`</span>`)
	}
	return b.String()
}

// chapterPreview is the unfurl text: the opening of the chapter, trimmed to a
// sentence-ish length so a shared link reads well in a message thread. It is
// the page's og:description, which a messenger shows a PERSON under the link.
//
// In the form the app shares a verse in (bibletext.VerseSharedText): the divine
// name in the small capitals the page draws it with, which is what the account
// holder chose for every verse a reader sends. The stored "Lord" would be a
// spelling no page of the edition shows, and the one that erases the
// distinction the small capitals carry (docs/DIVINE_NAME.md). A verse that
// marks nothing — every verse of the public-domain editions — is unchanged.
func chapterPreview(verses []bibletext.Verse) string {
	var b strings.Builder
	for _, v := range verses {
		if b.Len() > 180 {
			break
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strings.Join(strings.Fields(bibletext.VerseSharedText(v)), " "))
	}
	s := b.String()
	if len(s) > 200 {
		if cut := strings.LastIndexByte(s[:200], ' '); cut > 0 {
			s = s[:cut]
		} else {
			// No space to cut at: back off to a whole character, so a small
			// capital (two or three bytes) is never split.
			cut = 200
			for cut > 0 && !utf8.RuneStart(s[cut]) {
				cut--
			}
			s = s[:cut]
		}
		s = strings.TrimRight(s, " ,;:—–") + " . . ."
	}
	return s
}

// chapterDescription is the same opening for a MACHINE: the page's
// <meta name="description">, which search engines read and show. Text for a
// machine takes the divine name in CAPITALS (bibletext.OutboundText), as an AI
// request does — "LORD", the plain-text convention of every other edition —
// because a small capital has no Unicode equivalence to the letter it is drawn
// for, so text matched against "LORD" or "Lord" does not match "Lᴏʀᴅ"
// (docs/DIVINE_NAME.md). It is the preview's own words, cut where the preview
// is cut; for a preview with no small capitals, every public-domain chapter's,
// it is the preview.
func chapterDescription(preview string) string {
	return bibletext.OutboundText(preview)
}

// navBar carries the version switcher and the trail back up. The switcher links
// to the same book and chapter in each other version, and reader.js appends the
// current verse fragment at runtime (carryVerse) so switching keeps your place —
// matching the app. The fragment cannot be baked in here: it is not known until
// someone opens the page with a verse in the URL. What can be baked in is where
// each verse of this chapter lands in the other version, for a chapter the two
// number differently (switcherVerseMap), so the carried verse is the same
// passage rather than the same number.
func navBar(v loadedVersion, all []loadedVersion, book, slug string, chapter int) string {
	var b strings.Builder
	b.WriteString(`<nav class="top"><a class="home" href="../../../">BibleText</a><span class="crumbs">`)
	fmt.Fprintf(&b, `<a href="../../">%s</a> <span class="sep">/</span> <a href="../">%s</a>`,
		template.HTMLEscapeString(strings.ToUpper(v.ID)), template.HTMLEscapeString(book))
	b.WriteString(`</span><span class="vers">`)
	for _, other := range all {
		if !hasChapter(other, book, chapter) {
			continue
		}
		cls := "vpick"
		vmap := ""
		if other.ID == v.ID {
			cls = "vpick on"
		} else if m, ok := switcherVerseMap(v, other, all, book, chapter); ok {
			vmap = ` data-vmap="` + m + `"`
		}
		otherSlug, _ := bibletext.BookSlug(book)
		fmt.Fprintf(&b, `<a class="%s" title="%s"%s href="../../../%s/%s/%d/">%s</a>`,
			cls, template.HTMLEscapeString(other.Name), vmap, other.ID, otherSlug, chapter,
			template.HTMLEscapeString(strings.ToUpper(other.ID)))
	}
	b.WriteString(`</span></nav>`)
	// "Go to" gets its own centred line under the nav row, so it competes with
	// neither the trail nor the version pills for width. It is a real link to
	// the book grid, so it works with JavaScript off; reader.js upgrades it
	// into a reference type-ahead.
	b.WriteString(`<div class="gotorow"><a class="goto" id="gotobtn" href="../../">Go to</a></div>`)
	return b.String()
}

// switcherVerseMap is where each verse of this chapter of v lands in other,
// for reader.js to carry a shared verse across the switch (carryVerse), and
// false when the two number the chapter alike and the verse travels as it is.
//
// Whether they do is the question the notice pages ask of their offers,
// numberingDiff over bibletext.ChapterNumberingDifference, so both kinds of
// page agree on which chapters differ. Where they do, every verse of this
// chapter goes through bibletext.MapVerse — the versification tables, never a
// list kept here — and each one other really has is written as
// "verse:chapter.verse.place": its chapter and number there, and its place
// among that chapter's verses, counted from 0, which is what lets reader.js
// tell a range that lands as one passage from one that would take in verses
// nobody sent. A verse other lacks, or a book whose numbering does not
// correspond at all (no book of the published translations; the WEBC's Greek
// Esther keeps the Hebrew numbers), is left out, so an empty map is a chapter
// no verse of which can be carried.
func switcherVerseMap(v, other loadedVersion, all []loadedVersion, book string, chapter int) (string, bool) {
	if numberingDiff(v.ID, other.ID, book, chapter, all) == bibletext.NumberingSame {
		return "", false
	}
	var toks []string
	for _, verse := range v.bible.Verses[book][chapter] {
		ch, n, _ := bibletext.MapVerse(v.ID, other.ID, book, chapter, verse.Verse)
		if ch == 0 {
			continue
		}
		place, has := 0, false
		for _, there := range other.bible.Verses[book][ch] {
			switch {
			case there.Verse < n:
				place++
			case there.Verse == n:
				has = true
			}
		}
		if !has {
			continue
		}
		toks = append(toks, fmt.Sprintf("%d:%d.%d.%d", verse.Verse, ch, n, place))
	}
	return strings.Join(toks, " "), true
}

// arrowLink is one chapter arrow. A missing neighbour stays in the layout as a
// dimmed, unclickable glyph rather than vanishing, so the pair does not jump
// sideways at the first or last chapter of a book.
func arrowLink(glyph, rel, book string, chapter int) string {
	if chapter <= 0 {
		return fmt.Sprintf(`<span class="arrow off" aria-hidden="true">%s</span>`, glyph)
	}
	return fmt.Sprintf(`<a class="arrow" rel="%s" href="../%d/" title="%s %d" aria-label="%s %d">%s</a>`,
		rel, chapter, template.HTMLEscapeString(book), chapter,
		template.HTMLEscapeString(book), chapter, glyph)
}

func hasChapter(v loadedVersion, book string, chapter int) bool {
	return len(v.bible.Verses[book][chapter]) > 0
}

func renderBookList(v loadedVersion, all []loadedVersion) string {
	var b strings.Builder
	b.WriteString(`<div class="wrap"><nav class="top plain"><a class="home" href="../">BibleText</a><span class="vers">`)
	for _, other := range all {
		cls := "vpick"
		if other.ID == v.ID {
			cls = "vpick on"
		}
		fmt.Fprintf(&b, `<a class="%s" title="%s" href="../%s/">%s</a>`,
			cls, template.HTMLEscapeString(other.Name), other.ID, strings.ToUpper(other.ID))
	}
	b.WriteString(`</span></nav>`)
	fmt.Fprintf(&b, `<h1 class="ref">%s</h1><p class="ver">Choose a book</p><ul class="grid">`,
		template.HTMLEscapeString(v.Name))
	for _, book := range v.bible.Books {
		slug, ok := bibletext.BookSlug(book)
		if !ok || len(v.bible.Verses[book]) == 0 {
			continue
		}
		fmt.Fprintf(&b, `<li><a href="%s/">%s</a></li>`, slug, template.HTMLEscapeString(book))
	}
	b.WriteString(`</ul></div>`)
	return pageShellHead(v.Name+" | BibleText", v.Name, "Read the "+v.Name+" — free, no ads, no account.",
		"https://bibletext.co.uk/"+v.ID+"/", b.String(), 1, headFor(v))
}

func renderChapterList(v loadedVersion, book, slug string, chapters []int) string {
	var b strings.Builder
	b.WriteString(`<div class="wrap"><nav class="top plain"><a class="home" href="../../">BibleText</a><span class="crumbs">`)
	fmt.Fprintf(&b, `<a href="../">%s</a>`, template.HTMLEscapeString(strings.ToUpper(v.ID)))
	b.WriteString(`</span></nav>`)
	fmt.Fprintf(&b, `<h1 class="ref">%s</h1><p class="ver">%s — choose a chapter</p><ul class="grid nums">`,
		template.HTMLEscapeString(book), template.HTMLEscapeString(v.Name))
	for _, c := range chapters {
		fmt.Fprintf(&b, `<li><a href="%d/">%d</a></li>`, c, c)
	}
	b.WriteString(`</ul></div>`)
	title := book + " — " + v.Name + " | BibleText"
	return pageShellHead(title, book+" ("+v.Name+")",
		fmt.Sprintf("%s has %d chapters. Read it free in the %s.", book, len(chapters), v.Name),
		"https://bibletext.co.uk/"+v.ID+"/"+slug+"/", b.String(), 2, headFor(v))
}

// writeNotFound emits the SITE-WIDE 404 at the root. GitHub Pages serves it for
// any unknown path, which is the only server-side hook a static host offers —
// so it is where a mistyped or aging link gets rescued rather than dead-ending.
// Today that rescue is only the whole-Bible links below: the body is fixed
// apart from the licensed editions `versions` carries, and the #guess paragraph
// is left empty — nothing populates it. Any per-book or per-version guessing
// (and the care that would need, so a Catholic-only book is never offered
// under a version lacking it) remains to be written.
//
// THE NOTICE VERSIONS ARE DELIBERATELY NOT IN THIS LIST. The sentence above the
// links is "That page isn't here — but the whole Bible is", and every item
// under it has to make that true. /nkjv/ with the NKJV's text off does not: it
// is a signpost, not a Bible, and a reader who has just failed to find a page
// would be sent to another page with no words on it. With the text on it can
// finish the sentence, so it joins the list — after the three, which keep the
// bytes they have always had.
//
// (The canon-gap pages are a different matter and need no entry here: they live
// at real paths under the published versions, so they are reached directly
// rather than through the 404.)
func writeNotFound(site *siteWriter, versions []loadedVersion) error {
	licensed := ""
	for _, v := range versions {
		if v.licence != nil {
			licensed += fmt.Sprintf(`<li><a href="/%s/">%s</a></li>`, v.ID, template.HTMLEscapeString(v.Name))
		}
	}
	body := `<div class="wrap"><h1 class="ref">Not found</h1>` +
		`<p class="ver">That page isn't here — but the whole Bible is.</p>` +
		`<p id="guess" class="guess"></p>` +
		`<ul class="grid"><li><a href="/web/">World English Bible</a></li>` +
		`<li><a href="/bsb/">Berean Standard Bible</a></li>` +
		`<li><a href="/webc/">WEB Catholic</a></li>` + licensed + `</ul></div>`
	page := pageShell("Not found | BibleText", "BibleText",
		"Read the Bible online — free, no ads, no account.", "", body, 0)
	// The 404 lives at the site root, so its asset paths must be absolute.
	page = strings.ReplaceAll(page, `href="assets/`, `href="/assets/`)
	page = strings.ReplaceAll(page, `src="assets/`, `src="/assets/`)
	return site.write("404.html", page)
}

// chapterNotes writes the chapter's footnote section — the translators' own
// wording-and-manuscript notes, the ones explaining a verse the translation
// omits, any riding on a psalm's title, and a note the feed ran into a
// section heading's words.
//
// ALWAYS VISIBLE, not a disclosure. The site has no settings and no scripting,
// so there is no toggle to honour and nothing to remember a choice in; a
// <details> would ask every reader to discover the apparatus for themselves on
// every page. The app shows the section to a reader who has asked for it, and
// the page's answer to "who asked for it" is that a reader who scrolled past
// the end of the chapter did.
//
// It sits OUTSIDE </article>, which is deliberate: the article is the scripture,
// and the apparatus is about it. Nothing here can reach a verse.
//
// Ordering, keying and the cross-reference exclusion all come from
// bibletext.ChapterFootnoteEntries rather than being worked out again here, so
// the page cannot drift from the app. That exclusion is why the NKJV
// contributes nothing when its text is published (nkjv_text.go) — its verses'
// apparatus is cross-references, whose display is an open licensing question,
// and the notes kept on its headings are not listed at all — and with its
// text off a licensed chapter has no page here at all (notice.go, which never
// calls chapterBody).
func chapterNotes(bd *bibletext.BibleData, book string, chapter int, verses []bibletext.Verse) string {
	entries := bibletext.ChapterFootnoteEntries(bd, book, chapter, verses)
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<aside class="notes"><h2>Notes</h2><dl>`)
	for _, e := range entries {
		fmt.Fprintf(&b, `<dt>%s</dt><dd>%s</dd>`,
			template.HTMLEscapeString(e.Key), template.HTMLEscapeString(e.Text))
	}
	b.WriteString(`</dl></aside>`)
	return b.String()
}
