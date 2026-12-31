// Package app contains the product: projects, items, labels, guidelines, checked answers, trials, packages and exports.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/adala-alternative-source-code/internal/agent"
	"github.com/imranbru99/adala-alternative-source-code/internal/learn"
	"github.com/imranbru99/adala-alternative-source-code/internal/platform"
	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func userErr(f string, a ...any) error { return platform.UserError(fmt.Sprintf(f, a...)) }

// told turns an error of the pure packages into one that people may read.
func told(err error) error {
	if err == nil {
		return nil
	}
	return platform.UserError(upper(err.Error()) + ".")
}

func upper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

const schema = `
CREATE TABLE IF NOT EXISTS guides(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, n INTEGER NOT NULL, text TEXT NOT NULL, examples TEXT NOT NULL DEFAULT '[]', rules TEXT NOT NULL DEFAULT '[]', note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('draft','waiting','live','old','refused')), origin TEXT NOT NULL DEFAULT 'person', from_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL, touched TEXT NOT NULL DEFAULT '', by_id INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, decided_at INTEGER NOT NULL DEFAULT 0, UNIQUE(project_id,n));
CREATE UNIQUE INDEX IF NOT EXISTS ux_guides_live ON guides(project_id) WHERE status='live';
CREATE TABLE IF NOT EXISTS items(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, ref TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0, eq TEXT NOT NULL, near INTEGER NOT NULL, weak INTEGER NOT NULL DEFAULT 0, b0 INTEGER NOT NULL, b1 INTEGER NOT NULL, b2 INTEGER NOT NULL, b3 INTEGER NOT NULL, grp INTEGER NOT NULL DEFAULT 0, more TEXT NOT NULL DEFAULT '{}', origin TEXT NOT NULL, draw INTEGER NOT NULL, people INTEGER NOT NULL DEFAULT 1, status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','doubt','done')), answer TEXT NOT NULL DEFAULT '', by_kind TEXT NOT NULL DEFAULT '', label_id INTEGER NOT NULL DEFAULT 0, score REAL NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '', todo INTEGER NOT NULL DEFAULT 0, ask INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0, UNIQUE(project_id,eq));
CREATE INDEX IF NOT EXISTS ix_items ON items(project_id,status,id);
CREATE INDEX IF NOT EXISTS ix_items_ws ON items(workspace_id);
CREATE INDEX IF NOT EXISTS ix_items_grp ON items(project_id,grp);
CREATE UNIQUE INDEX IF NOT EXISTS ux_items_ref ON items(project_id,ref) WHERE ref<>'';
CREATE INDEX IF NOT EXISTS ix_items_b0 ON items(project_id,b0,near,grp) WHERE weak=0;
CREATE INDEX IF NOT EXISTS ix_items_b1 ON items(project_id,b1,near,grp) WHERE weak=0;
CREATE INDEX IF NOT EXISTS ix_items_b2 ON items(project_id,b2,near,grp) WHERE weak=0;
CREATE INDEX IF NOT EXISTS ix_items_b3 ON items(project_id,b3,near,grp) WHERE weak=0;
CREATE INDEX IF NOT EXISTS ix_items_todo ON items(todo) WHERE todo>0;
CREATE INDEX IF NOT EXISTS ix_items_ask ON items(ask) WHERE ask>0;
CREATE TABLE IF NOT EXISTS pictures(item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS labels(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, kind TEXT NOT NULL CHECK(kind IN ('rule','classifier','model','person','decision')), user_id INTEGER NOT NULL DEFAULT 0, guide_id INTEGER NOT NULL, answer TEXT NOT NULL, why TEXT NOT NULL DEFAULT '', sure REAL NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'live' CHECK(status IN ('live','old','back')), late INTEGER NOT NULL DEFAULT 0, ms INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_labels ON labels(item_id,status);
CREATE INDEX IF NOT EXISTS ix_labels_user ON labels(project_id,user_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_labels_person ON labels(item_id,user_id) WHERE kind='person' AND status='live';
CREATE UNIQUE INDEX IF NOT EXISTS ux_labels_other ON labels(item_id,kind) WHERE kind<>'person' AND status='live';
CREATE TABLE IF NOT EXISTS claims(item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, until INTEGER NOT NULL, PRIMARY KEY(item_id,user_id));
CREATE TABLE IF NOT EXISTS checks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL, item_id INTEGER NOT NULL UNIQUE REFERENCES items(id) ON DELETE CASCADE, half TEXT NOT NULL CHECK(half IN ('a','b')), answer TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, answered_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_checks ON checks(project_id,half);
CREATE TABLE IF NOT EXISTS brains(project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE, data TEXT NOT NULL, items INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS requests(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, item_id INTEGER REFERENCES items(id) ON DELETE SET NULL, guide_id INTEGER NOT NULL, trial_id INTEGER NOT NULL DEFAULT 0, purpose TEXT NOT NULL CHECK(purpose IN ('label','trial','proposal')), status TEXT NOT NULL CHECK(status IN ('sent','done','failed','unknown','left')), month TEXT NOT NULL, cost INTEGER NOT NULL, tokens INTEGER NOT NULL DEFAULT 0, say TEXT NOT NULL DEFAULT '', answer TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_requests ON requests(project_id,month);
CREATE INDEX IF NOT EXISTS ix_requests_item ON requests(item_id);
CREATE TABLE IF NOT EXISTS trials(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE, guide_rev INTEGER NOT NULL, base_id INTEGER NOT NULL, half TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('running','done','stopped')), say TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL, created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS trial_answers(trial_id INTEGER NOT NULL REFERENCES trials(id) ON DELETE CASCADE, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, old TEXT NOT NULL DEFAULT '', new TEXT NOT NULL DEFAULT '', old_ok INTEGER NOT NULL, new_ok INTEGER NOT NULL, PRIMARY KEY(trial_id,item_id));
CREATE TABLE IF NOT EXISTS packages(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, name TEXT NOT NULL, rate INTEGER NOT NULL DEFAULT 0, due TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','approved','closed')), counted INTEGER NOT NULL DEFAULT 0, by_id INTEGER NOT NULL DEFAULT 0, made_by INTEGER NOT NULL, created_at INTEGER NOT NULL, decided_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS package_items(package_id INTEGER NOT NULL REFERENCES packages(id) ON DELETE CASCADE, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, PRIMARY KEY(package_id,item_id));
CREATE INDEX IF NOT EXISTS ix_package_items ON package_items(item_id);
CREATE TABLE IF NOT EXISTS deliveries(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, receiver_id INTEGER NOT NULL REFERENCES receivers(id) ON DELETE CASCADE, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'waiting' CHECK(status IN ('waiting','sent','failed')), tries INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL, say TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_deliveries ON deliveries(status,next_at);
`

