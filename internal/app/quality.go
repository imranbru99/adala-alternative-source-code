package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/imranbru99/adala-alternative-source-code/internal/agree"
	"github.com/imranbru99/adala-alternative-source-code/internal/intake"
	"github.com/imranbru99/adala-alternative-source-code/internal/learn"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

func fingerOf(t string) string { return intake.Finger(t).Equal }

// share writes a rate with its range for a page.
func share(k, n int) Row { return percent(agree.Share(k, n)) }

func percent(f agree.Figure) Row {
	if !f.OK {
		return Row{"ok": false, "why": f.Why, "n": f.N}
	}
	r := Row{"ok": true, "v": fmt.Sprintf("%.1f %%", 100*f.Value), "n": f.N, "w": int(100*f.Value + .5)}
	if f.Range {
		r["range"] = fmt.Sprintf("%.1f to %.1f %%", 100*f.Low, 100*f.High)
	}
	return r
}

func plain(f agree.Figure) Row {
	if !f.OK {
		return Row{"ok": false, "why": f.Why, "n": f.N}
	}
	r := Row{"ok": true, "v": fmt.Sprintf("%.3f", f.Value), "n": f.N}
	if f.Range {
		r["range"] = fmt.Sprintf("%.3f to %.3f", f.Low, f.High)
	}
	return r
}

type vote struct {
	item, user int64
	answer     string
}

// votes returns the answers that people gave without seeing those of others.
func (s *service) votes(p project) ([]vote, error) {
	rs, err := s.a.DB.All("SELECT item_id,user_id,answer FROM labels WHERE project_id=? AND kind='person' AND status='live' AND late=0 AND answer<>'' ORDER BY item_id,user_id", p.id())
	out := make([]vote, 0, len(rs))
	for _, r := range rs {
		out = append(out, vote{r.I("item_id"), r.I("user_id"), r.S("answer")})
	}
	return out, err
}

type agreement struct {
	Raw, Alpha, Kappa Row
	KappaOf           string
	PerLabel          []Row
	RawName           string
}

func (s *service) agreement(p project, vs []vote) agreement {
	units, pairs := []agree.Unit{}, []float64{}
	by := map[int64]map[int64]string{}
	order := []int64{}
	for _, v := range vs {
		if by[v.item] == nil {
			by[v.item] = map[int64]string{}
			order = append(order, v.item)
		}
		by[v.item][v.user] = v.answer
	}
	users, both := []int64{}, map[[2]int64]int{}
	for _, it := range order {
		us := []int64{}
		for u := range by[it] {
			us = append(us, u)
			if !slices.Contains(users, u) {
				users = append(users, u)
			}
		}
		slices.Sort(us)
		u, sum, n := agree.Unit{}, 0.0, 0.0
		for i, a := range us {
			x := by[it][a]
			if p.S.Kind == scheme.Number {
				u = append(u, p.S.Words(x)[0])
			} else {
				u = append(u, x)
			}
			for _, b := range us[i+1:] {
				n++
				both[[2]int64{a, b}]++
				switch p.S.Kind {
				case scheme.Place:
					sum += scheme.MatchSpans(x, by[it][b])
				case scheme.Box:
					sum += scheme.Match(x, by[it][b])
				default:
					if p.S.Same(x, by[it][b]) {
						sum++
					}
				}
			}
		}
		units = append(units, u)
		if n > 0 {
			pairs = append(pairs, sum/n)
		}
	}
	out := agreement{Raw: percent(agree.Mean(pairs)), RawName: "Same answer"}
	switch p.S.Kind {
	case scheme.Place:
		out.RawName = "Same places"
		return out
	case scheme.Box:
		out.RawName = "Overlapping boxes"
		return out
	case scheme.Text:
		return out
	}
	out.Alpha = plain(agree.Alpha(units, p.S.Kind == scheme.Number))
	if p.S.Kind == scheme.Several {
		for _, l := range p.S.Labels {
			one := []agree.Unit{}
			for _, u := range units {
				w := agree.Unit{}
				for _, x := range u {
					w = append(w, fmt.Sprint(slices.Contains(p.S.Words(x), l.Key)))
				}
				one = append(one, w)
			}
			out.PerLabel = append(out.PerLabel, Row{"label": l.Key, "alpha": plain(agree.Alpha(one, false))})
		}
	}
	if p.S.Kind != scheme.One || len(both) == 0 {
		return out
	}
	var top [2]int64
	for k, n := range both {
		if n > both[top] || n == both[top] && (k[0] < top[0] || k[0] == top[0] && k[1] < top[1]) {
			top = k
		}
	}
	ps := [][2]string{}
	for _, it := range order {
		if a, b := by[it][top[0]], by[it][top[1]]; a != "" && b != "" {
			ps = append(ps, [2]string{a, b})
		}
	}
	out.Kappa = plain(agree.Kappa(ps))
	out.KappaOf = fmt.Sprintf("%d,%d", top[0], top[1])
	return out
}

