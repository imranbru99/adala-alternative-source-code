package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	mrand "math/rand/v2"
	"strings"
	"time"

	"github.com/imranbru99/adala-alternative-source-code/internal/intake"
	"github.com/imranbru99/adala-alternative-source-code/internal/learn"
	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

const day = 86400

// play writes the past of the demo. Everything goes through the same functions as real work, on a clock that starts six weeks
// ago, so all figures are the real thing. Only the ferry company and its passengers are invented.
type play struct {
	s     *service
	ws    int64
	clock int64
	who   map[string]int64
	dice  *mrand.Rand
	err   error
}

func (d *play) fail(err error) bool {
	if d.err == nil && err != nil {
		d.err = err
	}
	return d.err != nil
}

func (d *play) pick(xs []string) string { return xs[d.dice.IntN(len(xs))] }

func (d *play) project(id int64) project {
	p, err := d.s.project(d.ws, id)
	d.fail(err)
	return p
}

func (d *play) make(r Row, g guide) int64 {
	for k, v := range (Row{"workspace_id": d.ws, "created_by": d.who["manager"], "created_at": d.clock, "updated_at": d.clock, "status": "active", "medium": "text", "labels": "", "people": 2, "sure": 90, "share": 10, "alone": "nobody"}) {
		if _, ok := r[k]; !ok {
			r[k] = v
		}
	}
	id, err := d.s.a.DB.Insert("projects", r)
	if d.fail(err) {
		return 0
	}
	v, err := d.s.firstGuide(id, d.who["manager"])
	if d.fail(err) {
		return 0
	}
	if g.Text != "" {
		_, err = d.s.a.DB.Run("UPDATE guides SET text=?,rules=?,examples=? WHERE id=?", g.Text, scheme.Enc(g.Rules), scheme.Enc(g.Examples), v)
		d.fail(err)
	}
	return id
}

func (d *play) add(id int64, in []thing) []int64 {
	if d.err != nil {
		return nil
	}
	rep, err := d.s.add(d.project(id), in, "file", d.who["manager"])
	d.fail(err)
	d.s.placeAll()
	return rep.Added
}

func (d *play) label(id, item int64, who string, answer, why string) {
	if d.err != nil {
		return
	}
	p := d.project(id)
	if d.err == nil {
		_, err := d.s.give(p, item, d.who[who], p.Guide.ID, answer, why, int64(2200+d.dice.IntN(9000)))
		d.fail(err)
	}
	d.clock += int64(20 + d.dice.IntN(60))
}

func (d *play) decide(id int64, answers func(Row) (string, string)) {
	rs, err := d.s.a.DB.All("SELECT * FROM items WHERE project_id=? AND status='doubt' ORDER BY id", id)
	if d.fail(err) {
		return
	}
	p := d.project(id)
	for _, r := range rs {
		a, why := answers(r)
		if a == "" {
			continue
		}
		d.fail(d.s.tx(func(t store) error {
			if _, err := t.Insert("labels", Row{"workspace_id": d.ws, "project_id": id, "item_id": r.I("id"), "kind": "decision", "user_id": d.who["owner"], "guide_id": p.Guide.ID, "answer": a, "why": why, "late": 1, "created_at": d.clock}); err != nil {
				return err
			}
			return d.s.settle(t, p, r.I("id"))
		}))
	}
}

type letter struct{ text, label, second string }

