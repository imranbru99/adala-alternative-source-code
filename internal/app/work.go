package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

const (
	claimFor = 600 // seconds for which an item on the screen of one person is kept from others
	// labelled counts the items of a package that its person has answered.
	labelled = "(SELECT COUNT(*) FROM package_items i JOIN labels l ON l.item_id=i.item_id AND l.kind='person' AND l.status='live' AND l.user_id=k.user_id WHERE i.package_id=k.id)"
)

// next finds the item that this person should label now and keeps it for them.
func (s *service) next(p project, user int64, manager bool, after int64) (Row, error) {
	var got Row
	err := s.tx(func(t store) error {
		now := s.now()
		if _, err := t.Run("DELETE FROM claims WHERE until<? OR user_id=? AND item_id IN (SELECT id FROM items WHERE project_id=?)", now, user, p.id()); err != nil {
			return err
		}
		known := ""
		if manager { // a manager knows the checked answers, so those items are for others
			known = " AND i.id NOT IN (SELECT item_id FROM checks WHERE project_id=?1)"
		}
		var err error
		// first the packages of this person
		got, err = t.One(`SELECT i.*,k.id AS package FROM package_items x JOIN packages k ON k.id=x.package_id AND k.user_id=?2 AND k.status='open' JOIN items i ON i.id=x.item_id
			WHERE k.project_id=?1 AND i.status='open' AND i.ask<>1 AND i.todo=0 AND i.id<>?3`+known+` AND NOT EXISTS(SELECT 1 FROM labels l WHERE l.item_id=i.id AND l.kind='person' AND l.user_id=?2 AND l.status='live') ORDER BY i.score DESC,i.draw,i.id LIMIT 1`, p.id(), user, after)
		if err != nil {
			return err
		}
		if got == nil {
			// then what nobody else is working on
			got, err = t.One(`SELECT i.*,0 AS package FROM items i WHERE i.project_id=?1 AND i.status='open' AND i.ask<>1 AND i.todo=0 AND i.id<>?3`+known+`
				AND NOT EXISTS(SELECT 1 FROM labels l WHERE l.item_id=i.id AND l.kind='person' AND l.user_id=?2 AND l.status='live')
				AND (SELECT COUNT(DISTINCT u) FROM (SELECT user_id AS u FROM labels WHERE item_id=i.id AND kind='person' AND status='live' UNION SELECT user_id FROM claims WHERE item_id=i.id AND user_id<>?2
					UNION SELECT k.user_id FROM package_items x JOIN packages k ON k.id=x.package_id AND k.status='open' WHERE x.item_id=i.id AND k.user_id<>?2))<?4
				ORDER BY i.score DESC,i.draw,i.id LIMIT 1`, p.id(), user, after, p.need())
		}
		if err != nil || got == nil {
			return err
		}
		_, err = t.Run("INSERT INTO claims(item_id,user_id,until) VALUES(?,?,?) ON CONFLICT DO UPDATE SET until=excluded.until", got.I("id"), user, now+claimFor)
		return err
	})
	return got, err
}

// give stores the label of a person. guide is the version that stood on their screen.
func (s *service) give(p project, id, user, guideID int64, answer, why string, ms int64) (Row, error) {
	var out Row
	return out, s.tx(func(t store) error {
		r, err := t.One("SELECT * FROM items WHERE id=? AND project_id=?", id, p.id())
		if err != nil {
			return err
		}
		if r == nil {
			return platform.ErrNotFound
		}
		g, err := t.One("SELECT id,status FROM guides WHERE id=? AND project_id=? AND status IN ('live','old')", guideID, p.id())
		if err != nil {
			return err
		}
		if g == nil {
			return userErr("This version of the guideline was never in force. Open the item again.")
		}
		prev, err := t.One("SELECT * FROM labels WHERE item_id=? AND user_id=? AND kind='person' AND status='live'", id, user)
		if err != nil {
			return err
		}
		if prev != nil && prev.S("answer") == answer && prev.S("why") == why && prev.I("guide_id") == guideID {
			return nil // sent twice
		}
		// a label counts for the measures of agreement only if its writer could not see the others
		late := r.S("status") == "done" || t.Int("SELECT COUNT(*) FROM labels WHERE item_id=? AND user_id=? AND kind='person' AND late=1", id, user) > 0
		if _, err := t.Run("UPDATE labels SET status='old' WHERE item_id=? AND user_id=? AND kind='person' AND status='live'", id, user); err != nil {
			return err
		}
		if ms < 300 || ms > 3600_000 {
			ms = 0
		}
		if _, err := t.Insert("labels", Row{"workspace_id": p.ws(), "project_id": p.id(), "item_id": id, "kind": "person", "user_id": user, "guide_id": guideID, "answer": answer, "why": platform.Trunc(500, why), "sure": 0, "late": late, "ms": ms, "created_at": s.now()}); err != nil {
			return err
		}
		if _, err := t.Run("DELETE FROM claims WHERE item_id=? AND user_id=?", id, user); err != nil {
			return err
		}
		if err := s.settle(t, p, id); err != nil {
			return err
		}
		out, err = t.One("SELECT * FROM items WHERE id=?", id)
		return err
	})
}