// machineError estimates how often a machine that may finish items alone is wrong. It uses only the items that were drawn
// for people when they arrived, so nobody has chosen them, and leaves out those where people had answered the same or nearly
// the same item before the machine did. The second value counts drawn items without a result yet.
func (s *service) machineError(p project) (Row, int64) {
	if p.alone() == 0 {
		return nil, 0
	}
	rs, err := s.a.DB.All(`SELECT i.id,i.status,i.answer,i.by_kind,l.kind,l.answer AS machine,l.sure FROM items i JOIN labels l ON l.item_id=i.id AND l.status='live' AND l.kind IN ('rule','classifier','model') WHERE i.project_id=? AND i.draw<?
		AND NOT EXISTS(SELECT 1 FROM items o JOIN labels x ON x.item_id=o.id AND x.kind IN ('person','decision') AND x.id<l.id WHERE o.project_id=i.project_id AND o.grp=i.grp) ORDER BY i.id,CASE l.kind WHEN 'rule' THEN 0 WHEN 'classifier' THEN 1 ELSE 2 END`, p.id(), p.I("share")*100)
	if err != nil {
		return nil, 0
	}
	n, wrong, wait, last := 0, 0, int64(0), int64(0)
	for _, r := range rs {
		k := r.S("kind")
		if r.I("id") == last || !(k == "rule" || k == "classifier" && p.alone() >= 2 && num(r, "sure") >= p.sure() || k == "model" && p.alone() >= 3) {
			continue
		}
		last = r.I("id")
		if r.S("status") != "done" || r.S("by_kind") != "person" && r.S("by_kind") != "decision" {
			wait++
			continue
		}
		if n++; !p.S.Same(r.S("machine"), r.S("answer")) {
			wrong++
		}
	}
	d := share(wrong, n)
	d["wrong"] = wrong
	return d, wait
}

// against compares the labellers with the checked answers. Only managers get to see it: whoever could try labels and read
// this result would find out the hidden answers one by one.
func (s *service) against(p project) ([]Row, []Row, error) {
	rs, err := s.a.DB.All("SELECT c.answer AS truth,l.kind,l.answer,l.user_id FROM checks c JOIN labels l ON l.item_id=c.item_id AND l.status='live' AND l.answer<>'' WHERE c.project_id=? AND c.answer<>''", p.id())
	if err != nil {
		return nil, nil, err
	}
	type tally struct{ k, n int }
	kinds, people, wrong := map[string]*tally{}, map[int64]*tally{}, map[string]int{}
	bump := func(t *tally, right bool) *tally {
		if t == nil {
			t = &tally{}
		}
		if t.n++; right {
			t.k++
		}
		return t
	}
	for _, r := range rs {
		right := p.S.Same(r.S("truth"), r.S("answer"))
		kinds[r.S("kind")] = bump(kinds[r.S("kind")], right)
		if r.S("kind") == "person" {
			people[r.I("user_id")] = bump(people[r.I("user_id")], right)
			if !right && p.S.Kind == scheme.One {
				wrong[p.S.Words(r.S("truth"))[0]+"\x00"+p.S.Words(r.S("answer"))[0]]++
			}
		}
	}
	out := []Row{}
	for _, k := range []string{"rule", "classifier", "model", "person", "decision"} {
		if t := kinds[k]; t != nil {
			out = append(out, Row{"kind": k, "f": share(t.k, t.n)})
		}
	}
	ps := []Row{}
	for u, t := range people {
		ps = append(ps, Row{"user_id": u, "f": share(t.k, t.n)})
	}
	return out, ps, nil
}

