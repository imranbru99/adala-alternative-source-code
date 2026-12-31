package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/adala-alternative-source-code/internal/intake"
	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

const (
	maxGuide    = 20000
	maxExamples = 30
	maxRules    = 60
)

// draft copies a version into a new one that can be edited.
func (s *service) draft(t store, p project, from guide, user int64, origin, note string) (int64, error) {
	n := t.Int("SELECT MAX(n) FROM guides WHERE project_id=?", p.id())
	return t.Insert("guides", Row{"workspace_id": p.ws(), "project_id": p.id(), "n": n + 1, "text": from.Text, "examples": scheme.Enc(from.Examples), "rules": scheme.Enc(from.Rules), "status": "draft", "origin": origin, "from_id": p.Guide.ID, "user_id": user, "note": note, "touched": "," + strconv.FormatInt(user, 10) + ",", "created_at": s.now()})
}

// loadGuide finds a version. Versions that were never in force are for people who may work on them.
func (s *service) loadGuide(c *ctx) (Row, project, error) {
	r, err := s.a.Record("guides", c.WSID(), c.ID("id"))
	if err != nil {
		return nil, project{}, err
	}
	if st := r.S("status"); st != "live" && st != "old" && !c.Can("editor") {
		return nil, project{}, platform.ErrNotFound
	}
	p, err := s.project(c.WSID(), r.I("project_id"))
	return r, p, err
}

// knownChecks lists the examples of a guideline that belong to the checked set, or are nearly the same as an item of it.
func (s *service) knownChecks(p project, es []Example) ([]int, error) {
	out := []int{}
	for i, e := range es {
		if e.Text == "" {
			if s.a.DB.Int("SELECT COUNT(*) FROM checks c JOIN items i ON i.id=c.item_id WHERE i.project_id=? AND i.grp=(SELECT grp FROM items WHERE id=?)", p.id(), e.Item) > 0 {
				out = append(out, i)
			}
			continue
		}
		f := intake.Finger(e.Text)
		if s.a.DB.Int("SELECT COUNT(*) FROM checks c JOIN items i ON i.id=c.item_id WHERE i.project_id=? AND (i.eq=? OR i.grp=(SELECT grp FROM items WHERE project_id=? AND eq=?))", p.id(), f.Equal, p.id(), f.Equal) > 0 {
			out = append(out, i)
			continue
		}
		if f.Weak {
			continue
		}
		b := intake.Bands(f.Near)
		rs, err := s.a.DB.All("SELECT i.near FROM checks c JOIN items i ON i.id=c.item_id WHERE i.project_id=? AND i.weak=0 AND (i.b0=? OR i.b1=? OR i.b2=? OR i.b3=?)", p.id(), b[0], b[1], b[2], b[3])
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(rs, func(r Row) bool { return intake.Alike(uint64(r.I("near")), f.Near) }) {
			out = append(out, i)
		}
	}
	return out, nil
}

// ruleTest tells for each rule how it did on finished items that people have answered. It uses all of them: leaving out the
// checked ones would show everybody who writes a rule which items those are.
func (s *service) ruleTest(p project, g guide) ([]Row, Row, error) {
	if p.picture() || len(g.Rules) == 0 {
		return nil, nil, nil
	}
	rs, err := s.a.DB.All("SELECT text,answer FROM items WHERE project_id=? AND status='done' AND by_kind IN ('person','decision') ORDER BY id DESC LIMIT 3000", p.id())
	if err != nil {
		return nil, nil, err
	}
	hits, right := map[string]int{}, map[string]int{}
	n, all := 0, 0
	for _, r := range rs {
		h, ok := p.S.Apply(g.Rules, r.S("text"))
		if !ok {
			continue
		}
		n++
		same := p.S.Same(h.Answer, r.S("answer"))
		if same {
			all++
		}
		for _, k := range h.Rules {
			hits[k]++
			if same {
				right[k]++
			}
		}
	}
	out := []Row{}
	for _, r := range g.Rules {
		out = append(out, Row{"name": r.Name, "any": strings.Join(r.Any, ", "), "none": strings.Join(r.None, ", "), "pattern": r.Pattern, "answer": r.Answer, "hits": hits[r.Name], "f": share(right[r.Name], hits[r.Name])})
	}
	return out, Row{"items": len(rs), "hits": n, "part": fmt.Sprintf("%.0f %%", 100*float64(n)/float64(max(1, len(rs)))), "f": share(all, n)}, nil
}