type service struct {
	a     *platform.App
	bg    context.Context
	wake  chan struct{}
	now   func() int64
	roll  func(int64) int64 // a random number below n; the demo always gets the same ones
	quiet bool              // the demo writes its past without telling receivers
	mu    sync.Mutex
	turn  sync.Mutex // changes take turns in the order in which they came
	busy  map[string]bool
	brain map[int64]cached
}

type cached struct {
	at int64
	m  learn.Model
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), now: platform.Now, roll: rand.Int64N, busy: map[string]bool{}, brain: map[int64]cached{}}
}

func (s *service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// store offers the helpers of the database inside a transaction.
type store struct{ tx *sql.Tx }

func (s store) All(q string, args ...any) ([]Row, error) {
	rows, err := s.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s store) One(q string, args ...any) (Row, error) {
	rs, err := s.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (s store) Int(q string, args ...any) int64 {
	var n sql.NullFloat64
	if s.tx.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return int64(n.Float64)
}

func (s store) Run(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s store) Changed(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s store) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	return s.Run("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
}

// tx runs fn in one transaction. Only one runs at a time, so what fn reads stays true until it has written.
func (s *service) tx(fn func(store) error) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(store{t}); err != nil {
		return err
	}
	return t.Commit()
}

// Example is an item with its answer inside of a guideline.
type Example struct {
	Text   string `json:"text"`
	Answer string `json:"answer"`
	Why    string `json:"why,omitempty"`
	Item   int64  `json:"item,omitempty"`
}

// guide is one version of a guideline: words for people and models, examples, and the rules that belong to them.
type guide struct {
	ID, N    int64
	Text     string
	Examples []Example
	Rules    []scheme.Rule
}

func readGuide(r Row) guide {
	g := guide{ID: r.I("id"), N: r.I("n"), Text: r.S("text")}
	_ = json.Unmarshal([]byte(r.S("examples")), &g.Examples)
	_ = json.Unmarshal([]byte(r.S("rules")), &g.Rules)
	return g
}

type project struct {
	Row
	S     scheme.Scheme
	Guide guide
}

func (p project) id() int64     { return p.I("id") }
func (p project) ws() int64     { return p.I("workspace_id") }
func (p project) picture() bool { return p.S0("medium") == "picture" }
func (p project) need() int     { return int(max(1, p.I("people"))) }
func (p project) learns() bool {
	return !p.picture() && (p.S.Kind == scheme.One || p.S.Kind == scheme.Several)
}
func (p project) alone() int       { return indexOf(aloneNames, p.S0("alone")) }
func (p project) sure() float64    { return float64(p.I("sure")) / 100 }
func (p project) audit(r Row) bool { return r.I("draw") < p.I("share")*100 }

// S0 reads a text column; the scheme hides the method of the record.
func (p project) S0(k string) string { return p.Row.S(k) }

func indexOf(xs []string, x string) int {
	for i := range xs {
		if xs[i] == x {
			return i
		}
	}
	return 0
}

func schemeOf(r Row) (scheme.Scheme, error) {
	return scheme.New(r.S("kind"), r.S("labels"), r.S("low"), r.S("high"), r.S("distance"), r.S("pattern"))
}

// project loads a project of a workspace with its scheme and the guideline in force.
func (s *service) project(ws, id int64) (project, error) {
	r, err := s.a.Record("projects", ws, id)
	if err != nil {
		return project{}, err
	}
	p := project{Row: r}
	if p.S, err = schemeOf(r); err != nil {
		return p, told(err)
	}
	g, err := s.a.DB.One("SELECT * FROM guides WHERE project_id=? AND status='live'", id)
	if err != nil {
		return p, err
	}
	if g == nil {
		return p, errors.New("a project without a guideline")
	}
	p.Guide = readGuide(g)
	return p, nil
}

func (s *service) item(ws, id int64) (Row, project, error) {
	r, err := s.a.Record("items", ws, id)
	if err != nil {
		return nil, project{}, err
	}
	p, err := s.project(ws, r.I("project_id"))
	return r, p, err
}

func (s *service) model(ws Row) agent.Model {
	m := agent.Model{Base: s.a.Cfg.LLMBase, Key: s.a.Cfg.LLMKey, Name: s.a.Cfg.LLMModel, AllowPrivate: true} // the shared model is chosen by whoever runs the server
	if ws.S("llm_base") != "" {
		m = agent.Model{Base: ws.S("llm_base"), Key: s.a.Open(ws.S("llm_key")), Name: ws.S("llm_model"), AllowPrivate: s.a.Cfg.AllowPrivateNet}
	}
	zero := 0.0
	m.Temperature, m.MaxTokens = &zero, 700
	return m
}

func (s *service) modelOf(ws int64) agent.Model {
	w, err := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil || w == nil {
		return agent.Model{}
	}
	return s.model(w)
}

func (s *service) usesModel(p project) bool {
	return p.B("use_model") && !p.picture() && s.modelOf(p.ws()).Ready()
}

// sole reports whether a workspace has only one person who could approve.
func (s *service) sole(ws int64) bool {
	return s.a.DB.Int("SELECT COUNT(*) FROM members m JOIN users u ON u.id=m.user_id AND u.status='active' WHERE m.workspace_id=? AND m.role IN ('manager','owner')", ws) < 2
}

func month(t int64) string { return time.Unix(t, 0).UTC().Format("2006-01") }

// Setup registers the product with the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if err := s.prepare(); err != nil {
		return err
	}
	if a.Cfg.Demo && a.DB.Int("SELECT COUNT(*) FROM users") == 0 {
		theService = s // Seed writes the past first and starts the work after that
		return nil
	}
	go s.loop()
	return nil
}

