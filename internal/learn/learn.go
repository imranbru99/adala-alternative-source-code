// Package learn holds a small statistical classifier that is trained on the labels of a project,
// an honest estimate of how good it is, and the search for rules that would repair frequent mistakes.
package learn

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

// Example is a labelled text. Items that are duplicates of each other share their group.
type Example struct {
	Group  int64
	Text   string
	Labels []string // one label, or any number of them
}

// Bayes is a naive Bayes model over words and pairs of neighbouring words.
type Bayes struct {
	Classes []string             `json:"c"`
	Items   []float64            `json:"n"` // items per class
	Sum     []float64            `json:"s"` // words per class
	Words   map[string][]float64 `json:"w"`
}

// Model answers for a whole project: one classifier, or one yes/no classifier per label.
type Model struct {
	Many  bool    `json:"many"`
	Heads []Bayes `json:"heads"`
	Curve []Knot  `json:"curve"` // turns the raw confidence into the share of right answers seen in testing
	Test  Test    `json:"test"`
}

// Knot is one step of the curve: a raw confidence of at least At was right in Right of all cases.
type Knot struct{ At, Right float64 }

// Test is the result on items that the tested model had not seen, nor a duplicate of them.
type Test struct {
	Items, Right, Groups int
	Table                map[string]map[string]int // true answer, then given answer
	Raw                  []Try                     // every tested item
}

// Try is one tested item with the calibrated confidence it would have got.
type Try struct {
	Sure  float64
	Right bool
}

// Need is the number of labelled items below which no classifier is built.
const Need = 20

func features(text string) []string {
	t := scheme.Tokens(text)
	if len(t) > 2000 {
		t = t[:2000]
	}
	out := slices.Clone(t)
	for i := 0; i+1 < len(t); i++ {
		out = append(out, t[i]+" "+t[i+1])
	}
	return out
}

func bayes(classes []string, xs []Example, class func(Example) int) Bayes {
	b := Bayes{Classes: classes, Items: make([]float64, len(classes)), Sum: make([]float64, len(classes)), Words: map[string][]float64{}}
	for _, x := range xs {
		c := class(x)
		if c < 0 {
			continue
		}
		b.Items[c]++
		for _, w := range features(x.Text) {
			if b.Words[w] == nil {
				b.Words[w] = make([]float64, len(classes))
			}
			b.Words[w][c]++
			b.Sum[c]++
		}
	}
	return b
}

// scores gives one number per class; the largest wins. Unknown words say nothing.
func (b Bayes) scores(fs []string) []float64 {
	const a = .5
	all, out := 0.0, make([]float64, len(b.Classes))
	for _, n := range b.Items {
		all += n
	}
	v := float64(len(b.Words)) + 1
	for c := range out {
		if b.Items[c] == 0 {
			out[c] = math.Inf(-1)
			continue
		}
		out[c] = math.Log(b.Items[c] / all)
		for _, w := range fs {
			if n := b.Words[w]; n != nil {
				out[c] += math.Log((n[c] + a) / (b.Sum[c] + a*v))
			}
		}
	}
	return out
}

// chances turns scores into shares that add up to one.
func chances(s []float64) []float64 {
	m := slices.Max(s)
	out, all := make([]float64, len(s)), 0.0
	for i, x := range s {
		out[i] = math.Exp(x - m)
		all += out[i]
	}
	for i := range out {
		out[i] /= all
	}
	return out
}

func best(p []float64) int {
	k := 0
	for i := range p {
		if p[i] > p[k] {
			k = i
		}
	}
	return k
}

// raw answers without the curve.
func (m Model) raw(text string) ([]string, float64) {
	fs := features(text)
	if !m.Many {
		if len(m.Heads) == 0 {
			return nil, 0
		}
		p := chances(m.Heads[0].scores(fs))
		k := best(p)
		return []string{m.Heads[0].Classes[k]}, p[k]
	}
	out, sure := []string{}, 1.0
	for _, h := range m.Heads {
		p := chances(h.scores(fs))
		if p[1] > p[0] {
			out = append(out, h.Classes[1])
		}
		sure *= max(p[0], p[1])
	}
	return out, sure
}

// Guess answers for a text. sure is the share of right answers that the model had in its test at this confidence.
func (m Model) Guess(text string) (labels []string, sure float64) {
	labels, r := m.raw(text)
	return labels, m.sure(r)
}

func (m Model) sure(r float64) float64 {
	s := 0.0
	for _, k := range m.Curve {
		if r >= k.At {
			s = k.Right
		}
	}
	if len(m.Curve) > 0 && s == 0 {
		s = m.Curve[0].Right
	}
	return s
}

