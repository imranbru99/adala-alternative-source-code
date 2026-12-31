package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
	"github.com/imranbru99/adala-alternative-source-code/web"
)

// bench is a workspace with one person per role, a second editor, a stranger, and a pretended model service.
type bench struct {
	t      *testing.T
	a      *platform.App
	s      *service
	h      http.Handler
	ctx    context.Context
	stop   context.CancelFunc
	dir    string
	url    string
	ws     int64
	who    map[string]int64
	jar    map[string][]*http.Cookie
	at     atomic.Int64
	models atomic.Int64
	mu     sync.Mutex
	asked  []string
	hooks  []*http.Request
	bodies []string
	reply  func(q string) (int, string, int64)
	take   func(http.ResponseWriter, *http.Request)
}

func newBench(t *testing.T) *bench {
	b := &bench{t: t, dir: t.TempDir(), who: map[string]int64{}, jar: map[string][]*http.Cookie{}}
	b.at.Store(time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC).Unix())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		reply, take := b.reply, b.take
		hook := strings.HasPrefix(r.URL.Path, "/hook")
		if hook {
			b.hooks, b.bodies = append(b.hooks, r), append(b.bodies, string(raw))
		} else {
			b.asked = append(b.asked, string(raw))
		}
		b.mu.Unlock()
		if hook {
			if take != nil {
				take(w, r)
			}
			return
		}
		b.models.Add(1)
		code, out, tokens := 200, `{"answer":"praise","why":"sounds content"}`, int64(500)
		if reply != nil {
			var q struct{ Messages []struct{ Content string } }
			_ = json.Unmarshal(raw, &q)
			code, out, tokens = reply(q.Messages[len(q.Messages)-1].Content)
		}
		if code == 0 { // the line breaks before an answer comes
			c, _, _ := w.(http.Hijacker).Hijack()
			_ = c.Close()
			return
		}
		if code != 200 {
			http.Error(w, "secret detail key-123", code)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": out}}}, "usage": map[string]any{"total_tokens": tokens}})
	}))
	t.Cleanup(srv.Close)
	b.url = srv.URL
	b.open()
	t.Cleanup(func() { b.stop(); b.idle(); _ = b.a.DB.Close() })
	return b
}

func (b *bench) open() {
	a, err := platform.New(platform.Config{DataDir: b.dir, Secret: "x", LLMBase: b.url, LLMModel: "fake-1", BaseURL: "http://x", AllowPrivateNet: true}, Brand, web.FS)
	if err != nil {
		b.t.Fatal(err)
	}
	b.a = a
	b.ctx, b.stop = context.WithCancel(context.Background())
	b.s = newService(b.ctx, a)
	b.s.now = b.at.Load
	if err := b.s.prepare(); err != nil {
		b.t.Fatal(err)
	}
	b.h = a.Handler()
	if b.ws != 0 {
		return
	}
	a.Starter = nil
	for _, n := range []string{"owner", "manager", "editor", "second", "viewer", "stranger"} {
		if b.who[n], err = a.CreateUser(n, n+"@x.test", "password-1", "user"); err != nil {
			b.t.Fatal(err)
		}
	}
	if b.ws, err = a.CreateWorkspace("W", b.who["owner"]); err != nil {
		b.t.Fatal(err)
	}
	other, err := a.CreateWorkspace("Other", b.who["stranger"])
	if err != nil {
		b.t.Fatal(err)
	}
	for n, r := range map[string]string{"manager": "manager", "editor": "editor", "second": "editor", "viewer": "viewer"} {
		if err := a.AddMember(b.ws, b.who[n], r); err != nil {
			b.t.Fatal(err)
		}
	}
	if _, err := a.DB.Run("UPDATE workspaces SET plan='large',plan_until=? WHERE id IN (?,?)", platform.Now()+1e8, b.ws, other); err != nil {
		b.t.Fatal(err)
	}
}

