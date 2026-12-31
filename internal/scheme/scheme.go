// Package scheme knows the kinds of labels: what an answer may look like, when two answers are the same, and how rules find one.
package scheme

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind is the form of an answer.
type Kind string

// The kinds of answers.
const (
	One     Kind = "one"     // exactly one of the labels
	Several Kind = "several" // any number of the labels, also none
	Number  Kind = "number"  // an exact decimal
	Place   Kind = "place"   // marked places in the text, each with a label
	Box     Kind = "box"     // boxes on a picture, each with a label
	Text    Kind = "text"    // free text, checked by length and pattern
)

// Kinds lists every kind.
var Kinds = []string{"one", "several", "number", "place", "box", "text"}

// Label is one possible answer with its meaning.
type Label struct{ Key, Means string }

// Scheme describes the answers a project accepts.
type Scheme struct {
	Kind      Kind
	Labels    []Label
	Low, High *big.Rat
	Close     *big.Rat // two numbers closer than this count as the same
	Pattern   *regexp.Regexp
}

// Span is a marked place. Start and End count characters (Unicode code points); End is not part of it.
type Span struct {
	Start int    `json:"s"`
	End   int    `json:"e"`
	Label string `json:"l"`
}

// Rect is a box on the upright picture, in ten-thousandths of its width and height.
type Rect struct {
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Label string `json:"l"`
}

var decimal = regexp.MustCompile(`^[+-]?\d{1,15}(\.\d{1,9})?$`)

// Decimal reads an exact number and returns its shortest form.
func Decimal(s string) (*big.Rat, string, error) {
	s = strings.TrimSpace(s)
	if !decimal.MatchString(s) {
		return nil, "", errors.New("write a number like 12 or 4.5, with a dot and at most nine places after it")
	}
	r, _ := new(big.Rat).SetString(s)
	t := r.FloatString(9)
	t = strings.TrimRight(strings.TrimRight(t, "0"), ".")
	if t == "-0" || t == "" {
		t = "0"
	}
	return r, t, nil
}