func (s *service) workRoutes() {
	a := s.a
	a.Member("GET /app/label", "editor", func(c *ctx) error {
		ps, err := a.DB.All("SELECT * FROM projects WHERE workspace_id=? AND status='active' ORDER BY id", c.WSID())
		if err != nil {
			return err
		}
		for _, p := range ps {
			p["c"] = s.counts(p.I("id"))
			p["mine"] = a.DB.Int("SELECT COUNT(*) FROM labels WHERE project_id=? AND user_id=? AND kind='person' AND status='live'", p.I("id"), c.UID())
		}
		return c.Render("label_choose", Row{"Title": "Label", "Rows": ps})
	})
	a.Member("GET /app/projects/{id}/label", "editor", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		after, _ := strconv.ParseInt(c.F("after"), 10, 64)
		r, err := s.next(p, c.UID(), c.Can("manager"), after)
		if err != nil {
			return err
		}
		if r == nil && after > 0 {
			if r, err = s.next(p, c.UID(), c.Can("manager"), 0); err != nil {
				return err
			}
		}
		d := s.tabs(p, "", "label")
		d["Item"], d["Now"], d["GuideID"], d["GuideN"], d["Guide"] = r, nowOf(p, ""), p.Guide.ID, p.Guide.N, p.Guide.Text
		d["Examples"] = s.examples(p, p.Guide)
		last, err := a.DB.One("SELECT l.answer,i.id,i.text FROM labels l JOIN items i ON i.id=l.item_id WHERE l.project_id=? AND l.user_id=? AND l.kind='person' AND l.status='live' ORDER BY l.id DESC LIMIT 1", p.id(), c.UID())
		if err != nil {
			return err
		}
		if last != nil {
			last["show"] = p.S.Show(last.S("answer"), last.S("text"))
			if last.S("answer") == "" {
				last["show"] = "cannot be answered"
			}
		}
		d["Last"] = last
		d["Today"] = a.DB.Int("SELECT COUNT(*) FROM labels WHERE project_id=? AND user_id=? AND kind='person' AND status='live' AND created_at>?", p.id(), c.UID(), s.now()-86400)
		if r != nil && r.I("package") > 0 {
			d["Package"], _ = a.DB.One("SELECT k.*,(SELECT COUNT(*) FROM package_items i WHERE i.package_id=k.id) AS items,"+labelled+" AS made FROM packages k WHERE k.id=?", r.I("package"))
		}
		return c.Render("label", d)
	})
	a.Member("POST /app/items/{id}/label", "editor", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if p.S0("status") != "active" {
			return userErr("The project is closed.")
		}
		if r.S("by_kind") == "decision" && r.S("status") == "done" {
			return userErr("A manager has decided about this item. Ask them if you see it differently.")
		}
		answer, note := "", c.F("note")
		if c.F("cannot") == "1" {
			if len([]rune(note)) < 3 {
				return userErr("Write in a few words what the guideline leaves open.")
			}
		} else if answer, err = formAnswer(c, p.S, r.S("text")); err != nil {
			return told(err)
		}
		g, _ := strconv.ParseInt(c.F("guide"), 10, 64)
		ms, _ := strconv.ParseInt(c.F("ms"), 10, 64)
		now, err := s.give(p, r.I("id"), c.UID(), g, answer, note, ms)
		if err != nil {
			return err
		}
		msg := ""
		if g != p.Guide.ID {
			msg = fmt.Sprintf("Saved under an older version of the guideline. Version %d is in force now; please read it.", p.Guide.N)
		}
		if now != nil && now.S("status") == "doubt" {
			a.NotifyWorkspace(c.WSID(), "manager", "An item in “"+p.S0("name")+"” needs a decision", "/app/decide")
		}
		if c.F("next") == "1" {
			return c.Go(fmt.Sprintf("/app/projects/%d/label?after=%d", p.id(), r.I("id")), msg)
		}
		if msg == "" {
			msg = "Your label is saved."
		}
		return c.Go(fmt.Sprintf("/app/items/%d", r.I("id")), msg)
	})
	a.Member("POST /app/items/{id}/back", "editor", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if err := s.tx(func(t store) error {
			n, err := t.Changed("UPDATE labels SET status='back' WHERE item_id=? AND user_id=? AND kind='person' AND status='live'", r.I("id"), c.UID())
			if err != nil {
				return err
			}
			if n == 0 {
				return userErr("You have no label on this item.")
			}
			return s.settle(t, p, r.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/items/%d", r.I("id")), "Your label was taken back. It stays in the record as taken back.")
	})
	a.Member("GET /app/decide", "manager", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM items WHERE workspace_id=? AND status='doubt' ORDER BY id LIMIT 20", c.WSID())
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			p, err := s.project(c.WSID(), r.I("project_id"))
			if err != nil {
				return err
			}
			ls, err := a.DB.All("SELECT l.*,g.n FROM labels l JOIN guides g ON g.id=l.guide_id WHERE l.item_id=? AND l.status='live' ORDER BY l.id", r.I("id"))
			if err != nil {
				return err
			}
			own, takes := false, []Row{}
			for _, l := range ls {
				l["show"], l["by"], l["json"] = p.S.Show(l.S("answer"), r.S("text")), s.who(c, l), l.S("answer")
				if l.S("answer") == "" {
					l["show"] = "cannot be answered"
				}
				own = own || l.S("kind") == "person" && l.I("user_id") == c.UID()
				if l.S("answer") != "" && !slices.ContainsFunc(takes, func(x Row) bool { return x.S("json") == l.S("answer") }) {
					takes = append(takes, l)
				}
			}
			out = append(out, Row{"Item": r, "P": p.Row, "Kind": string(p.S.Kind), "Labels": p.S.Labels, "Slips": ls, "Takes": takes, "Now": nowOf(p, ""), "GuideID": p.Guide.ID, "Own": own && !s.sole(c.WSID())})
		}
		return c.Render("decide", Row{"Title": "Decide", "Cards": out, "Total": a.DB.Int("SELECT COUNT(*) FROM items WHERE workspace_id=? AND status='doubt'", c.WSID())})
	})
	a.Member("POST /app/items/{id}/decide", "manager", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		undo, answer, why := c.F("undo") == "1", "", c.F("note")
		if !undo {
			if a.DB.Int("SELECT COUNT(*) FROM labels WHERE item_id=? AND user_id=? AND kind='person' AND status='live'", r.I("id"), c.UID()) > 0 && !s.sole(c.WSID()) {
				return userErr("You labelled this item yourself, so another manager has to decide.")
			}
			if why == "" {
				return userErr("Write the reason. It helps the next version of the guideline.")
			}
			if v := c.F("take"); v != "" { // one of the answers that are already there
				answer, err = p.S.Read(v, r.S("text"))
			} else {
				answer, err = formAnswer(c, p.S, r.S("text"))
			}
			if err != nil {
				return told(err)
			}
		}
		if err := s.tx(func(t store) error {
			if _, err := t.Run("UPDATE labels SET status=? WHERE item_id=? AND kind='decision' AND status='live'", map[bool]string{true: "back", false: "old"}[undo], r.I("id")); err != nil {
				return err
			}
			if !undo {
				if _, err := t.Insert("labels", Row{"workspace_id": p.ws(), "project_id": p.id(), "item_id": r.I("id"), "kind": "decision", "user_id": c.UID(), "guide_id": p.Guide.ID, "answer": answer, "why": platform.Trunc(500, why), "late": 1, "created_at": s.now()}); err != nil {
					return err
				}
			}
			return s.settle(t, p, r.I("id"))
		}); err != nil {
			return err
		}
		c.Audit("item.decide", r.S("id"))
		if c.F("next") == "1" {
			return c.Go("/app/decide", "Decided.")
		}
		return c.Go(fmt.Sprintf("/app/items/%d", r.I("id")), map[bool]string{true: "The decision was taken back.", false: "Decided."}[undo])
	})
	a.Member("POST /app/projects/{id}/again", "manager", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		where, args, what := "l.guide_id<>?", []any{p.Guide.ID}, "labelled under an older version"
		if v := c.F("label"); v != "" {
			k, ok := p.S.Has(v)
			if !ok {
				return userErr("This label does not exist in the project.")
			}
			where, args, what = where+" AND instr(i.answer,?)>0", append(args, scheme.Enc(k)), "labelled “"+k+"” under an older version"
		}
		var n int64
		if err := s.tx(func(t store) error {
			ids, err := t.All("SELECT i.id FROM items i JOIN labels l ON l.id=i.label_id WHERE i.project_id=? AND i.status='done' AND "+where, append([]any{p.id()}, args...)...)
			if err != nil {
				return err
			}
			for _, r := range ids {
				if _, err := t.Run("UPDATE labels SET status='old' WHERE item_id=? AND status='live'", r.I("id")); err != nil {
					return err
				}
				if _, err := t.Run("UPDATE items SET todo=1,ask=0,status='open',answer='',by_kind='',label_id=0,done_at=0 WHERE id=?", r.I("id")); err != nil {
					return err
				}
				n++
			}
			return nil
		}); err != nil {
			return err
		}
		s.nudge()
		c.Audit("project.again", fmt.Sprintf("project %d: %d items", p.id(), n))
		return c.Go(fmt.Sprintf("/app/projects/%d", p.id()), fmt.Sprintf("%d items %s are open again. Their old labels stay in the record.", n, what))
	})
	a.Member("GET /app/projects/{id}/checked", "manager", s.checkedPage)
	a.Member("POST /app/projects/{id}/checked/draw", "manager", func(c *ctx) error {
		p, err := s.project(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		n, _ := strconv.Atoi(c.F("n"))
		if n < 1 || n > 500 {
			return userErr("Draw between 1 and 500 items.")
		}
		got, err := s.drawChecks(p, n)
		if err != nil {
			return err
		}
		c.Audit("checked.draw", fmt.Sprintf("project %d: %d", p.id(), got))
		return c.Go(fmt.Sprintf("/app/projects/%d/checked", p.id()), fmt.Sprintf("%d items were drawn at random. Nobody else can see which ones.", got))
	})
	a.Member("POST /app/items/{id}/check", "manager", func(c *ctx) error {
		r, p, err := s.item(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if c.F("remove") == "1" {
			if _, err := a.DB.Run("DELETE FROM checks WHERE item_id=?", r.I("id")); err != nil {
				return err
			}
			c.Audit("checked.remove", r.S("id"))
			return c.Go(fmt.Sprintf("/app/items/%d", r.I("id")), "The item is no longer in the checked set.")
		}
		ans, err := formAnswer(c, p.S, r.S("text"))
		if err != nil {
			return told(err)
		}
		if err := s.check(p, r.I("id"), ans, c.UID()); err != nil {
			return err
		}
		c.Audit("checked.answer", r.S("id"))
		if c.F("next") == "1" {
			return c.Go(fmt.Sprintf("/app/projects/%d/checked", p.id()), "")
		}
		return c.Go(fmt.Sprintf("/app/items/%d", r.I("id")), "The checked answer is saved.")
	})
}

// drawChecks puts random items into the checked set, half of them into each part. Items that are nearly the same share a part,
// and items that stand in a guideline as an example are left out.
func (s *service) drawChecks(p project, n int) (int, error) {
	got := 0
	err := s.tx(func(t store) error {
		shown, err := exampleItems(t, p.id())
		if err != nil {
			return err
		}
		rs, err := t.All("SELECT id,grp FROM items WHERE project_id=?1 AND grp NOT IN (SELECT i.grp FROM checks c JOIN items i ON i.id=c.item_id WHERE c.project_id=?1) ORDER BY id", p.id())
		if err != nil {
			return err
		}
		for i := len(rs) - 1; i > 0; i-- { // shuffled
			j := s.roll(int64(i + 1))
			rs[i], rs[j] = rs[j], rs[i]
		}
		na, nb := t.Int("SELECT COUNT(*) FROM checks WHERE project_id=? AND half='a'", p.id()), t.Int("SELECT COUNT(*) FROM checks WHERE project_id=? AND half='b'", p.id())
		grps := map[int64]bool{}
		for _, r := range rs {
			if got == n || grps[r.I("grp")] || slices.Contains(shown, r.I("id")) {
				continue
			}
			grps[r.I("grp")] = true
			half := "a"
			if na > nb {
				half = "b"
				nb++
			} else {
				na++
			}
			if _, err := t.Insert("checks", Row{"workspace_id": p.ws(), "project_id": p.id(), "item_id": r.I("id"), "half": half, "created_at": s.now()}); err != nil {
				return err
			}
			got++
		}
		return s.unlearn(t, p.id())
	})
	s.nudge()
	return got, err
}

// check stores a checked answer.
func (s *service) check(p project, item int64, answer string, user int64) error {
	defer s.nudge()
	return s.tx(func(t store) error {
		shown, err := exampleItems(t, p.id())
		if err != nil {
			return err
		}
		if slices.Contains(shown, item) {
			return userErr("This item, or one that is nearly the same, stands in a guideline as an example. Everybody has seen its answer, so it cannot be used for checking.")
		}
		old, err := t.One("SELECT id FROM checks WHERE item_id=?", item)
		if err != nil {
			return err
		}
		if old != nil {
			_, err := t.Run("UPDATE checks SET answer=?,user_id=?,answered_at=? WHERE item_id=?", answer, user, s.now(), item)
			return err
		}
		half := "a"
		if g, err := t.One("SELECT c.half FROM checks c JOIN items i ON i.id=c.item_id WHERE i.project_id=?1 AND i.grp=(SELECT grp FROM items WHERE id=?2)", p.id(), item); err != nil {
			return err
		} else if g != nil {
			half = g.S("half")
		} else if d := t.Int("SELECT COALESCE(SUM(CASE half WHEN 'a' THEN 1 ELSE -1 END),0) FROM checks WHERE project_id=?", p.id()); d > 2 || d >= -2 && s.roll(2) == 1 {
			half = "b" // by chance, so that a regular order in a file cannot shape the halves
		}
		if _, err := t.Insert("checks", Row{"workspace_id": p.ws(), "project_id": p.id(), "item_id": item, "half": half, "answer": answer, "user_id": user, "created_at": s.now(), "answered_at": s.now()}); err != nil {
			return err
		}
		return s.unlearn(t, p.id())
	})
}

// unlearn drops a classifier that has seen items which are now checked ones. The next one is built without them.
func (s *service) unlearn(t store, project int64) error {
	_, err := t.Run("DELETE FROM brains WHERE project_id=?1 AND EXISTS(SELECT 1 FROM checks c JOIN items i ON i.id=c.item_id JOIN items o ON o.project_id=i.project_id AND o.grp=i.grp WHERE c.project_id=?1 AND o.status='done' AND o.by_kind IN ('person','decision') AND c.created_at>=(SELECT created_at FROM brains WHERE project_id=?1))", project)
	return err
}

// exampleItems lists the items that stand as examples in any version of the guideline, with their near duplicates.
func exampleItems(t store, project int64) ([]int64, error) {
	gs, err := t.All("SELECT * FROM guides WHERE project_id=?", project)
	if err != nil {
		return nil, err
	}
	eq := map[string]bool{}
	out := []int64{}
	for _, g := range gs {
		for _, e := range readGuide(g).Examples {
			eq[fingerOf(e.Text)] = true
			if e.Item > 0 {
				out = append(out, e.Item)
			}
		}
	}
	for k := range eq {
		if r, err := t.One("SELECT id FROM items WHERE project_id=? AND eq=?", project, k); err != nil {
			return nil, err
		} else if r != nil {
			out = append(out, r.I("id"))
		}
	}
	for _, id := range slices.Clone(out) { // and what is nearly the same
		rs, err := t.All("SELECT id FROM items WHERE project_id=?1 AND grp=(SELECT grp FROM items WHERE id=?2 AND project_id=?1)", project, id)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			out = append(out, r.I("id"))
		}
	}
	return out, nil
}