// letters invents messages of passengers with the label that a careful reader would give, and the one a hurried reader might.
func (d *play) letters(n int) []letter {
	port, ship := []string{"Holmsund", "Vargö", "Ekna", "Sandhamn", "Lunna"}, []string{"Tern", "Fulmar", "Eider"}
	when := []string{"on Monday", "last Friday", "yesterday", "this morning", "on Sunday evening", "two weeks ago", "in the storm on Tuesday"}
	open := []string{"", "", "Hello, ", "Good morning. ", "Dear team, ", "Hi there! "}
	end := []string{"", "", " Greetings, Mira", " Kind regards, J. Holt", " Regards, the Okafor family", " Best, Tomasz", " Sent from the pier."}
	say := map[string][]string{
		"praise":         {"the crew of the %[2]s was wonderful %[3]s and even found a blanket for my grandmother.", "what a smooth crossing to %[1]s %[3]s! The cinnamon buns are the best on the coast.", "thank you for waiting three minutes for our late bus at %[1]s.", "thanks to the deckhand on the %[2]s who carried my cello %[3]s.", "I travel with you every week and the new seats on the %[2]s are lovely.", "thank you, the captain let our daughter ring the bell %[3]s. She still talks about it."},
		"complaint":      {"the %[2]s left %[1]s forty minutes late %[3]s and nobody told us why.", "the toilets on the %[2]s were dirty %[3]s, for the second time this month.", "your machine at %[1]s took my money %[3]s and gave no ticket.", "the heating on the %[2]s did not work and the crew shrugged.", "a crew member on the %[2]s was very rude to my father %[3]s.", "the announcement at %[1]s was wrong and we missed the last boat %[3]s."},
		"question":       {"can I bring a bicycle trailer on the %[2]s to %[1]s?", "is there a boat from %[1]s after eight in the evening?", "do dogs need a ticket for the crossing to %[1]s?", "where can I charge an electric car near the pier in %[1]s?", "does the student discount also count for the %[2]s?", "how early do we have to be at %[1]s with a camper van?"},
		"lost item":      {"I left a green rucksack on the %[2]s %[3]s, upper deck, left side.", "has anybody found a child's glasses with a red frame on the boat to %[1]s %[3]s?", "my umbrella with a wooden handle stayed on the %[2]s %[3]s.", "I am missing my keys since the crossing to %[1]s %[3]s. There is a small cork ball on them."},
		"booking change": {"please move our four tickets to %[1]s from the 9:40 to the 13:10 boat.", "we need to cancel the car place on the %[2]s, booked %[3]s.", "please add one more child to our booking for %[1]s.", "our group is now eleven instead of nine for the trip to %[1]s, please change the booking."},
	}
	tricky := []letter{
		{"thank you for the trip to %[1]s, but the deposit for the bicycle has not come back since %[3]s.", "complaint", "praise"},
		{"thanks for the reply. The deposit of 20 for the key on the %[2]s is still missing.", "complaint", "praise"},
		{"the crew was lovely, still, we stood in the rain at %[1]s for an hour %[3]s.", "complaint", "praise"},
		{"could somebody finally repair the lamp on the pier in %[1]s?", "complaint", "question"},
		{"can I change my ticket to %[1]s to another day, and what does it cost?", "booking change", "question"},
		{"did anybody hand in a grey scarf %[3]s? It was on the %[2]s.", "lost item", "question"},
	}
	order := []string{"complaint", "question", "praise", "complaint", "lost item", "question", "booking change", "praise", "complaint"}
	out := []letter{}
	for i := range n {
		l := letter{}
		if i%5 == 3 {
			l = tricky[(i/5)%len(tricky)]
		} else {
			l.label = order[d.dice.IntN(len(order))]
			l.text = d.pick(say[l.label])
		}
		t := strings.NewReplacer("%[1]s", d.pick(port), "%[2]s", d.pick(ship), "%[3]s", d.pick(when)).Replace(l.text)
		o := d.pick(open)
		if !strings.HasSuffix(o, ", ") {
			t = upper(t)
		}
		l.text = o + t + d.pick(end)
		out = append(out, l)
	}
	return out
}

// Seed fills the demo workspace with the work of the invented ferry company Skerry Line and starts the background work.
func Seed(a *platform.App, ws, owner int64) error {
	s := theService
	if s == nil {
		s = newService(nil, a)
	}
	if err := seedAt(s, ws, owner, platform.Now()); err != nil {
		return err
	}
	if theService != nil {
		time.AfterFunc(2*time.Second, s.loop) // the server has put its settings back in place by then
	}
	return nil
}

