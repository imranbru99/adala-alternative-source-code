package agree

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

func near(t *testing.T, what string, got, want, by float64) {
	t.Helper()
	if math.Abs(got-want) > by || math.IsNaN(got) {
		t.Errorf("%s: got %.5f, want %.5f", what, got, want)
	}
}

// The example of four observers and twelve units with missing answers from Krippendorff's paper
// "Computing Krippendorff's Alpha-Reliability", which names 0.743 for names and 0.849 for intervals.
var paper = []string{
	"1 2 3 3 2 1 4 1 2 . . .",
	"1 2 3 3 2 2 4 1 2 5 . 3",
	". 3 3 3 2 3 4 2 2 5 1 .",
	"1 2 3 3 2 4 4 1 2 5 1 .",
}

func units(rows []string) []Unit {
	out := []Unit{}
	for _, r := range rows {
		for i, v := range strings.Fields(r) {
			if i == len(out) {
				out = append(out, Unit{})
			}
			if v != "." {
				out[i] = append(out[i], v)
			}
		}
	}
	return out
}

func TestPublishedExamples(t *testing.T) {
	near(t, "alpha for names", Alpha(units(paper), false).Value, .743, .0005)
	near(t, "alpha for intervals", Alpha(units(paper), true).Value, .849, .0005)
	if f := Alpha(units(paper), false); f.N != 11 {
		t.Errorf("%d items count, but the item with one answer must not", f.N)
	}
	// two observers and ten units from the same paper: 0.095
	near(t, "alpha for two", Alpha(units([]string{"0 1 0 0 0 0 0 0 1 0", "1 1 1 0 0 1 0 0 0 0"}), false).Value, .095, .0005)
	// the usual textbook table for kappa: 20 both yes, 5 and 10 mixed, 15 both no gives 0.4
	ps := [][2]string{}
	put := func(n int, a, b string) {
		for range n {
			ps = append(ps, [2]string{a, b})
		}
	}
	put(20, "y", "y")
	put(5, "y", "n")
	put(10, "n", "y")
	put(15, "n", "n")
	near(t, "kappa", Kappa(ps).Value, .4, 1e-12)
	f := Share(8, 10) // Wilson's range for 8 of 10
	near(t, "low", f.Low, .4902, .0001)
	near(t, "high", f.High, .9433, .0001)
	near(t, "sign test", Sign(8, 1), 20.0/512, 1e-9)
}

// slow is alpha straight from its definition: every pair of answers within an item against every pair of all answers.
func slow(us []Unit, interval bool) float64 {
	d := func(a, b string) float64 {
		if interval {
			x, _ := strconv.ParseFloat(a, 64)
			y, _ := strconv.ParseFloat(b, 64)
			return (x - y) * (x - y)
		}
		if a == b {
			return 0
		}
		return 1
	}
	all, do := []string{}, 0.0
	for _, u := range us {
		if len(u) < 2 {
			continue
		}
		all = append(all, u...)
		for i := range u {
			for j := range u {
				if i != j {
					do += d(u[i], u[j]) / float64(len(u)-1)
				}
			}
		}
	}
	de := 0.0
	for i := range all {
		for j := range all {
			if i != j {
				de += d(all[i], all[j])
			}
		}
	}
	n := float64(len(all))
	return 1 - (do/n)/(de/(n*(n-1)))
}

func TestAlphaIsItsDefinition(t *testing.T) {
	r, tried := rand.New(rand.NewPCG(1, 2)), 0
	for range 400 {
		us := []Unit{}
		for range 2 + r.IntN(14) {
			u := Unit{}
			for range r.IntN(5) {
				u = append(u, strconv.Itoa(r.IntN(4)))
			}
			us = append(us, u)
		}
		for _, iv := range []bool{false, true} {
			if f := Alpha(us, iv); f.OK {
				tried++
				near(t, "alpha", f.Value, slow(us, iv), 1e-9)
				if f.Range && (f.Low > f.High) {
					t.Errorf("range %v", f)
				}
			}
		}
	}
	if tried < 500 {
		t.Fatalf("only %d comparisons", tried)
	}
}

func TestEdges(t *testing.T) {
	if f := Alpha(nil, false); f.OK || f.Why == "" {
		t.Error("nothing must not have a value")
	}
	if f := Alpha([]Unit{{"a"}, {"b"}}, false); f.OK {
		t.Error("without overlap there is no agreement to measure")
	}
	if f := Alpha([]Unit{{"a", "a"}, {"a", "a"}}, false); f.OK || f.Why != oneLabel {
		t.Error("one label only has no alpha", f)
	}
	if f := Kappa([][2]string{{"a", "a"}}); f.OK {
		t.Error("one label only has no kappa")
	}
	if f := Raw([]Unit{{"a", "a"}}); !f.OK || f.Value != 1 || f.Range || f.N != 1 {
		t.Error("one item has a value and no range", f)
	}
	if f := Alpha([]Unit{{"a", "b"}}, false); !f.OK || f.Value != 0 {
		t.Error("one item with two answers", f)
	}
	if f := Kappa([][2]string{{"a", "a"}, {"b", "b"}, {"c", "c"}}); f.Value != 1 {
		t.Error("full agreement is exactly one", f)
	}
	if Sign(0, 0) != 1 || Share(0, 0).OK || Share(0, 5).Low != 0 || Share(5, 5).High != 1 {
		t.Error("edges of the tests")
	}
	if a, b := Alpha(units(paper), false), Alpha(units(paper), false); a != b {
		t.Error("the range changes from call to call")
	}
}

func TestShift(t *testing.T) {
	a, b := []string{}, []string{}
	for i := range 200 {
		a = append(a, string(rune('a'+i%3)))
		b = append(b, string(rune('a'+i%3)))
	}
	if d, p := Shift(a, b); d > .02 || p < .5 {
		t.Error("equal groups differ", d, p)
	}
	for i := range 80 {
		b[i] = "a"
	}
	if d, p := Shift(a, b); d < .2 || p > .01 {
		t.Error("a clear shift is not seen", d, p)
	}
}