// idle waits until no background task is running.
func (b *bench) idle() {
	for range 2000 {
		b.s.mu.Lock()
		n := len(b.s.busy)
		b.s.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatal("a background task does not end")
}

// work does what the server does in the background, once.
func (b *bench) work() {
	b.s.placeAll()
	b.s.startTrials()
	b.s.askAll()
	b.s.deliverAll()
	b.s.trainAll()
	b.idle()
	b.s.placeAll()
}

type answer struct {
	code     int
	to, body string
}

func (b *bench) call(who, method, path string, form url.Values) answer {
	b.t.Helper()
	if who != "" && b.jar[who] == nil {
		r := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"email": {who + "@x.test"}, "password": {"password-1"}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", len(b.jar)+1)
		w := httptest.NewRecorder()
		b.h.ServeHTTP(w, r)
		if b.jar[who] = w.Result().Cookies(); len(b.jar[who]) == 0 {
			b.t.Fatal("no sign-in for", who, w.Code)
		}
	}
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range b.jar[who] {
		if c.Name != "flash" {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	msg := ""
	for _, c := range w.Result().Cookies() {
		if c.Name == "flash" {
			msg, _ = url.QueryUnescape(c.Value)
		}
	}
	return answer{w.Code, w.Header().Get("Location"), msg + w.Body.String()}
}

func (b *bench) get(who, path string) answer { b.t.Helper(); return b.call(who, "GET", path, nil) }
func (b *bench) post(who, path string, kv ...string) answer {
	b.t.Helper()
	f := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		f.Add(kv[i], kv[i+1])
	}
	return b.call(who, "POST", path, f)
}

// must posts and expects success.
func (b *bench) must(who, path string, kv ...string) answer {
	b.t.Helper()
	r := b.post(who, path, kv...)
	if r.code >= 400 || strings.HasPrefix(r.body, "bad|") {
		b.t.Fatalf("%s %s: %d %s", who, path, r.code, r.body[:min(300, len(r.body))])
	}
	return r
}

// refuse posts and expects that nothing happens, with these words as the reason.
func (b *bench) refuse(who, path, why string, kv ...string) {
	b.t.Helper()
	r := b.post(who, path, kv...)
	if r.code < 400 && !strings.HasPrefix(r.body, "bad|") || !strings.Contains(r.body, why) {
		b.t.Errorf("%s %s: not refused with %q: %d %s", who, path, why, r.code, r.body[:min(300, len(r.body))])
	}
}

func (b *bench) row(q string, args ...any) Row {
	b.t.Helper()
	r, err := b.a.DB.One(q, args...)
	if err != nil || r == nil {
		b.t.Fatalf("%s: %v %v", q, r, err)
	}
	return r
}

func (b *bench) n(q string, args ...any) int64 { return b.a.DB.Int(q, args...) }

// project makes a project with one label out of three, changed by set.
func (b *bench) project(set Row) project {
	b.t.Helper()
	r := Row{"workspace_id": b.ws, "created_by": b.who["manager"], "created_at": 1, "updated_at": 1, "name": "P", "question": "What is it?", "status": "active", "medium": "text", "kind": "one", "labels": "praise = content\ncomplaint = angry\nquestion", "people": 1, "alone": "nobody", "sure": 90, "share": 0}
	for k, v := range set {
		r[k] = v
	}
	id, err := b.a.DB.Insert("projects", r)
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.s.firstGuide(id, b.who["manager"]); err != nil {
		b.t.Fatal(err)
	}
	return b.load(id)
}

func (b *bench) load(id int64) project {
	b.t.Helper()
	p, err := b.s.project(b.ws, id)
	if err != nil {
		b.t.Fatal(err)
	}
	return p
}

func (b *bench) rules(p project, rs ...scheme.Rule) project {
	b.t.Helper()
	if _, err := b.a.DB.Run("UPDATE guides SET rules=? WHERE id=?", scheme.Enc(rs), p.Guide.ID); err != nil {
		b.t.Fatal(err)
	}
	return b.load(p.id())
}

func (b *bench) add(p project, xs ...string) []int64 {
	b.t.Helper()
	rep, err := b.s.add(p, texts(xs), "person", b.who["manager"])
	if err != nil {
		b.t.Fatal(err)
	}
	b.s.placeAll()
	return rep.Added
}

func (b *bench) label(p project, item int64, who, a string) {
	b.t.Helper()
	if _, err := b.s.give(p, item, b.who[who], p.Guide.ID, a, "", 0); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) checked(p project, item int64, a string) {
	b.t.Helper()
	if err := b.s.check(p, item, a, b.who["manager"]); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) item(id int64) Row { b.t.Helper(); return b.row("SELECT * FROM items WHERE id=?", id) }

func at(f string, a ...any) string { return fmt.Sprintf(f, a...) }

func num1(i int64) string { return strconv.FormatInt(i, 10) }

func newDice() *mrand.Rand { return mrand.New(mrand.NewPCG(1, 2)) }