func (s *service) checkedPage(c *ctx) error {
	p, err := s.project(c.WSID(), c.ID("id"))
	if err != nil {
		return err
	}
	rs, err := s.a.DB.All("SELECT c.*,i.text,i.ref,i.w,i.h,i.status AS state,i.answer AS final FROM checks c JOIN items i ON i.id=c.item_id WHERE c.project_id=? ORDER BY c.answer='' DESC,c.id", p.id())
	if err != nil {
		return err
	}
	var open Row
	a, b, left := 0, 0, 0
	list := []Row{}
	for _, r := range rs {
		if r.S("answer") == "" {
			left++
			if open == nil {
				open = r
			}
			continue
		}
		if r.S("half") == "a" {
			a++
		} else {
			b++
		}
		r["show"], r["fin"] = p.S.Show(r.S("answer"), r.S("text")), p.S.Show(r.S("final"), r.S("text"))
		r["same"] = r.S("state") == "done" && p.S.Same(r.S("answer"), r.S("final"))
		if len(list) < 200 {
			list = append(list, r)
		}
	}
	d := s.tabs(p, "", "checked")
	d["Open"], d["Left"], d["A"], d["B2"], d["Rows"], d["Now"] = open, left, a, b, list, nowOf(p, "")
	d["Uses"] = s.a.DB.Int("SELECT COUNT(*) FROM trials WHERE project_id=? AND half='b' AND status='done'", p.id())
	d["Guide"] = p.Guide.Text
	return c.Render("checked", d)
}

