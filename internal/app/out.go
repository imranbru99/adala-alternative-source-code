package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/adala-alternative-source-code/internal/agent"
	"github.com/imranbru99/adala-alternative-source-code/internal/intake"
	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

// safe stops spreadsheet programs from running cell text as a formula.
func safe(s string) string {
	if t := strings.TrimLeft(s, " \t\r\n\u00a0\ufeff\u3000"); t != "" && strings.ContainsRune("=+-@", rune(t[0])) {
		if _, _, err := scheme.Decimal(t); err != nil || t[0] == '+' {
			return "'" + s
		}
	}
	return s
}

// aliases gives every person of a project a number, in the order in which they began.
func (s *service) aliases(project int64) (map[int64]string, error) {
	rs, err := s.a.DB.All("SELECT user_id,MIN(id) AS n FROM labels WHERE project_id=? AND user_id>0 GROUP BY user_id ORDER BY n", project)
	out := map[int64]string{}
	for i, r := range rs {
		out[r.I("user_id")] = "P" + strconv.Itoa(i+1)
	}
	return out, err
}

// value writes an answer for programs: places with their words, boxes in pixels of the upright picture.
func value(p project, r Row, answer string) any {
	if answer == "" {
		return nil
	}
	switch p.S.Kind {
	case scheme.Several:
		return p.S.Words(answer)
	case scheme.Place:
		out, rs := []Row{}, []rune(r.S("text"))
		for _, x := range scheme.Spans(answer) {
			if x.Start >= 0 && x.Start < x.End && x.End <= len(rs) {
				out = append(out, Row{"label": x.Label, "start": x.Start, "end": x.End, "quote": string(rs[x.Start:x.End])})
			}
		}
		return out
	case scheme.Box:
		out := []Row{}
		px := func(v, side int) int { return (v*side + 5000) / 10000 }
		w, h := int(r.I("w")), int(r.I("h"))
		for _, b := range scheme.Rects(answer) {
			out = append(out, Row{"label": b.Label, "x": px(b.X, w), "y": px(b.Y, h), "width": px(b.X+b.W, w) - px(b.X, w), "height": px(b.Y+b.H, h) - px(b.Y, h)})
		}
		return out
	}
	return p.S.Words(answer)[0]
}

func iso(n int64) string { return time.Unix(n, 0).UTC().Format(time.RFC3339) }

// origin tells who or what gave a label, without a name.
func origin(l Row, alias map[int64]string) Row {
	o := Row{"kind": l.S("kind"), "guideline_version": l.I("n"), "at": iso(l.I("created_at"))}
	if v := l.S("why"); v != "" {
		o["reason"] = v
	}
	switch l.S("kind") {
	case "person", "decision":
		o["who"] = alias[l.I("user_id")]
	case "classifier":
		o["confidence"] = float64(int(num(l, "sure")*1000+.5)) / 1000
	default:
		o["who"] = l.S("source")
	}
	return o
}

func (s *service) record(p project, r Row, alias map[int64]string, every bool) (Row, error) {
	out := Row{"id": r.I("id"), "reference": r.S("ref"), "status": r.S("status"), "answer": value(p, r, r.S("answer"))}
	if p.picture() {
		out["width"], out["height"] = r.I("w"), r.I("h")
	} else {
		out["text"] = r.S("text")
	}
	if m := r.S("more"); m != "" && m != "{}" {
		out["fields"] = json.RawMessage(m)
	}
	if r.S("status") != "done" {
		return out, nil // labels are shown when nobody can be led by them any more
	}
	ls, err := s.a.DB.All("SELECT l.*,g.n FROM labels l JOIN guides g ON g.id=l.guide_id WHERE l.item_id=? AND l.status='live' ORDER BY l.id", r.I("id"))
	if err != nil {
		return nil, err
	}
	list := []Row{}
	for _, l := range ls {
		if l.I("id") == r.I("label_id") {
			out["origin"] = origin(l, alias)
		}
		o := origin(l, alias)
		o["answer"] = value(p, r, l.S("answer"))
		list = append(list, o)
	}
	if every {
		out["labels"] = list
	}
	return out, nil
}

// eachDone goes through the finished items in portions, so that large projects do not fill the memory.
func (s *service) eachDone(p project, fn func(Row) error) error {
	for last := int64(0); ; {
		rs, err := s.a.DB.All("SELECT * FROM items WHERE project_id=? AND status='done' AND id>? ORDER BY id LIMIT 500", p.id(), last)
		if err != nil {
			return err
		}
		for _, r := range rs {
			if err := fn(r); err != nil {
				return err
			}
			last = r.I("id")
		}
		if len(rs) < 500 {
			return nil
		}
	}
}

