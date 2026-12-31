package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/imranbru99/adala-alternative-source-code/internal/intake"
	"github.com/imranbru99/adala-alternative-source-code/internal/learn"
	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

// portion is how many items are stored in one go.
const portion = 200

func num(r Row, k string) float64 {
	switch v := r[k].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	}
	return 0
}

// thing is an item on its way into a project.
type thing struct {
	intake.Record
	pic *intake.Picture
}

func texts(xs []string) []thing {
	out := []thing{}
	for i, x := range xs {
		out = append(out, thing{Record: intake.Record{Line: i + 1, Text: x}})
	}
	return out
}

// report says what became of incoming items.
type report struct {
	Added    []int64
	Same     int // already there
	Near     int // added, but nearly the same as another one
	Hidden   int // personal data replaced
	Checked  int
	Problems []intake.Problem
	Known    map[int]int64 // line of the file and the number of the item that is already there
}

// add takes items into a project: it hides personal data, leaves out what is already there and lets the machines look at the rest.
func (s *service) add(p project, in []thing, origin string, user int64) (report, error) {
	rep := report{Known: map[int]int64{}}
	if p.S0("status") != "active" {
		return rep, userErr("The project is closed.")
	}
	type ready struct {
		thing
		f intake.Print
	}
	list, inFile := []ready{}, map[string]bool{}
	for _, r := range in {
		x := ready{thing: r}
		if x.pic != nil {
			x.f = x.pic.Print
		} else {
			t, err := intake.Text(x.Text)
			if err == nil && p.B("mask") {
				n := 0
				t, n = intake.Hide(t)
				rep.Hidden += n
				for k, v := range x.More {
					v, n = intake.Hide(v)
					x.More[k] = v
					rep.Hidden += n
				}
				x.Ref, _ = intake.Hide(x.Ref)
			}
			if err != nil {
				rep.Problems = append(rep.Problems, intake.Problem{Line: r.Line, Why: err.Error()})
				continue
			}
			x.Text = t
			x.f = intake.Finger(t)
		}
		if inFile[x.f.Equal] {
			rep.Same++
			continue
		}
		if old, err := s.a.DB.One("SELECT id FROM items WHERE project_id=? AND eq=?", p.id(), x.f.Equal); err != nil {
			return rep, err
		} else if old != nil {
			rep.Same++
			rep.Known[x.Line] = old.I("id")
			continue
		}
		if x.Ref != "" && (inFile["ref "+x.Ref] || s.a.DB.Int("SELECT COUNT(*) FROM items WHERE project_id=? AND ref=?", p.id(), x.Ref) > 0) {
			rep.Problems = append(rep.Problems, intake.Problem{Line: r.Line, Why: "the id " + platform.Trunc(40, x.Ref) + " already belongs to another item"})
			continue
		}
		inFile[x.f.Equal] = true
		if x.Ref != "" {
			inFile["ref "+x.Ref] = true
		}
		list = append(list, x)
	}
	if len(list) == 0 {
		return rep, nil
	}
	if err := s.a.Spend(p.ws(), "items", int64(len(list))); err != nil {
		return rep, err
	}
	for from := 0; from < len(list); from += portion { // short transactions, so that others can work meanwhile
		if from > 0 {
			time.Sleep(15 * time.Millisecond)
		}
		if err := s.tx(func(t store) error {
			for _, x := range list[from:min(len(list), from+portion)] {
				if t.Int("SELECT COUNT(*) FROM items WHERE project_id=?1 AND (eq=?2 OR ref<>'' AND ref=?3)", p.id(), x.f.Equal, x.Ref) > 0 {
					rep.Same++
					continue
				}
				more, _ := json.Marshal(x.More)
				if len(x.More) == 0 {
					more = []byte("{}")
				}
				b := intake.Bands(x.f.Near)
				r := Row{"workspace_id": p.ws(), "project_id": p.id(), "ref": x.Ref, "text": x.Text, "eq": x.f.Equal, "near": int64(x.f.Near), "weak": x.f.Weak, "b0": b[0], "b1": b[1], "b2": b[2], "b3": b[3], "more": string(more), "origin": origin, "draw": s.roll(10000), "todo": 1, "user_id": user, "created_at": s.now()}
				if x.pic != nil {
					r["w"], r["h"] = x.pic.W, x.pic.H
				}
				id, err := t.Insert("items", r)
				if err != nil {
					return err
				}
				if x.pic != nil {
					if _, err := t.Run("INSERT INTO pictures(item_id,data) VALUES(?,?)", id, x.pic.Data); err != nil {
						return err
					}
				}
				near, err := s.group(t, p.id(), id, x.f)
				if err != nil {
					return err
				}
				if near {
					rep.Near++
				}
				rep.Added = append(rep.Added, id)
			}
			return nil
		}); err != nil {
			return rep, err
		}
	}
	s.nudge()
	return rep, nil
}