// diff compares two texts line by line.
func diff(a, b string) []Row {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	if len(x)*len(y) > 4_000_000 {
		return []Row{{"k": "same", "t": "The texts are too long to compare here."}}
	}
	l := make([][]int, len(x)+1)
	for i := range l {
		l[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	out, i, j := []Row{}, 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			out = append(out, Row{"k": "same", "t": x[i]})
			i++
			j++
		case i < len(x) && (j == len(y) || l[i+1][j] >= l[i][j+1]):
			out = append(out, Row{"k": "gone", "t": x[i]})
			i++
		default:
			out = append(out, Row{"k": "new", "t": y[j]})
			j++
		}
	}
	return out
}

func words(s string) []string {
	out := []string{}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// readForm reads a version from the edit form.
func readForm(c *ctx, p project, old guide) (guide, error) {
	g := guide{ID: old.ID, N: old.N, Text: strings.TrimSpace(strings.ReplaceAll(c.F("text"), "\r", ""))}
	if g.Text == "" || len([]rune(g.Text)) > maxGuide {
		return g, userErr("Write the guideline in at most %d characters.", maxGuide)
	}
	f := func(k string, i int) string {
		if v := c.R.Form[k]; i < len(v) {
			return strings.TrimSpace(strings.ReplaceAll(v[i], "\r", ""))
		}
		return ""
	}
	names := map[string]bool{}
	for i := range c.R.Form["rname"] {
		r := scheme.Rule{Name: f("rname", i), Any: words(f("rany", i)), None: words(f("rnone", i)), Pattern: f("rpattern", i), Answer: f("ranswer", i)}
		if len(r.Any) == 0 && r.Pattern == "" && r.Name == "" {
			continue
		}
		if r.Name == "" {
			return g, userErr("Give every rule a name.")
		}
		if names[r.Name] {
			return g, userErr("Two rules are called “%s”.", r.Name)
		}
		names[r.Name] = true
		if k, ok := p.S.Has(r.Answer); ok {
			r.Answer = k
		}
		if err := p.S.Check(r); err != nil {
			return g, told(err)
		}
		g.Rules = append(g.Rules, r)
	}
	for i := range c.R.Form["etext"] {
		id, _ := strconv.ParseInt(f("eitem", i), 10, 64)
		e := Example{Text: f("etext", i), Why: platform.Trunc(500, f("ewhy", i))}
		if j := slices.IndexFunc(old.Examples, func(o Example) bool { return id > 0 && o.Item == id }); j >= 0 && (e.Text == old.Examples[j].Text || p.picture()) {
			e.Item, e.Text = id, old.Examples[j].Text
			if p.picture() {
				if f("eanswer", i) != "" { // an empty answer removes the example
					e.Answer = old.Examples[j].Answer
					g.Examples = append(g.Examples, e)
				}
				continue
			}
		}
		if e.Text == "" {
			continue
		}
		if len([]rune(e.Text)) > 4000 {
			return g, userErr("An example is longer than 4,000 characters.")
		}
		a, err := parse(p.S, f("eanswer", i), e.Text)
		if err != nil {
			return g, userErr("Example %d: %s.", i+1, err)
		}
		e.Answer = a
		g.Examples = append(g.Examples, e)
	}
	if len(g.Rules) > maxRules || len(g.Examples) > maxExamples {
		return g, userErr("A guideline holds up to %d rules and %d examples.", maxRules, maxExamples)
	}
	return g, nil
}

func (s *service) guideRoutes() {
	a := s.a
	a.Member("GET /app/projects/{id}/guide", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/guides/%d", p.Guide.ID), "")
	})
	a.Member("GET /app/guides/{id}", "viewer", func(c *ctx) error {
		r, p, err := s.loadGuide(c)
		if err != nil {
			return err
		}
		g := readGuide(r)
		d := s.tabs(p, "", "guide")
		d["G"], d["Examples"] = r, s.examples(p, g)
		if d["Rules"], d["RuleSum"], err = s.ruleTest(p, g); err != nil {
			return err
		}
		all, err := a.DB.All("SELECT g.id,g.n,g.status,g.note,g.origin,g.created_at,g.decided_at,(SELECT COUNT(*) FROM labels l WHERE l.guide_id=g.id AND l.status='live') AS labels FROM guides g WHERE g.project_id=? ORDER BY g.n DESC", p.id())
		if err != nil {
			return err
		}
		if !c.Can("editor") {
			all = slices.DeleteFunc(all, func(r Row) bool { return r.S("status") != "live" && r.S("status") != "old" })
		}
		d["Versions"] = all
		st := r.S("status")
		if st == "draft" || st == "waiting" {
			d["Diff"], d["Late"] = diff(p.Guide.Text, g.Text), r.I("from_id") != p.Guide.ID
			d["DropRules"], d["AddRules"] = ruleDiff(p.Guide.Rules, g.Rules)
		} else if o, _ := a.DB.One("SELECT * FROM guides WHERE id=?", r.I("from_id")); o != nil {
			d["Diff"], d["DiffN"] = diff(o.S("text"), g.Text), o.I("n")
		}
		touched := strings.Contains(r.S("touched"), ","+strconv.FormatInt(c.UID(), 10)+",")
		d["MayEdit"] = c.Can("editor") && st == "draft"
		d["MayDecide"] = c.Can("manager") && st == "waiting" && (!touched || s.sole(c.WSID()))
		d["OwnWork"] = c.Can("manager") && st == "waiting" && touched && !s.sole(c.WSID())
		if c.Can("manager") {
			bad, err := s.knownChecks(p, g.Examples)
			if err != nil {
				return err
			}
			ns := []string{}
			for _, i := range bad {
				ns = append(ns, strconv.Itoa(i+1))
			}
			d["Leaks"] = strings.Join(ns, ", ")
			if d["Trials"], err = s.trialsOf(p, r); err != nil {
				return err
			}
			d["A"] = a.DB.Int("SELECT COUNT(*) FROM checks WHERE project_id=? AND half='a' AND answer<>''", p.id())
			d["Bn"] = a.DB.Int("SELECT COUNT(*) FROM checks WHERE project_id=? AND half='b' AND answer<>''", p.id())
			d["Confirmed"] = s.confirmed(r)
			if n := s.trialCeiling(p, g); n > 0 {
				d["Ceiling"] = dollars(n)
			}
		}
		return c.Render("guide", d)
	})
	a.Member("POST /app/projects/{id}/draft", "editor", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		from := p.Guide
		if v, _ := strconv.ParseInt(c.F("from"), 10, 64); v > 0 && v != from.ID {
			r, err := a.DB.One("SELECT * FROM guides WHERE id=? AND project_id=?", v, p.id())
			if err != nil {
				return err
			}
			if r == nil {
				return platform.ErrNotFound
			}
			from = readGuide(r)
		}
		var id int64
		if err := s.tx(func(t store) (err error) {
			if t.Int("SELECT COUNT(*) FROM guides WHERE project_id=? AND status IN ('draft','waiting')", p.id()) >= 20 {
				return userErr("There are already 20 open drafts. Finish or delete some first.")
			}
			id, err = s.draft(t, p, from, c.UID(), "person", "")
			return err
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/guides/%d/edit", id), "")
	})
	a.Member("GET /app/guides/{id}/edit", "editor", func(c *ctx) error {
		r, p, err := s.loadGuide(c)
		if err != nil {
			return err
		}
		if r.S("status") != "draft" {
			return c.Fail(fmt.Sprintf("/app/guides/%d", r.I("id")), "Only drafts can be edited. Make a new draft from this version.")
		}
		return s.editPage(c, r, p, readGuide(r), "")
	})
	a.Member("POST /app/guides/{id}", "editor", func(c *ctx) error {
		r, p, err := s.loadGuide(c)
		if err != nil {
			return err
		}
		if r.S("status") != "draft" {
			return userErr("Only drafts can be edited.")
		}
		old := readGuide(r)
		g, err := readForm(c, p, old)
		if err != nil {
			return s.editPage(c, r, p, formBack(c, g, old), err.Error())
		}
		rev, _ := strconv.ParseInt(c.F("rev"), 10, 64)
		touched := r.S("touched")
		if me := strconv.FormatInt(c.UID(), 10) + ","; !strings.Contains(touched, ","+me) {
			touched += me
		}
		n, err := a.DB.Changed("UPDATE guides SET text=?,examples=?,rules=?,note=?,touched=?,rev=rev+1 WHERE id=? AND rev=? AND status='draft'", g.Text, scheme.Enc(g.Examples), scheme.Enc(g.Rules), platform.Trunc(200, c.F("note")), touched, g.ID, rev)
		if err != nil {
			return err
		}
		if n == 0 {
			return s.editPage(c, r, p, g, "Somebody else has changed this draft in the meantime. Compare it in a second window before you save again.")
		}
		return c.Go(fmt.Sprintf("/app/guides/%d", g.ID), "The draft is saved.")
	})
	a.Member("POST /app/guides/{id}/move", "editor", s.moveGuide)
	a.Member("POST /app/items/{id}/example", "editor", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if r.S("status") != "done" {
			return userErr("Only a finished item can become an example.")
		}
		var id int64
		if err := s.tx(func(t store) error {
			g, err := t.One("SELECT * FROM guides WHERE project_id=? AND status='draft' AND user_id=? AND from_id=? ORDER BY id DESC LIMIT 1", p.id(), c.UID(), p.Guide.ID)
			if err != nil {
				return err
			}
			if g == nil {
				if id, err = s.draft(t, p, p.Guide, c.UID(), "person", "Examples from finished items"); err != nil {
					return err
				}
				if g, err = t.One("SELECT * FROM guides WHERE id=?", id); err != nil {
					return err
				}
			}
			v := readGuide(g)
			id = v.ID
			if slices.ContainsFunc(v.Examples, func(e Example) bool { return e.Item == r.I("id") }) {
				return userErr("The item is already an example in your draft.")
			}
			if len(v.Examples) >= maxExamples {
				return userErr("The draft already has %d examples.", maxExamples)
			}
			if len([]rune(r.S("text"))) > 4000 {
				return userErr("The item is too long for an example.")
			}
			v.Examples = append(v.Examples, Example{Text: r.S("text"), Answer: r.S("answer"), Why: platform.Trunc(500, c.F("note")), Item: r.I("id")})
			_, err = t.Run("UPDATE guides SET examples=?,rev=rev+1 WHERE id=?", scheme.Enc(v.Examples), id)
			return err
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/guides/%d", id), "The item is now an example in your draft.")
	})
}

func ruleDiff(old, now []scheme.Rule) (gone, fresh []string) {
	has := func(rs []scheme.Rule, r scheme.Rule) bool {
		return slices.ContainsFunc(rs, func(x scheme.Rule) bool { return scheme.Enc(x) == scheme.Enc(r) })
	}
	for _, r := range old {
		if !has(now, r) {
			gone = append(gone, r.Name)
		}
	}
	for _, r := range now {
		if !has(old, r) {
			fresh = append(fresh, r.Name)
		}
	}
	return gone, fresh
}

// formBack keeps what was typed when something in it was wrong.
func formBack(c *ctx, g, old guide) guide {
	g.Rules, g.Examples = nil, nil
	at := func(k string, i int) string {
		if v := c.R.Form[k]; i < len(v) {
			return v[i]
		}
		return ""
	}
	for i := range c.R.Form["rname"] {
		if at("rname", i)+at("rany", i)+at("rpattern", i) != "" {
			g.Rules = append(g.Rules, scheme.Rule{Name: at("rname", i), Any: words(at("rany", i)), None: words(at("rnone", i)), Pattern: at("rpattern", i), Answer: at("ranswer", i)})
		}
	}
	for i := range c.R.Form["etext"] {
		id, _ := strconv.ParseInt(at("eitem", i), 10, 64)
		if at("etext", i) != "" || id > 0 {
			g.Examples = append(g.Examples, Example{Text: at("etext", i), Answer: "\x00" + at("eanswer", i), Why: at("ewhy", i), Item: id})
		}
	}
	return g
}

func (s *service) editPage(c *ctx, r Row, p project, g guide, bad string) error {
	d := s.tabs(p, "", "guide")
	es := []Row{}
	for _, e := range g.Examples {
		show, typed := strings.CutPrefix(e.Answer, "\x00")
		if !typed {
			show = p.S.Show(e.Answer, e.Text)
			if p.S.Kind == scheme.Box {
				show = e.Answer
			}
			if p.S.Kind == scheme.Place { // the same words may stand in the text twice, so positions are kept when they matter
				if back, err := parse(p.S, show, e.Text); err != nil || back != e.Answer {
					show = e.Answer
				}
			}
		}
		es = append(es, Row{"text": e.Text, "answer": show, "why": e.Why, "item": e.Item})
	}
	rs := []Row{}
	for _, x := range g.Rules {
		rs = append(rs, Row{"name": x.Name, "any": strings.Join(x.Any, ", "), "none": strings.Join(x.None, ", "), "pattern": x.Pattern, "answer": x.Answer})
	}
	for range 2 {
		rs = append(rs, Row{"new": true})
		if !p.picture() {
			es = append(es, Row{"new": true})
		}
	}
	note := r.S("note")
	if bad != "" {
		note = c.F("note")
	}
	d["G"], d["Text"], d["Examples"], d["Rules"], d["Bad"], d["Note"], d["HasRules"] = r, g.Text, es, rs, bad, note, !p.picture()
	return c.Render("guide_edit", d)
}

// moveGuide takes a version one step further: to approval, back, into force, or away.
func (s *service) moveGuide(c *ctx) error {
	r, p, err := s.loadGuide(c)
	if err != nil {
		return err
	}
	do, id, st := c.F("do"), r.I("id"), r.S("status")
	at := fmt.Sprintf("/app/guides/%d", id)
	set := func(from, to string) error {
		n, err := s.a.DB.Changed("UPDATE guides SET status=?,by_id=?,decided_at=? WHERE id=? AND status=? AND rev=?", to, c.UID(), s.now(), id, from, r.I("rev"))
		if err == nil && n == 0 {
			return userErr("Somebody else was faster. Please look again.")
		}
		return err
	}
	switch do {
	case "submit":
		if st != "draft" {
			return userErr("Only a draft can be sent for approval.")
		}
		if err := set("draft", "waiting"); err != nil {
			return err
		}
		s.a.NotifyWorkspace(c.WSID(), "manager", fmt.Sprintf("Version %d of the guideline “%s” waits for approval", r.I("n"), p.S0("name")), at)
		return c.Go(at, "Sent for approval.")
	case "back":
		if st != "waiting" {
			return userErr("This version does not wait for approval.")
		}
		if !c.Can("manager") && r.I("user_id") != c.UID() {
			return platform.ErrForbidden
		}
		return done(c, set("waiting", "draft"), at, "It is a draft again.", "guide.back")
	case "delete":
		if st != "draft" {
			return userErr("Only drafts can be deleted.")
		}
		if !c.Can("manager") && r.I("user_id") != c.UID() {
			return platform.ErrForbidden
		}
		_, err := s.a.DB.Run("DELETE FROM guides WHERE id=? AND status='draft'", id)
		return done(c, err, fmt.Sprintf("/app/guides/%d", p.Guide.ID), "The draft was deleted.", "guide.delete")
	case "accept", "refuse":
		if !c.Can("manager") {
			return platform.ErrForbidden
		}
		if st != "waiting" {
			return userErr("This version does not wait for approval.")
		}
		if strings.Contains(r.S("touched"), ","+strconv.FormatInt(c.UID(), 10)+",") && !s.sole(c.WSID()) {
			return userErr("You worked on this version yourself. Another manager or owner has to decide.")
		}
		if do == "refuse" {
			return done(c, set("waiting", "refused"), at, "Refused. The version stays in the record.", "guide.refuse")
		}
		if err := s.accept(p, r, c.UID()); err != nil {
			return err
		}
		c.Audit("guide.accept", fmt.Sprintf("project %d, version %d", p.id(), r.I("n")))
		return c.Go(at, fmt.Sprintf("Version %d is in force. Items that were finished before keep the version they were labelled under.", r.I("n")))
	}
	return userErr("Choose what to do.")
}

// accept puts a version in force. Open items are looked at again by the machines.
func (s *service) accept(p project, r Row, user int64) error {
	bad, err := s.knownChecks(p, readGuide(r).Examples)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return userErr("Example %d belongs to the checked set or is nearly the same as an item of it. Remove the example or the check first.", bad[0]+1)
	}
	if r.S("origin") != "person" && !s.confirmed(r) {
		return userErr("A proposal has to be tried on the first half of the checked items and confirmed on the second half before it can be accepted.")
	}
	defer s.nudge()
	return s.tx(func(t store) error {
		if t.Int("SELECT id FROM guides WHERE project_id=? AND status='live'", p.id()) != r.I("from_id") {
			return userErr("Another version has come into force since this one was begun. Make a new draft, so that nothing gets lost.")
		}
		if t.Int("SELECT COUNT(*) FROM guides WHERE id=? AND status='waiting' AND rev=?", r.I("id"), r.I("rev")) == 0 {
			return userErr("Somebody else was faster. Please look again.")
		}
		if _, err := t.Run("UPDATE guides SET status='old' WHERE project_id=? AND status='live'", p.id()); err != nil {
			return err
		}
		if _, err := t.Run("UPDATE guides SET status='live',by_id=?,decided_at=? WHERE id=?", user, s.now(), r.I("id")); err != nil {
			return err
		}
		_, err := t.Run("UPDATE items SET todo=1,ask=CASE WHEN ask=2 THEN 0 ELSE ask END WHERE project_id=? AND status<>'done'", p.id())
		return err
	})
}