func seedAt(s *service, ws, owner, now int64) error {
	d := &play{s: s, ws: ws, clock: now - 42*day, who: map[string]int64{"owner": owner}, dice: mrand.New(mrand.NewPCG(21, 5))}
	for _, r := range []string{"manager", "editor"} {
		d.who[r] = s.a.DB.Int("SELECT user_id FROM members WHERE workspace_id=? AND role=?", ws, r)
	}
	for _, n := range []string{"Samir", "Tove"} {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		id, err := s.a.CreateUser(n+" Labeller", strings.ToLower(n)+"@demo.test", hex.EncodeToString(b), "user")
		if err != nil {
			return err
		}
		if err := s.a.AddMember(ws, id, "editor"); err != nil {
			return err
		}
		d.who[strings.ToLower(n)] = id
	}
	real, roll := s.now, s.roll
	s.roll = d.dice.Int64N
	s.now, s.quiet = func() int64 { return d.clock }, true
	defer func() { s.now, s.roll, s.quiet = real, roll, false }()
	d.messages(now)
	d.urgency(now)
	d.notes(now)
	d.pictures(now)
	if d.err != nil {
		return fmt.Errorf("demo: %w", d.err)
	}
	p := s.a.DB.Int("SELECT id FROM projects WHERE workspace_id=? ORDER BY id LIMIT 1", ws)
	if _, err := s.a.DB.Insert("receivers", Row{"workspace_id": ws, "created_by": owner, "created_at": now - 5*day, "updated_at": now - 5*day, "name": "Help desk", "project": p, "url": "https://desk.skerry-line.example/labels", "secret": s.a.Seal("demo-secret-for-signatures"), "status": "paused"}); err != nil {
		return err
	}
	_, err := s.a.DB.Insert("posts", Row{"slug": "what-a-label-means-changes", "title": "What a label means changes", "summary": "The word stays the same and its meaning moves. A version number next to each label costs nothing and saves the data.", "published": 1, "created_at": now - 19*day, "body": `In March, “complaint” meant that somebody was angry. In May the team decided that a broken lamp is a complaint too, however politely it is reported. In September a colleague counts complaints and finds that they have doubled since spring.

Nothing doubled. The word stayed and its meaning moved.

This happens in every labelling project, and it should. People read real items and learn what the first page of rules forgot. The trouble starts when the change is agreed over coffee and nobody writes down the day.

The remedy is small. Give the guideline a number. Raise it with every change of meaning. Store the number with each label. Now the colleague can count within one version, or compare two, or decide to label the old items again.

Two habits help. Change one thing at a time, so that a jump in the counts has one possible cause. And let somebody approve the change who did not write it. They will ask what happens to items that were nearly complaints, and that question belongs into the next example.`})
	return err
}