// examples prepares the examples of a guideline for people.
func (s *service) examples(p project, g guide) []Row {
	out := []Row{}
	for _, e := range g.Examples {
		out = append(out, Row{"text": e.Text, "answer": p.S.Show(e.Answer, e.Text), "why": e.Why, "item": e.Item})
	}
	return out
}

func (s *service) peopleRoutes() {
	a := s.a
	a.Member("GET /app/packages", "editor", func(c *ctx) error {
		where, args := "k.workspace_id=?", []any{c.WSID()}
		if !c.Can("manager") {
			where, args = where+" AND k.user_id=?", append(args, c.UID())
		}
		rs, err := a.DB.All("SELECT k.*,p.name AS project,u.name AS person,(SELECT COUNT(*) FROM package_items i WHERE i.package_id=k.id) AS items,"+labelled+" AS made FROM packages k JOIN projects p ON p.id=k.project_id JOIN users u ON u.id=k.user_id WHERE "+where+" ORDER BY k.status='open' DESC,k.id DESC LIMIT 200", args...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["own"] = r.I("user_id") == c.UID()
			n := r.I("made")
			if r.S("status") != "open" {
				n = r.I("counted")
			}
			r["sum"], r["made"] = n*r.I("rate"), n
		}
		d := Row{"Title": "Packages", "Rows": rs, "Sole": s.sole(c.WSID())}
		if c.Can("manager") {
			d["Projects"], _ = a.DB.All("SELECT id,name FROM projects WHERE workspace_id=? AND status='active' ORDER BY name", c.WSID())
			d["People"], _ = a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' ORDER BY u.name", c.WSID())
		}
		return c.Render("packages", d)
	})
	a.Member("POST /app/packages", "manager", func(c *ctx) error {
		pid, _ := strconv.ParseInt(c.F("project"), 10, 64)
		p, err := s.project(c.WSID(), pid)
		if err != nil {
			return userErr("Choose a project.")
		}
		uid, _ := strconv.ParseInt(c.F("person"), 10, 64)
		m, err := a.DB.One("SELECT role FROM members WHERE workspace_id=? AND user_id=?", c.WSID(), uid)
		if err != nil {
			return err
		}
		if m == nil || m.S("role") == "viewer" {
			return userErr("Choose a person who may label.")
		}
		n, _ := strconv.Atoi(c.F("n"))
		if n < 1 || n > 2000 {
			return userErr("A package holds between 1 and 2,000 items.")
		}
		due := c.F("due")
		if due != "" && !isDate(due) {
			return userErr("The last day has to be a date.")
		}
		rate := p.I("pay")
		if v := c.F("rate"); v != "" {
			x, _, err := scheme.Decimal(v)
			if err != nil || x.Sign() < 0 {
				return userErr("Write the pay as an amount such as 0.05.")
			}
			f, _ := x.Float64()
			if rate = int64(f*100 + .5); rate > 100000 {
				return userErr("The pay for one item is too high.")
			}
		}
		name := c.F("name")
		if name == "" {
			name = p.S0("name")
		}
		var id int64
		got := 0
		if err := s.tx(func(t store) error {
			known := ""
			if m.S("role") != "editor" {
				known = " AND i.id NOT IN (SELECT item_id FROM checks)"
			}
			rs, err := t.All(`SELECT i.id FROM items i WHERE i.project_id=?1 AND i.status='open' AND i.ask<>1 AND i.todo=0`+known+`
				AND NOT EXISTS(SELECT 1 FROM labels l WHERE l.item_id=i.id AND l.kind='person' AND l.user_id=?2 AND l.status='live')
				AND NOT EXISTS(SELECT 1 FROM package_items x JOIN packages k ON k.id=x.package_id AND k.status='open' WHERE x.item_id=i.id AND k.user_id=?2)
				AND (SELECT COUNT(DISTINCT u) FROM (SELECT user_id AS u FROM labels WHERE item_id=i.id AND kind='person' AND status='live' UNION SELECT k.user_id FROM package_items x JOIN packages k ON k.id=x.package_id AND k.status='open' WHERE x.item_id=i.id))<?4
				ORDER BY i.score DESC,i.draw LIMIT ?3`, p.id(), uid, n, p.need())
			if err != nil {
				return err
			}
			if got = len(rs); got == 0 {
				return userErr("There are no open items for this person in the project.")
			}
			if id, err = t.Insert("packages", Row{"workspace_id": c.WSID(), "project_id": p.id(), "user_id": uid, "name": platform.Trunc(80, name), "rate": rate, "due": due, "made_by": c.UID(), "created_at": s.now()}); err != nil {
				return err
			}
			for _, r := range rs {
				if _, err := t.Run("INSERT INTO package_items(package_id,item_id) VALUES(?,?)", id, r.I("id")); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		c.Audit("package.create", strconv.FormatInt(id, 10))
		a.Notify(uid, fmt.Sprintf("You have a package of %d items: %s", got, platform.Trunc(60, name)), "/app/packages")
		return c.Go("/app/packages", fmt.Sprintf("The package has %d items.", got))
	})
	a.Member("POST /app/packages/{id}/end", "manager", func(c *ctx) error {
		do := c.F("do")
		if do != "approved" && do != "closed" {
			return userErr("Choose what to do.")
		}
		return done(c, s.tx(func(t store) error {
			k, err := t.One("SELECT k.*,"+labelled+" AS made FROM packages k WHERE k.id=? AND k.workspace_id=?", c.ID("id"), c.WSID())
			if err != nil {
				return err
			}
			if k == nil {
				return platform.ErrNotFound
			}
			if k.S("status") != "open" {
				return userErr("The package has already ended.")
			}
			if do == "approved" && k.I("user_id") == c.UID() && !s.sole(c.WSID()) {
				return userErr("Nobody approves their own work. Ask another manager.")
			}
			_, err = t.Run("UPDATE packages SET status=?,counted=?,by_id=?,decided_at=? WHERE id=?", do, k.I("made"), c.UID(), s.now(), k.I("id"))
			return err
		}), "/app/packages", map[string]string{"approved": "Approved. The amount is a record; nothing was paid out.", "closed": "Closed. Unfinished items go back to everybody."}[do], "package."+do)
	})
	a.Member("GET /app/people", "editor", s.peoplePage)
}

func done(c *ctx, err error, to, msg, audit string) error {
	if err != nil {
		return err
	}
	c.Audit(audit, c.R.PathValue("id"))
	return c.Go(to, msg)
}

func isDate(s string) bool {
	return len(s) == 10 && s[4] == '-' && s[7] == '-' && strings.Trim(s, "0123456789-") == ""
}
