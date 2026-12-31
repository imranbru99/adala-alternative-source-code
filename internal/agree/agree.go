// Package agree measures how far labellers agree, and how sure such a figure is.
package agree

import (
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
)

// Figure is a measure with its 95 percent range. Why says why there is no value.
type Figure struct {
	Value, Low, High float64
	N                int // items that count
	OK, Range        bool
	Why              string
}

// Unit holds the answers that different labellers gave to one item.
type Unit []string

func usable(us []Unit) []Unit {
	out := []Unit{}
	for _, u := range us {
		if len(u) > 1 {
			out = append(out, u)
		}
	}
	return out
}

const (
	noItems  = "no item has answers from two labellers"
	oneLabel = "everybody always gave the same answer, so agreement cannot be told apart from chance"
)

// Raw is the share of agreeing pairs of labellers. Every pair on every item counts once.
func Raw(us []Unit) Figure {
	us = usable(us)
	if len(us) == 0 {
		return Figure{Why: noItems}
	}
	hit, all := make([]float64, len(us)), make([]float64, len(us))
	for i, u := range us {
		for a := range u {
			for b := a + 1; b < len(u); b++ {
				all[i]++
				if u[a] == u[b] {
					hit[i]++
				}
			}
		}
	}
	return boot(len(us), func(ix []int) (float64, bool) {
		h, n := 0.0, 0.0
		for _, i := range ix {
			h, n = h+hit[i], n+all[i]
		}
		return h / n, true
	}, "")
}

// Kappa is Cohen's kappa for two labellers. Every pair holds the answers of the first and the second one to the same item.
func Kappa(ps [][2]string) Figure {
	if len(ps) == 0 {
		return Figure{Why: noItems}
	}
	id := map[string]int{}
	key := func(s string) int {
		if _, ok := id[s]; !ok {
			id[s] = len(id)
		}
		return id[s]
	}
	xs := make([][2]int, len(ps))
	for i, p := range ps {
		xs[i] = [2]int{key(p[0]), key(p[1])}
	}
	k := len(id)
	return boot(len(ps), func(ix []int) (float64, bool) {
		a, b, same := make([]int, k), make([]int, k), 0
		for _, i := range ix {
			a[xs[i][0]]++
			b[xs[i][1]]++
			if xs[i][0] == xs[i][1] {
				same++
			}
		}
		by := 0 // exact whole numbers, so that perfect agreement is exactly 1
		for j := range a {
			by += a[j] * b[j]
		}
		n := len(ix)
		if by == n*n {
			return 0, false
		}
		return float64(same*n-by) / float64(n*n-by), true
	}, oneLabel)
}

// Alpha is Krippendorff's alpha for any number of labellers, also with missing answers.
// With interval it treats the answers as numbers, otherwise as names.
func Alpha(us []Unit, interval bool) Figure {
	us = usable(us)
	if len(us) == 0 {
		return Figure{Why: noItems}
	}
	id, val := map[string]int{}, []float64{}
	type cell struct {
		v []int
		d float64 // disagreement inside of the item, already divided by its answers less one
	}
	cs := make([]cell, len(us))
	for i, u := range us {
		c := cell{v: make([]int, len(u))}
		for j, s := range u {
			if _, ok := id[s]; !ok {
				id[s] = len(id)
				x, _ := strconv.ParseFloat(s, 64)
				val = append(val, x)
			}
			c.v[j] = id[s]
		}
		for a := range c.v {
			for b := range c.v {
				if a != b {
					c.d += dist(c.v[a], c.v[b], val, interval)
				}
			}
		}
		c.d /= float64(len(u) - 1)
		cs[i] = c
	}
	return boot(len(us), func(ix []int) (float64, bool) {
		do, n, cnt := 0.0, 0, make([]int, len(id))
		for _, i := range ix {
			do += cs[i].d
			n += len(cs[i].v)
			for _, v := range cs[i].v {
				cnt[v]++
			}
		}
		kinds, de := 0, 0.0
		if interval {
			mean := 0.0
			for v, c := range cnt {
				mean += float64(c) * val[v] / float64(n)
			}
			for v, c := range cnt {
				de += 2 * float64(n) * float64(c) * (val[v] - mean) * (val[v] - mean)
			}
		} else {
			de = float64(n) * float64(n)
			for _, c := range cnt {
				de -= float64(c) * float64(c)
			}
		}
		for _, c := range cnt {
			if c > 0 {
				kinds++
			}
		}
		if kinds < 2 {
			return 0, false
		}
		return 1 - float64(n-1)*do/de, true
	}, oneLabel)
}

