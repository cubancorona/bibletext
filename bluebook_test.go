package bibletext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Bluebook conformance suite for verse sharing.
//
// Every case below is grounded in a real, online Bluebook / legal-citation example,
// style guide, or practice quiz — the source URL rides with each case. The corpus was
// harvested from these authorities (Rule 15.8 "The Bible", Rule 5 "Quotations"):
//
//	Rule 15.8 / Bible citation form:
//	  https://www.liberty.edu/casas/academic-success-center/writing-style-guides/bluebook-resources/
//	  https://library.ju.edu/bluebook-citation/secondary-sources
//	  https://libguides.law.ucdavis.edu/c.php?g=1014499&p=7371167
//	  https://harvardlawreview.org/blog/2023/06/on-taboos-morality-and-bluebook-citations/
//	  https://en.wikipedia.org/wiki/Bible_citation
//	  https://libguides.princeton.edu/religion/citingsacredtexts
//	  https://sbtswriting.squarespace.com/blog/2018/10/17/bible-references-citations-and-translations-a-how-to-guide
//	Rule 5 / quotations (50-word block-quote threshold, quotation marks):
//	  https://www.monmouth.edu/resources-for-writers/documents/bluebook-quotations.pdf/
//	  https://www.ubalt.edu/law/assets/documents/Due%20Diligence%20Guide%20Effective%20Use%20of%20Quotations%20Spring%202018.pdf
//	  https://blog.legaleasecitations.com/bluebook-tip-block-quotes/
//
// The app's surface under test: citationForSelection -> "Book C:V" / "Book C:V–W"
// (en dash) / "Book C"; formatBibleQuote -> Rule 5 marks; cleanQuoteText -> verse
// number stripping; citationLine / composeShareText -> the assembled share.

// bbChapter builds an AppState whose current chapter holds the given verses (by
// number -> text), so citationForSelection / cleanQuoteText can be exercised. Verses
// are stored in ascending number order, matching how a real chapter reads.
func bbChapter(book string, chapter int, verses map[int]string) *AppState {
	bd := NewBibleData()
	bd.Books = []string{book}
	var vs []Verse
	for n := 1; n <= 200; n++ {
		if t, ok := verses[n]; ok {
			vs = append(vs, Verse{BookName: book, Chapter: chapter, Verse: n, Text: t})
		}
	}
	bd.Verses[book] = map[int][]Verse{chapter: vs}
	return &AppState{Bible: bd, CurrentBook: book, CurrentChapter: chapter}
}