func (d *play) messages(now int64) {
	rules := []scheme.Rule{
		{Name: "says thank you", Any: []string{"thank you", "thanks"}, Answer: "praise"},
		{Name: "left on board", Any: []string{"I left", "stayed on", "I am missing", "anybody found"}, Answer: "lost item"},
		{Name: "tickets to change", Any: []string{"please move", "please add", "cancel", "please change"}, Answer: "booking change"},
	}
	text := "Read the whole message and ask: **what does the writer want from us?** Give the one label that decides who has to answer.\n\n- **praise**: they are content and need nothing.\n- **complaint**: something went wrong, however politely they say it.\n- **question**: they need to know something.\n- **lost item**: they look for a thing that stayed on board or on the pier.\n- **booking change**: they want a booking to be different."
	id := d.make(Row{"name": "Passenger messages", "question": "What does the writer want from us?", "kind": "one", "labels": "praise = content, needs nothing\ncomplaint = something went wrong\nquestion = needs to know something\nlost item = looks for a thing\nbooking change = wants a booking to be different", "alone": aloneNames[2], "sure": 90, "share": 20, "pay": 6}, guide{Text: text, Rules: rules, Examples: []Example{
		{Text: "The coffee was cold, the view was not. We will be back!", Answer: scheme.Enc("praise"), Why: "The cold coffee is a joke. They are content."},
		{Text: "The gate opened late again. No need to answer.", Answer: scheme.Enc("complaint"), Why: "Something went wrong, even if they do not want an answer."},
	}})
	if d.err != nil {
		return
	}
	truth := map[int64]letter{}
	all := d.letters(330)
	people := []string{"editor", "samir", "tove"}
	slip := map[string]int{"editor": 5, "samir": 9, "tove": 14}
	work := func(items []int64) {
		for i, it := range items {
			l := truth[it]
			for k := range 2 {
				r, err := d.s.a.DB.One("SELECT status FROM items WHERE id=?", it)
				if d.fail(err) || r.S("status") == "done" && k == 0 {
					break
				}
				who, a := people[(i+k)%3], l.label
				if l.second != "" && d.dice.IntN(100) < 4*slip[who] || d.dice.IntN(100) < slip[who]/4 {
					if a = l.second; a == "" {
						a = d.pick([]string{"question", "complaint"})
					}
				}
				d.label(id, it, who, scheme.Enc(a), "")
			}
		}
	}
	settleDoubts := func() {
		d.decide(id, func(r Row) (string, string) {
			l := truth[r.I("id")]
			return scheme.Enc(l.label), map[string]string{"complaint": "Something went wrong, so it is a complaint, however friendly the first words are.", "lost item": "They look for a thing. The question mark is only polite.", "booking change": "They want the booking to be different; the price is a detail."}[l.label]
		})
	}
	for w := range 6 {
		d.clock = max(d.clock, now-int64(42-w*7)*day)
		in, ls := []thing{}, all[w*55:(w+1)*55]
		for i, l := range ls {
			in = append(in, thing{Record: intake.Record{Line: i + 1, Ref: fmt.Sprintf("SK-%05d", 20411+w*55+i), Text: l.text, More: map[string]string{"channel": d.pick([]string{"web form", "mail", "app"})}}})
		}
		added := d.add(id, in)
		if d.err != nil {
			return
		}
		rs, err := d.s.a.DB.All("SELECT id,text FROM items WHERE project_id=?", id)
		if d.fail(err) {
			return
		}
		for _, r := range rs {
			for _, l := range ls {
				if l.text == r.S("text") {
					truth[r.I("id")] = l
				}
			}
		}
		if w == 1 { // the checked set comes from the first two weeks
			_, err := d.s.drawChecks(d.project(id), 60)
			d.fail(err)
			ks, err := d.s.a.DB.All("SELECT item_id FROM checks WHERE project_id=?", id)
			d.fail(err)
			for _, k := range ks {
				d.fail(d.s.check(d.project(id), k.I("item_id"), scheme.Enc(truth[k.I("item_id")].label), d.who["manager"]))
			}
		}
		if w == 5 {
			added = added[:min(len(added), 22)]
		}
		work(added)
		if w < 5 {
			settleDoubts()
		}
		if w == 1 { // the second version, written by an editor
			d.version(id, "editor", text+"\n\nIf a friendly message also names a problem, it is a **complaint**. If a question is about a thing that got lost, it is a **lost item**.", nil, "Friendly messages with a problem are complaints")
		}
		if w > 0 && w < 5 {
			_, err := d.s.train(d.project(id))
			d.fail(err)
			d.s.placeAll()
		}
	}
	// a proposal from the grouped mistakes, tried on both halves
	d.proposal(id)
	// packages
	for _, k := range []Row{{"name": "June messages, part 1", "user_id": d.who["samir"], "status": "approved", "counted": 40, "by_id": d.who["owner"], "decided_at": now - 9*day, "created_at": now - 20*day, "due": ""}, {"name": "Newest messages", "user_id": d.who["editor"], "status": "open", "created_at": now - day, "due": ""}} {
		k["name"] = strings.Replace(k.S("name"), "June messages", "Passenger messages", 1)
		k["workspace_id"], k["project_id"], k["rate"], k["made_by"] = d.ws, id, 6, d.who["manager"]
		pk, err := d.s.a.DB.Insert("packages", k)
		if d.fail(err) {
			return
		}
		q := "INSERT INTO package_items(package_id,item_id) SELECT ?,item_id FROM labels WHERE project_id=? AND user_id=? AND kind='person' AND status='live' ORDER BY id LIMIT 40"
		if k.S("status") == "open" {
			q = "INSERT INTO package_items(package_id,item_id) SELECT ?1,i.id FROM items i WHERE i.project_id=?2 AND i.status='open' AND NOT EXISTS(SELECT 1 FROM labels l WHERE l.item_id=i.id AND l.user_id=?3) ORDER BY i.id LIMIT 12"
		}
		_, err = d.s.a.DB.Run(q, pk, id, k["user_id"])
		d.fail(err)
	}
}