// confusion shows how the answers of single people compare with the final ones.
func (s *service) confusion(p project) Row {
	if p.S.Kind != scheme.One {
		return nil
	}
	rs, err := s.a.DB.All("SELECT i.answer AS final,l.answer,COUNT(*) AS n FROM labels l JOIN items i ON i.id=l.item_id AND i.status='done' AND i.by_kind IN ('person','decision') WHERE l.project_id=? AND l.kind='person' AND l.status='live' AND l.late=0 AND l.answer<>'' GROUP BY 1,2", p.id())
	if err != nil || len(rs) == 0 {
		return nil
	}
	n := map[string]map[string]int64{}
	for _, r := range rs {
		f, a := p.S.Words(r.S("final"))[0], p.S.Words(r.S("answer"))[0]
		if n[f] == nil {
			n[f] = map[string]int64{}
		}
		n[f][a] += r.I("n")
	}
	rows := []Row{}
	for _, f := range p.S.Labels {
		cells, all := []Row{}, int64(0)
		for _, a := range p.S.Labels {
			all += n[f.Key][a.Key]
		}
		for _, a := range p.S.Labels {
			v := n[f.Key][a.Key]
			cells = append(cells, Row{"n": v, "right": a.Key == f.Key, "share": v * 100 / max(1, all)})
		}
		rows = append(rows, Row{"label": f.Key, "cells": cells})
	}
	return Row{"rows": rows, "labels": p.S.Labels}
}

// drift compares the newest finished items with those before them.
func (s *service) drift(p project) Row {
	if p.S.Kind != scheme.One && p.S.Kind != scheme.Number {
		return nil
	}
	rs, err := s.a.DB.All("SELECT answer,text FROM items WHERE project_id=? AND status='done' ORDER BY id DESC LIMIT 1200", p.id())
	if err != nil || len(rs) < 60 {
		return Row{"few": len(rs)}
	}
	k := min(200, len(rs)/3)
	pick := func(rs []Row) []string {
		out := []string{}
		for _, r := range rs {
			if p.S.Kind == scheme.Number && p.S.Low != nil && p.S.High != nil && p.S.Low.Cmp(p.S.High) < 0 { // numbers in five steps
				x, _, _ := scheme.Decimal(p.S.Words(r.S("answer"))[0])
				lo, _ := p.S.Low.Float64()
				hi, _ := p.S.High.Float64()
				v, _ := x.Float64()
				out = append(out, fmt.Sprint(int(4.999*(v-lo)/(hi-lo))))
				continue
			}
			out = append(out, r.S("answer"))
		}
		return out
	}
	fresh, before := pick(rs[:k]), pick(rs[k:])
	d, chance := agree.Shift(before, fresh)
	out := Row{"new": k, "old": len(rs) - k, "d": fmt.Sprintf("%.0f %%", 100*d), "chance": fmt.Sprintf("%.1f %%", 100*chance), "moved": chance < .01 && d >= .1}
	if p.S.Kind == scheme.One {
		moves := []Row{}
		for _, l := range p.S.Labels {
			a, b := 0, 0
			for _, x := range before {
				if x == scheme.Enc(l.Key) {
					a++
				}
			}
			for _, x := range fresh {
				if x == scheme.Enc(l.Key) {
					b++
				}
			}
			moves = append(moves, Row{"label": l.Key, "before": fmt.Sprintf("%.1f %%", 100*float64(a)/float64(len(before))), "after": fmt.Sprintf("%.1f %%", 100*float64(b)/float64(k))})
		}
		out["moves"] = moves
	}
	if m, ok := s.brainOf(p.id()); ok {
		sum := func(rs []Row) float64 {
			x := 0.0
			for _, r := range rs {
				x += m.Unknown(r.S("text"))
			}
			return 100 * x / float64(len(rs))
		}
		out["words"] = fmt.Sprintf("%.0f %%", sum(rs[:k]))
	}
	return out
}