// group puts an item together with those that are nearly the same. Groups that it connects become one.
func (s *service) group(t store, project, id int64, f intake.Print) (bool, error) {
	grp := id
	if !f.Weak {
		b := intake.Bands(f.Near)
		rs, err := t.All("SELECT DISTINCT near,grp FROM items WHERE project_id=?1 AND weak=0 AND b0=?2 UNION SELECT DISTINCT near,grp FROM items WHERE project_id=?1 AND weak=0 AND b1=?3 UNION SELECT DISTINCT near,grp FROM items WHERE project_id=?1 AND weak=0 AND b2=?4 UNION SELECT DISTINCT near,grp FROM items WHERE project_id=?1 AND weak=0 AND b3=?5", project, b[0], b[1], b[2], b[3])
		if err != nil {
			return false, err
		}
		found := []int64{}
		for _, r := range rs {
			if r.I("grp") > 0 && intake.Alike(uint64(r.I("near")), f.Near) && !slices.Contains(found, r.I("grp")) {
				found = append(found, r.I("grp"))
			}
		}
		if len(found) > 0 {
			grp = slices.Min(found)
			for _, g := range found {
				if g != grp {
					if _, err := t.Run("UPDATE items SET grp=? WHERE project_id=? AND grp=?", grp, project, g); err != nil {
						return false, err
					}
				}
			}
			if err := oneHalf(t, project, grp); err != nil {
				return false, err
			}
		}
	}
	_, err := t.Run("UPDATE items SET grp=? WHERE id=?", grp, id)
	return grp != id, err
}

// oneHalf keeps items that are nearly the same in the same half of the checked set.
func oneHalf(t store, project, grp int64) error {
	_, err := t.Run(`UPDATE checks SET half=(SELECT MIN(c.half) FROM checks c JOIN items i ON i.id=c.item_id WHERE i.project_id=?1 AND i.grp=?2) WHERE item_id IN (SELECT id FROM items WHERE project_id=?1 AND grp=?2)`, project, grp)
	return err
}

// placeAll lets rules and classifier look at items that are new or whose guideline has changed.
func (s *service) placeAll() {
	for range 20 {
		rs, err := s.a.DB.All("SELECT id,project_id,workspace_id FROM items WHERE todo=1 ORDER BY id LIMIT 200")
		if err != nil || len(rs) == 0 {
			return
		}
		ps := map[int64]project{}
		for _, r := range rs {
			p, ok := ps[r.I("project_id")]
			if !ok {
				if p, err = s.project(r.I("workspace_id"), r.I("project_id")); err != nil {
					_, _ = s.a.DB.Run("UPDATE items SET todo=0 WHERE id=?", r.I("id"))
					continue
				}
				ps[p.id()] = p
			}
			if err := s.place(p, r.I("id")); err != nil {
				logPanic("place", err)
				return
			}
		}
		if s.bg.Err() != nil {
			return
		}
	}
	s.nudge()
}

type guess struct {
	kind, answer, why, source string
	sure                      float64
}