// version writes a new version as one person and lets another accept it.
func (d *play) version(id int64, author, text string, rules []scheme.Rule, note string) {
	if d.err != nil {
		return
	}
	p := d.project(id)
	g := p.Guide
	g.Text = text
	if rules != nil {
		g.Rules = rules
	}
	var v int64
	if d.fail(d.s.tx(func(t store) (err error) {
		if v, err = d.s.draft(t, p, g, d.who[author], "person", note); err != nil {
			return err
		}
		_, err = t.Run("UPDATE guides SET status='waiting' WHERE id=?", v)
		return err
	})) {
		return
	}
	r, err := d.s.a.DB.One("SELECT * FROM guides WHERE id=?", v)
	if !d.fail(err) {
		d.fail(d.s.accept(p, r, d.who["manager"]))
		d.s.placeAll()
	}
}

func (d *play) proposal(id int64) {
	if d.err != nil {
		return
	}
	p := d.project(id)
	_, cases, _, err := d.s.mistakes(p)
	if d.fail(err) {
		return
	}
	g, note := p.Guide, []string{}
	for _, x := range learn.Ideas(cases, 5) {
		g.Rules = append([]scheme.Rule{{Name: "learned: " + x.Words[0], Any: x.Words, Answer: x.Answer}}, g.Rules...)
		note = append(note, "“"+x.Words[0]+"” means "+x.Answer)
		if len(note) == 2 {
			break
		}
	}
	if len(note) == 0 {
		d.fail(fmt.Errorf("no proposal"))
		return
	}
	var v int64
	d.fail(d.s.tx(func(t store) (err error) {
		v, err = d.s.draft(t, p, g, 0, "rules", strings.Join(note, "; "))
		return err
	}))
	for _, h := range []string{"a", "b"} {
		t, err := d.s.a.DB.Insert("trials", Row{"workspace_id": d.ws, "project_id": id, "guide_id": v, "guide_rev": 1, "base_id": p.Guide.ID, "half": h, "status": "running", "user_id": d.who["manager"], "created_at": d.clock})
		if d.fail(err) {
			return
		}
		r, err := d.s.a.DB.One("SELECT * FROM trials WHERE id=?", t)
		if !d.fail(err) {
			d.s.runTrial(r)
		}
	}
	_, err = d.s.a.DB.Run("UPDATE guides SET status='waiting' WHERE id=?", v)
	d.fail(err)
}

// practice is the stand-in for a language model in the demo: a few words and a number. Its labels say so.
const practice = "practice stand-in (word rules, no language model)"