// Why lists the words that spoke most for the answer compared with the next best one.
func (m Model) Why(text string) []string {
	if m.Many || len(m.Heads) == 0 || len(m.Heads[0].Classes) < 2 {
		return nil
	}
	b, fs := m.Heads[0], features(text)
	s := b.scores(fs)
	k, second := best(s), -1
	for i := range s {
		if i != k && (second < 0 || s[i] > s[second]) {
			second = i
		}
	}
	type wt struct {
		w string
		x float64
	}
	ws, seen, v := []wt{}, map[string]bool{}, float64(len(b.Words))+1
	for _, w := range fs {
		n := b.Words[w]
		if n == nil || seen[w] || b.Sum[second] == 0 {
			continue
		}
		seen[w] = true
		if x := math.Log((n[k]+.5)/(b.Sum[k]+.5*v)) - math.Log((n[second]+.5)/(b.Sum[second]+.5*v)); x > .3 {
			ws = append(ws, wt{w, x})
		}
	}
	slices.SortStableFunc(ws, func(a, b wt) int { return cmp.Compare(b.x, a.x) })
	out := []string{}
	for _, w := range ws[:min(3, len(ws))] {
		out = append(out, w.w)
	}
	return out
}

// Unknown is the share of the words of a text that the model has never seen.
func (m Model) Unknown(text string) float64 {
	t, n := scheme.Tokens(text), 0
	if len(t) == 0 || len(m.Heads) == 0 {
		return 1
	}
	for _, w := range t {
		if m.Heads[0].Words[w] == nil {
			n++
		}
	}
	return float64(n) / float64(len(t))
}

func fit(labels []string, many bool, xs []Example) Model {
	m := Model{Many: many}
	if !many {
		m.Heads = []Bayes{bayes(labels, xs, func(x Example) int { return slices.Index(labels, x.Labels[0]) })}
		return m
	}
	for _, l := range labels {
		m.Heads = append(m.Heads, bayes([]string{"", l}, xs, func(x Example) int {
			if slices.Contains(x.Labels, l) {
				return 1
			}
			return 0
		}))
	}
	return m
}

const folds = 5

// Train builds a model from all examples. Its test comes from five other models: each one is asked only about
// a fifth of the groups that was kept away from it, so an item and its duplicate are never on both sides.
func Train(labels []string, many bool, xs []Example) (Model, bool) {
	groups, clean := []int64{}, []Example{}
	for _, x := range xs {
		if !many && (len(x.Labels) != 1 || !slices.Contains(labels, x.Labels[0])) {
			continue
		}
		clean = append(clean, x)
		groups = append(groups, x.Group)
	}
	slices.Sort(groups)
	groups = slices.Compact(groups)
	kinds := map[string]bool{}
	for _, x := range clean {
		if many {
			kinds[scheme.Enc(x.Labels)] = true
		} else {
			kinds[x.Labels[0]] = true
		}
	}
	if len(clean) < Need || len(groups) < Need || len(kinds) < 2 {
		return Model{}, false
	}
	fold := map[int64]int{}
	for i, g := range groups {
		fold[g] = i % folds // in the order of their numbers, so that the result can be repeated
	}
	type try struct {
		raw   float64
		right bool
	}
	tries, test := []try{}, Test{Items: len(clean), Groups: len(groups), Table: map[string]map[string]int{}}
	for f := range folds {
		in := []Example{}
		for _, x := range clean {
			if fold[x.Group] != f {
				in = append(in, x)
			}
		}
		if len(in) == 0 {
			continue
		}
		m := fit(labels, many, in)
		for _, x := range clean {
			if fold[x.Group] != f {
				continue
			}
			got, r := m.raw(x.Text)
			right := same(got, x.Labels)
			tries = append(tries, try{r, right})
			if right {
				test.Right++
			}
			if !many {
				if test.Table[x.Labels[0]] == nil {
					test.Table[x.Labels[0]] = map[string]int{}
				}
				test.Table[x.Labels[0]][got[0]]++
			}
		}
	}
	m := fit(labels, many, clean)
	sort.SliceStable(tries, func(i, j int) bool { return tries[i].raw < tries[j].raw })
	type block struct {
		at   float64
		k, n int
	}
	bs := []block{}
	for i := 0; i < len(tries); i++ { // join neighbours until a higher confidence is never less often right
		b := block{tries[i].raw, 0, 1}
		if tries[i].right {
			b.k = 1
		}
		bs = append(bs, b)
		for len(bs) > 1 {
			x, y := bs[len(bs)-2], bs[len(bs)-1]
			if y.at != x.at && y.k*x.n >= x.k*y.n && x.n >= 10 && y.n >= 10 {
				break
			}
			if y.at != x.at && y.k*x.n >= x.k*y.n && y.n < 10 && x.n >= 10 {
				break
			}
			bs = append(bs[:len(bs)-2], block{x.at, x.k + y.k, x.n + y.n})
		}
	}
	if len(bs) > 1 && bs[len(bs)-1].n < 10 { // the last step needs enough cases of its own
		x, y := bs[len(bs)-2], bs[len(bs)-1]
		bs = append(bs[:len(bs)-2], block{x.at, x.k + y.k, x.n + y.n})
	}
	for _, b := range bs {
		m.Curve = append(m.Curve, Knot{b.at, (float64(b.k) + 1) / (float64(b.n) + 2)}) // never quite certain
	}
	for i := 1; i < len(m.Curve); i++ {
		m.Curve[i].Right = max(m.Curve[i].Right, m.Curve[i-1].Right)
	}
	for _, t := range tries {
		test.Raw = append(test.Raw, Try{m.sure(t.raw), t.right})
	}
	m.Test = test
	return m, true
}