// place asks the rules and the classifier about one item and settles it.
func (s *service) place(p project, id int64) error {
	r, err := s.a.DB.One("SELECT * FROM items WHERE id=?", id)
	if err != nil || r == nil {
		return err
	}
	gs, score, reason := []guess{}, 0.0, ""
	ask := 0
	if !p.picture() {
		if h, ok := p.S.Apply(p.Guide.Rules, r.S("text")); ok {
			gs = append(gs, guess{"rule", h.Answer, "", strings.Join(h.Rules, ", "), 1})
		}
		m, ok := s.brainOf(p.id())
		// a classifier that has learned from this very item would only repeat what people said about it
		if ok && p.learns() && s.a.DB.Int("SELECT COUNT(*) FROM labels WHERE item_id=? AND kind IN ('person','decision')", id) == 0 {
			g, unlike, rare := s.think(p, m, r.S("text"))
			if len(gs) == 0 {
				gs = append(gs, g)
			}
			score = .5*(1-g.sure) + .3*unlike + .2*rare
			reason = "the classifier is not sure"
			if .3*unlike > .5*(1-g.sure) && unlike > .3 {
				reason = "unlike the items seen so far"
			} else if .2*rare > .5*(1-g.sure) && rare > .8 {
				reason = "perhaps one of the rare ones"
			}
		}
		if (len(gs) == 0 || gs[0].kind == "classifier" && gs[0].sure < p.sure()) && s.usesModel(p) {
			ask = 1
		}
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM items i WHERE i.project_id=? AND i.grp=? AND i.id<>? AND i.status='done'", p.id(), r.I("grp"), id) > 0 {
		score, reason = score-1, "nearly the same as a finished item"
	}
	return s.tx(func(t store) error {
		now, err := t.One("SELECT todo,ask,status FROM items WHERE id=?", id)
		if err != nil || now == nil {
			return err
		}
		if _, err := t.Run("UPDATE labels SET status='old' WHERE item_id=? AND kind IN ('rule','classifier') AND status='live'", id); err != nil {
			return err
		}
		if ask == 1 && (now.I("ask") > 1 || t.Int("SELECT COUNT(*) FROM labels WHERE item_id=? AND kind='model' AND status='live' AND guide_id=?", id, p.Guide.ID) > 0) {
			ask = int(now.I("ask")) // it was asked already, or its last request needs a decision
			if ask == 1 {
				ask = 0
			}
		}
		for _, g := range gs {
			if _, err := t.Insert("labels", Row{"workspace_id": p.ws(), "project_id": p.id(), "item_id": id, "kind": g.kind, "guide_id": p.Guide.ID, "answer": g.answer, "why": g.why, "sure": g.sure, "source": g.source, "created_at": s.now()}); err != nil {
				return err
			}
		}
		people := 0
		if p.audit(r) {
			people = 1
		}
		if _, err := t.Run("UPDATE items SET todo=0,ask=?,people=?,score=?,reason=? WHERE id=?", ask, people, score, reason, id); err != nil {
			return err
		}
		return s.settle(t, p, id)
	})
}

func (s *service) think(p project, m learn.Model, text string) (g guess, unlike, rare float64) {
	ls, sure := m.Guess(text)
	g = guess{kind: "classifier", sure: sure, source: strconv.Itoa(m.Test.Items) + " items"}
	if m.Many {
		g.answer = scheme.Enc(ls)
	} else {
		g.answer = scheme.Enc(ls[0])
		all, mine := 0.0, 0.0
		for i, n := range m.Heads[0].Items {
			all += n
			if m.Heads[0].Classes[i] == ls[0] {
				mine = n
			}
		}
		rare = 1 - mine/max(1, all)
	}
	if ws := m.Why(text); len(ws) > 0 {
		g.why = "Words that spoke for it: " + strings.Join(ws, ", ")
	}
	return g, m.Unknown(text), rare
}