func (d *play) urgency(now int64) {
	if d.err != nil {
		return
	}
	d.clock = now - 16*day
	id := d.make(Row{"name": "How urgent is it?", "question": "How soon does somebody have to act, from 1 to 5?", "kind": "number", "low": "1", "high": "5", "distance": "0.5", "alone": aloneNames[3], "share": 30, "people": 1, "use_model": 1, "price": 60, "budget": 500, "pay": 4}, guide{Text: "Imagine that nobody reads the message before tomorrow evening. **How bad would that be?**\n\n- **1**: nothing happens\n- **3**: somebody is annoyed or loses a little money\n- **5**: somebody is stranded, hurt or in danger\n\nHalf steps are allowed.", Rules: []scheme.Rule{{Name: "somebody is stranded", Any: []string{"stranded", "missed the last boat"}, Answer: "5"}, {Name: "a gate or lamp is broken", Any: []string{"lamp", "railing"}, Answer: "4"}}})
	texts := map[string]string{}
	in := []thing{}
	for i, l := range d.letters(520)[330:] { // other messages than in the first project
		if len(in) == 90 {
			break
		}
		v := map[string]string{"praise": "1", "complaint": "3", "question": "2", "lost item": "2.5", "booking change": "2.5"}[l.label]
		if strings.Contains(l.text, "missed the last boat") {
			v = "5"
		} else if strings.Contains(l.text, "lamp") {
			v = "4"
		} else if strings.Contains(l.text, "rude") || strings.Contains(l.text, "took my money") {
			v = "3.5"
		}
		texts[l.text] = v
		in = append(in, thing{Record: intake.Record{Line: i + 1, Text: l.text}})
	}
	ids := d.add(id, in)
	p := d.project(id)
	for i, it := range ids {
		r, err := d.s.a.DB.One("SELECT * FROM items WHERE id=?", it)
		if d.fail(err) {
			return
		}
		v := texts[r.S("text")]
		if r.S("status") != "done" { // the stand-in reads a few words only, so it is wrong now and then
			say, why := "2", "no word that sounds urgent"
			for _, w := range []struct{ w, v, why string }{{"late", "3", "speaks of a delay"}, {"left", "2.5", "something was left behind"}, {"dirty", "3", "speaks of dirt"}, {"thank", "1", "says thank you"}, {"lovely", "1", "sounds content"}, {"wonderful", "1", "sounds content"}, {"rude", "3.5", "speaks of rudeness"}, {"change", "2.5", "wants a change"}, {"please", "2.5", "asks for something"}} {
				if strings.Contains(strings.ToLower(r.S("text")), w.w) {
					say, why = w.v, w.why
					break
				}
			}
			d.fail(d.s.tx(func(t store) error {
				if _, err := t.Insert("labels", Row{"workspace_id": d.ws, "project_id": id, "item_id": it, "kind": "model", "guide_id": p.Guide.ID, "answer": scheme.Enc(say), "why": why, "source": practice, "created_at": d.clock}); err != nil {
					return err
				}
				return d.s.settle(t, p, it)
			}))
		}
		if r.I("people") == 1 && i < 74 {
			d.label(id, it, []string{"editor", "tove"}[i%2], scheme.Enc(v), "")
		}
	}
	n := 0
	d.decide(id, func(r Row) (string, string) {
		if n++; n > 6 && n%2 == 0 {
			return "", ""
		}
		return scheme.Enc(texts[r.S("text")]), "Judged by what happens until tomorrow evening."
	})
}

