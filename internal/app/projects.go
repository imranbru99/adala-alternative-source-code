package app

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

func logPanic(what string, v any) { slog.Error("background task", "task", what, "value", v) }

// aloneNames says which machines may finish an item without a person, from none to all.
var aloneNames = []string{"nobody", "rules", "rules and classifier", "rules, classifier and model"}

func (s *service) modules() error {
	a := s.a
	projects := platform.Resource{Key: "projects", Title: "Projects", Singular: "project", Icon: "layers", Write: "manager", Limit: "projects",
		Desc: "One question asked about many items, with its labels, limits and guideline.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "question", Label: "Question to answer for each item", Type: "text", Required: true, Help: "For example: What does the writer want from us?"},
			{Name: "medium", Label: "Items are", Type: "select", Options: []string{"text", "picture"}, Default: "text"},
			{Name: "kind", Label: "Kind of label", Type: "select", Options: scheme.Kinds, Default: "one", List: true, Help: "one: exactly one label. several: any number, also none. number: an exact decimal. place: marked places in the text. box: boxes on a picture. text: a short free text."},
			{Name: "labels", Label: "Labels, one per line", Type: "textarea", Help: "Write the meaning after an equals sign: complaint = something went wrong and the writer is not content."},
			{Name: "low", Label: "Smallest number", Type: "text", Help: "Only for numbers."},
			{Name: "high", Label: "Largest number", Type: "text"},
			{Name: "distance", Label: "Numbers count as equal up to this distance", Type: "text"},
			{Name: "pattern", Label: "Pattern for free text", Type: "text", Help: "Optional, in the RE2 language. The whole answer has to fit."},
			{Name: "people", Label: "People per item", Type: "number", Default: "1", Help: "From 1 to 5. Two or more make it possible to measure agreement."},
			{Name: "alone", Label: "May finish an item without a person", Type: "select", Options: aloneNames, Default: aloneNames[0]},
			{Name: "sure", Label: "The classifier has to be this sure, in percent", Type: "number", Default: "90", Help: "Measured on labelled items that the classifier had not seen."},
			{Name: "share", Label: "Share of items that people check anyway, in percent", Type: "number", Default: "10", Help: "Drawn at random when an item arrives. The error of the machines is estimated from these items."},
			{Name: "mask", Label: "Hide mail addresses, links, account numbers and long numbers before anything is stored", Type: "bool"},
			{Name: "use_model", Label: "Ask the connected language model when no rule fits and the classifier is not sure", Type: "bool"},
			{Name: "price", Label: "Price of the model for a million tokens", Type: "money", Min: "manager"},
			{Name: "budget", Label: "Most to spend on the model in a month", Type: "money", Min: "manager"},
			{Name: "pay", Label: "Pay for one labelled item in a package", Type: "money", Min: "manager", Help: "Only a record. Nothing is paid out."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "closed"}, Default: "active", List: true},
		},
		Check: s.checkProject,
		Saved: func(c *ctx, id int64, isNew bool) {
			if isNew {
				if _, err := s.firstGuide(id, c.UID()); err != nil {
					slog.Error("first guideline", "err", err)
				}
			}
			_, _ = a.DB.Run("UPDATE items SET todo=1 WHERE project_id=? AND status='open'", id)
			s.nudge()
		},
		Show: s.showProject,
	}
	if err := a.AddResource(&projects); err != nil {
		return err
	}
	receivers := platform.Resource{Key: "receivers", Title: "Receivers", Singular: "receiver", Icon: "share", Write: "manager",
		Desc: "Addresses of your own programs that get a signed message for each finished item.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "project", Label: "Project", Type: "ref", Ref: "projects", Required: true, List: true},
			{Name: "url", Label: "Address", Type: "url", Required: true, List: true, Min: "manager"},
			{Name: "secret", Label: "Secret for the signature", Type: "secret", Help: "At least 16 characters. The message is signed with HMAC-SHA256."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		},
		Check: func(c *ctx, r Row) error {
			if v := c.F("secret"); v != "" && len(v) < 16 {
				return userErr("The secret needs at least 16 characters.")
			}
			if r.I("id") == 0 && r.S("secret") == "" {
				return userErr("Enter a secret, so that your program can recognise the messages.")
			}
			return nil
		},
		Show: s.showReceiver,
	}
	return a.AddResource(&receivers)
}

