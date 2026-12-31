package app

import "testing"

// The demo is the same every time, and shows what the pages are about.
func TestDemo(t *testing.T) {
	b := newBench(t)
	s := newService(b.ctx, b.a)
	if err := seedAt(s, b.ws, b.who["owner"], 1798700000); err != nil {
		t.Fatal(err)
	}
	r, _ := b.a.DB.One("SELECT g.*,(SELECT COUNT(*) FROM trials WHERE guide_id=g.id AND status='done') AS trials FROM guides g WHERE status='waiting'")
	n, gain, loss := s.gains(b.a.DB.Int("SELECT id FROM trials WHERE half='a'"))
	n2, gain2, loss2 := s.gains(b.a.DB.Int("SELECT id FROM trials WHERE half='b'"))
	t.Log(r.S("note"), "| first half", n, gain, loss, "| second half", n2, gain2, loss2)
	if r.I("trials") != 2 || gain <= loss || gain2 < loss2 || !s.confirmed(r) {
		t.Error("the proposal of the demo is not convincing")
	}
	for q, least := range map[string]int64{"SELECT COUNT(*) FROM items WHERE by_kind='rule'": 40, "SELECT COUNT(*) FROM items WHERE by_kind='classifier'": 30, "SELECT COUNT(*) FROM items WHERE by_kind='model'": 30, "SELECT COUNT(*) FROM items WHERE by_kind='person'": 80, "SELECT COUNT(*) FROM items WHERE by_kind='decision'": 8, "SELECT COUNT(*) FROM items WHERE status='doubt'": 3, "SELECT COUNT(*) FROM items WHERE status='open'": 8} {
		if got := b.a.DB.Int(q); got < least {
			t.Errorf("%s: %d", q, got)
		}
	}
	if b.a.DB.Int("SELECT COUNT(*) FROM labels WHERE kind='model' AND source<>?", practice) != 0 {
		t.Error("an answer of the stand-in is not marked")
	}
	if b.a.DB.Int("SELECT COUNT(*) FROM requests") != 0 || b.models.Load() != 0 {
		t.Error("the demo asked a model")
	}
}