// New checks the settings of a project. labels holds one label per line, as in "praise = the writer is pleased".
func New(kind, labels, low, high, near, pattern string) (Scheme, error) {
	s := Scheme{Kind: Kind(kind)}
	if !slices.Contains(Kinds, kind) {
		return s, errors.New("choose a kind of label")
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(labels, "\r", ""), "\n") {
		k, m, _ := strings.Cut(l, "=")
		if k = strings.TrimSpace(k); k == "" {
			continue
		}
		if utf8.RuneCountInString(k) > 60 || strings.ContainsAny(k, ",|") {
			return s, fmt.Errorf("the label %q is longer than 60 characters or contains a comma or bar", k)
		}
		f := strings.ToLower(k)
		if seen[f] {
			return s, fmt.Errorf("the label %q is there twice", k)
		}
		seen[f] = true
		s.Labels = append(s.Labels, Label{k, strings.TrimSpace(m)})
	}
	switch s.Kind {
	case One:
		if len(s.Labels) < 2 {
			return s, errors.New("write at least two labels, one per line")
		}
	case Several, Place, Box:
		if len(s.Labels) < 1 {
			return s, errors.New("write at least one label, one per line")
		}
	}
	if len(s.Labels) > 40 {
		return s, errors.New("a project can have at most 40 labels")
	}
	num := func(v, what string) (*big.Rat, error) {
		if strings.TrimSpace(v) == "" {
			return nil, nil
		}
		r, _, err := Decimal(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		return r, nil
	}
	var err error
	if s.Low, err = num(low, "smallest number"); err != nil {
		return s, err
	}
	if s.High, err = num(high, "largest number"); err != nil {
		return s, err
	}
	if s.Close, err = num(near, "distance"); err != nil {
		return s, err
	}
	if s.Close != nil && s.Close.Sign() < 0 {
		return s, errors.New("the distance cannot be negative")
	}
	if s.Low != nil && s.High != nil && s.Low.Cmp(s.High) > 0 {
		return s, errors.New("the smallest number is larger than the largest")
	}
	if pattern != "" {
		if len(pattern) > 300 {
			return s, errors.New("the pattern is longer than 300 characters")
		}
		if s.Pattern, err = regexp.Compile("^(?:" + pattern + ")$"); err != nil {
			return s, errors.New("the pattern for free text cannot be read")
		}
	}
	return s, nil
}

// Has reports whether a label exists and returns its exact spelling.
func (s Scheme) Has(k string) (string, bool) {
	k = strings.TrimSpace(k)
	for _, l := range s.Labels {
		if l.Key == k {
			return l.Key, true
		}
	}
	for _, l := range s.Labels {
		if strings.EqualFold(l.Key, k) {
			return l.Key, true
		}
	}
	return "", false
}

// Enc writes a value as JSON on one line, with letters as they are.
func Enc(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}

// Read checks an answer given as JSON and returns it in its one tidy form. text is the item the answer belongs to.
func (s Scheme) Read(raw string, text string) (string, error) {
	bad := errors.New("the answer does not have the form of this project")
	if len(raw) > 60000 {
		return "", bad
	}
	strange := errors.New("this label does not exist in the project")
	switch s.Kind {
	case One:
		var v string
		if json.Unmarshal([]byte(raw), &v) != nil {
			return "", bad
		}
		k, ok := s.Has(v)
		if !ok {
			return "", strange
		}
		return Enc(k), nil
	case Several:
		var vs []string
		if json.Unmarshal([]byte(raw), &vs) != nil || vs == nil {
			return "", bad
		}
		on := map[string]bool{}
		for _, v := range vs {
			k, ok := s.Has(v)
			if !ok {
				return "", strange
			}
			on[k] = true
		}
		out := []string{}
		for _, l := range s.Labels {
			if on[l.Key] {
				out = append(out, l.Key)
			}
		}
		return Enc(out), nil
	case Number:
		var v any
		d := json.NewDecoder(strings.NewReader(raw))
		d.UseNumber()
		if d.Decode(&v) != nil {
			return "", errors.New("write a number like 12 or 4.5")
		}
		n, ok := v.(json.Number)
		if t, isText := v.(string); isText {
			n, ok = json.Number(t), true
		}
		if !ok {
			return "", errors.New("write a number like 12 or 4.5")
		}
		r, t, err := Decimal(n.String())
		if err != nil {
			return "", err
		}
		if s.Low != nil && r.Cmp(s.Low) < 0 || s.High != nil && r.Cmp(s.High) > 0 {
			return "", errors.New("the number is outside of the allowed range")
		}
		return Enc(t), nil
	case Place:
		var ps []Span
		if json.Unmarshal([]byte(raw), &ps) != nil || ps == nil {
			return "", bad
		}
		if len(ps) > 300 {
			return "", errors.New("at most 300 places can be marked in one text")
		}
		rs, set, out := []rune(text), map[Span]bool{}, []Span{}
		for _, p := range ps {
			k, ok := s.Has(p.Label)
			if !ok {
				return "", strange
			}
			p.Label = k
			if p.Start < 0 || p.End > len(rs) || p.Start >= p.End {
				return "", errors.New("a marked place lies outside of the text")
			}
			for p.Start < p.End && unicode.IsSpace(rs[p.Start]) {
				p.Start++
			}
			for p.End > p.Start && unicode.IsSpace(rs[p.End-1]) {
				p.End--
			}
			if p.Start == p.End {
				continue
			}
			p.Start, p.End = Whole(rs, p.Start, p.End)
			if !set[p] {
				set[p] = true
				out = append(out, p)
			}
		}
		sort.Slice(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if a.Start != b.Start {
				return a.Start < b.Start
			}
			if a.End != b.End {
				return a.End < b.End
			}
			return a.Label < b.Label
		})
		return Enc(out), nil
	case Box:
		var bs []Rect
		if json.Unmarshal([]byte(raw), &bs) != nil || bs == nil {
			return "", bad
		}
		if len(bs) > 200 {
			return "", errors.New("at most 200 boxes can be drawn on one picture")
		}
		set, out := map[Rect]bool{}, []Rect{}
		for _, b := range bs {
			k, ok := s.Has(b.Label)
			if !ok {
				return "", strange
			}
			b.Label = k
			if b.X < 0 || b.Y < 0 || b.W < 1 || b.H < 1 || b.X > 10000 || b.Y > 10000 || b.W > 10000-b.X || b.H > 10000-b.Y {
				return "", errors.New("a box lies outside of the picture")
			}
			if !set[b] {
				set[b] = true
				out = append(out, b)
			}
		}
		slices.SortFunc(out, func(a, b Rect) int {
			return cmp.Or(a.Y-b.Y, a.X-b.X, a.H-b.H, a.W-b.W, strings.Compare(a.Label, b.Label))
		})
		return Enc(out), nil
	}
	var v string
	if json.Unmarshal([]byte(raw), &v) != nil {
		return "", bad
	}
	if v = strings.TrimSpace(v); v == "" || utf8.RuneCountInString(v) > 2000 {
		return "", errors.New("write between 1 and 2,000 characters")
	}
	if s.Pattern != nil && !s.Pattern.MatchString(v) {
		return "", errors.New("the text does not have the form that this project asks for")
	}
	return Enc(v), nil
}

// Whole widens a place so that it never cuts through a character as people see it: letters keep their accents, emoji their colour.
func Whole(rs []rune, a, b int) (int, int) {
	for a > 0 && glued(rs, a) {
		a--
	}
	for b < len(rs) && b > 0 && glued(rs, b) {
		b++
	}
	return a, b
}