func (s *service) checkProject(c *ctx, r Row) error {
	sch, err := schemeOf(r)
	if err != nil {
		return told(err)
	}
	if (r.S("medium") == "picture") != (sch.Kind == scheme.Box) && sch.Kind != scheme.One && sch.Kind != scheme.Several && sch.Kind != scheme.Number && sch.Kind != scheme.Text || sch.Kind == scheme.Box && r.S("medium") != "picture" || sch.Kind == scheme.Place && r.S("medium") != "text" {
		return userErr("Boxes need pictures, and places need texts.")
	}
	for _, x := range []struct {
		k, what string
		lo, hi  int64
	}{{"people", "People per item", 1, 5}, {"sure", "The certainty of the classifier", 50, 100}, {"share", "The share that people check", 0, 100}} {
		if r.I(x.k) < x.lo || r.I(x.k) > x.hi {
			return userErr("%s has to be between %d and %d.", x.what, x.lo, x.hi)
		}
	}
	if r.B("use_model") && r.S("medium") == "picture" {
		return userErr("The model reads texts only, so it cannot be used for pictures.")
	}
	if r.B("use_model") && (r.I("budget") < 1 || r.I("price") < 1) {
		return userErr("Enter the price of the model and the most it may cost in a month.")
	}
	id := r.I("id")
	if id == 0 {
		return nil
	}
	old, err := s.project(c.WSID(), id)
	if err != nil {
		return err
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM items WHERE project_id=?", id) > 0 && (old.S0("kind") != r.S("kind") || old.S0("medium") != r.S("medium")) {
		return userErr("The project already has items, so its medium and kind of label stay as they are. Make a new project instead.")
	}
	if old.S0("labels") == r.S("labels") {
		return nil
	}
	used := map[string]string{}
	rs, err := s.a.DB.All("SELECT DISTINCT answer FROM labels WHERE project_id=?1 AND status='live' UNION SELECT DISTINCT answer FROM checks WHERE project_id=?1", id)
	if err != nil {
		return err
	}
	for _, x := range rs {
		for _, w := range old.S.Words(x.S("answer")) {
			used[w] = "labels"
		}
	}
	gs, err := s.a.DB.All("SELECT * FROM guides WHERE project_id=? AND status IN ('live','draft','waiting')", id)
	if err != nil {
		return err
	}
	for _, g := range gs {
		v := readGuide(g)
		for _, e := range v.Examples {
			for _, w := range old.S.Words(e.Answer) {
				used[w] = "the guideline"
			}
		}
		for _, e := range v.Rules {
			used[e.Answer] = "the guideline"
		}
	}
	for _, l := range old.S.Labels {
		if k, ok := sch.Has(l.Key); (!ok || k != l.Key) && used[l.Key] != "" {
			return userErr("The label “%s” is still used by %s, so it cannot be removed or renamed.", l.Key, used[l.Key])
		}
	}
	return nil
}

// firstGuide writes version 1 from the question and the meaning of the labels.
func (s *service) firstGuide(id, user int64) (int64, error) {
	r, err := s.a.DB.One("SELECT * FROM projects WHERE id=?", id)
	if err != nil || r == nil {
		return 0, err
	}
	sch, err := schemeOf(r)
	if err != nil {
		return 0, err
	}
	b := strings.Builder{}
	b.WriteString(r.S("question") + "\n")
	for _, l := range sch.Labels {
		b.WriteString("\n- **" + l.Key + "**")
		if l.Means != "" {
			b.WriteString(": " + l.Means)
		}
	}
	return s.a.DB.Insert("guides", Row{"workspace_id": r.I("workspace_id"), "project_id": id, "n": 1, "text": b.String(), "status": "live", "user_id": user, "note": "Written from the settings of the project", "created_at": s.now(), "decided_at": s.now()})
}

