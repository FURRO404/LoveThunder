package wt

import (
	"math/bits"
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

// phraseFlag holds what scripts/genlang.py found out about a phrase.
type phraseFlag uint8

const (
	flagGlued phraseFlag = 1 << iota // starts with punctuation: the space before it may be missing
	flagCJK                          // only CJK languages: every space in and around it may be missing
)

type hudPhrase struct {
	verb  Verb
	kind  phraseKind
	langs uint32 // bit i = HudLanguages[i]
	flags phraseFlag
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
		space := `\s+`
		if p.flags&flagCJK != 0 {
			space = `\s*`
		}
		body, lit := phrasePattern(p.text, space)
		lead := space
		if p.flags&flagGlued != 0 {
			lead = `\s*`
		}
		var re string
		switch p.kind {
		case phrasePair:
			re = `^(.+?)` + lead + body + space + `(.+)$`
		case phraseAchieve:
			if strings.HasPrefix(p.text, "%s") {
				// the line starts with the actor, then the "%s" text: the actor is one
				// unit (tag, platform icon, name), the rest belongs to the phrase
				re = `^(` + unitName + `)` + lead + body + `$`
				break
			}
			fallthrough
		default:
			re = `^(.+?)` + lead + body + `$`
		}
		out = append(out, hudTemplate{hudPhrase: p, re: regexp.MustCompile(re), lit: lit, size: utf8.RuneCountInString(p.text)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].size > out[j].size })
	return out
}

// phrasePattern turns a lang phrase into a regexp body. Spaces match space, a run of
// white space (CJK: also none). Tabs and zero-width spaces are line break hints in the lang files (Japanese,
// Chinese): they may or may not reach the text, so they match nothing as well. "%s" is
// a placeholder. A final full stop is optional. lit is the longest fixed piece.
func phrasePattern(text, space string) (body, lit string) {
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
			b.WriteString(space)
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
// the languages of the phrase that matched. Phrases of the prefer languages are tried
// first. A player name may hold a phrase word of another language, so a match whose
// units do not have the "Name (Vehicle)" shape is only taken when no other fits.
func match(msg string, mask, prefer uint32) (Line, uint32, bool) {
	msg = cleanLine(msg)
	var fb Line
	var fbLangs uint32
	for pass := 0; pass < 2; pass++ {
		for i := range hudTemplates {
			t := &hudTemplates[i]
			if t.langs&mask == 0 || (t.langs&prefer != 0) != (pass == 0) || !strings.Contains(msg, t.lit) {
				continue
			}
			l, ok := t.parse(msg)
			if !ok {
				continue
			}
			if wellFormed(l.units) {
				return l, t.langs, true
			}
			if fbLangs == 0 {
				fb, fbLangs = l, t.langs
			}
		}
	}
	return fb, fbLangs, fbLangs != 0
}

func (t *hudTemplate) parse(msg string) (Line, bool) {
	m := t.re.FindStringSubmatch(msg)
	if m == nil {
		return Line{}, false
	}
	switch t.kind {
	case phrasePair:
		a, av := splitUnit(m[1])
		b, bv := splitUnit(m[2])
		if a == "" && av == "" {
			return Line{}, false
		}
		return Line{Verb: t.verb, Actor: a, ActorVeh: av, Victim: b, VictimVeh: bv, units: []string{m[1], m[2]}}, true
	case phraseSolo:
		v, vv := splitUnit(m[1])
		return Line{Verb: t.verb, Victim: v, VictimVeh: vv, units: []string{m[1]}}, true
	case phraseAchieve:
		a, _ := splitUnit(m[1])
		what := strings.TrimSpace(msg[len(m[1]):])
		if len(m) > 2 {
			what = m[2]
		}
		return Line{Verb: t.verb, Actor: a, Victim: strings.Trim(what, " \"«»“”„"), units: []string{m[1]}}, true
	}
	return Line{}, false
}

// wellFormed reports whether each unit reads "[tag] name", "[tag] name (vehicle)",
// "(vehicle)" or a bare vehicle name: brackets, if any, close at the end.
func wellFormed(units []string) bool {
	for _, u := range units {
		u = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(u), "."))
		if u == "" {
			return false
		}
		i := strings.IndexAny(u, "()")
		if i < 0 {
			continue
		}
		if u[i] != '(' || !strings.HasSuffix(u, ")") {
			return false
		}
		depth := 0
		for j := i; j < len(u); j++ {
			switch u[j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && j != len(u)-1 {
					return false
				}
			}
		}
	}
	return true
}

// LanguageMask returns the phrase set for a language setting: all languages for ""
// or "auto" or an unknown name, else that language plus English (the lang files fall
// back to English for some phrases).
func LanguageMask(lang string) uint32 {
	if b := langBit(lang); b != 0 {
		return b | 1
	}
	return ^uint32(0)
}

// langBit returns the mask bit of a language name, 0 for "" or an unknown name.
func langBit(lang string) uint32 {
	for i, l := range HudLanguages {
		if strings.EqualFold(l, lang) {
			return 1 << i
		}
	}
	return 0
}

// HudParser parses kill feed lines and tells which language they are in.
type HudParser struct {
	hits []int64 // this battle; a phrase of n languages adds hitWeight/n to each
	lang string  // the language setting of the last Parse
	prev string  // the language detected in the last battle
}

// hitWeight divides by every language count up to 21, so the shares stay whole.
const hitWeight = 232792560

// Parse parses msg with the phrases of lang ("" = every language). The phrases of lang,
// or else of the detected language, are tried first.
func (p *HudParser) Parse(msg, lang string) (Line, bool) {
	p.lang = lang
	prefer := langBit(lang)
	if prefer == 0 {
		prefer = langBit(p.Detected())
	}
	l, langs, ok := match(msg, LanguageMask(lang), prefer)
	if ok && langs != 0 {
		if p.hits == nil {
			p.hits = make([]int64, len(HudLanguages))
		}
		w := hitWeight / int64(bits.OnesCount32(langs))
		for i := range p.hits {
			if langs&(1<<i) != 0 {
				p.hits[i] += w
			}
		}
	}
	return l, ok
}

// NewBattle starts a new count. Until a line of the new battle parses, Detected keeps
// the last result.
func (p *HudParser) NewBattle() {
	p.prev = p.Detected()
	p.hits = nil
}

// Detected returns the language of this battle's kill feed: the one with the most
// lines, a line of a phrase that several languages share counting in part for each.
// A tie goes to the language setting, then to the last battle's language. Before the
// first line it returns the last battle's language, "" at first.
func (p *HudParser) Detected() string {
	best, n := -1, int64(0)
	for i, h := range p.hits {
		if h > n || h == n && h > 0 && p.rank(i) > p.rank(best) {
			best, n = i, h
		}
	}
	if best < 0 {
		return p.prev
	}
	return HudLanguages[best]
}

func (p *HudParser) rank(i int) int {
	switch {
	case i < 0:
		return 0
	case strings.EqualFold(HudLanguages[i], p.lang):
		return 2
	case HudLanguages[i] == p.prev:
		return 1
	}
	return 0
}