func attach(c *ctx, kind, name string) {
	c.W.Header().Set("Content-Type", kind+"; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
}

func (s *service) writeLines(c *ctx, p project) error {
	alias, err := s.aliases(p.id())
	if err != nil {
		return err
	}
	attach(c, "application/x-ndjson", fmt.Sprintf("labels-%d.jsonl", p.id()))
	e := json.NewEncoder(c.W)
	e.SetEscapeHTML(false)
	return s.eachDone(p, func(r Row) error {
		o, err := s.record(p, r, alias, true)
		if err != nil {
			return err
		}
		return e.Encode(o)
	})
}

func (s *service) outRoutes() {
	a := s.a
	a.Member("GET /app/projects/{id}/export", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		d := s.tabs(p, "", "export")
		if d["Sheet"], err = s.dataSheet(p); err != nil {
			return err
		}
		return c.Render("export", d)
	})
	a.Member("GET /app/projects/{id}/export/{file}", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		switch c.R.PathValue("file") {
		case "labels.jsonl":
			return s.writeLines(c, p)
		case "datasheet.md":
			t, err := s.dataSheet(p)
			if err != nil {
				return err
			}
			attach(c, "text/markdown", fmt.Sprintf("datasheet-%d.md", p.id()))
			_, err = io.WriteString(c.W, t)
			return err
		case "labels.csv":
			alias, err := s.aliases(p.id())
			if err != nil {
				return err
			}
			attach(c, "text/csv", fmt.Sprintf("labels-%d.csv", p.id()))
			w := csv.NewWriter(c.W)
			_ = w.Write([]string{"id", "reference", "text", "answer", "answer_json", "kind", "who", "confidence", "guideline_version", "reason", "labelled_at"})
			if err := s.eachDone(p, func(r Row) error {
				o, err := s.record(p, r, alias, false)
				if err != nil {
					return err
				}
				g, _ := o["origin"].(Row)
				conf := ""
				if v, ok := g["confidence"]; ok {
					conf = fmt.Sprint(v)
				}
				return w.Write([]string{r.S("id"), safe(r.S("ref")), safe(r.S("text")), safe(p.S.Show(r.S("answer"), r.S("text"))), safe(scheme.Enc(o["answer"])), g.S("kind"), safe(g.S("who")), conf, g.S("guideline_version"), safe(g.S("reason")), g.S("at")})
			}); err != nil {
				return err
			}
			w.Flush()
			return w.Error()
		case "checked.jsonl":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			rs, err := a.DB.All("SELECT i.*,c.answer AS truth,c.half,c.answered_at FROM checks c JOIN items i ON i.id=c.item_id WHERE c.project_id=? AND c.answer<>'' ORDER BY c.id", p.id())
			if err != nil {
				return err
			}
			c.Audit("checked.export", fmt.Sprintf("project %d", p.id()))
			attach(c, "application/x-ndjson", fmt.Sprintf("checked-%d.jsonl", p.id()))
			e := json.NewEncoder(c.W)
			e.SetEscapeHTML(false)
			for _, r := range rs {
				if err := e.Encode(Row{"id": r["id"], "reference": r["ref"], "text": r["text"], "checked_answer": value(p, r, r.S("truth")), "half": r["half"], "at": iso(r.I("answered_at"))}); err != nil {
					return err
				}
			}
			return nil
		}
		return platform.ErrNotFound
	})
	a.API("GET /api/v1/projects/{id}/labels.jsonl", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return s.writeLines(c, p)
	})
	a.API("GET /api/v1/projects/{id}/items", "viewer", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		where, args := "project_id=?", []any{p.id()}
		if st := c.F("status"); st != "" {
			if st != "open" && st != "doubt" && st != "done" {
				return userErr("status is open, doubt or done")
			}
			where, args = where+" AND status=?", append(args, st)
		}
		after, _ := strconv.ParseInt(c.F("after"), 10, 64)
		rs, err := a.DB.All("SELECT * FROM items WHERE "+where+" AND id>? ORDER BY id LIMIT 100", append(args, after)...)
		if err != nil {
			return err
		}
		alias, err := s.aliases(p.id())
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			o, err := s.record(p, r, alias, false)
			if err != nil {
				return err
			}
			out = append(out, o)
		}
		next := int64(0)
		if len(rs) == 100 {
			next = rs[99].I("id")
		}
		return c.JSON(200, Row{"items": out, "next_after": next})
	})
	a.API("GET /api/v1/items/{id}", "viewer", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		alias, err := s.aliases(p.id())
		if err != nil {
			return err
		}
		o, err := s.record(p, r, alias, true)
		if err != nil {
			return err
		}
		o["project"] = p.id()
		return c.JSON(200, o)
	})
	a.API("POST /api/v1/projects/{id}/items", "editor", s.apiItems)
	a.Member("POST /app/receivers/{id}/again", "manager", func(c *ctx) error {
		r, err := a.Record("receivers", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		n, err := a.DB.Changed("UPDATE deliveries SET status='waiting',tries=0,next_at=? WHERE receiver_id=? AND status='failed'", s.now(), r.I("id"))
		if err != nil {
			return err
		}
		s.nudge()
		return c.Go(fmt.Sprintf("/app/receivers/%d", r.I("id")), fmt.Sprintf("%d messages are sent again with their old numbers.", n))
	})
}