// settle works out the state of an item from its labels. Every change of a label ends here.
func (s *service) settle(t store, p project, id int64) error {
	r, err := t.One("SELECT * FROM items WHERE id=?", id)
	if err != nil || r == nil {
		return err
	}
	ls, err := t.All("SELECT * FROM labels WHERE item_id=? AND status='live' ORDER BY id", id)
	if err != nil {
		return err
	}
	var decision, machine Row
	persons, unsure := []Row{}, false
	for _, l := range ls {
		switch k := l.S("kind"); {
		case k == "decision":
			decision = l
		case k == "person" && l.S("answer") == "":
			unsure = true
		case k == "person":
			persons = append(persons, l)
		case machine == nil && (k == "rule" && p.alone() >= 1 || k == "classifier" && p.alone() >= 2 && num(l, "sure") >= p.sure() || k == "model" && p.alone() >= 3):
			machine = l
		}
	}
	same := true
	for _, l := range persons {
		same = same && p.S.Same(l.S("answer"), persons[0].S("answer"))
	}
	status, by := "open", Row(nil)
	switch {
	case decision != nil:
		status, by = "done", decision
	case unsure:
		status = "doubt"
	case len(persons) >= p.need():
		if by, status = persons[0], "done"; !same || len(persons) == 1 && machine != nil && !p.S.Same(machine.S("answer"), by.S("answer")) {
			by, status = nil, "doubt"
		}
	case !same:
		status = "doubt"
	case len(persons) > 0 && machine != nil && r.I("people") == 0:
		if by, status = machine, "done"; !p.S.Same(machine.S("answer"), persons[0].S("answer")) {
			by, status = nil, "doubt"
		}
	case machine != nil && r.I("people") == 0:
		status, by = "done", machine
	}
	answer, kind, label, at := "", "", int64(0), int64(0)
	if by != nil {
		answer, kind, label, at = by.S("answer"), by.S("kind"), by.I("id"), s.now()
		if r.S("status") == "done" && r.S("answer") == answer {
			at = r.I("done_at")
		}
	}
	if _, err := t.Run("UPDATE items SET status=?,answer=?,by_kind=?,label_id=?,done_at=? WHERE id=?", status, answer, kind, label, at, id); err != nil {
		return err
	}
	if status == "done" && (r.S("status") != "done" || r.S("answer") != answer) && !s.quiet {
		r["answer"], r["done_at"] = answer, at
		return s.tell(t, p, r, by)
	}
	return nil
}

// parse reads an answer as people write it in a table: "late, broken" or "town: Bergen; name: Zoe".
func parse(sc scheme.Scheme, v, text string) (string, error) {
	v = strings.TrimSpace(v)
	switch sc.Kind {
	case scheme.Several:
		out := []string{}
		if v != "" && v != "none of them" && v != "none" {
			for _, x := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '|' }) {
				out = append(out, strings.TrimSpace(x))
			}
		}
		return sc.Read(scheme.Enc(out), text)
	case scheme.Place:
		if strings.HasPrefix(v, "[") {
			return sc.Read(v, text)
		}
		type quote struct{ Label, Quote string }
		qs := []quote{}
		if v != "" && v != "nothing marked" {
			for _, x := range strings.Split(v, "; ") {
				l, q, ok := strings.Cut(x, ": ")
				if !ok {
					return "", errors.New("write places as “label: words”, separated by a semicolon and a space")
				}
				qs = append(qs, quote{l, q})
			}
		}
		out, from := []scheme.Span{}, map[string]int{}
		for _, q := range qs {
			at := -1
			if q.Quote != "" {
				if i := strings.Index(text[from[q.Quote]:], q.Quote); i >= 0 {
					at = from[q.Quote] + i
				}
			}
			if at < 0 {
				return "", fmt.Errorf("the words “%s” do not stand in the text", platform.Trunc(60, q.Quote))
			}
			from[q.Quote] = at + len(q.Quote)
			n := utf8.RuneCountInString(text[:at])
			out = append(out, scheme.Span{Start: n, End: n + utf8.RuneCountInString(q.Quote), Label: strings.TrimSpace(q.Label)})
		}
		return sc.Read(scheme.Enc(out), text)
	case scheme.Box:
		return sc.Read(v, text)
	}
	return sc.Read(scheme.Enc(v), text)
}