// counts tells how far a project is.
func (s *service) counts(id int64) Row {
	r, err := s.a.DB.One(`SELECT COUNT(*) AS items, COALESCE(SUM(status='done'),0) AS done, COALESCE(SUM(status='doubt'),0) AS doubt, COALESCE(SUM(status='open' AND ask<>1 AND todo=0),0) AS open, COALESCE(SUM(todo=1 OR ask=1 AND status='open'),0) AS machine,
		COALESCE(SUM(status='done' AND by_kind='rule'),0) AS rule, COALESCE(SUM(status='done' AND by_kind='classifier'),0) AS classifier, COALESCE(SUM(status='done' AND by_kind='model'),0) AS model, COALESCE(SUM(status='done' AND by_kind='person'),0) AS person, COALESCE(SUM(status='done' AND by_kind='decision'),0) AS decision
		FROM items WHERE project_id=?`, id)
	if err != nil || r == nil {
		return Row{}
	}
	r["people"], r["left"] = r.I("person")+r.I("decision"), r.I("items")-r.I("done")-r.I("doubt")
	return r
}

// dollars writes an amount given in millionths of a dollar.
func dollars(n int64) string {
	if n%10000 == 0 {
		return fmt.Sprintf("$%.2f", float64(n)/1e6)
	}
	return fmt.Sprintf("$%.4f", float64(n)/1e6)
}

func (s *service) dashboard(c *ctx) (string, Row, error) {
	ps, err := s.a.DB.All("SELECT * FROM projects WHERE workspace_id=? ORDER BY status, id", c.WSID())
	if err != nil {
		return "", nil, err
	}
	for _, p := range ps {
		p["c"] = s.counts(p.I("id"))
	}
	d := Row{"Title": "Overview", "Projects": ps}
	d["Packages"], _ = s.a.DB.All("SELECT k.*,p.name AS project,(SELECT COUNT(*) FROM package_items i WHERE i.package_id=k.id) AS items,"+labelled+" AS made FROM packages k JOIN projects p ON p.id=k.project_id WHERE k.user_id=? AND k.workspace_id=? AND k.status='open' ORDER BY k.due='',k.due,k.id", c.UID(), c.WSID())
	if c.Can("manager") {
		d["Doubts"] = s.a.DB.Int("SELECT COUNT(*) FROM items WHERE workspace_id=? AND status='doubt'", c.WSID())
		d["Waiting"], _ = s.a.DB.All("SELECT g.id,g.n,p.name FROM guides g JOIN projects p ON p.id=g.project_id WHERE g.workspace_id=? AND g.status='waiting' ORDER BY g.id", c.WSID())
		d["Unknown"], _ = s.a.DB.All("SELECT p.id,p.name,COUNT(*) AS n FROM requests q JOIN projects p ON p.id=q.project_id WHERE q.workspace_id=? AND q.status='unknown' GROUP BY p.id", c.WSID())
	}
	last, err := s.a.DB.All("SELECT * FROM items WHERE workspace_id=? AND status='done' ORDER BY done_at DESC,id DESC LIMIT 6", c.WSID())
	if err != nil {
		return "", nil, err
	}
	d["Slips"] = s.slips(c, last)
	return "dashboard", d, nil
}

// slips prepares finished items as cards.
func (s *service) slips(c *ctx, items []Row) []Row {
	ps, out := map[int64]project{}, []Row{}
	for _, r := range items {
		p, ok := ps[r.I("project_id")]
		if !ok {
			var err error
			if p, err = s.project(c.WSID(), r.I("project_id")); err != nil {
				continue
			}
			ps[p.id()] = p
		}
		l, _ := s.a.DB.One("SELECT l.*,g.n FROM labels l JOIN guides g ON g.id=l.guide_id WHERE l.id=?", r.I("label_id"))
		out = append(out, Row{"id": r["id"], "text": r["text"], "w": r["w"], "project": p.S0("name"), "answer": p.S.Show(r.S("answer"), r.S("text")), "by": s.who(c, l), "n": l.I("n"), "at": r["done_at"], "ref": r["ref"], "kind": l.S("kind")})
	}
	return out
}

// who names the source of a label. Names of colleagues are for managers.
func (s *service) who(c *ctx, l Row) string {
	switch l.S("kind") {
	case "rule":
		return "rule “" + l.S("source") + "”"
	case "classifier":
		return fmt.Sprintf("classifier, %d %% sure", int(num(l, "sure")*100+.5))
	case "model":
		return "model " + l.S("source")
	}
	what := "labelled by "
	if l.S("kind") == "decision" {
		what = "decided by "
	}
	if l.I("user_id") == c.UID() {
		return what + "you"
	}
	if c.Can("manager") {
		if u, _ := s.a.DB.One("SELECT name FROM users WHERE id=?", l.I("user_id")); u != nil {
			return what + u.S("name")
		}
	}
	return what + "a person"
}