func (d *play) notes(now int64) {
	if d.err != nil {
		return
	}
	d.clock = now - 8*day
	id := d.make(Row{"name": "Deck log: ships, ports, times", "question": "Which ships, ports and times does the note name?", "kind": "place", "labels": "ship = name of one of our ships\nport = name of a port or pier\ntime = time of day", "mask": 1, "share": 100}, guide{Text: "Mark every **ship**, every **port** and every **time of day**. Mark the name only, without “the” or “at”. A port that is only part of a person's name is not marked.", Rules: []scheme.Rule{{Name: "our ships", Any: []string{"Tern", "Fulmar", "Eider"}, Answer: "ship"}, {Name: "clock times", Pattern: `\b\d{1,2}:\d{2}\b`, Answer: "time"}}, Examples: nil})
	log := []string{
		"Tern left Holmsund at 7:40, calm sea, 112 passengers 👍",
		"Fulmar waits at Vargö, engine check until 11:15",
		"Swell off Ekna. Eider turned back to Lunna at 16:05.",
		"Lost scarf handed in on the Tern, owner: mira.h@mail.example",
		"Gate in Sandhamn stuck again at 9:20, crew of the Fulmar opened it by hand",
		"Late bus, Eider left Lunna at 18:32 instead of 18:25",
		"Medical call on the Tern near Ekna at 13:48, everybody is well ❤️",
		"Vargö pier lamp out. Captain Ekna Berg informed at 21:10.",
		"Fuel taken in Holmsund, Eider back in service from 12:00",
		"مسافر على متن Fulmar يسأل عن Vargö الساعة 10:30",
		"Two bicycles too many for the Tern at Sandhamn, next boat 14:55",
		"Fog. Fulmar and Eider stay in Lunna until 8:00.",
	}
	ids := d.add(id, texts(log))
	p := d.project(id)
	mark := func(t string, full bool) string {
		out := []scheme.Span{}
		rs := []rune(t)
		for _, w := range []struct{ w, l string }{{"Tern", "ship"}, {"Fulmar", "ship"}, {"Eider", "ship"}, {"Holmsund", "port"}, {"Vargö", "port"}, {"Ekna", "port"}, {"Sandhamn", "port"}, {"Lunna", "port"}} {
			n := []rune(w.w)
			for i := 0; i+len(n) <= len(rs); i++ {
				if string(rs[i:i+len(n)]) == w.w && (!full || !strings.HasPrefix(string(rs[i:]), "Ekna Berg")) {
					out = append(out, scheme.Span{Start: i, End: i + len(n), Label: w.l})
				}
			}
		}
		if h, ok := p.S.Apply(p.Guide.Rules[1:], t); ok {
			out = append(out, scheme.Spans(h.Answer)...)
		}
		a, err := p.S.Read(scheme.Enc(out), t)
		d.fail(err)
		return a
	}
	for i, it := range ids {
		r, err := d.s.a.DB.One("SELECT text FROM items WHERE id=?", it)
		if d.fail(err) || i >= 9 {
			return
		}
		d.label(id, it, "samir", mark(r.S("text"), true), "")
		d.label(id, it, "editor", mark(r.S("text"), i%5 != 2), "")
	}
}

func (d *play) pictures(now int64) {
	if d.err != nil {
		return
	}
	d.clock = now - 4*day
	id := d.make(Row{"name": "Harbour camera", "question": "Where are boats and buoys?", "medium": "picture", "kind": "box", "labels": "boat = anything with a hull, also half hidden\nbuoy = floating marks", "share": 100}, guide{Text: "Draw a box around every **boat** and every **buoy**. The box touches the outermost parts, with mast and sail. Leave out reflections in the water."})
	in, boxes := []thing{}, map[string][]scheme.Rect{}
	for i := range 6 {
		b, rs := scene(d.dice, i)
		pic, err := intake.ReadPicture(b)
		if d.fail(err) {
			return
		}
		ref := fmt.Sprintf("camera-2-%03d.jpg", 118+i*7)
		boxes[ref] = rs
		in = append(in, thing{Record: intake.Record{Line: i + 1, Ref: ref}, pic: &pic})
	}
	p := d.project(id)
	for i, it := range d.add(id, in) {
		if i >= 4 {
			break
		}
		r, err := d.s.a.DB.One("SELECT ref FROM items WHERE id=?", it)
		if d.fail(err) {
			return
		}
		for _, who := range []string{"editor", "samir"} {
			rs := []scheme.Rect{}
			for k, b := range boxes[r.S("ref")] {
				if who == "samir" && i == 3 && k == 0 {
					continue // one box was forgotten, so somebody has to decide
				}
				b.X, b.Y = max(0, b.X+d.dice.IntN(60)-30), max(0, b.Y+d.dice.IntN(60)-30)
				b.W, b.H = min(b.W, 10000-b.X), min(b.H, 10000-b.Y)
				rs = append(rs, b)
			}
			a, err := p.S.Read(scheme.Enc(rs), "")
			if d.fail(err) {
				return
			}
			d.label(id, it, who, a, "")
		}
	}
}