// formAnswer reads the answer of the label form.
func formAnswer(c *ctx, sc scheme.Scheme, text string) (string, error) {
	_ = c.F("a")
	vs := c.R.Form["a"]
	switch sc.Kind {
	case scheme.Several:
		if len(vs) == 0 {
			return "", errors.New("choose labels, or “none of them”")
		}
		if slices.Contains(vs, "") {
			if len(vs) > 1 {
				return "", errors.New("“none of them” does not go together with a label")
			}
			vs = []string{}
		}
		return sc.Read(scheme.Enc(vs), text)
	case scheme.Place, scheme.Box:
		return sc.Read(c.F("a"), text)
	}
	if c.F("a") == "" {
		return "", errors.New("choose or write an answer")
	}
	return sc.Read(scheme.Enc(c.F("a")), text)
}

func (s *service) itemRoutes() {
	a := s.a
	a.Member("GET /app/projects/{id}/items", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		where, args := "project_id=?", []any{p.id()}
		if q := c.F("q"); q != "" {
			where += " AND (text LIKE ? ESCAPE '\\' OR ref LIKE ? ESCAPE '\\')"
			like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
			args = append(args, like, like)
		}
		if st := c.F("status"); st == "open" || st == "done" || st == "doubt" {
			where += " AND status=?"
			args = append(args, st)
		}
		if k, ok := p.S.Has(c.F("label")); ok {
			where += " AND status='done' AND (answer=? OR instr(answer,?)>0)"
			args = append(args, scheme.Enc(k), scheme.Enc(k))
		}
		if g := c.F("same"); g != "" {
			n, _ := strconv.ParseInt(g, 10, 64)
			where += " AND grp=?"
			args = append(args, n)
		}
		pg := max(1, Row{"n": c.F("page")}.I("n"))
		total := a.DB.Int("SELECT COUNT(*) FROM items WHERE "+where, args...)
		rs, err := a.DB.All("SELECT * FROM items WHERE "+where+" ORDER BY id DESC LIMIT 30 OFFSET ?", append(args, (pg-1)*30)...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["show"] = p.S.Show(r.S("answer"), r.S("text"))
		}
		d := s.tabs(p, "", "items")
		d["Rows"], d["Total"], d["Q"], d["Status"], d["Label"], d["Page"], d["Prev"], d["Next"], d["More"] = rs, total, c.F("q"), c.F("status"), c.F("label"), pg, pg-1, pg+1, total > pg*30
		return c.Render("items", d)
	})
	a.Member("GET /app/projects/{id}/import", "editor", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return c.Render("import", s.tabs(p, "", "items"))
	})
	a.Member("POST /app/projects/{id}/import", "editor", s.upload)
	a.Member("GET /app/items/{id}", "viewer", s.showItem)
	a.Member("GET /app/items/{id}/picture", "viewer", func(c *ctx) error {
		r, err := a.Record("items", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		d, err := a.DB.One("SELECT data FROM pictures WHERE item_id=?", r.I("id"))
		if err != nil {
			return err
		}
		if d == nil {
			return platform.ErrNotFound
		}
		h := c.W.Header()
		h.Set("Content-Type", "image/jpeg")
		h.Set("Cache-Control", "private, no-store")
		_, err = io.WriteString(c.W, d.S("data"))
		return err
	})
	a.Member("POST /app/items/{id}/delete", "manager", func(c *ctx) error {
		r, _, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if err := s.forget(r); err != nil {
			return err
		}
		c.Audit("item.delete", r.S("id"))
		return c.Go(fmt.Sprintf("/app/projects/%d/items", r.I("project_id")), "The item, its labels and its copies in guidelines were deleted. The classifier learns again without it.")
	})
}