func (s *service) qualityRoutes() {
	s.a.Member("GET /app/projects/{id}/quality", "editor", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		vs, err := s.votes(p)
		if err != nil {
			return err
		}
		g := s.agreement(p, vs)
		d := s.tabs(p, "", "quality")
		d["G"] = g
		if g.KappaOf != "" && c.Can("manager") {
			a, b, _ := strings.Cut(g.KappaOf, ",")
			names := []string{}
			for _, u := range []string{a, b} {
				if r, _ := s.a.DB.One("SELECT name FROM users WHERE id=?", u); r != nil {
					names = append(names, r.S("name"))
				}
			}
			d["KappaOf"] = strings.Join(names, " and ")
		}
		d["Error"], d["ErrorWait"] = s.machineError(p)
		d["Matrix"], d["Drift"] = s.confusion(p), s.drift(p)
		if m, ok := s.brainOf(p.id()); ok {
			d["Test"] = share(m.Test.Right, m.Test.Items)
			steps := []Row{}
			for _, least := range []float64{.5, .7, .8, .9, .95} {
				n, k := 0, 0
				for _, t := range m.Test.Raw {
					if t.Sure >= least {
						if n++; t.Right {
							k++
						}
					}
				}
				steps = append(steps, Row{"least": fmt.Sprintf("%.0f %%", 100*least), "part": fmt.Sprintf("%.0f %%", 100*float64(n)/float64(max(1, m.Test.Items))), "f": share(k, n), "mine": least == p.sure()})
			}
			d["Steps"], d["Groups"] = steps, m.Test.Groups
		}
		if c.Can("manager") {
			if d["Against"], _, err = s.against(p); err != nil {
				return err
			}
		}
		return c.Render("quality", d)
	})
}

func (s *service) peoplePage(c *ctx) error {
	where, args := "", []any{c.WSID()}
	if !c.Can("manager") {
		where, args = " AND l.user_id=?", append(args, c.UID())
	}
	rs, err := s.a.DB.All("SELECT l.user_id,l.project_id,u.name,p.name AS project,COUNT(*) AS n,SUM(l.answer='') AS open,SUM(l.created_at>"+fmt.Sprint(s.now()-7*86400)+") AS week FROM labels l JOIN users u ON u.id=l.user_id JOIN projects p ON p.id=l.project_id WHERE l.workspace_id=? AND l.kind='person' AND l.status='live'"+where+" GROUP BY 1,2 ORDER BY u.name,p.id", args...)
	if err != nil {
		return err
	}
	ps, ag := map[int64]project{}, map[int64][]Row{}
	for _, r := range rs {
		id := r.I("project_id")
		p, ok := ps[id]
		if !ok {
			if p, err = s.project(c.WSID(), id); err != nil {
				return err
			}
			ps[id] = p
			if c.Can("manager") {
				if _, ag[id], err = s.against(p); err != nil {
					return err
				}
			}
		}
		ms, _ := s.a.DB.All("SELECT ms FROM labels WHERE project_id=? AND user_id=? AND kind='person' AND status='live' AND ms>0 ORDER BY ms", id, r.I("user_id"))
		if len(ms) > 0 {
			r["pace"] = fmt.Sprintf("%.0f s", float64(ms[len(ms)/2].I("ms"))/1000)
		}
		// agreement with the others, on items that both labelled without seeing each other
		vs, err := s.votes(p)
		if err != nil {
			return err
		}
		mine, k, n := map[int64]string{}, 0, 0
		for _, v := range vs {
			if v.user == r.I("user_id") {
				mine[v.item] = v.answer
			}
		}
		for _, v := range vs {
			if a, ok := mine[v.item]; ok && v.user != r.I("user_id") {
				if n++; p.S.Same(a, v.answer) {
					k++
				}
			}
		}
		r["agree"] = share(k, n)
		for _, x := range ag[id] {
			if x.I("user_id") == r.I("user_id") {
				r["checked"] = x["f"]
			}
		}
	}
	return c.Render("people", Row{"Title": "People", "Rows": rs})
}