func (s *service) apiItems(c *ctx) error {
	p, err := s.project(c.WSID(), c.ID("id"))
	if err != nil {
		return err
	}
	if p.picture() {
		return userErr("pictures are added in the panel")
	}
	type one struct {
		Text      *string         `json:"text"`
		Reference string          `json:"reference"`
		Fields    map[string]any  `json:"fields"`
		Items     json.RawMessage `json:"items"`
	}
	raw, err := io.ReadAll(c.R.Body)
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return userErr("the request is larger than 6 MB")
		}
		return userErr("the request did not arrive completely")
	}
	read := func(b []byte, v any) error {
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields() // a label in a request would otherwise be dropped without a word
		if err := d.Decode(v); err != nil {
			return userErr("send JSON with text, reference and fields, or with items as a list of these")
		}
		if d.More() {
			return userErr("send a single JSON object")
		}
		return nil
	}
	var v one
	if err := read(raw, &v); err != nil {
		return err
	}
	list, single := []one{v}, true
	if v.Items != nil {
		single = false
		if v.Text != nil {
			return userErr("send either text or items")
		}
		list = nil
		if err := read(v.Items, &list); err != nil {
			return err
		}
	}
	if len(list) == 0 || len(list) > 500 {
		return userErr("send between 1 and 500 items")
	}
	in := []thing{}
	for i, x := range list {
		if x.Text == nil || x.Items != nil {
			return userErr("item %d has no text", i+1)
		}
		more := map[string]string{}
		for k, f := range x.Fields {
			if len(more) == 30 {
				break
			}
			switch f := f.(type) {
			case string:
				more[platform.Trunc(60, k)] = platform.Trunc(500, f)
			case float64, bool:
				more[platform.Trunc(60, k)] = fmt.Sprint(f)
			}
		}
		in = append(in, thing{Record: intake.Record{Line: i + 1, Ref: platform.Trunc(100, strings.TrimSpace(x.Reference)), Text: *x.Text, More: more}})
	}
	rep, err := s.add(p, in, "api", c.UID())
	if err != nil {
		return err
	}
	if single {
		if len(rep.Added) == 1 {
			return c.JSON(201, Row{"id": rep.Added[0], "duplicate": false})
		}
		if id := rep.Known[1]; id > 0 {
			return c.JSON(200, Row{"id": id, "duplicate": true})
		}
		if len(rep.Problems) > 0 {
			return userErr("%s", rep.Problems[0].Why)
		}
	}
	probs := []Row{}
	for _, x := range rep.Problems {
		probs = append(probs, Row{"item": x.Line, "problem": x.Why})
	}
	ids := rep.Added
	if ids == nil {
		ids = []int64{}
	}
	return c.JSON(201, Row{"added": ids, "duplicates": rep.Same, "nearly_the_same": rep.Near, "problems": probs})
}

// tell writes a message for every receiver of the project. It is part of the change itself, so none gets lost.
func (s *service) tell(t store, p project, r, by Row) error {
	rs, err := t.All("SELECT id FROM receivers WHERE workspace_id=? AND project=? AND status='active'", p.ws(), p.id())
	if err != nil || len(rs) == 0 {
		return err
	}
	g := t.Int("SELECT n FROM guides WHERE id=?", by.I("guide_id"))
	body := Row{"event": "item.finished", "project": p.id(), "item": r.I("id"), "reference": r.S("ref"), "answer": value(p, r, r.S("answer")), "kind": by.S("kind"), "guideline_version": g, "at": iso(r.I("done_at"))}
	for _, x := range rs {
		if _, err := t.Insert("deliveries", Row{"workspace_id": p.ws(), "receiver_id": x.I("id"), "item_id": r.I("id"), "body": scheme.Enc(body), "next_at": s.now(), "created_at": s.now()}); err != nil {
			return err
		}
	}
	s.nudge()
	return nil
}

