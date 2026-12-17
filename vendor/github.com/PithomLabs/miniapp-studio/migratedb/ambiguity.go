package migratedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

// VersionUnknownError reports an ambiguous marker write: the commit
// may or may not have applied server-side and the outcome could not
// be established. Returned BARE (never database.Error-wrapped:
// database.Error lacks Unwrap and would hide errors.As). Callers must
// treat it as "investigate + reconcile out-of-band", never rollback.
type VersionUnknownError struct {
	Version int
	Dirty   bool
	Reason  string
}

func (e *VersionUnknownError) Error() string {
	return fmt.Sprintf("migratedb: version marker v%d dirty=%v outcome UNKNOWN (%s; investigate, do not assume rollback)",
		e.Version, e.Dirty, e.Reason)
}

// gatePollInterval paces backend-death polls (incident-only path;
// keeps query volume modest under the gate bound).
const gatePollInterval = 100 * time.Millisecond

// reconcileCommit establishes the outcome of a commit that outlived
// its context. Design (see vb-inv-v1.log): the original backend is
// terminated and confirmed dead FIRST (a lock-holding zombie would
// block the marker read; active termination is a liveness
// requirement), then one marker read decides — present is definitive
// (serialization forbids concurrent writers), absent after death is
// definitively not-committed (a dead backend cannot apply later). A
// definitively-uncommitted first attempt retries exactly once on the
// adopted fresh connection. Every step runs on fresh
// Background-derived bounds — truth establishment outlives the
// run's cancellation, like Close. Returns nil only when the marker
// holds the attempted values.
//
// Pool discipline: database/sql offers no connection-destroy, and a
// closed conn may be reissued from the pool — so reconcile NEVER
// reuses d.db. It dials a dedicated one-shot pool (guaranteed-new
// TCP connection), adopts it on definitive outcomes, and drains the
// abandoned pool in the background. Residual, stated plainly: the
// wedged Commit goroutine + socket outlive abandonment until TCP
// keepalive death or process exit (incident-only; migrator runs are
// short-lived CLI processes; tests FIN through the proxy and assert
// full cleanup).
func (d *Driver) reconcileCommit(version int, dirty bool, retryAlready bool) error {
	d.abandonConn(version)
	d.cfg.Sink(Event{Version: version, Phase: "set_version_ambiguous", Deadline: d.cfg.OpTimeout, Err: context.DeadlineExceeded, Reusable: false})
	unknown := func(reason string) error {
		return &VersionUnknownError{Version: version, Dirty: dirty, Reason: reason}
	}
	fresh, pool, err := d.freshConn(version)
	if err != nil {
		return unknown("reconcile-conn: " + classify(err))
	}
	// Candidate pool ownership: adopted on definitive outcomes,
	// synchronously closed on UNKNOWN (it holds no wedged
	// in-flight work — only completed or bounded-failed reads).
	discard := func() { _ = pool.Close() }
	// Death BEFORE reads: a lock-holding zombie would block the
	// marker read forever, so the original backend is terminated
	// (atomically verified ours) and confirmed dead first. Active
	// termination is a liveness requirement, not an optimization:
	// passive waiting leaves the version table (and advisory lock)
	// held until keepalive death. A dead backend cannot apply
	// later, so the single read below is decisive (no re-read).
	if d.pid != 0 {
		d.terminateOriginal(fresh, version)
		if err := d.waitBackendGone(fresh, version); err != nil {
			_ = fresh.Close()
			discard()
			return unknown("backend-gate: " + classifyGate(err))
		}
	}
	v, dr, empty, err := d.readMarker(fresh, version)
	if err != nil {
		_ = fresh.Close()
		discard()
		return unknown("marker-unreadable: " + classify(err))
	}
	// Marker present ⟹ our tx necessarily finished (READ COMMITTED
	// shows only committed data; nobody else writes the version
	// table under the mutex + advisory serialization).
	if !empty && v == version && dr == dirty {
		if err := d.adoptConn(fresh, pool, version); err != nil {
			return unknown("adopt: " + classify(err))
		}
		return nil // committed (ack lost, marker proves it)
	}
	if empty && version < 0 && !dirty {
		// TRUNCATE-only attempt: committed-empty and never-ran are
		// state-identical, so the postcondition holds regardless.
		if err := d.adoptConn(fresh, pool, version); err != nil {
			return unknown("adopt: " + classify(err))
		}
		return nil
	}
	if d.pid == 0 {
		// No death-gate possible (pid unknown): an absent marker is
		// unsound (the tx may still apply) — UNKNOWN, never retry.
		_ = fresh.Close()
		discard()
		return unknown("no-backend-gate (pid unknown)")
	}
	// Definitively NOT committed: dead backend + absent marker.
	if retryAlready {
		_ = fresh.Close()
		discard()
		return unknown("retry-ambiguous (single retry exhausted)")
	}
	if err := d.adoptConn(fresh, pool, version); err != nil {
		return unknown("adopt: " + classify(err))
	}
	retryStart := time.Now()
	retryCtx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	retryErr := d.setVersionTx(retryCtx, version, dirty, true)
	cancel()
	d.cfg.Sink(Event{Version: version, Phase: "set_version_retry", Elapsed: time.Since(retryStart), Deadline: d.cfg.OpTimeout, Err: retryErr, Reusable: retryErr == nil})
	return retryErr
}

// drainPoolAsync detaches and closes the abandoned pool in the
// background (its wedged in-flight work must never block reconcile;
// the pool cleaner + idle resources release promptly, the wedged
// socket until keepalive death — see the reconcileCommit residual).
func (d *Driver) drainPoolAsync(version int) {
	old := d.db
	d.db = nil
	go func() {
		err := old.Close()
		d.cfg.Sink(Event{Version: version, Phase: "set_version_pool_drain", Deadline: d.cfg.OpTimeout, Err: err, Reusable: false})
	}()
}