// glued reports whether the character at i belongs to the one before it.
func glued(rs []rune, i int) bool {
	r, p := rs[i], rs[i-1]
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || r == 0x200D || r >= 0xFE00 && r <= 0xFE0F || r >= 0x1F3FB && r <= 0x1F3FF || r >= 0xE0020 && r <= 0xE007F {
		return true
	}
	if p == 0x200D || p == '\r' && r == '\n' {
		return true
	}
	flag := func(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }
	if flag(r) && flag(p) { // flags are pairs: count how many stand before
		n := 0
		for j := i - 1; j >= 0 && flag(rs[j]); j-- {
			n++
		}
		return n%2 == 1
	}
	return false
}

// Spans returns the places of an answer.
func Spans(answer string) []Span { v := []Span{}; _ = json.Unmarshal([]byte(answer), &v); return v }

// Rects returns the boxes of an answer.
func Rects(answer string) []Rect { v := []Rect{}; _ = json.Unmarshal([]byte(answer), &v); return v }

// Words returns an answer as the labels or the value it holds.
func (s Scheme) Words(answer string) []string {
	switch s.Kind {
	case Several:
		v := []string{}
		_ = json.Unmarshal([]byte(answer), &v)
		return v
	case Place:
		out := []string{}
		for _, p := range Spans(answer) {
			out = append(out, p.Label)
		}
		return out
	case Box:
		out := []string{}
		for _, p := range Rects(answer) {
			out = append(out, p.Label)
		}
		return out
	}
	v := ""
	_ = json.Unmarshal([]byte(answer), &v)
	return []string{v}
}

// Show writes an answer for people. text is needed for places.
func (s Scheme) Show(answer, text string) string {
	if answer == "" {
		return ""
	}
	switch s.Kind {
	case Several:
		if w := s.Words(answer); len(w) > 0 {
			return strings.Join(w, ", ")
		}
		return "none of them"
	case Place:
		rs, out := []rune(text), []string{}
		for _, p := range Spans(answer) {
			if p.Start >= 0 && p.Start < p.End && p.End <= len(rs) {
				out = append(out, p.Label+": "+string(rs[p.Start:p.End]))
			}
		}
		if len(out) == 0 {
			return "nothing marked"
		}
		return strings.Join(out, "; ")
	case Box:
		n, order := map[string]int{}, []string{}
		for _, w := range s.Words(answer) {
			if n[w]++; n[w] == 1 {
				order = append(order, w)
			}
		}
		for i, w := range order {
			order[i] = fmt.Sprintf("%d × %s", n[w], w)
		}
		if len(order) == 0 {
			return "nothing marked"
		}
		return strings.Join(order, ", ")
	}
	return s.Words(answer)[0]
}

// Same reports whether two answers in tidy form count as equal.
func (s Scheme) Same(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	switch s.Kind {
	case Number:
		x, _, e1 := Decimal(s.Words(a)[0])
		y, _, e2 := Decimal(s.Words(b)[0])
		if e1 != nil || e2 != nil || s.Close == nil {
			return false
		}
		d := new(big.Rat).Sub(x, y)
		return d.Abs(d).Cmp(s.Close) <= 0
	case Text:
		f := func(v string) string { return strings.Join(strings.Fields(strings.ToLower(s.Words(v)[0])), " ") }
		return f(a) == f(b)
	case Box:
		return Match(a, b) == 1
	}
	return false
}

// Match compares two sets of boxes: twice the number of pairs with the same label that overlap by at least half, divided by all boxes.
func Match(a, b string) float64 {
	x, y := Rects(a), Rects(b)
	if len(x)+len(y) == 0 {
		return 1
	}
	type pair struct {
		i, j int
		o    float64
	}
	ps := []pair{}
	for i := range x {
		for j := range y {
			if x[i].Label == y[j].Label {
				if o := overlap(x[i], y[j]); o >= .5 {
					ps = append(ps, pair{i, j, o})
				}
			}
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].o > ps[j].o })
	ui, uj, n := map[int]bool{}, map[int]bool{}, 0
	for _, p := range ps {
		if !ui[p.i] && !uj[p.j] {
			ui[p.i], uj[p.j] = true, true
			n++
		}
	}
	return 2 * float64(n) / float64(len(x)+len(y))
}

func overlap(a, b Rect) float64 {
	w := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	h := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	in := float64(w) * float64(h)
	return in / (float64(a.W)*float64(a.H) + float64(b.W)*float64(b.H) - in)
}

// MatchSpans compares two sets of places the same way, but a pair has to begin and end at the same characters.
func MatchSpans(a, b string) float64 {
	x, y := Spans(a), Spans(b)
	if len(x)+len(y) == 0 {
		return 1
	}
	n := 0
	for _, p := range x {
		if slices.Contains(y, p) {
			n++
		}
	}
	return 2 * float64(n) / float64(len(x)+len(y))
}
