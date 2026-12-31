package learn

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

func corpus(n int, noise int) []Example {
	r, out := rand.New(rand.NewPCG(5, 6)), []Example{}
	good, bad, any := []string{"lovely", "thanks", "great", "friendly"}, []string{"broken", "late", "refund", "rude"}, []string{"ferry", "ticket", "boat", "crew", "monday", "harbour"}
	for i := range n {
		w, l := good, "praise"
		if i%2 == 0 {
			w, l = bad, "complaint"
		}
		if r.IntN(100) < noise {
			w = any
		}
		out = append(out, Example{int64(i + 1), fmt.Sprintf("%s %s %s %s", any[r.IntN(6)], w[r.IntN(4)], any[r.IntN(6)], w[r.IntN(4)]), []string{l}})
	}
	return out
}

func TestTraining(t *testing.T) {
	m, ok := Train([]string{"praise", "complaint", "question"}, false, corpus(200, 0))
	if !ok || m.Test.Items != 200 || m.Test.Right < 190 {
		t.Fatalf("%v %+v", ok, m.Test.Right)
	}
	if l, sure := m.Guess("the crew was rude and the ferry late"); l[0] != "complaint" || sure < .8 || sure >= 1 {
		t.Error(l, sure)
	}
	if w := m.Why("thanks for the lovely boat"); len(w) == 0 {
		t.Error("no reason")
	}
	if _, ok := Train([]string{"praise", "complaint"}, false, corpus(19, 0)); ok {
		t.Error("too few items")
	}
	if _, ok := Train([]string{"praise", "complaint"}, false, corpus(200, 0)[:0]); ok {
		t.Error("nothing")
	}
}

// Labels that have nothing to do with the text must not look good, not even when every text is there three times:
// the copies share a group and stay on one side.
func TestCopiesDoNotFlatterTheTest(t *testing.T) {
	r, xs := rand.New(rand.NewPCG(8, 9)), []Example{}
	for g := range 120 {
		l := []string{"a", "b"}[r.IntN(2)]
		text := fmt.Sprintf("word%d word%d word%d word%d", r.IntN(5000), r.IntN(5000), r.IntN(5000), r.IntN(5000))
		for range 3 {
			xs = append(xs, Example{int64(g + 1), text, []string{l}})
		}
	}
	m, ok := Train([]string{"a", "b"}, false, xs)
	if !ok || m.Test.Groups != 120 {
		t.Fatal(ok, m.Test.Groups)
	}
	if p := float64(m.Test.Right) / float64(m.Test.Items); p > .68 {
		t.Errorf("random labels were tested as %.2f right", p)
	}
	for i := range xs { // the same data with separate groups shows what would happen otherwise
		xs[i].Group = int64(i + 1)
	}
	m, _ = Train([]string{"a", "b"}, false, xs)
	if p := float64(m.Test.Right) / float64(m.Test.Items); p < .9 {
		t.Errorf("the comparison does not show the leak: %.2f", p)
	}
}

// The promised confidence has to be kept on new items.
func TestConfidenceIsHonest(t *testing.T) {
	all := corpus(1400, 30)
	m, _ := Train([]string{"praise", "complaint"}, false, all[:700])
	for _, least := range []float64{.6, .8, .9} {
		n, right, said := 0, 0, 0.0
		for _, x := range all[700:] {
			if l, sure := m.Guess(x.Text); sure >= least {
				n++
				said += sure
				if l[0] == x.Labels[0] {
					right++
				}
			}
		}
		if n > 50 && float64(right)/float64(n) < said/float64(n)-.06 {
			t.Errorf("at %.1f: said %.3f, right %.3f of %d", least, said/float64(n), float64(right)/float64(n), n)
		}
	}
}

func TestSeveral(t *testing.T) {
	xs := []Example{}
	for i := range 120 {
		l, s := []string{}, "the parcel"
		if i%2 == 0 {
			l, s = append(l, "late"), s+" came late again"
		}
		if i%3 == 0 {
			l, s = append(l, "broken"), s+" broken glass"
		}
		xs = append(xs, Example{int64(i + 1), fmt.Sprint(s, " no ", i), l})
	}
	m, ok := Train([]string{"late", "broken"}, true, xs)
	if !ok || m.Test.Right < 110 {
		t.Fatal(ok, m.Test.Right)
	}
	if l, _ := m.Guess("late again and broken glass"); len(l) != 2 {
		t.Error(l)
	}
	if l, _ := m.Guess("the parcel"); len(l) != 0 {
		t.Error(l)
	}
}

func TestIdeas(t *testing.T) {
	cs := []Case{}
	for i := range 40 {
		c := Case{fmt.Sprintf("the boat was nice on day %d", i), "praise", "praise"}
		if i%8 == 0 {
			c = Case{fmt.Sprintf("the deposit never came back %d", i), "praise", "complaint"}
		}
		cs = append(cs, c)
	}
	is := Ideas(cs, 3)
	if len(is) == 0 || is[0].Answer != "complaint" || is[0].Fixes != 5 || is[0].Breaks != 0 {
		t.Fatalf("%+v", is)
	}
	if len(is) > 1 {
		t.Errorf("the same mistakes give several ideas: %+v", is)
	}
	if a, b := fmt.Sprint(Ideas(cs, 3)), fmt.Sprint(Ideas(cs, 3)); a != b {
		t.Error("the ideas change from call to call")
	}
	if is := Ideas(cs[:1], 3); len(is) != 0 {
		t.Error("one mistake is not a pattern")
	}
}