// forget deletes an item everywhere: labels, picture, requests and deliveries go with it, guidelines lose the example,
// and the classifier, which holds its words, is built again.
func (s *service) forget(r Row) error {
	err := s.tx(func(t store) error {
		gs, err := t.All("SELECT * FROM guides WHERE project_id=?", r.I("project_id"))
		if err != nil {
			return err
		}
		for _, g := range gs {
			v := readGuide(g)
			keep := slices.DeleteFunc(slices.Clone(v.Examples), func(e Example) bool {
				return e.Item == r.I("id") || r.S("text") != "" && intake.Finger(e.Text).Equal == r.S("eq")
			})
			if len(keep) != len(v.Examples) {
				if _, err := t.Run("UPDATE guides SET examples=?,rev=rev+1 WHERE id=?", scheme.Enc(keep), v.ID); err != nil {
					return err
				}
			}
		}
		if _, err := t.Run("DELETE FROM brains WHERE project_id=?", r.I("project_id")); err != nil {
			return err
		}
		if _, err := t.Run("UPDATE requests SET answer='',item_id=NULL WHERE item_id=?", r.I("id")); err != nil { // what it cost still counts
			return err
		}
		_, err = t.Run("DELETE FROM items WHERE id=?", r.I("id"))
		return err
	})
	s.nudge()
	return err
}

func (s *service) upload(c *ctx) error {
	p, err := s.project(c.WSID(), c.ID("id"))
	if err != nil {
		return err
	}
	tooLarge := userErr("The upload is larger than 6 MB. Split the file, or send fewer pictures at a time.")
	if err := c.R.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return tooLarge
		}
		return userErr("The upload did not arrive completely.")
	}
	files := []*multipart.FileHeader{}
	if c.R.MultipartForm != nil {
		defer func() { _ = c.R.MultipartForm.RemoveAll() }()
		files = c.R.MultipartForm.File["file"]
	}
	in, rep, note := []thing{}, report{}, ""
	probs := []intake.Problem{}
	if p.picture() {
		if len(files) == 0 {
			return userErr("Choose at least one picture.")
		}
		for i, f := range files {
			b, err := readFile(f)
			if err != nil {
				return err
			}
			pic, err := intake.ReadPicture(b)
			if err != nil {
				probs = append(probs, intake.Problem{Line: i + 1, Why: platform.Trunc(60, filepath.Base(f.Filename)) + ": " + err.Error()})
				continue
			}
			in = append(in, thing{Record: intake.Record{Line: i + 1, Ref: platform.Trunc(100, filepath.Base(f.Filename))}, pic: &pic})
		}
	} else if len(files) > 0 && files[0].Size > 0 {
		b, err := readFile(files[0])
		if err != nil {
			return err
		}
		read := intake.CSV
		if n := strings.ToLower(files[0].Filename); strings.HasSuffix(n, ".jsonl") || strings.HasSuffix(n, ".ndjson") || strings.HasPrefix(strings.TrimSpace(string(b[:min(len(b), 40)])), "{") {
			read = intake.Lines
		}
		batch, err := read(b, c.F("column"))
		if err != nil {
			return told(err)
		}
		note, probs = batch.Note, batch.Problems
		for _, r := range batch.Records {
			in = append(in, thing{Record: r})
		}
	} else {
		if c.F("text") == "" {
			return userErr("Choose a file or write a text.")
		}
		for i, t := range strings.Split(strings.ReplaceAll(c.F("text"), "\r", ""), "\n---\n") {
			in = append(in, thing{Record: intake.Record{Line: i + 1, Text: t}})
		}
	}
	answers := map[string]string{}
	for _, x := range in {
		if x.Answer == "" {
			continue
		}
		if !c.Can("manager") {
			return userErr("The file has a column checked_answer. Only managers can bring checked answers.")
		}
		answers[intake.Finger(masked(p, x.Text)).Equal] = x.Answer
	}
	if rep, err = s.add(p, in, "file", c.UID()); err != nil {
		return err
	}
	rep.Problems = append(probs, rep.Problems...)
	for eq, v := range answers {
		r, err := a1(s, p, eq)
		if err != nil {
			return err
		}
		if r == nil {
			continue
		}
		ans, err := parse(p.S, v, r.S("text"))
		if err != nil {
			rep.Problems = append(rep.Problems, intake.Problem{Line: 0, Why: "checked answer “" + platform.Trunc(40, v) + "”: " + err.Error()})
			continue
		}
		if err := s.check(p, r.I("id"), ans, c.UID()); err != nil {
			return err
		}
		rep.Checked++
	}
	c.Audit("items.import", fmt.Sprintf("project %d: %d items", p.id(), len(rep.Added)))
	d := s.tabs(p, "", "items")
	d["Report"], d["Note"], d["Problems"] = rep, note, rep.Problems[:min(100, len(rep.Problems))]
	d["Added"], d["Lost"] = len(rep.Added), len(rep.Problems)
	return c.Render("import", d)
}

