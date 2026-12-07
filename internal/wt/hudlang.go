package wt

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The kill feed is built by the game as "<who> <phrase> <whom>" (two-party phrases),
// "<whom> <phrase>" (crash, exit, air defense) and "<who> <phrase>" (another player's
// award). In an award line the actor is always the unit before the phrase; a "%s" in the
// phrase is the award name or the other player, never the actor. The phrases come from the
// game's lang tables, see hudlang_gen.go and scripts/genlang.py.

type phraseKind uint8

const (
	phrasePair    phraseKind = iota // <who> phrase <whom>
	phraseSolo                      // <whom> phrase
	phraseAchieve                   // <who> phrase
)

type hudPhrase struct {
	verb  Verb
	kind  phraseKind
	langs uint32 // bit i = HudLanguages[i]
	text  string // as the game loads it: tabs and zero-width spaces kept
}

type hudTemplate struct {
	hudPhrase
	re   *regexp.Regexp
	lit  string // a piece every matching line contains
	size int    // phrase length in runes; longer phrases are tried first
}

var hudTemplates = buildTemplates(hudPhrases)

// tagDecorators are the start and end characters a squad tag is wrapped in
// (clanTagDecorators, battalionTagDecorators and regaliaTagDecorators in the game's
// warpoints.blk). Nicknames hold only letters, digits and "_", so a word wrapped in
// one of these pairs is a tag.
var tagDecorators = []string{"**", "--", "..", "==", "[]", "^^", "┺┻", "┼┽", "┾┿", "╀╀",
	"╁╂", "╃╄", "╅╅", "╆╇", "╈╉", "╊╋", "╌╌", "╍╎", "╏╏", "═║", "╒╓", "╔╕", "╖╖",
	"╗╘", "╙╚", "╛╛", "╜╜", "╝╝"}

// unitName matches the name part of a unit: an optional squad tag, an optional
// platform icon (⋆ PC, ⋇ console, ⋊ PSN) and the nickname, joined by no-break spaces.
var unitName = func() string {
	var alt []string
	for _, d := range tagDecorators {
		r := []rune(d)
		alt = append(alt, regexp.QuoteMeta(string(r[0]))+`\S*`+regexp.QuoteMeta(string(r[1])))
	}
	return `(?:(?:` + strings.Join(alt, "|") + `)\s+)?(?:[⋆⋇⋊]\s+)?\S+`
}()

func buildTemplates(ps []hudPhrase) []hudTemplate {
	out := make([]hudTemplate, 0, len(ps))
	for _, p := range ps {
		body, lit := phrasePattern(p.text)
		var re string
		switch p.kind {
		case phrasePair:
			re = `^(.+?)\s+` + body + `\s+(.+)$`
		case phraseAchieve:
			if strings.HasPrefix(p.text, "%s") {
				// the line starts with the actor, then the "%s" text: the actor is one
				// unit (tag, platform icon, name), the rest belongs to the phrase
				re = `^(` + unitName + `)\s+` + body + `$`
				break
			}
			fallthrough
		default:
			re = `^(.+?)\s+` + body + `$`
		}
		out = append(out, hudTemplate{hudPhrase: p, re: regexp.MustCompile(re), lit: lit, size: utf8.RuneCountInString(p.text)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].size > out[j].size })
	return out
}

// phrasePattern turns a lang phrase into a regexp body. Spaces match any run of white
// space. Tabs and zero-width spaces are line break hints in the lang files (Japanese,
// Chinese): they may or may not reach the text, so they match nothing as well. "%s" is
// a placeholder. A final full stop is optional. lit is the longest fixed piece.
func phrasePattern(text string) (body, lit string) {
	if t, ok := strings.CutSuffix(text, "."); ok {
		text = t
	} else if t, ok := strings.CutSuffix(text, "。"); ok {
		text = t
	}
	var b, piece strings.Builder
	flush := func() {
		if piece.Len() > len(lit) {
			lit = piece.String()
		}
		piece.Reset()
	}
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == ' ':
			flush()
			for i+n < len(text) && text[i+n] == ' ' {
				n++
			}
			b.WriteString(`\s+`)
		case r == '\t' || r == '​':
			flush()
			b.WriteString(`[\s\x{200B}]*`)
		case r == '%' && strings.HasPrefix(text[i:], "%s"):
			flush()
			n = 2
			b.WriteString(`(.*?)`)
		default:
			piece.WriteRune(r)
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
		i += n
	}
	flush()
	return b.String() + `[.。]?`, lit
}

// cleanLine turns the no-break spaces the game puts between tag, name and vehicle
// into plain spaces.
func cleanLine(msg string) string {
	return strings.TrimSpace(strings.ReplaceAll(msg, " ", " "))
}

// match parses a HUD line with the phrases of the languages in mask. It also returns
// the languages of the phrase that matched.
func match(msg string, mask uint32) (Line, uint32, bool) {
	msg = cleanLine(msg)
	for i := range hudTemplates {
		t := &hudTemplates[i]
		if t.langs&mask == 0 || !strings.Contains(msg, t.lit) {
			continue
		}
		m := t.re.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		switch t.kind {
		case phrasePair:
			a, av := splitUnit(m[1])
			b, bv := splitUnit(m[2])
			if a == "" && av == "" {
				continue
			}
			return Line{Verb: t.verb, Actor: a, ActorVeh: av, Victim: b, VictimVeh: bv, units: []string{m[1], m[2]}}, t.langs, true
		case phraseSolo:
			v, vv := splitUnit(m[1])
			return Line{Verb: t.verb, Victim: v, VictimVeh: vv, units: []string{m[1]}}, t.langs, true
		case phraseAchieve:
			a, _ := splitUnit(m[1])
			what := strings.TrimSpace(msg[len(m[1]):])
			if len(m) > 2 {
				what = m[2]
			}
			return Line{Verb: t.verb, Actor: a, Victim: strings.Trim(what, " \"«»“”„"), units: []string{m[1]}}, t.langs, true
		}
	}
	return Line{}, 0, false
}

// LanguageMask returns the phrase set for a language setting: all languages for ""
// or "auto" or an unknown name, else that language plus English (the lang files fall
// back to English for some phrases).
func LanguageMask(lang string) uint32 {
	for i, l := range HudLanguages {
		if strings.EqualFold(l, lang) {
			return 1<<i | 1
		}
	}
	return ^uint32(0)
}

// HudParser parses kill feed lines and counts which languages they matched.
type HudParser struct {
	hits []int
}

// Parse parses msg with the phrases of lang ("" = every language).
func (p *HudParser) Parse(msg, lang string) (Line, bool) {
	l, langs, ok := match(msg, LanguageMask(lang))
	if ok && langs != 0 {
		if p.hits == nil {
			p.hits = make([]int, len(HudLanguages))
		}
		for i := range p.hits {
			if langs&(1<<i) != 0 {
				p.hits[i]++
			}
		}
	}
	return l, ok
}

// Detected returns the language most parsed lines matched, "" before the first one.
// A phrase that several languages share counts for each of them.
func (p *HudParser) Detected() string {
	best, n := "", 0
	for i, h := range p.hits {
		if h > n {
			best, n = HudLanguages[i], h
		}
	}
	return best
}