// brainOf loads the classifier of a project.
func (s *service) brainOf(id int64) (learn.Model, bool) {
	r, err := s.a.DB.One("SELECT created_at,items FROM brains WHERE project_id=?", id)
	if err != nil || r == nil {
		return learn.Model{}, false
	}
	at := r.I("created_at")*1000000 + r.I("items")
	s.mu.Lock()
	c, ok := s.brain[id]
	s.mu.Unlock()
	if ok && c.at == at {
		return c.m, true
	}
	r, err = s.a.DB.One("SELECT data FROM brains WHERE project_id=?", id)
	if err != nil || r == nil {
		return learn.Model{}, false
	}
	var m learn.Model
	if json.Unmarshal([]byte(r.S("data")), &m) != nil {
		return m, false
	}
	s.mu.Lock()
	s.brain[id] = cached{at, m}
	s.mu.Unlock()
	return m, true
}

// lessons are the items a classifier may learn from: people have answered them, and neither they nor items that are nearly
// the same belong to the checked set.
func (s *service) lessons(p project) ([]Row, error) {
	return s.a.DB.All("SELECT id,grp,text,answer FROM items WHERE project_id=?1 AND status='done' AND by_kind IN ('person','decision') AND grp NOT IN (SELECT i.grp FROM checks c JOIN items i ON i.id=c.item_id WHERE c.project_id=?1) ORDER BY id DESC LIMIT 20000", p.id())
}

// train builds the classifier of a project. It reports false when there is too little to learn from.
func (s *service) train(p project) (bool, error) {
	if !p.learns() {
		return false, nil
	}
	rs, err := s.lessons(p)
	if err != nil {
		return false, err
	}
	xs, keys := []learn.Example{}, []string{}
	for _, l := range p.S.Labels {
		keys = append(keys, l.Key)
	}
	for _, r := range rs {
		xs = append(xs, learn.Example{Group: r.I("grp"), Text: r.S("text"), Labels: p.S.Words(r.S("answer"))})
	}
	m, ok := learn.Train(keys, p.S.Kind == scheme.Several, xs)
	if !ok {
		return false, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return false, err
	}
	return true, s.tx(func(t store) error {
		if _, err := t.Run("INSERT INTO brains(project_id,data,items,created_at) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET data=excluded.data,items=excluded.items,created_at=excluded.created_at", p.id(), string(b), len(rs), s.now()); err != nil {
			return err
		}
		_, err := t.Run("UPDATE items SET todo=1 WHERE project_id=? AND status='open'", p.id())
		return err
	})
}

// trainAll builds classifiers again when enough new answers have come in.
func (s *service) trainAll() {
	rs, err := s.a.DB.All(`SELECT p.id,p.workspace_id,COALESCE(b.items,0) AS had,b.project_id IS NULL AS none,(SELECT COUNT(*) FROM items i WHERE i.project_id=p.id AND i.status='done' AND i.by_kind IN ('person','decision') AND i.grp NOT IN (SELECT y.grp FROM checks c JOIN items y ON y.id=c.item_id WHERE c.project_id=p.id)) AS n
		FROM projects p LEFT JOIN brains b ON b.project_id=p.id WHERE p.medium='text' AND p.kind IN ('one','several') AND p.status='active'`)
	if err != nil {
		return
	}
	for _, r := range rs {
		if r.I("n") < learn.Need || !r.B("none") && r.I("n") < r.I("had")+max(10, r.I("had")/10) {
			continue
		}
		s.mu.Lock()
		tried := s.brain[-r.I("id")]
		s.brain[-r.I("id")] = cached{at: r.I("n")}
		s.mu.Unlock()
		if r.B("none") && tried.at == r.I("n") {
			continue // the same answers were too few or too uniform a moment ago
		}
		if p, err := s.project(r.I("workspace_id"), r.I("id")); err == nil {
			if ok, err := s.train(p); err != nil {
				logPanic("train", err)
			} else if ok {
				s.a.Hub.Publish(fmt.Sprintf("ws:%d", p.ws()), "project", Row{"id": p.id()})
			}
		}
	}
}