// tabs is what every page of a project shows at its top.
func (s *service) tabs(p project, title, on string) Row {
	return Row{"Title": p.S0("name") + title, "P": p.Row, "N": s.counts(p.id()), "On": on, "Labels": p.S.Labels, "Kind": string(p.S.Kind)}
}

func (s *service) showProject(c *ctx, r Row) error {
	p, err := s.project(c.WSID(), r.I("id"))
	if err != nil {
		return err
	}
	d := s.tabs(p, "", "sheet")
	d["GuideN"], d["GuideID"], d["Rules"] = p.Guide.N, p.Guide.ID, len(p.Guide.Rules)
	last, err := s.a.DB.All("SELECT * FROM items WHERE project_id=? AND status='done' ORDER BY done_at DESC,id DESC LIMIT 6", p.id())
	if err != nil {
		return err
	}
	d["Slips"] = s.slips(c, last)
	d["Mix"] = s.mix(p)
	d["Error"], d["ErrorWait"] = s.machineError(p)
	if b, _ := s.a.DB.One("SELECT items,created_at FROM brains WHERE project_id=?", p.id()); b != nil {
		m, _ := s.brainOf(p.id())
		d["Brain"], d["BrainTest"] = b, share(m.Test.Right, m.Test.Items)
	}
	d["Learns"], d["UsesModel"] = p.learns(), s.usesModel(p)
	if c.Can("manager") {
		d["Spent"], d["Budget"] = dollars(s.spent(p.id())), dollars(p.I("budget")*10000)
		d["Checked"] = s.a.DB.Int("SELECT COUNT(*) FROM checks WHERE project_id=? AND answer<>''", p.id())
		d["Unknown"] = s.a.DB.Int("SELECT COUNT(*) FROM requests WHERE project_id=? AND status='unknown'", p.id())
	}
	return c.Render("project", d)
}

// mix counts the finished answers by label.
func (s *service) mix(p project) []platform.Point {
	if len(p.S.Labels) == 0 {
		return nil
	}
	n, out := map[string]int64{}, []platform.Point{}
	rs, _ := s.a.DB.All("SELECT answer,COUNT(*) AS n FROM items WHERE project_id=? AND status='done' GROUP BY answer", p.id())
	for _, r := range rs {
		seen := map[string]bool{}
		for _, w := range p.S.Words(r.S("answer")) {
			if !seen[w] {
				seen[w] = true
				n[w] += r.I("n")
			}
		}
	}
	for _, l := range p.S.Labels {
		out = append(out, platform.Point{Label: l.Key, N: n[l.Key]})
	}
	return out
}

func (s *service) starter(ws, owner int64) error {
	id, err := s.a.DB.Insert("projects", Row{"workspace_id": ws, "created_by": owner, "created_at": s.now(), "updated_at": s.now(), "name": "Practice: guest messages", "question": "What does the writer want from us?", "medium": "text", "kind": "one", "labels": "praise = the writer is content\ncomplaint = something went wrong\nquestion = the writer needs an answer", "people": 1, "alone": "rules", "sure": 90, "share": 20, "status": "active"})
	if err != nil {
		return err
	}
	g, err := s.firstGuide(id, owner)
	if err != nil {
		return err
	}
	b, _ := json.Marshal([]scheme.Rule{{Name: "says thank you", Any: []string{"thank you", "thanks"}, None: []string{"but", "however"}, Answer: "praise"}})
	if _, err := s.a.DB.Run("UPDATE guides SET rules=? WHERE id=?", string(b), g); err != nil {
		return err
	}
	p, err := s.project(ws, id)
	if err != nil {
		return err
	}
	recs := []string{"Thank you for the quiet room, we slept very well.", "The shower was cold on both mornings.", "Can we bring a dog next time?", "Nobody told us that the kitchen closes at eight.", "Is there a bus from the station on Sundays?", "Your colleague at the desk found my lost ring. Wonderful!"}
	_, err = s.add(p, texts(recs), "person", owner)
	return err
}
