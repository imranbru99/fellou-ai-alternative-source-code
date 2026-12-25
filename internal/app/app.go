package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/visit"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func fail(format string, args ...any) error { return platform.UserError(fmt.Sprintf(format, args...)) }

const schema = `
CREATE TABLE IF NOT EXISTS routes(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, private INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', site TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'draft', spec TEXT NOT NULL, rev INTEGER NOT NULL DEFAULT 1, ideas TEXT NOT NULL DEFAULT '[]', every TEXT NOT NULL DEFAULT '', clock TEXT NOT NULL DEFAULT '06:00', day INTEGER NOT NULL DEFAULT 1, next_at INTEGER NOT NULL DEFAULT 0, trust INTEGER NOT NULL DEFAULT -1, hook_url TEXT NOT NULL DEFAULT '', hook_key TEXT NOT NULL DEFAULT '', out_hash TEXT NOT NULL DEFAULT '', out_start TEXT NOT NULL DEFAULT '', personal_by TEXT NOT NULL DEFAULT '', personal_at INTEGER NOT NULL DEFAULT 0, terms_by TEXT NOT NULL DEFAULT '', terms_at INTEGER NOT NULL DEFAULT 0, trouble TEXT NOT NULL DEFAULT '', broken TEXT NOT NULL DEFAULT '', accepted_run INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_routes ON routes(workspace_id,id);
CREATE INDEX IF NOT EXISTS ix_routes_out ON routes(out_hash);
CREATE TABLE IF NOT EXISTS copies(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, route_id INTEGER NOT NULL REFERENCES routes(id) ON DELETE CASCADE, run_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, url TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', body BLOB NOT NULL, size INTEGER NOT NULL, skipped INTEGER NOT NULL DEFAULT 0, drawing INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_copies ON copies(route_id,run_id);
CREATE TABLE IF NOT EXISTS runs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, route_id INTEGER NOT NULL REFERENCES routes(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, cause TEXT NOT NULL, state TEXT NOT NULL, spec TEXT NOT NULL, rev INTEGER NOT NULL, message TEXT NOT NULL DEFAULT '', wake_at INTEGER NOT NULL DEFAULT 0, ended TEXT NOT NULL DEFAULT '', review TEXT NOT NULL DEFAULT '', reviewer TEXT NOT NULL DEFAULT '', reviewed_at INTEGER NOT NULL DEFAULT 0, notes TEXT NOT NULL DEFAULT '[]', broken TEXT NOT NULL DEFAULT '', before_run INTEGER NOT NULL DEFAULT 0, gone TEXT NOT NULL DEFAULT '[]', n_new INTEGER NOT NULL DEFAULT 0, n_changed INTEGER NOT NULL DEFAULT 0, n_same INTEGER NOT NULL DEFAULT 0, n_gone INTEGER NOT NULL DEFAULT -1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_runs ON runs(route_id,id);
CREATE INDEX IF NOT EXISTS ix_runs_ws ON runs(workspace_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS ix_runs_one ON runs(route_id) WHERE state IN ('running','waiting','paused');
CREATE TABLE IF NOT EXISTS run_pages(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, run_id INTEGER NOT NULL REFERENCES runs(id) ON DELETE CASCADE, kind TEXT NOT NULL, url TEXT NOT NULL, final TEXT NOT NULL DEFAULT '', depth INTEGER NOT NULL DEFAULT 1, state TEXT NOT NULL DEFAULT 'todo', paid INTEGER NOT NULL DEFAULT 0, tries INTEGER NOT NULL DEFAULT 0, found INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', copy_id INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL DEFAULT 0, UNIQUE(run_id,kind,url));
CREATE TABLE IF NOT EXISTS run_rows(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, run_id INTEGER NOT NULL REFERENCES runs(id) ON DELETE CASCADE, page_id INTEGER NOT NULL, inner_id INTEGER NOT NULL DEFAULT 0, ident TEXT NOT NULL, state TEXT NOT NULL, why TEXT NOT NULL DEFAULT '', cells TEXT NOT NULL, near TEXT NOT NULL DEFAULT '', diff TEXT NOT NULL DEFAULT '', old TEXT NOT NULL DEFAULT '{}', UNIQUE(run_id,ident));
CREATE INDEX IF NOT EXISTS ix_run_rows_inner ON run_rows(inner_id);
CREATE TABLE IF NOT EXISTS deliveries(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, route_id INTEGER NOT NULL REFERENCES routes(id) ON DELETE CASCADE, run_id INTEGER NOT NULL, state TEXT NOT NULL DEFAULT 'queued', tries INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, UNIQUE(run_id));
CREATE TABLE IF NOT EXISTS blueprints(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', site TEXT NOT NULL DEFAULT '', spec TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_blueprints ON blueprints(workspace_id,id);
`

// service carries what the modules share.
type service struct {
	*platform.App
	stop    context.Context
	visitor *visit.Visitor
	reading chan struct{} // pages being parsed at the same time
	busy    sync.Map      // one lock for each route: only one worker walks it
	now     func() time.Time
}