// calculator is the public page that measures agreement for a pasted table.
func (s *service) publicRoutes() {
	const sample = "Anna\tBen\tCleo\npraise\tpraise\tpraise\ncomplaint\tcomplaint\tquestion\nquestion\tquestion\tquestion\npraise\tcomplaint\tpraise\ncomplaint\tcomplaint\t\nquestion\tquestion\tquestion\npraise\tpraise\tpraise\ncomplaint\tcomplaint\tcomplaint\n"
	page := func(c *ctx, text string, numbers bool) error {
		d := Row{"Title": "Agreement calculator", "Text": text, "Numbers": numbers}
		if err := calculate(d, text, numbers); err != nil {
			d["Bad"] = err.Error()
		}
		return c.Render("calculator", d)
	}
	s.a.Public("GET /agreement", func(c *ctx) error { return page(c, sample, false) })
	s.a.Public("POST /agreement", func(c *ctx) error {
		if !s.a.Allow("agreement:"+c.IP(), 60, 60e9) {
			return userErr("Too many calculations in a minute. Please wait a moment.")
		}
		t := c.R.FormValue("table")
		if len(t) > 200000 {
			return userErr("The table is larger than 200 KB.")
		}
		return page(c, t, c.F("numbers") == "1")
	})
}

func calculate(d Row, text string, numbers bool) error {
	ls := strings.Split(strings.Trim(strings.ReplaceAll(text, "\r", ""), "\n"), "\n")
	if len(ls) < 2 {
		return userErr("Paste a first line with names and one line for each item.")
	}
	if len(ls) > 5001 {
		return userErr("The calculator takes up to 5,000 items.")
	}
	sep := "\t"
	if !strings.Contains(ls[0], "\t") {
		if sep = ","; strings.Count(ls[0], ";") > strings.Count(ls[0], ",") {
			sep = ";"
		}
	}
	names := strings.Split(ls[0], sep)
	if len(names) < 2 || len(names) > 20 {
		return userErr("The first line needs between 2 and 20 names, separated by tabs, commas or semicolons.")
	}
	us, cols, odd := []agree.Unit{}, make([]map[int]string, len(names)), 0
	for i := range cols {
		cols[i] = map[int]string{}
	}
	for i, l := range ls[1:] {
		u := agree.Unit{}
		for j, v := range strings.Split(l, sep) {
			if v = strings.TrimSpace(v); v == "" || j >= len(names) {
				continue
			}
			if numbers {
				_, t, err := scheme.Decimal(v)
				if err != nil {
					odd++
					continue
				}
				v = t
			}
			u = append(u, v)
			cols[j][i] = v
		}
		us = append(us, u)
	}
	d["Raw"], d["Alpha"], d["Odd"], d["Items"] = percent(agree.Raw(us)), plain(agree.Alpha(us, numbers)), odd, len(us)
	pairs := []Row{}
	for i := range names {
		for j := i + 1; j < len(names) && len(pairs) < 45; j++ {
			ps := [][2]string{}
			for k := range us {
				if a, b := cols[i][k], cols[j][k]; a != "" && b != "" {
					ps = append(ps, [2]string{a, b})
				}
			}
			pairs = append(pairs, Row{"a": strings.TrimSpace(names[i]), "b": strings.TrimSpace(names[j]), "k": plain(agree.Kappa(ps))})
		}
	}
	slices.SortStableFunc(pairs, func(a, b Row) int { return cmp.Compare(a.S("a"), b.S("a")) })
	d["Pairs"] = pairs
	return nil
}