func same(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// Case is an item where a machine was wrong and people decided.
type Case struct {
	Text        string
	Given, True string
}

// Idea is a rule that would have repaired mistakes.
type Idea struct {
	Words       []string
	Answer      string
	Fixes       int // wrong answers that become right
	Breaks      int // right answers that become wrong
	Seen, Right int // decided items with these words, and how many of them have this answer
}

// Ideas looks for a word, or a pair of neighbouring words, that stands in several wrongly labelled items and nearly always
// belongs to one answer. all holds every decided item with what the machine said and what is true.
func Ideas(all []Case, most int) []Idea {
	type tally struct{ n, right, fix, brk map[string]int }
	t := tally{map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}}
	sets, answers := make([]map[string]bool, len(all)), map[string]bool{}
	for i, c := range all {
		answers[c.True] = true
		sets[i] = map[string]bool{}
		for _, f := range features(c.Text) {
			sets[i][f] = true
		}
	}
	out := []Idea{}
	order := []string{}
	for a := range answers {
		order = append(order, a)
	}
	slices.Sort(order)
	for _, a := range order {
		clear(t.n)
		clear(t.right)
		clear(t.fix)
		clear(t.brk)
		for i, c := range all {
			for f := range sets[i] {
				t.n[f]++
				if c.True == a {
					t.right[f]++
					if c.Given != a {
						t.fix[f]++
					}
				} else if c.Given == c.True {
					t.brk[f]++
				}
			}
		}
		for f, x := range t.fix {
			if x >= 2 && t.right[f] >= 3 && t.right[f]*10 >= t.n[f]*9 && x > 2*t.brk[f] && !stop[f] && strings.ContainsFunc(f, unicode.IsLetter) {
				out = append(out, Idea{[]string{f}, a, x, t.brk[f], t.n[f], t.right[f]})
			}
		}
	}
	slices.SortFunc(out, func(a, b Idea) int {
		return cmp.Or(cmp.Compare(b.Fixes-b.Breaks, a.Fixes-a.Breaks), cmp.Compare(b.Right, a.Right), cmp.Compare(strings.Count(a.Words[0], " "), strings.Count(b.Words[0], " ")), cmp.Compare(len(b.Words[0]), len(a.Words[0])), cmp.Compare(a.Words[0], b.Words[0]), cmp.Compare(a.Answer, b.Answer))
	})
	kept, used := []Idea{}, map[int]bool{}
	for _, d := range out { // an idea counts only for mistakes that no better idea repairs
		fresh := 0
		for i, c := range all {
			if sets[i][d.Words[0]] && c.True == d.Answer && c.Given != d.Answer && !used[i] {
				fresh++
			}
		}
		if fresh < 2 {
			continue
		}
		for i, c := range all {
			if sets[i][d.Words[0]] && c.True == d.Answer {
				used[i] = true
			}
		}
		if kept = append(kept, d); len(kept) == most {
			break
		}
	}
	return kept
}

// Words that connect sentences and say nothing about their subject.
var stop = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range []string{"a", "an", "the", "and", "or", "but", "of", "to", "in", "on", "at", "for", "from", "with", "by", "is", "are", "was", "were", "be", "been", "it", "its", "this", "that", "these", "i", "we", "you", "he", "she", "they", "my", "our", "your", "me", "us", "as", "so", "if", "not", "no", "do", "does", "did", "have", "has", "had", "will", "would", "can", "could", "there", "here", "which", "who", "what", "when", "how", "all", "one", "out", "up", "der", "die", "das", "und", "ist", "le", "la", "et", "de", "el", "que", "y"} {
		m[w] = true
	}
	return m
}()
