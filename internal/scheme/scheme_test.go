package scheme

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

func must(t *testing.T, kind, labels string, more ...string) Scheme {
	t.Helper()
	for len(more) < 4 {
		more = append(more, "")
	}
	s, err := New(kind, labels, more[0], more[1], more[2], more[3])
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAnswers(t *testing.T) {
	one := must(t, "one", "praise = happy\ncomplaint = angry")
	many := must(t, "several", "late\nbroken\nrude")
	num := must(t, "number", "", "0", "5", "0.5")
	txt := must(t, "text", "", "", "", "", `[A-Z]{2}\d{3}`)
	for _, c := range []struct {
		s       Scheme
		in, out string
	}{
		{one, `"Praise"`, `"praise"`}, {one, `" complaint "`, `"complaint"`}, {one, `"spam"`, ""}, {one, `["praise"]`, ""}, {one, `null`, ""}, {one, `{"label":"praise"}`, ""},
		{many, `["rude","late","late"]`, `["late","rude"]`}, {many, `[]`, `[]`}, {many, `null`, ""}, {many, `["late","x"]`, ""},
		{num, `4.50`, `"4.5"`}, {num, `"004"`, `"4"`}, {num, `5.0000000001`, ""}, {num, `5.1`, ""}, {num, `-0`, `"0"`}, {num, `1e1`, ""}, {num, `"4,5"`, ""}, {num, `true`, ""}, {num, `NaN`, ""},
		{txt, `" AB123 "`, `"AB123"`}, {txt, `"AB1234"`, ""}, {txt, `""`, ""},
	} {
		got, err := c.s.Read(c.in, "")
		if (err != nil) != (c.out == "") || got != c.out {
			t.Errorf("%s %s: got %q, %v", c.s.Kind, c.in, got, err)
		}
	}
	if !num.Same(`"4"`, `"4.5"`) || num.Same(`"4"`, `"4.6"`) || one.Same(`"praise"`, "") {
		t.Error("distance between numbers")
	}
	if exact := must(t, "number", ""); exact.Same(`"0.1"`, `"0.10000001"`) {
		t.Error("without a distance numbers have to be equal")
	}
	if _, err := New("number", "", "5", "1", "", ""); err == nil {
		t.Error("range upside down")
	}
	if _, err := New("one", "a\nA", "", "", "", ""); err == nil {
		t.Error("twice the same label")
	}
}

func TestPlaces(t *testing.T) {
	s := must(t, "place", "name\nplace")
	text := "Zoe\u0301 👩🏽‍🚀 flew to שָׁלוֹם 🇧🇩🇳🇱."
	rs := []rune(text)
	for i := range rs {
		for j := i + 1; j <= len(rs); j++ {
			a, err := s.Read(Enc([]Span{{i, j, "name"}}), text)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range Spans(a) {
				if p.End < len(rs) && glued(rs, p.End) || p.Start > 0 && glued(rs, p.Start) {
					t.Fatalf("%d-%d cuts through a character: %q", i, j, string(rs[p.Start:p.End]))
				}
				if p.Start > i && strings.TrimSpace(string(rs[i:p.Start])) != "" || p.End < j && strings.TrimSpace(string(rs[p.End:j])) != "" {
					t.Fatalf("%d-%d lost something: %q", i, j, string(rs[p.Start:p.End]))
				}
				if b, err := s.Read(Enc([]Span{p}), text); err != nil || b != Enc([]Span{p}) {
					t.Fatalf("not stable: %v %s", p, b)
				}
			}
		}
	}
	show := func(q string) string {
		i := strings.Index(text, q)
		n := utf8.RuneCountInString(text[:i])
		a, err := s.Read(Enc([]Span{{n, n + 1, "place"}}), text)
		if err != nil {
			t.Fatal(err)
		}
		return s.Show(a, text)
	}
	if got := show("👩"); got != "place: 👩🏽‍🚀" {
		t.Errorf("the astronaut was cut: %q", got)
	}
	if got := show("🇳🇱"); got != "place: 🇳🇱" {
		t.Errorf("the flag was cut: %q", got)
	}
	for _, bad := range []string{`[{"s":-1,"e":2,"l":"name"}]`, `[{"s":0,"e":999,"l":"name"}]`, `[{"s":3,"e":3,"l":"name"}]`, `[{"s":0,"e":1,"l":"x"}]`, `[{"s":0.5,"e":1,"l":"name"}]`, `null`} {
		if _, err := s.Read(bad, text); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}

func TestBoxes(t *testing.T) {
	s := must(t, "box", "ship\ntree")
	for _, bad := range []string{`[{"x":0,"y":0,"w":0,"h":5,"l":"ship"}]`, `[{"x":9000,"y":0,"w":1001,"h":5,"l":"ship"}]`, `[{"x":-1,"y":0,"w":5,"h":5,"l":"ship"}]`, `[{"x":1,"y":9223372036854775807,"w":5,"h":5,"l":"ship"}]`} {
		if _, err := s.Read(bad, ""); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	a, _ := s.Read(`[{"x":100,"y":100,"w":1000,"h":1000,"l":"ship"},{"x":5000,"y":5000,"w":100,"h":100,"l":"tree"}]`, "")
	b, _ := s.Read(`[{"x":5010,"y":5000,"w":100,"h":100,"l":"tree"},{"x":150,"y":120,"w":1000,"h":1000,"l":"ship"}]`, "")
	c, _ := s.Read(`[{"x":150,"y":120,"w":1000,"h":1000,"l":"tree"}]`, "")
	if !s.Same(a, b) || s.Same(a, c) || Match(a, c) != 0 || Match(`[]`, `[]`) != 1 {
		t.Error("boxes", Match(a, b), Match(a, c))
	}
}

func TestRules(t *testing.T) {
	s := must(t, "one", "praise\ncomplaint")
	rules := []Rule{{Name: "refund", Any: []string{"refund", "money back"}, None: []string{"no refund"}, Answer: "complaint"}, {Name: "thanks", Any: []string{"thank"}, Answer: "praise"}}
	for text, want := range map[string]string{"I want my MONEY  back!": "complaint", "refunded": "", "no refund needed, thank you": "praise", "Thank you, but refund me": "complaint", "": ""} {
		h, ok := s.Apply(rules, text)
		if ok != (want != "") || ok && s.Show(h.Answer, "") != want {
			t.Errorf("%q: %v %v", text, h, ok)
		}
	}
	p := must(t, "place", "town\norder")
	for _, c := range []struct {
		text, want string
		r          Rule
	}{
		{"ȺȺȺȺ İzmir and izmir", "town: izmir", Rule{Name: "t", Any: []string{"izmir"}, Answer: "town"}},
		{"Order NB-204 and NB-9", "order: NB-204; order: NB-9", Rule{Name: "o", Pattern: `NB-\d+`, Answer: "order"}},
		{"ref: 77 😀 ref: 8", "order: 77; order: 8", Rule{Name: "o", Pattern: `ref: (\d+)`, Answer: "order"}},
		{"東京に行く", "town: 東京", Rule{Name: "t", Any: []string{"東京"}, Answer: "town"}},
	} {
		h, ok := p.Apply([]Rule{c.r}, c.text)
		if got := p.Show(h.Answer, c.text); !ok || got != c.want {
			t.Errorf("%q: %q", c.text, got)
		}
	}
	n := must(t, "number", "", "0", "100")
	if h, ok := n.Apply([]Rule{{Name: "x", Pattern: `total (\S+)`}}, "total 012.50"); !ok || h.Answer != `"12.5"` {
		t.Error("number by pattern", h, ok)
	}
	if h, ok := n.Apply([]Rule{{Name: "x", Pattern: `total (\S+)`}}, "total 900"); ok {
		t.Error("outside of the range", h)
	}
	for _, bad := range []Rule{{Name: "", Any: []string{"a"}, Answer: "praise"}, {Name: "x", Answer: "praise"}, {Name: "x", Any: []string{"!!"}, Answer: "praise"}, {Name: "x", Any: []string{"a"}, Answer: "spam"}, {Name: "x", Pattern: "(", Answer: "praise"}} {
		if s.Check(bad) == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

// Random letters whose lower case is longer or shorter must not move a place or crash the rules.
func TestPositionsWithOddLetters(t *testing.T) {
	s := must(t, "place", "town")
	r, odd := rand.New(rand.NewPCG(3, 4)), []rune("ȺİẞΣKÅ😀é́ \n.x")
	for range 3000 {
		pre := []rune{}
		for range r.IntN(40) {
			pre = append(pre, odd[r.IntN(len(odd))])
		}
		text := string(pre) + " Bergen " + string(pre)
		h, ok := s.Apply([]Rule{{Name: "t", Any: []string{"bergen"}, Answer: "town"}}, text)
		if !ok || !strings.HasPrefix(s.Show(h.Answer, text), "town: Bergen") {
			t.Fatalf("%q: %q", text, s.Show(h.Answer, text))
		}
	}
}