func dist(a, b int, val []float64, interval bool) float64 {
	if a == b {
		return 0
	}
	if interval {
		return (val[a] - val[b]) * (val[a] - val[b])
	}
	return 1
}

// Mean averages one figure per item.
func Mean(xs []float64) Figure {
	if len(xs) == 0 {
		return Figure{Why: noItems}
	}
	return boot(len(xs), func(ix []int) (float64, bool) {
		s := 0.0
		for _, i := range ix {
			s += xs[i]
		}
		return s / float64(len(ix)), true
	}, "")
}

// boot computes a figure and its range by drawing the items again a thousand times. The draws are always the same,
// so the same labels always give the same range.
func boot(n int, f func([]int) (float64, bool), why string) Figure {
	ix := make([]int, n)
	for i := range ix {
		ix[i] = i
	}
	v, ok := f(ix)
	out := Figure{Value: v, N: n, OK: ok}
	if !ok {
		out.Why, out.Value = why, 0
		return out
	}
	if n < 5 {
		return out // too few items for a range
	}
	r, vs := rand.New(rand.NewPCG(7, uint64(n))), []float64{}
	for range 1000 {
		for i := range ix {
			ix[i] = r.IntN(n)
		}
		if x, ok := f(ix); ok {
			vs = append(vs, x)
		}
	}
	if len(vs) < 900 {
		return out // one answer is so rare that most draws miss it
	}
	sort.Float64s(vs)
	out.Low, out.High, out.Range = vs[len(vs)*25/1000], vs[len(vs)*975/1000], true
	return out
}

// Share is a rate k of n with its 95 percent range by Wilson's method.
func Share(k, n int) Figure {
	if n <= 0 {
		return Figure{Why: "nothing was compared yet"}
	}
	const z = 1.959963984540054
	p, m := float64(k)/float64(n), float64(n)
	d := 1 + z*z/m
	c, w := (p+z*z/(2*m))/d, z*math.Sqrt(p*(1-p)/m+z*z/(4*m*m))/d
	lo, hi := math.Max(0, c-w), math.Min(1, c+w)
	if k == 0 {
		lo = 0
	}
	if k == n {
		hi = 1
	}
	return Figure{Value: p, Low: lo, High: hi, N: n, OK: true, Range: true}
}

// Sign is the exact two-sided test on won and lost items: how likely is a difference this large if nothing had changed.
func Sign(won, lost int) float64 {
	n, k := won+lost, min(won, lost)
	if n == 0 {
		return 1
	}
	p := 0.0
	for i := 0; i <= k; i++ {
		a, _ := math.Lgamma(float64(n + 1))
		b, _ := math.Lgamma(float64(i + 1))
		c, _ := math.Lgamma(float64(n - i + 1))
		p += math.Exp(a - b - c - float64(n)*math.Ln2)
	}
	return math.Min(1, 2*p)
}

// Shift compares how often each answer occurs in two groups. It returns half the sum of the differences and the chance
// of such a difference if both groups came from the same source, found by mixing them 2,000 times.
func Shift(before, after []string) (float64, float64) {
	if len(before) == 0 || len(after) == 0 {
		return 0, 1
	}
	id, all := map[string]int{}, []int{}
	for _, s := range append(append([]string{}, before...), after...) {
		if _, ok := id[s]; !ok {
			id[s] = len(id)
		}
		all = append(all, id[s])
	}
	nb := len(before)
	far := func() float64 {
		a, b, d := make([]float64, len(id)), make([]float64, len(id)), 0.0
		for i, v := range all {
			if i < nb {
				a[v]++
			} else {
				b[v]++
			}
		}
		for i := range a {
			d += math.Abs(a[i]/float64(nb) - b[i]/float64(len(all)-nb))
		}
		return d / 2
	}
	got, r, more := far(), rand.New(rand.NewPCG(11, uint64(len(all)))), 0
	const rounds = 2000
	for range rounds {
		r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		if far() >= got-1e-12 {
			more++
		}
	}
	return got, float64(more+1) / (rounds + 1)
}