// freshConn dials a guaranteed-new connection on a dedicated one-shot
// pool built from a copy of the construction config (same TLS,
// timeouts, and backstops; never the abandoned pool).
func (d *Driver) freshConn(version int) (*sql.Conn, *sql.DB, error) {
	fail := func(err error) (*sql.Conn, *sql.DB, error) {
		d.cfg.Sink(Event{Version: version, Phase: "set_version_reconcile", Deadline: d.cfg.OpTimeout, Err: err, Reusable: false})
		return nil, nil, err
	}
	cc := d.cfg.ConnConfig
	params := make(map[string]string, len(cc.Config.RuntimeParams)+1)
	for k, v := range cc.Config.RuntimeParams {
		params[k] = v
	}
	cc.Config.RuntimeParams = params
	pool := sql.OpenDB(stdlib.GetConnector(cc))
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	defer cancel()
	conn, err := pool.Conn(ctx)
	if err != nil {
		_ = pool.Close()
		return fail(err)
	}
	return conn, pool, nil
}

// adoptConn verifies a candidate, learns its backend identity, and
// installs pool+conn as the driver's dedicated resources, clearing
// the poison (the old backend is dead or its outcome proven —
// nothing suspect remains). Refuses resurrection after Close.
// Failure closes the candidate and keeps the driver dead.
func (d *Driver) adoptConn(conn *sql.Conn, pool *sql.DB, version int) error {
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	defer cancel()
	var pid int32
	var started time.Time
	var err error
	if d.closed.Load() {
		err = errors.New("migratedb: driver closed during reconcile")
	} else {
		err = conn.QueryRowContext(ctx, `SELECT pg_backend_pid(), backend_start FROM pg_stat_activity WHERE pid = pg_backend_pid()`).Scan(&pid, &started)
	}
	d.cfg.Sink(Event{Version: version, Phase: "set_version_reconnect", Deadline: d.cfg.OpTimeout, Err: err, Reusable: err == nil})
	if err != nil {
		_ = conn.Close()
		_ = pool.Close()
		return err
	}
	d.conn = conn
	d.db = pool
	d.pid, d.backendStart = pid, started
	d.poisoned.Store(false)
	return nil
}

// readMarker reads the version marker over conn. empty reports no
// row; any other failure is uninterpretable here (UNKNOWN, never a
// NilVersion mapping — that is Version()'s fresh-DB semantic).
func (d *Driver) readMarker(conn *sql.Conn, version int) (v int, dirty, empty bool, err error) {
	query := `SELECT version, dirty FROM ` + quoteIdentifier(d.schema) + `.` + quoteIdentifier(d.table) + ` LIMIT 1`
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	defer cancel()
	err = conn.QueryRowContext(ctx, query).Scan(&v, &dirty)
	if err == nil {
		return v, dirty, false, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, true, nil
	}
	return 0, false, false, err
}

// terminateOriginal best-effort SIGTERMs our abandoned backend. The
// match is atomic in one statement (pid + backend_start + user +
// app): a reused pid cannot match (its start differs), so an
// innocent backend can never be signaled. Every outcome — signaled,
// already gone (no rows), or error (permissions, unreadable) —
// proceeds to the death poll, which arbitrates. Best-effort, never
// load-bearing for correctness.
func (d *Driver) terminateOriginal(conn *sql.Conn, version int) {
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	defer cancel()
	var terminated bool
	err := conn.QueryRowContext(ctx,
		`SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		 WHERE pid = $1 AND backend_start = $2 AND usename = CURRENT_USER AND application_name = $3`,
		d.pid, d.backendStart, appName).Scan(&terminated)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil // already gone (or never matched) — the poll confirms
	}
	d.cfg.Sink(Event{Version: version, Phase: "set_version_terminate", Deadline: d.cfg.OpTimeout, Err: err, Reusable: false})
}

// waitBackendGone polls until the abandoned backend is provably over:
// pid gone, pid reused (different backend_start), or backend idle
// (no open tx — an open tx always shows an in-transaction state). A
// backend still in-transaction may still apply — the caller must
// report UNKNOWN, never not-committed. NULL/other states count as
// alive (fail toward UNKNOWN).
func (d *Driver) waitBackendGone(conn *sql.Conn, version int) error {
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.OpTimeout)
	defer cancel()
	start := time.Now()
	for {
		var count int
		err := conn.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM pg_stat_activity WHERE pid = $1 AND backend_start = $2 AND (state IS NULL OR state <> 'idle')`,
			d.pid, d.backendStart).Scan(&count)
		if err != nil {
			d.cfg.Sink(Event{Version: version, Phase: "set_version_gate", Elapsed: time.Since(start), Deadline: d.cfg.OpTimeout, Err: err, Reusable: false})
			return err
		}
		if count == 0 {
			d.cfg.Sink(Event{Version: version, Phase: "set_version_gate", Elapsed: time.Since(start), Deadline: d.cfg.OpTimeout, Err: nil, Reusable: false})
			return nil
		}
		select {
		case <-ctx.Done():
			d.cfg.Sink(Event{Version: version, Phase: "set_version_gate", Elapsed: time.Since(start), Deadline: d.cfg.OpTimeout, Err: ctx.Err(), Reusable: false})
			return ctx.Err()
		case <-time.After(gatePollInterval):
		}
	}
}

// classifyGate labels gate outcomes for UNKNOWN reasons (backend
// alive past the bound vs gate unreadable).
func classifyGate(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "backend-alive"
	}
	return "gate-unreadable:" + classify(err)
}