// scene paints a harbour with a few boats and buoys, and returns where they are.
func scene(r *mrand.Rand, n int) ([]byte, []scheme.Rect) {
	const w, h = 960, 600
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	sky := [][2]color.RGBA{{{232, 214, 205, 255}, {188, 200, 214, 255}}, {{205, 222, 232, 255}, {150, 186, 208, 255}}, {{240, 200, 170, 255}, {150, 140, 170, 255}}}[n%3]
	mix := func(a, b color.RGBA, t float64) color.RGBA {
		f := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t) }
		return color.RGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
	}
	line := 230
	for y := range h {
		for x := range w {
			if y < line {
				m.SetRGBA(x, y, mix(sky[1], sky[0], float64(y)/float64(line)))
				continue
			}
			t := float64(y-line) / float64(h-line)
			c := mix(color.RGBA{120, 150, 160, 255}, color.RGBA{38, 66, 84, 255}, t)
			if math.Sin(float64(x)/(14+40*t)+math.Sin(float64(y)/7)*2+float64(n)) > .93 {
				c = mix(c, color.RGBA{230, 236, 236, 255}, .25)
			}
			m.SetRGBA(x, y, c)
		}
	}
	for x := range w { // far islands
		top := line - int(26+14*math.Sin(float64(x)/90+float64(n))+8*math.Sin(float64(x)/31))
		for y := top; y < line; y++ {
			m.SetRGBA(x, y, color.RGBA{92, 106, 112, 255})
		}
	}
	fill := func(x0, y0, x1, y1 int, c color.RGBA, in func(x, y int) bool) {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				if in == nil || in(x, y) {
					m.SetRGBA(x, y, c)
				}
			}
		}
	}
	out := []scheme.Rect{}
	add := func(x0, y0, x1, y1 int, l string) {
		out = append(out, scheme.Rect{X: x0 * 10000 / w, Y: y0 * 10000 / h, W: (x1 - x0) * 10000 / w, H: (y1 - y0) * 10000 / h, Label: l})
	}
	hulls := []color.RGBA{{122, 42, 99, 255}, {236, 232, 224, 255}, {176, 62, 48, 255}, {44, 74, 62, 255}}
	for i := range 2 + n%2 {
		k := 70 + r.IntN(60)
		x, y := 60+i*300+r.IntN(90), 300+r.IntN(170)
		c := hulls[(i+n)%len(hulls)]
		fill(x, y, x+2*k, y+k/2, c, func(px, py int) bool { e := (py - y) * 2 / 3; return px >= x+e && px <= x+2*k-e }) // hull
		if (i+n)%2 == 0 {
			fill(x+k-3, y-2*k, x+k+3, y, color.RGBA{70, 56, 48, 255}, nil)
			fill(x+k+6, y-2*k, x+2*k, y-8, color.RGBA{248, 244, 236, 255}, func(px, py int) bool { return (px-x-k-6)*2 <= (py-y+2*k)*9/10 })
			add(x, y-2*k, x+2*k, y+k/2, "boat")
		} else {
			fill(x+k/2, y-k/2, x+3*k/2, y, color.RGBA{250, 248, 244, 255}, nil)
			for q := range 3 {
				fill(x+k/2+10+q*k/4, y-k/3, x+k/2+22+q*k/4, y-k/8, color.RGBA{70, 100, 120, 255}, nil)
			}
			add(x, y-k/2, x+2*k, y+k/2, "boat")
		}
	}
	for i := range 1 + (n+1)%3 {
		x, y, k := 150+i*260+r.IntN(140), 500+r.IntN(60), 13+r.IntN(6)
		fill(x-k, y-k, x+k, y+k, color.RGBA{222, 92, 40, 255}, func(px, py int) bool { return (px-x)*(px-x)+(py-y)*(py-y) <= k*k })
		fill(x-3, y-2*k, x+3, y-k+3, color.RGBA{60, 50, 50, 255}, nil)
		add(x-k, y-2*k, x+k, y+k, "buoy")
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: 90})
	return b.Bytes(), out
}