func (s *service) prepare() error {
	a := s.a
	if err := s.modules(); err != nil {
		return err
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	// what was out when the server ended has an unknown result: it may have been paid, so nobody asks again by itself
	if err := s.tx(func(t store) error {
		if _, err := t.Run("UPDATE items SET ask=3 WHERE id IN (SELECT item_id FROM requests WHERE status IN ('sent','unknown') AND purpose='label') AND ask=1"); err != nil {
			return err
		}
		if _, err := t.Run("UPDATE requests SET status=CASE purpose WHEN 'label' THEN 'unknown' ELSE 'left' END,ended_at=?,say='the server ended while the request was out; it may have been paid' WHERE status='sent'", s.now()); err != nil {
			return err
		}
		// earlier versions kept the full answer to a proposal, which can repeat items that are deleted by now
		if _, err := t.Run("UPDATE requests SET answer='' WHERE item_id IS NULL AND answer<>''"); err != nil {
			return err
		}
		_, err := t.Run("UPDATE trials SET status='stopped',ended_at=?,say='The server ended while the trial was running. Start it again; answers that were there already are not kept.' WHERE status='running'", s.now())
		return err
	}); err != nil {
		return err
	}
	a.Dashboard = s.dashboard
	a.Starter = s.starter
	s.itemRoutes()
	s.workRoutes()
	s.guideRoutes()
	s.learnRoutes()
	s.qualityRoutes()
	s.peopleRoutes()
	s.outRoutes()
	s.publicRoutes()
	return nil
}

// theService lets the demo write its past before the workers begin.
var theService *service

func (s *service) loop() {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	n := 0
	for {
		s.placeAll()
		s.startTrials()
		s.askAll()
		s.deliverAll()
		if n%4 == 0 {
			s.trainAll()
		}
		if n%40 == 39 { // deleted records leave the log file of the database as well
			_, _ = s.a.DB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
		}
		n++
		select {
		case <-s.bg.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// once makes sure that only one worker has a job of this name at a time.
func (s *service) once(key string, fn func()) {
	s.mu.Lock()
	if s.busy[key] {
		s.mu.Unlock()
		return
	}
	s.busy[key] = true
	s.mu.Unlock()
	go func() {
		defer func() {
			if v := recover(); v != nil {
				logPanic(key, v)
			}
			s.mu.Lock()
			delete(s.busy, key)
			s.mu.Unlock()
			s.nudge()
		}()
		fn()
	}()
}