// joinVerses concatenates a chapter's verse texts in number order — the shape a
// whole-verse reading-view selection arrives in.
func joinVerses(verses map[int]string) string {
	var parts []string
	for n := 1; n <= 200; n++ {
		if t, ok := verses[n]; ok {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// --- Rule 15.8: the citation reference form -----------------------------------

func TestBluebookCitationForm(t *testing.T) {
	cases := []struct {
		name    string
		book    string
		chapter int
		verses  map[int]string
		sel     string // explicit selection; "" => the joined verse text
		want    string
		src     string
	}{
		{
			name: "single verse, colon between chapter and verse",
			book: "John", chapter: 3,
			verses: map[int]string{16: "For God so loved the world, that he gave his one and only Son, that whoever believes in him should not perish."},
			want:   "John 3:16",
			src:    "liberty.edu bluebook-resources; bibliography.com",
		},
		{
			name: "short verse (Jesus wept) still pins to its number",
			book: "John", chapter: 11,
			verses: map[int]string{35: "Jesus wept, moved with compassion for them."},
			want:   "John 11:35",
			src:    "harvardlawreview.org/blog/2023/06 (taboos & Bluebook citations)",
		},
		{
			name: "same-chapter verse RANGE uses an en dash, chapter not repeated",
			book: "John", chapter: 3,
			verses: map[int]string{
				16: "For God so loved the world, that he gave his one and only Son, that whoever believes in him should not perish.",
				17: "For God didn't send his Son into the world to judge the world, but that the world should be saved through him.",
			},
			want: "John 3:16–17", // en dash U+2013, no spaces
			src:  "en.wikipedia.org/wiki/Bible_citation (John 3:16–17)",
		},
		{
			name: "three contiguous verses collapse to a single range (not a comma list)",
			book: "Matthew", chapter: 5,
			verses: map[int]string{
				3: "Blessed are the poor in spirit, for theirs is the Kingdom of Heaven, a promise sure.",
				4: "Blessed are those who mourn, for they shall be comforted in the fullness of time.",
				5: "Blessed are the gentle, for they shall inherit the earth that the Lord has made.",
			},
			want: "Matthew 5:3–5",
			src:  "en.wikipedia.org/wiki/Bible_citation (contiguous range form)",
		},
		{
			name: "numbered book keeps its numeral, spelled out in full",
			book: "2 Kings", chapter: 11,
			verses: map[int]string{8: "You shall surround the king on every side, each man with his weapons in his hand."},
			want:   "2 Kings 11:8",
			src:    "libguides.princeton.edu/religion/citingsacredtexts (2 Kings 11:8)",
		},
		{
			name: "numbered book, en-dash range",
			book: "1 Corinthians", chapter: 13,
			verses: map[int]string{
				4: "Love is patient and is kind. Love doesn't envy. Love doesn't brag, is not proud.",
				5: "Love doesn't behave itself inappropriately, doesn't seek its own way, is not provoked.",
			},
			want: "1 Corinthians 13:4–5",
			src:  "libguides.law.ucdavis.edu; en.wikipedia.org/wiki/Bible_citation",
		},
		{
			name: "multi-word book name is spelled out in full",
			book: "Song of Solomon", chapter: 2,
			verses: map[int]string{1: "I am a rose of Sharon, a lily of the valleys of the field."},
			want:   "Song of Solomon 2:1",
			src:    "Bluebook spells the book out (no Bible abbreviation table)",
		},
		{
			name: "unmatched selection falls back to the chapter-only form",
			book: "John", chapter: 3,
			verses: map[int]string{16: "For God so loved the world, that he gave his one and only Son."},
			sel:    "a phrase that appears nowhere in this chapter whatsoever",
			want:   "John 3",
			src:    "en.wikipedia.org/wiki/Bible_citation (chapter-only form, e.g. John 3)",
		},
	}
	for _, c := range cases {
		state := bbChapter(c.book, c.chapter, c.verses)
		sel := c.sel
		if sel == "" {
			sel = joinVerses(c.verses)
		}
		if got := citationForSelection(state, sel, selSpan{}); got != c.want {
			t.Errorf("%s [%s]:\n got %q\nwant %q", c.name, c.src, got, c.want)
		}
	}
}

// TestBluebookDashes pins the two distinct dashes: an EN dash (U+2013) inside a verse
// range, and an EM dash (U+2014) introducing the attribution line. Mixing them up is
// the most common range-citation error the sources warn about.
func TestBluebookDashes(t *testing.T) {
	state := bbChapter("John", 3, map[int]string{
		16: "For God so loved the world, that he gave his one and only Son, that whoever believes in him should not perish.",
		17: "For God didn't send his Son into the world to judge the world, but that the world should be saved through him.",
	})
	cite := citationForSelection(state, joinVerses(map[int]string{
		16: "For God so loved the world, that he gave his one and only Son, that whoever believes in him should not perish.",
		17: "For God didn't send his Son into the world to judge the world, but that the world should be saved through him.",
	}), selSpan{})
	if !strings.ContainsRune(cite, '–') {
		t.Errorf("range citation must use an en dash (U+2013); got %q", cite)
	}
	if strings.ContainsRune(cite, '-') {
		t.Errorf("range citation must NOT use a hyphen; got %q", cite)
	}
	line := citationLine("John 3:16", "World English Bible")
	if !strings.HasPrefix(line, "— ") {
		t.Errorf("attribution line must start with an em dash (U+2014); got %q", line)
	}
}

// --- Rule 5: quotations -------------------------------------------------------

func TestBluebookQuotationRule5(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		src  string
	}{
		{
			"short quote with no marks of its own gets double quotation marks",
			"For God so loved the world, that he gave his one and only Son.",
			"“For God so loved the world, that he gave his one and only Son.”",
			"monmouth.edu bluebook-quotations.pdf (short quote, inline, double marks)",
		},
		{
			"verse with internal double quotes nests them to single inside the outer pair",
			"He answered, “It is written, ‘Man shall not live by bread alone.’”",
			"“He answered, ‘It is written, ‘Man shall not live by bread alone.’’”",
			"ubalt.edu Due Diligence Guide (Rule 5.1(b): double outside, single inside)",
		},
		{
			"straight double quotes are out-of-domain (scripture is curly) — left verbatim",
			"He said, \"Peace be with you.\"",
			"He said, \"Peace be with you.\"",
			"grammarbook.com — a straight \" may be an inch/ditto mark, so the app won't re-nest it",
		},
		{
			"verse that OPENS a quotation is balanced, then nested + wrapped",
			"“Blessed are the poor in spirit, for theirs is the Kingdom of Heaven.",
			"“Blessed are the poor in spirit, for theirs is the Kingdom of Heaven.”",
			"leading mark must survive; balanced for a self-contained share",
		},
		{
			"John 18:38: internal quotations nest to single inside the outer double",
			"“What is truth?” Pilate asked. And having said this, he told them, “I find no basis for a charge against Him.",
			"“‘What is truth?’ Pilate asked. And having said this, he told them, ‘I find no basis for a charge against Him.’”",
			"nested quotations take single marks (Rule 5.1(b))",
		},
		{
			"apostrophes are not double quotes, so the verse is still wrapped",
			"Don't be afraid; only believe.",
			"“Don't be afraid; only believe.”",
			"monmouth.edu (single marks/apostrophes don't conflict with outer doubles)",
		},
		{
			"verse that OPENS an embedded single-quoted citation is closed, not left dangling",
			"David says about Him: ‘I saw the Lord always before me; because He is at my right hand, I will not be shaken.",
			"“David says about Him: ‘I saw the Lord always before me; because He is at my right hand, I will not be shaken.’”",
			"Acts 2:25 opens David's psalm citation, which closes in v28 — the inner single must be matched (Rule 5.1(b))",
		},
		{
			"a curly apostrophe (God’s) is never mistaken for an unclosed inner single",
			"He was delivered up by God’s set plan and foreknowledge.",
			"“He was delivered up by God’s set plan and foreknowledge.”",
			"Acts 2:23 (BSB): closeInnerSingles counts the unambiguous opener ‘ only, so ’ apostrophes add no spurious mark",
		},
		{"empty stays empty", "", "", "degenerate guard"},
	}
	for _, c := range cases {
		if got := formatBibleQuote(c.in); got != c.want {
			t.Errorf("%s [%s]:\n got %q\nwant %q", c.name, c.src, got, c.want)
		}
	}
}

// TestBluebookBlockQuoteThreshold is the Rule 5 50-word boundary: 49 words is an
// inline quotation (double marks); 50 or more is a block quotation (NO marks).
// Sources state "50 or more words"; the exact 49/50 specimen is synthesized to pin
// the boundary the rule describes.
func TestBluebookBlockQuoteThreshold(t *testing.T) {
	const src = "monmouth.edu bluebook-quotations.pdf; ubalt.edu Due Diligence Guide; legaleasecitations.com"
	// n words ending on a period, so the count is the only variable (a complete
	// sentence gets no end-omission mark — see TestBluebookEndOmission).
	w := func(n int) string { return strings.Repeat("word ", n-1) + "word." }

	if got, in := formatBibleQuote(w(49)), w(49); got != "“[W]"+in[1:]+"”" {
		t.Errorf("49 words must be inline-quoted [%s]:\n got %q", src, got)
	}
	if got, in := formatBibleQuote(w(50)), w(50); got != "[W]"+in[1:] {
		t.Errorf("50 words must be a block quote with NO marks [%s]:\n got %q", src, got)
	}
	if got, in := formatBibleQuote(w(51)), w(51); got != "[W]"+in[1:] {
		t.Errorf("51 words must be a block quote with NO marks [%s]:\n got %q", src, got)
	}
	if blockQuoteWords != 50 {
		t.Errorf("Bluebook Rule 5 block threshold should be 50, got %d", blockQuoteWords)
	}
}

// --- verse-number stripping (precondition for a clean quote) ------------------

func TestBluebookVerseNumberStripping(t *testing.T) {
	t.Run("leading marker removed", func(t *testing.T) {
		st := bbChapter("John", 11, map[int]string{35: "Jesus wept, moved with compassion."})
		if got := cleanQuoteText(st, "35 Jesus wept, moved with compassion."); got != "Jesus wept, moved with compassion." {
			t.Errorf("got %q", got)
		}
	})
	t.Run("each verse's marker removed across a range", func(t *testing.T) {
		v := map[int]string{
			16: "For God so loved the world, that he gave his one and only Son,",
			17: "For God didn't send his Son into the world to judge the world,",
		}
		st := bbChapter("John", 3, v)
		raw := "16 " + v[16] + " 17 " + v[17]
		want := v[16] + " " + v[17]
		if got := cleanQuoteText(st, raw); got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	})
	t.Run("a number inside the text is NOT stripped", func(t *testing.T) {
		st := bbChapter("Revelation", 7, map[int]string{4: "I heard the number of those who were sealed, 144,000,"})
		if got := cleanQuoteText(st, "4 I heard the number of those who were sealed, 144,000,"); got != "I heard the number of those who were sealed, 144,000," {
			t.Errorf("got %q", got)
		}
	})
}

// --- the assembled share (citation line + composition) ------------------------

func TestBluebookCitationLine(t *testing.T) {
	cases := []struct{ cite, version, want string }{
		{"John 3:16", "World English Bible", "— John 3:16 (World English Bible)"},
		{"John 11:35", "Berean Standard Bible", "— John 11:35 (Berean Standard Bible)"},
		{"1 Corinthians 13:4–5", "World English Bible", "— 1 Corinthians 13:4–5 (World English Bible)"},
	}
	for _, c := range cases {
		if got := citationLine(c.cite, c.version); got != c.want {
			t.Errorf("citationLine(%q,%q):\n got %q\nwant %q", c.cite, c.version, got, c.want)
		}
	}
	// Version is always spelled OUT, never an initialism (Bluebook names the version
	// in full: "(King James)", never "(KJV)").
	// Source: library.ju.edu/bluebook-citation; libguides.law.ucdavis.edu.
	for _, bad := range []string{"WEB", "BSB"} {
		if strings.Contains(citationLine("John 3:16", "World English Bible"), "("+bad+")") {
			t.Errorf("citation must not use the initialism (%s)", bad)
		}
	}
}

// TestBluebookSharePipeline runs the full text-share path on real verses, end to end.
func TestBluebookSharePipeline(t *testing.T) {
	t.Run("short verse: inline quotes + spelled-out version (WEB)", func(t *testing.T) {
		st := bbChapter("John", 11, map[int]string{35: "Jesus wept."})
		st.CurrentBook, st.CurrentChapter = "John", 11
		quote := formatBibleQuote(cleanQuoteText(st, "35 Jesus wept."))
		cite := citationForSelection(st, "Jesus wept.", selSpan{})
		got := composeShareText(quote, cite, "World English Bible")
		want := "“Jesus wept.”\n\n— John 11:35 (World English Bible)"
		if got != want {
			t.Errorf("\n got %q\nwant %q\n[src: harvardlawreview.org/blog/2023/06]", got, want)
		}
	})

	t.Run("long passage (50+ words): block form, NO outer quotes (BSB)", func(t *testing.T) {
		// 1 Corinthians 13:4-7 (BSB), ~70 words — exceeds the Rule 5 block threshold.
		text := "Love is patient, love is kind. It does not envy, it does not boast, it is not proud. It is not rude, it is not self-seeking, it is not easily angered, it keeps no account of wrongs. Love takes no pleasure in evil, but rejoices in the truth. It bears all things, believes all things, hopes all things, endures all things."
		quote := formatBibleQuote(text)
		if strings.HasPrefix(quote, "“") {
			t.Errorf("a 50+ word passage must not be wrapped in quotation marks; got leading mark")
		}
		got := composeShareText(quote, "1 Corinthians 13:4–7", "Berean Standard Bible")
		want := text + "\n\n— 1 Corinthians 13:4–7 (Berean Standard Bible)"
		if got != want {
			t.Errorf("\n got %q\nwant %q", got, want)
		}
	})
}

// TestBluebookQuoteMarkBalancing covers the rule that a shared fragment must be a
// balanced, self-contained quotation: a closing mark whose opener is in the
// surrounding (unselected) text gains a leading opener; an opener whose closer is in
// the surrounding text gains a trailing closer.
func TestBluebookQuoteMarkBalancing(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"already balanced is unchanged", "“Let there be light,” he said.", "“Let there be light,” he said."},
		{"no quotation marks is unchanged", "Jesus wept.", "Jesus wept."},
		{"dangling closer gains a leading opener", "truth?” Pilate asked.", "“truth?” Pilate asked."},
		{"dangling opener gains a trailing closer", "he said, “Follow me.", "he said, “Follow me.”"},
		{"close-then-open (John 18:38 fragment) gains both marks", "What is truth?” He told them, “I find no basis.", "“What is truth?” He told them, “I find no basis.”"},
		{"verse opening a multi-verse quotation gains a closer", "“Blessed are the poor in spirit.", "“Blessed are the poor in spirit.”"},
	}
	for _, c := range cases {
		if got := balanceQuoteMarks(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestBluebookFragmentPinsToVerse is the citation half of the John 18:38 fragment
// defect: a selection that OMITS the verse's leading quotation mark must still pin
// to its verse (bidirectional match), not fall back to the chapter-only "John 18".
func TestBluebookFragmentPinsToVerse(t *testing.T) {
	full := "“What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no basis for a charge against Him."
	st := bbChapter("John", 18, map[int]string{38: full})
	frag := "What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no basis for a charge against Him." // leading “ omitted
	if got := citationForSelection(st, frag, selSpan{}); got != "John 18:38" {
		t.Errorf("a fragment must still pin to John 18:38, got %q", got)
	}
}

// TestBluebookFragmentSharePipeline is that same fragment case end to end: a fragment
// that omits the leading quote and ends mid-quotation produces a balanced quotation
// and the correct verse citation.
func TestBluebookFragmentSharePipeline(t *testing.T) {
	full := "“What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no basis for a charge against Him."
	st := bbChapter("John", 18, map[int]string{38: full})
	frag := "What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no basis for a charge against Him."
	quote := formatBibleQuote(cleanQuoteText(st, frag))
	cite := citationForSelection(st, frag, selSpan{})
	got := composeShareText(quote, cite, "Berean Standard Bible")
	want := "“‘What is truth?’ Pilate asked. And having said this, he went out again to the Jews and told them, ‘I find no basis for a charge against Him.’”\n\n— John 18:38 (Berean Standard Bible)"
	if got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// TestBluebookEndOmission covers Rule 5.3 end-of-quotation omissions: a selection cut
// off MID-SENTENCE gains the FOUR-dot form " . . . ." — the spaced ellipsis marking
// the omission PLUS the period closing the sentence, because a shared quotation
// always stands as its own sentence (the bare three-dot form is for a quotation that
// trails into the quoter's own sentence, which a card never has). Never the single
// glyph "…". A complete sentence (ends on . ! ?) gets nothing; the mark sits inside a
// trailing closing quote; and a selection that merely begins mid-sentence gets NO
// leading ellipsis (the Bluebook uses a bracketed capital there instead).
// Sources: legalbluebook.com Rule 5.3; templelawreview.org; cmlawlibraryblog.classcaster.net.
func TestBluebookEndOmission(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"mid-sentence cut (ends on a word) gains ellipsis + period", "told them, I find no", "told them, I find no . . . ."},
		{"ends on a comma (sentence continues) gains ellipsis + period", "For God so loved the world,", "For God so loved the world, . . . ."},
		{"complete sentence (period) gets nothing", "Jesus wept.", "Jesus wept."},
		{"ends on a question mark gets nothing", "What is truth?", "What is truth?"},
		{"ends on an exclamation gets nothing", "Fire!", "Fire!"},
		{"mark goes INSIDE a trailing closing quote", "he told them, I find no”", "he told them, I find no . . . .”"},
		{"complete sentence inside a closing quote gets nothing", "a charge against Him.”", "a charge against Him.”"},
		{"already-marked text is not doubled", "I find no . . . .", "I find no . . . ."},
		{"legacy three-dot text is not re-marked", "I find no . . .", "I find no . . ."},
		{"unpunctuated Selah after question mark gets nothing", "How long will you love vanity and seek after falsehood? Selah", "How long will you love vanity and seek after falsehood? Selah"},
		{"unpunctuated Selah after closing quote gets nothing", "Many say of me,\n“God will not deliver him.” Selah", "Many say of me,\n“God will not deliver him.” Selah"},
		{"unpunctuated Higgaion Selah after period gets nothing", "the wicked are ensnared by the work of their hands. Higgaion Selah", "the wicked are ensnared by the work of their hands. Higgaion Selah"},
		{"mid-sentence comma before Selah still marks omitted continuation", "May God be gracious to us and bless us,\nand cause His face to shine upon us, Selah", "May God be gracious to us and bless us,\nand cause His face to shine upon us, Selah . . . ."},
		{"place-name Selah mid-sentence still marks omitted continuation", "Send the lambs for the ruler of the land from Selah", "Send the lambs for the ruler of the land from Selah . . . ."},
		{"standalone parenthetical sentence ending in .) gets nothing", "(Now an omer is a tenth of an ephah.)", "(Now an omer is a tenth of an ephah.)"},
		{"parenthetical sentence after completed sentence gets nothing", "‘How is it that You ask a drink from Me?’ (For Jews have no dealings with Samaritans.)", "‘How is it that You ask a drink from Me?’ (For Jews have no dealings with Samaritans.)"},
		{"closing verse of multi-verse parenthetical ending in .) gets nothing", "the washing of cups, pitchers, bronze vessels, and couches.)", "the washing of cups, pitchers, bronze vessels, and couches.)"},
		{"bracketed sentence ending in .] gets nothing", "[Deliver me from my fear.]", "[Deliver me from my fear.]"},
		{"mid-sentence parenthetical question still marks omitted outer sentence", "Oh let me escape there (isn’t it a little one?)", "Oh let me escape there (isn’t it a little one?) . . . ."},
		{"lowercase-opened parenthetical question clause still marks omitted outer sentence", "(for how could someone who doesn’t know how to rule his own house take care of God’s assembly?)", "(for how could someone who doesn’t know how to rule his own house take care of God’s assembly?) . . . ."},
		{"host sentence with final period inside closing parenthesis gets nothing", "you circumcise a boy on the Sabbath (not that it is from Moses, but from the patriarchs.)", "you circumcise a boy on the Sabbath (not that it is from Moses, but from the patriarchs.)"},
		{"unpunctuated parenthetical mid-sentence still marks omission", "(for an inheritance to possess)", "(for an inheritance to possess) . . . ."},
		{"comma shielded by closing quote is dropped before ellipsis", "‘Please let me drink a little water from your jar,’", "‘Please let me drink a little water from your jar . . . .’"},
		{"semicolon shielded by closing quote is dropped before ellipsis", "“You shall not take a wife of the daughters of Canaan;”", "“You shall not take a wife of the daughters of Canaan . . . .”"},
		{"em-dash shielded by closing quote is dropped before ellipsis", "“lest he take of the tree of life, and eat, and live forever—”", "“lest he take of the tree of life, and eat, and live forever . . . .”"},
	}
	for _, c := range cases {
		if got := addEndOmission(c.in, '.'); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestShareQuoteUnpunctuatedSelahEndToEnd(t *testing.T) {
	// BSB (CC0 public domain) Psalms 4:2–3 and 67:1–2: unpunctuated Selah at
	// the end of a completed sentence takes no ellipsis, while a mid-sentence
	// ", Selah" whose sentence continues in the next verse still takes the
	// four-dot omission mark.
	st4 := bbChapter("Psalms", 4, map[int]string{
		2: "How long, O men, will my honor be maligned?\nHow long will you love vanity and seek after falsehood? Selah",
		3: "Know that the LORD has set apart the godly for Himself;\nthe LORD hears when I call to Him.",
	})
	got4, cite4, ok := shareQuoteForPassage(st4, "Psalms", 4, 2, 2)
	if !ok || cite4 != "Psalms 4:2" {
		t.Fatalf("Psalms 4:2: ok=%v cite=%q", ok, cite4)
	}
	want4 := "“How long, O men, will my honor be maligned?\nHow long will you love vanity and seek after falsehood? Selah”"
	if got4 != want4 {
		t.Errorf("Psalms 4:2:\n got %q\nwant %q", got4, want4)
	}
	// Ragged-cut sweep across the entire two-verse Selah fixture.
	corpus4, spans4 := chapterProse(st4)
	for e := 1; e <= len(corpus4); e++ {
		if e < len(corpus4) && !utf8.RuneStart(corpus4[e]) {
			continue
		}
		assertCutInvariants(t, st4, corpus4, spans4, "Psalms 4 cut", corpus4[:e])
	}

	st67 := bbChapter("Psalms", 67, map[int]string{
		1: "May God be gracious to us and bless us,\nand cause His face to shine upon us, Selah",
		2: "that Your ways may be known on earth,\nYour salvation among all nations.",
	})
	got67, cite67, ok := shareQuoteForPassage(st67, "Psalms", 67, 1, 1)
	if !ok || cite67 != "Psalms 67:1" {
		t.Fatalf("Psalms 67:1: ok=%v cite=%q", ok, cite67)
	}
	want67 := "“May God be gracious to us and bless us,\nand cause His face to shine upon us, Selah . . . .”"
	if got67 != want67 {
		t.Errorf("Psalms 67:1:\n got %q\nwant %q", got67, want67)
	}
	corpus67, spans67 := chapterProse(st67)
	for e := 1; e <= len(corpus67); e++ {
		if e < len(corpus67) && !utf8.RuneStart(corpus67[e]) {
			continue
		}
		assertCutInvariants(t, st67, corpus67, spans67, "Psalms 67 cut", corpus67[:e])
	}

	// Parenthetical sentences: John 4:9 (WEB/BSB) ends on ".)" with no omitted
	// words, whereas Genesis 19:20's mid-sentence "(isn’t it a little one?),"
	// omits the rest of the sentence when cut at ")".
	stJn4 := bbChapter("John", 4, map[int]string{
		9:  "The Samaritan woman therefore said to him, “How is it that you, being a Jew, ask for a drink from me, a Samaritan woman?” (For Jews have no dealings with Samaritans.)",
		10: "Jesus answered her, “If you knew the gift of God, and who it is who says to you, ‘Give me a drink,’ you would have asked him, and he would have given you living water.”",
	})
	gotJn4, _, ok := shareQuoteForPassage(stJn4, "John", 4, 9, 9)
	if !ok || strings.Contains(gotJn4, ". . .") {
		t.Errorf("John 4:9 complete parenthetical sentence must not carry ellipsis: %q", gotJn4)
	}
	corpusJn4, spansJn4 := chapterProse(stJn4)
	for e := 1; e <= len(corpusJn4); e++ {
		if e < len(corpusJn4) && !utf8.RuneStart(corpusJn4[e]) {
			continue
		}
		assertCutInvariants(t, stJn4, corpusJn4, spansJn4, "John 4 cut", corpusJn4[:e])
	}

	stGen19 := bbChapter("Genesis", 19, map[int]string{
		20: "See now, this city is near to flee to, and it is a little one. Oh let me escape there (isn’t it a little one?), and my soul will live.",
	})
	corpusGen19, spansGen19 := chapterProse(stGen19)
	for e := 1; e <= len(corpusGen19); e++ {
		if e < len(corpusGen19) && !utf8.RuneStart(corpusGen19[e]) {
			continue
		}
		assertCutInvariants(t, stGen19, corpusGen19, spansGen19, "Genesis 19 cut", corpusGen19[:e])
	}
}

// TestBluebookBracketedCapital covers Rule 5.3(b)(i) + 5.2(a): a share stands as its
// own sentence, so a selection that begins MID-SENTENCE must not open with an
// ellipsis — instead "capitalize the first letter of the quoted language and place
// it in brackets if it is not already capitalized". Scripture capitalizes every
// sentence opening, so a lowercase first letter reliably signals a mid-sentence
// start. Sources: law.georgetown.edu Basic Bluebook Rules (R5.3); Indigo Book
// R8.3.2 ("[T]he actual knowledge provision turns on . . . ."); Baron of the
// Bluebook R5.3(b) ("[B]orders are less of a barrier . . .").
func TestBluebookBracketedCapital(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"lowercase start is bracket-capitalized", "raised Him from the dead", "[R]aised Him from the dead"},
		{"already-capital start is untouched", "Raised Him from the dead", "Raised Him from the dead"},
		{"leading quotation mark is skipped", "“come to me, all you who labor", "“[C]ome to me, all you who labor"},
		{"leading single mark is skipped too", "‘why have you forsaken me?’", "‘[W]hy have you forsaken me?’"},
		{"digit start is left verbatim", "40 days and 40 nights", "40 days and 40 nights"},
		{"existing bracket is left verbatim", "[T]he Lord is my shepherd", "[T]he Lord is my shepherd"},
		{"empty stays empty", "", ""},
	}
	for _, c := range cases {
		if got := bracketStartCapital(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestBluebookTerminalPunctuation covers the Rule 5.3(b)(iii) detail that the
// four-dot form retains "the final punctuation of the sentence being quoted" — a
// question cut short ends " . . . ?", not " . . . .". Source: Baron of the Bluebook
// R5.3(b) ("Why, then, are certain scholars advocating less . . . ?").
func TestBluebookTerminalPunctuation(t *testing.T) {
	if got := addEndOmission("Why, then, are certain scholars advocating less", '?'); got != "Why, then, are certain scholars advocating less . . . ?" {
		t.Errorf("question terminal: got %q", got)
	}
	if got := addEndOmission("he said unto them", '!'); got != "he said unto them . . . !" {
		t.Errorf("exclamation terminal: got %q", got)
	}
	if got := addEndOmission("an unknown terminal falls back to a period", 'x'); got != "an unknown terminal falls back to a period . . . ." {
		t.Errorf("fallback terminal: got %q", got)
	}

	// originalSentenceTerminal reads the chapter itself: a selection cut inside a
	// question-ending sentence reports '?'.
	st := bbChapter("John", 11, map[int]string{
		25: "Jesus said to her, “I am the resurrection and the life. He who believes in me will still live, even if he dies.",
		26: "Whoever lives and believes in me will never die. Do you believe this?”",
	})
	if got := originalSentenceTerminal(st, "Whoever lives and believes in me will never die. Do you believe", -1, 0); got != '?' {
		t.Errorf("cut inside a question: got %q, want '?'", got)
	}
	if got := originalSentenceTerminal(st, "text that appears nowhere", -1, 0); got != '.' {
		t.Errorf("unmatched selection must fall back to '.': got %q", got)
	}

	// End to end: the whole pipeline renders “…never die. Do you believe . . . ?”.
	sel := "Whoever lives and believes in me will never die. Do you believe"
	quote := formatBibleQuote(cleanQuoteText(st, sel), originalSentenceTerminal(st, sel, -1, 0))
	if want := "“Whoever lives and believes in me will never die. Do you believe . . . ?”"; quote != want {
		t.Errorf("pipeline:\n got %q\nwant %q", quote, want)
	}
}

// TestBluebookEndOmissionPipeline is the end-omission case end to end: John 18:38
// (BSB), the selection cut at "...I find no" (mid-sentence) and missing the leading
// quote. Expect the leading quote balanced, the omission ellipsis added, the verse's
// internal quotations nested down to single marks inside an outer double pair (Rule
// 5.1(b)), and the correct verse citation.
func TestBluebookEndOmissionPipeline(t *testing.T) {
	full := "“What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no basis for a charge against Him."
	st := bbChapter("John", 18, map[int]string{38: full})
	frag := "What is truth?” Pilate asked. And having said this, he went out again to the Jews and told them, “I find no"
	quote := formatBibleQuote(cleanQuoteText(st, frag))
	cite := citationForSelection(st, frag, selSpan{})
	got := composeShareText(quote, cite, "Berean Standard Bible")
	want := "“‘What is truth?’ Pilate asked. And having said this, he went out again to the Jews and told them, ‘I find no . . . .’”\n\n— John 18:38 (Berean Standard Bible)"
	if got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// TestBluebookActsShareCards pins the two Acts 2 (BSB) share cards end to end.
// Card A (Acts 2:25 alone) opens David's psalm citation, whose closing single mark
// lives in v28 — the inner single must be CLOSED, not left dangling (Rule 5.1(b)). Card B (Acts 2:22 through a mid-sentence
// cut in v24) is a 69-word BLOCK quotation with NO enclosing marks and a four-dot
// end omission (Rule 5.1(a) + 5.3(b)(iii)) — the deployed build wrongly showed three
// dots.
func TestBluebookActsShareCards(t *testing.T) {
	acts2 := map[int]string{
		22: "Men of Israel, listen to this message: Jesus of Nazareth was a man certified by God to you by miracles, wonders, and signs, which God did among you through Him, as you yourselves know.",
		23: "He was delivered up by God’s set plan and foreknowledge, and you, by the hands of the lawless, put Him to death by nailing Him to the cross.",
		24: "But God raised Him from the dead, releasing Him from the agony of death, because it was impossible for death to keep Him in its grip.",
		25: "David says about Him: ‘I saw the Lord always before me; because He is at my right hand, I will not be shaken.",
	}
	st := bbChapter("Acts", 2, acts2)

	// Card A — Acts 2:25 alone (inline; inner single closed).
	selA := acts2[25]
	quoteA := formatBibleQuote(cleanQuoteText(st, selA), originalSentenceTerminal(st, selA, -1, 0))
	gotA := composeShareText(quoteA, citationForSelection(st, selA, selSpan{}), "Berean Standard Bible")
	wantA := "“David says about Him: ‘I saw the Lord always before me; because He is at my right hand, I will not be shaken.’”\n\n— Acts 2:25 (Berean Standard Bible)"
	if gotA != wantA {
		t.Errorf("Card A (Acts 2:25):\n got %q\nwant %q", gotA, wantA)
	}

	// Card B — Acts 2:22 through a mid-sentence cut in v24 (block; four dots).
	selB := acts2[22] + " " + acts2[23] + " But God raised Him from the dead"
	quoteB := formatBibleQuote(cleanQuoteText(st, selB), originalSentenceTerminal(st, selB, -1, 0))
	gotB := composeShareText(quoteB, citationForSelection(st, selB, selSpan{}), "Berean Standard Bible")
	wantB := "Men of Israel, listen to this message: Jesus of Nazareth was a man certified by God to you by miracles, wonders, and signs, which God did among you through Him, as you yourselves know. He was delivered up by God’s set plan and foreknowledge, and you, by the hands of the lawless, put Him to death by nailing Him to the cross. But God raised Him from the dead . . . .\n\n— Acts 2:22–24 (Berean Standard Bible)"
	if gotB != wantB {
		t.Errorf("Card B (Acts 2:22–24):\n got %q\nwant %q", gotB, wantB)
	}
}

// TestBluebookOutOfScope documents — and pins — that the app produces its single
// contiguous-range form, NOT the multi-reference shapes Bluebook also permits but
// that the reading-view selection can never produce (cross-chapter spans, comma
// lists, semicolon-joined references). These are recorded so a future change that
// enables multi-chapter selection knows what to extend.
//
//	Sources for the out-of-scope forms: en.wikipedia.org/wiki/Bible_citation;
//	libguides.princeton.edu/religion/citingsacredtexts.
func TestBluebookOutOfScope(t *testing.T) {
	// Three contiguous verses never become "5:3, 5:4, 5:5" — they collapse to a range.
	st := bbChapter("Matthew", 5, map[int]string{
		3: "Blessed are the poor in spirit, for theirs is the Kingdom of Heaven, a promise sure.",
		4: "Blessed are those who mourn, for they shall be comforted in the fullness of time.",
		5: "Blessed are the gentle, for they shall inherit the earth that the Lord has made.",
	})
	cite := citationForSelection(st, joinVerses(map[int]string{
		3: "Blessed are the poor in spirit, for theirs is the Kingdom of Heaven, a promise sure.",
		4: "Blessed are those who mourn, for they shall be comforted in the fullness of time.",
		5: "Blessed are the gentle, for they shall inherit the earth that the Lord has made.",
	}), selSpan{})
	if strings.ContainsRune(cite, ',') || strings.ContainsRune(cite, ';') {
		t.Errorf("contiguous selection must be one range, not a comma/semicolon list; got %q", cite)
	}
	// The version parenthetical uses round parens, never the Turabian square-bracket
	// form "[New International Version]".
	if strings.ContainsAny(citationLine("John 3:16", "World English Bible"), "[]") {
		t.Error("citation must use round parentheses, not square brackets")
	}
}