func sign(secret, at, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(at + "." + body))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *service) deliverAll() {
	rs, err := s.a.DB.All("SELECT DISTINCT d.receiver_id FROM deliveries d JOIN receivers r ON r.id=d.receiver_id AND r.status='active' WHERE d.status='waiting' AND d.next_at<=?", s.now())
	if err != nil {
		return
	}
	for _, r := range rs {
		id := r.I("receiver_id")
		s.once(fmt.Sprintf("receiver %d", id), func() { s.deliver(id) })
	}
}

func (s *service) deliver(receiver int64) {
	r, err := s.a.DB.One("SELECT * FROM receivers WHERE id=? AND status='active'", receiver)
	if err != nil || r == nil {
		return
	}
	hc := agent.ModelClient(s.a.Cfg.AllowPrivateNet, 15*time.Second) // follows no redirects
	defer hc.CloseIdleConnections()
	ds, err := s.a.DB.All("SELECT * FROM deliveries WHERE receiver_id=? AND status='waiting' AND next_at<=? ORDER BY id LIMIT 50", receiver, s.now())
	if err != nil {
		return
	}
	for _, d := range ds {
		if s.bg.Err() != nil {
			return
		}
		say := s.post(hc, r, d)
		n := d.I("tries") + 1
		switch {
		case say == "":
			_, _ = s.a.DB.Run("UPDATE deliveries SET status='sent',tries=?,say='',ended_at=? WHERE id=?", n, s.now(), d.I("id"))
		case n >= 6:
			_, _ = s.a.DB.Run("UPDATE deliveries SET status='failed',tries=?,say=?,ended_at=? WHERE id=?", n, say, s.now(), d.I("id"))
			s.a.NotifyWorkspace(r.I("workspace_id"), "manager", "The receiver “"+r.S("name")+"” does not take messages", fmt.Sprintf("/app/receivers/%d", receiver))
		default:
			_, _ = s.a.DB.Run("UPDATE deliveries SET tries=?,say=?,next_at=? WHERE id=?", n, say, s.now()+[]int64{0, 10, 60, 600, 3600, 6 * 3600}[n], d.I("id"))
			return // the others would fail as well; keep their order
		}
	}
}

func (s *service) post(hc *http.Client, r, d Row) string {
	x, cancel := context.WithTimeout(s.bg, 15*time.Second)
	defer cancel()
	rq, err := http.NewRequestWithContext(x, "POST", r.S("url"), strings.NewReader(d.S("body")))
	if err != nil {
		return "the address cannot be used"
	}
	at := strconv.FormatInt(platform.Now(), 10)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Vasculum-Delivery", d.S("id"))
	rq.Header.Set("Vasculum-Signature", "t="+at+",v1="+sign(s.a.Open(r.S("secret")), at, d.S("body")))
	rs, err := hc.Do(rq)
	if err != nil {
		return "the address could not be reached, or it is private"
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(rs.Body, 64<<10))
	_ = rs.Body.Close()
	if rs.StatusCode < 200 || rs.StatusCode > 299 {
		return fmt.Sprintf("the receiver answered with %d", rs.StatusCode)
	}
	return ""
}

func (s *service) showReceiver(c *ctx, r Row) error {
	ds, err := s.a.DB.All("SELECT * FROM deliveries WHERE receiver_id=? ORDER BY id DESC LIMIT 50", r.I("id"))
	if err != nil {
		return err
	}
	n, err := s.a.DB.One("SELECT COALESCE(SUM(status='sent'),0) AS sent,COALESCE(SUM(status='waiting'),0) AS waiting,COALESCE(SUM(status='failed'),0) AS failed FROM deliveries WHERE receiver_id=?", r.I("id"))
	if err != nil {
		return err
	}
	p, _ := s.a.Record("projects", c.WSID(), r.I("project"))
	d := Row{"Title": r.S("name"), "R": Row{"id": r["id"], "name": r["name"], "status": r["status"], "project": r["project"]}, "Num": n, "ProjectName": p.S("name")}
	if c.Can("manager") {
		d["Rows"], d["Url"] = ds, r.S("url")
	}
	return c.Render("receiver", d)
}