func masked(p project, t string) string {
	t, err := intake.Text(t)
	if err == nil && p.B("mask") {
		t, _ = intake.Hide(t)
	}
	return t
}

func a1(s *service, p project, eq string) (Row, error) {
	return s.a.DB.One("SELECT * FROM items WHERE project_id=? AND eq=?", p.id(), eq)
}

func readFile(h *multipart.FileHeader) ([]byte, error) {
	f, err := h.Open()
	if err != nil {
		return nil, userErr("The file could not be opened.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 7<<20))
	if err != nil {
		return nil, userErr("The file could not be read.")
	}
	return b, nil
}

// visible returns the labels of an item that this person may see. Until an item is finished, people see only their own,
// so that nobody follows somebody else.
func (s *service) visible(c *ctx, r Row) ([]Row, bool, error) {
	ls, err := s.a.DB.All("SELECT l.*,g.n FROM labels l JOIN guides g ON g.id=l.guide_id WHERE l.item_id=? ORDER BY l.id DESC", r.I("id"))
	if err != nil || c.Can("manager") || r.S("status") == "done" {
		return ls, false, err
	}
	out := slices.DeleteFunc(slices.Clone(ls), func(l Row) bool { return l.S("kind") != "person" || l.I("user_id") != c.UID() })
	return out, len(out) < len(ls), nil
}

func (s *service) showItem(c *ctx) error {
	r, p, err := s.item(c.WSID(), c.ID("id"))
	if err != nil {
		return err
	}
	ls, hid, err := s.visible(c, r)
	if err != nil {
		return err
	}
	mine := Row(nil)
	for _, l := range ls {
		l["show"], l["by"], l["json"] = p.S.Show(l.S("answer"), r.S("text")), s.who(c, l), l.S("answer")
		if l.S("answer") == "" {
			l["show"] = "cannot be answered"
		}
		if l.S("kind") == "person" && l.S("status") == "live" && l.I("user_id") == c.UID() {
			mine = l
		}
	}
	more := map[string]string{}
	_ = json.Unmarshal([]byte(r.S("more")), &more)
	d := s.tabs(p, "", "items")
	d["Item"], d["Slips"], d["Hidden"], d["Mine"], d["More"] = r, ls, hid, mine, more
	d["Answer"] = p.S.Show(r.S("answer"), r.S("text"))
	d["Twins"] = s.a.DB.Int("SELECT COUNT(*) FROM items WHERE project_id=? AND grp=? AND id<>?", p.id(), r.I("grp"), r.I("id"))
	d["MayLabel"] = c.Can("editor") && p.S0("status") == "active"
	d["GuideID"], d["GuideN"] = p.Guide.ID, p.Guide.N
	if mine != nil {
		d["Now"] = nowOf(p, mine.S("answer"))
	} else {
		d["Now"] = nowOf(p, "")
	}
	if c.Can("manager") {
		if k, _ := s.a.DB.One("SELECT * FROM checks WHERE item_id=?", r.I("id")); k != nil {
			d["Check"], d["CheckShow"] = k, p.S.Show(k.S("answer"), r.S("text"))
		}
	}
	return c.Render("item", d)
}

// nowOf prepares the present answer for the form.
func nowOf(p project, answer string) Row {
	on := map[string]bool{}
	d := Row{"on": on, "json": "[]", "value": "", "none": false, "set": answer != ""}
	if answer == "" {
		return d
	}
	for _, w := range p.S.Words(answer) {
		on[w] = true
	}
	switch p.S.Kind {
	case scheme.Place, scheme.Box:
		d["json"] = answer
	case scheme.Several:
		d["none"] = len(on) == 0
	default:
		d["value"] = p.S.Words(answer)[0]
	}
	return d
}