// Setup registers the modules.
func Setup(c context.Context, a *platform.App) error {
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	s := &service{App: a, stop: c, reading: make(chan struct{}, 3), now: time.Now}
	v, err := visit.New(a.DB, s.rules, strings.Split(os.Getenv("PRIVATE_SITES"), ","))
	if err != nil {
		return err
	}
	v.Practice = practiceSites()
	s.visitor = v
	for _, rs := range s.resources() {
		if err := a.AddResource(rs); err != nil {
			return err
		}
	}
	s.routeRoutes()
	s.drawRoutes()
	s.runRoutes()
	s.outRoutes()
	s.sideRoutes()
	a.Dashboard = s.dashboard
	a.Starter = s.starter
	seeder = s
	s.wakeUp()
	a.Every(c, 2*time.Second, s.tick)
	a.Every(c, 5*time.Second, s.deliver)
	a.Every(c, time.Hour, s.sweep)
	return nil
}

var seeder *service

// rules reads what the operator decided about visits.
func (s *service) rules() visit.Rules {
	pause, _ := strconv.ParseFloat(os.Getenv("PAUSE_SECONDS"), 64)
	if pause <= 0 {
		pause = 3
	}
	if v, err := strconv.ParseFloat(s.Setting("visit_pause", ""), 64); err == nil && v >= 1 {
		pause = v
	}
	day, _ := strconv.ParseInt(s.Setting("visit_day", "1000"), 10, 64)
	r := visit.Rules{Contact: s.Setting("visit_contact", ""), Pause: time.Duration(min(pause, 600) * float64(time.Second)), Day: max(day, 1)}
	for _, b := range strings.Fields(s.Setting("visit_blocked", "")) {
		r.Blocked = append(r.Blocked, b)
	}
	return r
}

func (s *service) tx(fn func(*sql.Tx) error) error {
	t, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(t); err != nil {
		return err
	}
	return t.Commit()
}

// guard starts work in the background. A panic ends only this piece of work.
func guard(what string, fn func(), after func()) {
	go func() {
		defer func() {
			if v := recover(); v != nil {
				slog.Error(what, "value", v)
				if after != nil {
					after()
				}
			}
		}()
		fn()
	}()
}

const mine = "(r.private=0 OR r.user_id=?)"

// route loads a route that the current person may see.
func (s *service) route(c *ctx, id int64) (Row, error) {
	r, err := s.DB.One("SELECT r.*, u.name AS who FROM routes r LEFT JOIN users u ON u.id=r.user_id WHERE r.id=? AND r.workspace_id=? AND "+mine, id, c.WSID(), c.UID())
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// run loads a run together with its route.
func (s *service) run(c *ctx, id int64) (run, r Row, err error) {
	run, err = s.DB.One("SELECT n.*, u.name AS who FROM runs n LEFT JOIN users u ON u.id=n.user_id WHERE n.id=? AND n.workspace_id=?", id, c.WSID())
	if err != nil || run == nil {
		return nil, nil, either(err, platform.ErrNotFound)
	}
	if r, err = s.route(c, run.I("route_id")); err != nil {
		return nil, nil, platform.ErrNotFound
	}
	return run, r, nil
}

func (s *service) model(ws Row) agent.Model {
	if ws.S("llm_base") != "" && ws.S("llm_model") != "" {
		return agent.Model{Base: ws.S("llm_base"), Name: ws.S("llm_model"), Key: s.Open(ws.S("llm_key")), AllowPrivate: s.Cfg.AllowPrivateNet}
	}
	return agent.Model{Base: s.Cfg.LLMBase, Name: s.Cfg.LLMModel, Key: s.Cfg.LLMKey, AllowPrivate: true}
}

// tell sends a live event to the people who may see a route.
func (s *service) tell(r Row, event string, data any) {
	if r.B("private") {
		s.Hub.Publish(fmt.Sprintf("user:%d", r.I("user_id")), event, data)
		return
	}
	s.Hub.Publish(fmt.Sprintf("ws:%d", r.I("workspace_id")), event, data)
}

func pack(b []byte) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}

func unpack(s string) string {
	z, err := gzip.NewReader(strings.NewReader(s))
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(z, 16<<20))
	return string(b)
}

func siteOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return visit.Site(u)
}

// siteRule is what a workspace noted about a site.
func (s *service) siteRule(ws int64, site string) Row {
	r, _ := s.DB.One("SELECT * FROM sites WHERE workspace_id=? AND host=? ORDER BY id LIMIT 1", ws, site)
	if r == nil {
		return Row{}
	}
	return r
}

func (s *service) ask(ws int64, address string) visit.Ask {
	site := siteOf(address)
	r := s.siteRule(ws, site)
	return visit.Ask{URL: address, Own: r.B("own"), OwnOf: site, Pause: time.Duration(min(r.I("pause"), 3600)) * time.Second, Day: r.I("day_limit")}
}
