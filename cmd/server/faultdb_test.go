package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// sqlFault decides, for one statement about to run, whether it runs and what error the caller then gets.
// run=false with an error is a statement that never reached the database; run=true with an error is one
// that committed and then lost its connection before the answer arrived.
type sqlFault func(query string, args []driver.NamedValue) (run bool, err error)

// faultDB is a pool on the test database whose statements, and commits as "COMMIT", all pass through the
// fault set with setFault (none: they just run). Every statement goes through Prepare, as the MySQL driver does for any
// statement with arguments.
type faultDB struct {
	*sql.DB
	mu    sync.Mutex
	fault sqlFault
}

func newFaultDB(t *testing.T) *faultDB { t.Helper(); return newFaultDBAs(t, testCfg) }

func newFaultDBAs(t *testing.T, account *mysql.Config) *faultDB {
	t.Helper()
	cfg := account.Clone() // as openDB: UTC throughout
	cfg.ParseTime, cfg.Loc = true, time.UTC
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	c, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := &faultDB{}
	f.DB = sql.OpenDB(faultConnector{c, f})
	t.Cleanup(func() { f.DB.Close() })
	return f
}

func (f *faultDB) setFault(fault sqlFault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = fault
}

func (f *faultDB) check(query string, args []driver.NamedValue) (bool, error) {
	f.mu.Lock()
	fault := f.fault
	f.mu.Unlock()
	if fault == nil {
		return true, nil
	}
	return fault(query, args)
}

// errConnLost is what the MySQL driver returns when the connection breaks after the statement was sent.
var errConnLost = mysql.ErrInvalidConn

type faultConnector struct {
	driver.Connector
	f *faultDB
}

func (c faultConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return faultConn{conn, c.f}, nil
}

// faultConn exposes only Prepare, BeginTx and Close, so database/sql prepares every statement.
type faultConn struct {
	driver.Conn
	f *faultDB
}

func (c faultConn) Prepare(query string) (driver.Stmt, error) {
	s, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return faultStmt{s, query, c.f}, nil
}

func (c faultConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return faultTx{tx, c.f}, nil
}

type faultTx struct {
	driver.Tx
	f *faultDB
}

func (t faultTx) Commit() error {
	run, ferr := t.f.check("COMMIT", nil)
	if !run {
		t.Tx.Rollback()
		return ferr
	}
	if err := t.Tx.Commit(); err != nil {
		return err
	}
	return ferr
}

type faultStmt struct {
	driver.Stmt
	query string
	f     *faultDB
}

func (s faultStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	run, ferr := s.f.check(s.query, args)
	if !run {
		return nil, ferr
	}
	res, err := s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
	if err == nil && ferr != nil {
		return nil, ferr
	}
	return res, err
}

func (s faultStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	run, ferr := s.f.check(s.query, args)
	if !run {
		return nil, ferr
	}
	rows, err := s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
	if err == nil && ferr != nil {
		rows.Close()
		return nil, ferr
	}
	return rows, err
}

// failOnce fails the first statement match accepts, before it runs (ran=false) or after (ran=true), and
// lets every other statement through.
func failOnce(match func(query string, args []driver.NamedValue) bool, ran bool) sqlFault {
	var mu sync.Mutex
	fired := false
	return func(query string, args []driver.NamedValue) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if fired || !match(query, args) {
			return true, nil
		}
		fired = true
		return ran, errConnLost
	}
}

// faults applies each fault in turn to every statement: the first one to stop or fail a statement wins.
func faults(fs ...sqlFault) sqlFault {
	return func(query string, args []driver.NamedValue) (bool, error) {
		for _, f := range fs {
			if run, err := f(query, args); !run || err != nil {
				return run, err
			}
		}
		return true, nil
	}
}

// commit matches the end of a transaction.
func commit(query string, _ []driver.NamedValue) bool { return query == "COMMIT" }

// statusUpdate matches the transcoder's conditional update of a row of table to status to.
func statusUpdate(table string, to int) func(string, []driver.NamedValue) bool {
	return func(query string, args []driver.NamedValue) bool {
		return strings.HasPrefix(query, "UPDATE "+table+" SET status = ?") && len(args) > 0 && args[0].Value == int64(to)
	}
}

// statusRead matches the transcoder's re-read of row statuses.
func statusRead(table string) func(string, []driver.NamedValue) bool {
	return func(query string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(query, "SELECT id, status FROM "+table+" WHERE id IN")
	}
}
