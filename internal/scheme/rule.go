package scheme

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rule gives an answer when a text holds certain words or a pattern.
type Rule struct {
	Name    string   `json:"name"`
	Any     []string `json:"any,omitempty"`     // at least one of these words or phrases
	None    []string `json:"none,omitempty"`    // none of these
	Pattern string   `json:"pattern,omitempty"` // and this pattern, in the RE2 language
	Answer  string   `json:"answer"`            // label, or empty when the pattern finds the value
}

// Check makes sure that a rule can be used in a project.
func (s Scheme) Check(r Rule) error {
	if strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 80 {
		return errors.New("give every rule a name of at most 80 characters")
	}
	who := "the rule “" + r.Name + "” "
	if len(r.Any) == 0 && r.Pattern == "" {
		return errors.New(who + "needs words or a pattern")
	}
	if len(r.Any) > 100 || len(r.None) > 100 {
		return errors.New(who + "has more than 100 words")
	}
	for _, w := range append(append([]string{}, r.Any...), r.None...) {
		if len(words(w)) == 0 || utf8.RuneCountInString(w) > 100 {
			return errors.New(who + "has a word without letters or digits, or one that is too long")
		}
	}
	var re *regexp.Regexp
	if r.Pattern != "" {
		var err error
		if len(r.Pattern) > 300 {
			return errors.New(who + "has a pattern of more than 300 characters")
		}
		if re, err = regexp.Compile(r.Pattern); err != nil {
			return errors.New(who + "has a pattern that cannot be read")
		}
	}
	if r.Answer == "" && (s.Kind == Number || s.Kind == Text) {
		if re == nil || re.NumSubexp() < 1 {
			return errors.New(who + "needs an answer, or a pattern with a group in round brackets that finds it")
		}
		return nil
	}
	switch s.Kind {
	case Box:
		return errors.New("rules read words, so they cannot label pictures")
	case One, Several, Place:
		if _, ok := s.Has(r.Answer); !ok {
			return errors.New(who + "gives a label that does not exist in the project")
		}
	default:
		if _, err := s.Read(Enc(r.Answer), ""); err != nil {
			return errors.New(who + "gives an answer that does not fit the project")
		}
	}
	return nil
}

// Hit is what the rules found.
type Hit struct {
	Answer string
	Rules  []string // names, in their order
}

// Apply lets the rules read a text. For one label, a number or free text the first rule that fits decides; the others are collected.
func (s Scheme) Apply(rules []Rule, text string) (Hit, bool) {
	h, tok, low := Hit{}, " "+strings.Join(words(strings.ToLower(text)), " ")+" ", strings.ToLower(text)
	labels, spans := []string{}, []Span{}
	for _, r := range rules {
		if s.Check(r) != nil || len(r.Any) > 0 && !holds(tok, low, r.Any) || holds(tok, low, r.None) {
			continue
		}
		var re *regexp.Regexp
		if r.Pattern != "" {
			if re = regexp.MustCompile(r.Pattern); !re.MatchString(text) {
				continue
			}
		}
		switch s.Kind {
		case One:
			k, _ := s.Has(r.Answer)
			return Hit{Enc(k), []string{r.Name}}, true
		case Several:
			labels = append(labels, r.Answer)
			h.Rules = append(h.Rules, r.Name)
		case Place:
			n := len(spans)
			if re != nil {
				spans = append(spans, found(re, text, r.Answer)...)
			} else {
				for _, w := range r.Any {
					spans = append(spans, wordsAt(text, w, r.Answer)...)
				}
			}
			if len(spans) > n {
				h.Rules = append(h.Rules, r.Name)
			}
		default:
			v := r.Answer
			if v == "" {
				v = re.FindStringSubmatch(text)[1]
			}
			if a, err := s.Read(Enc(v), text); err == nil {
				return Hit{a, []string{r.Name}}, true
			}
		}
	}
	if s.Kind == Several && len(labels) > 0 {
		a, err := s.Read(Enc(labels), text)
		h.Answer = a
		return h, err == nil
	}
	if s.Kind == Place && len(spans) > 0 {
		if len(spans) > 300 {
			spans = spans[:300]
		}
		a, err := s.Read(Enc(spans), text)
		h.Answer = a
		return h, err == nil
	}
	return h, false
}

// holds only says yes or no: positions in lower-case text are never used on the text itself.
func holds(tok, low string, any []string) bool {
	for _, w := range any {
		if dense(w) {
			if strings.Contains(low, strings.ToLower(w)) {
				return true
			}
		} else if strings.Contains(tok, " "+strings.Join(words(strings.ToLower(w)), " ")+" ") {
			return true
		}
	}
	return false
}

func found(re *regexp.Regexp, text, label string) []Span {
	out := []Span{}
	for _, m := range re.FindAllStringSubmatchIndex(text, 300) {
		a, b := m[0], m[1]
		if len(m) > 3 && m[2] >= 0 { // a group in the pattern marks the part that counts
			a, b = m[2], m[3]
		}
		if a < b {
			n := utf8.RuneCountInString(text[:a])
			out = append(out, Span{n, n + utf8.RuneCountInString(text[a:b]), label})
		}
	}
	return out
}

// wordsAt finds a word or phrase in the text itself, so that positions stay right when lower case has another length.
func wordsAt(text, phrase, label string) []Span {
	parts := []string{}
	for _, t := range words(phrase) {
		parts = append(parts, regexp.QuoteMeta(t))
	}
	re, err := regexp.Compile(`(?i)` + strings.Join(parts, `[^\pL\pN\pM]+`))
	if err != nil || len(parts) == 0 {
		return nil
	}
	rs, out := []rune(text), []Span{}
	for _, p := range found(re, text, label) {
		if dense(phrase) || (p.Start == 0 || !part(rs[p.Start-1])) && (p.End == len(rs) || !part(rs[p.End])) {
			out = append(out, p)
		}
	}
	return out
}

func part(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

func words(s string) []string { return strings.FieldsFunc(s, func(r rune) bool { return !part(r) }) }

// dense reports whether a text uses a script without spaces between words.
func dense(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
			return true
		}
	}
	return false
}

// Tokens splits a text into lower-case words. Scripts without spaces give pairs of characters.
func Tokens(s string) []string {
	out := []string{}
	for _, w := range words(strings.ToLower(s)) {
		if !dense(w) {
			out = append(out, w)
			continue
		}
		rs := []rune(w)
		if len(rs) == 1 {
			out = append(out, w)
		}
		for i := 0; i+1 < len(rs); i++ {
			out = append(out, string(rs[i:i+2]))
		}
	}
	return out
}