// dataSheet describes the data for whoever will use it later.
func (s *service) dataSheet(p project) (string, error) {
	b := strings.Builder{}
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	line := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	n := s.counts(p.id())
	w("# Data sheet: %s\n", line(p.S0("name")))
	w("Question: %s\n", line(p.S0("question")))
	w("Kind of label: %s. Items: %s. Written on %s.\n", p.S.Kind, p.S0("medium"), time.Unix(s.now(), 0).UTC().Format("2 January 2006"))
	if len(p.S.Labels) > 0 {
		w("## Labels\n")
		mix := map[string]int64{}
		for _, x := range s.mix(p) {
			mix[x.Label] = x.N
		}
		for _, l := range p.S.Labels {
			means := l.Means
			if means != "" {
				means = " (" + means + ")"
			}
			w("- **%s**%s: %d finished items", l.Key, means, mix[l.Key])
		}
		w("")
	}
	w("## Where the labels come from\n")
	w("%d items, %d finished, %d in doubt, %d not finished.\n", n.I("items"), n.I("done"), n.I("doubt"), n.I("items")-n.I("done")-n.I("doubt"))
	for _, k := range []string{"person", "decision", "rule", "classifier", "model"} {
		if n.I(k) > 0 {
			w("- %s: %d", map[string]string{"person": "people", "decision": "decision by a manager", "rule": "rules", "classifier": "classifier trained in this project", "model": "language model"}[k], n.I(k))
		}
	}
	models, err := s.a.DB.All("SELECT DISTINCT l.source FROM labels l JOIN items i ON i.label_id=l.id WHERE i.project_id=? AND l.kind='model'", p.id())
	if err != nil {
		return "", err
	}
	for _, m := range models {
		w("\nName of the model: %s", line(m.S("source")))
	}
	w("\nEach finished item was given to %d person(s) unless a machine was allowed to finish it alone (%s).\n", p.need(), p.S0("alone"))
	w("## How far the labels can be trusted\n")
	vs, err := s.votes(p)
	if err != nil {
		return "", err
	}
	fig := func(what string, r Row) {
		if r == nil {
			return
		}
		if !r.B("ok") {
			w("- %s: not known (%s).", what, r.S("why"))
			return
		}
		t := fmt.Sprintf("- %s: %s from %d items", what, r.S("v"), r.I("n"))
		if v := r.S("range"); v != "" {
			t += ", 95 percent range " + v
		}
		w("%s.", t)
	}
	g := s.agreement(p, vs)
	fig(g.RawName+" among people who labelled the same item without seeing each other", g.Raw)
	fig("Krippendorff's alpha", g.Alpha)
	if e, wait := s.machineError(p); e != nil {
		fig("Estimated share of wrong answers where a machine may finish alone", e)
		if wait > 0 {
			w("- %d randomly drawn items still wait for a person.", wait)
		}
	}
	w("\n## Versions of the guideline\n")
	gs, err := s.a.DB.All("SELECT g.n,g.decided_at,(SELECT COUNT(*) FROM items i JOIN labels l ON l.id=i.label_id WHERE l.guide_id=g.id AND i.status='done') AS items FROM guides g WHERE g.project_id=? AND g.status IN ('live','old') ORDER BY g.n", p.id())
	if err != nil {
		return "", err
	}
	for _, x := range gs {
		w("- Version %d, in force since %s: %d finished items", x.I("n"), time.Unix(x.I("decided_at"), 0).UTC().Format("2 January 2006"), x.I("items"))
	}
	if len(gs) > 1 {
		w("\nItems keep the version they were labelled under. The files name it for every label.")
	}
	w("\n## What to keep in mind\n")
	if p.B("mask") {
		w("- Mail addresses, links, account numbers and long numbers were replaced before storage. Names of people were not.")
	} else {
		w("- Personal data was not removed from the items.")
	}
	w("- People appear as P1, P2 and so on.")
	if p.S.Kind == scheme.Place {
		w("- Positions count Unicode code points from 0; the end is not included.")
	}
	if p.S.Kind == scheme.Box {
		w("- Boxes are in pixels of the upright picture as it was uploaded, after the turn noted by the camera.")
	}
	if t, _ := s.a.DB.One("SELECT COUNT(*) AS n FROM (SELECT grp FROM items WHERE project_id=? GROUP BY grp HAVING COUNT(*)>1)", p.id()); t != nil && t.I("n") > 0 {
		w("- %d groups of items are nearly the same. Keep such items on one side when you split the data.", t.I("n"))
	}
	w("\n## Guideline in force (version %d)\n", p.Guide.N)
	w("%s", p.Guide.Text)
	return b.String(), nil
}
