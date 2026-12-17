package migratedb

import (
	"context"
	"database/sql"
	"errors"
	"io"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5/pgconn"
)

// sqlStateUndefinedTable mirrors store's string-literal convention.
const sqlStateUndefinedTable = "42P01"

// Run executes a migration body on the dedicated connection. The body
// travels as ONE statement string and the SERVER splits it — exactly
// like the stock driver default (x-multi-statement off). Client-side
// splitting is banned: migrate's splitter mangled a real framework
// migration (dollar-quoted bodies split mid-statement → 42601 on live
// Neon), while server-side parsing handles every construct. Any
// failure aborts the migration like stock; SQL errors do not poison.
func (d *Driver) Run(migration io.Reader) error {
	return d.withDeadline("run", int(d.version.Load()), d.cfg.OpTimeout, func(ctx context.Context) error {
		body, err := readWholeBody(migration)
		if err != nil {
			return &database.Error{OrigErr: err}
		}
		if _, err := d.conn.ExecContext(ctx, string(body)); err != nil {
			return &database.Error{OrigErr: err}
		}
		return nil
	})
}

// readWholeBody returns the migration untouched for single-Exec
// delivery. It exists as a named function so tests pin the
// no-client-side-splitting decision against future cleverness.
func readWholeBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(r)
}

// SetVersion records version+dirty in a single transaction sharing ONE
// child context for Begin, statements, and Commit/Rollback, so the
// whole marker write is bounded as a unit. database/sql Commit and
// Rollback take no context, so both race the unit deadline in a
// goroutine: a late commit reconciles over a fresh connection
// (committed / definitively-not-committed-then-retried-once /
// UNKNOWN — never a rollback claim), and a late rollback abandons
// the connection (aborting never applies, so no ambiguity). Same
// TRUNCATE+INSERT protocol as stock, including the issue-330
// nil-version rewrite rule. Serialized by opMu (concurrent marker
// writes must never interleave or cross-read reconciliation).
func (d *Driver) SetVersion(version int, dirty bool) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	phase := "mark_clean"
	if dirty {
		phase = "mark_dirty"
	}
	err := d.withDeadline(phase, version, d.cfg.OpTimeout, func(ctx context.Context) error {
		return d.setVersionTx(ctx, version, dirty, false)
	})
	if err == nil {
		d.version.Store(int64(version))
	}
	return err
}

// setVersionTx runs one marker-write attempt under ctx. retryAlready
// guards the single internal retry: a second ambiguity reports
// UNKNOWN instead of recursing.
func (d *Driver) setVersionTx(ctx context.Context, version int, dirty bool, retryAlready bool) error {
	tx, err := d.conn.BeginTx(ctx, nil)
	if err != nil {
		return &database.Error{OrigErr: err, Err: "transaction start failed"}
	}
	query := `TRUNCATE ` + quoteIdentifier(d.schema) + `.` + quoteIdentifier(d.table)
	if _, err := tx.ExecContext(ctx, query); err != nil {
		return d.rollbackJoin(ctx, tx, version, &database.Error{OrigErr: err, Query: []byte(query)})
	}
	if version >= 0 || (version == database.NilVersion && dirty) {
		query = `INSERT INTO ` + quoteIdentifier(d.schema) + `.` + quoteIdentifier(d.table) + ` (version, dirty) VALUES ($1, $2)`
		if _, err := tx.ExecContext(ctx, query, version, dirty); err != nil {
			return d.rollbackJoin(ctx, tx, version, &database.Error{OrigErr: err, Query: []byte(query)})
		}
	}
	commitDone := make(chan error, 1)
	go func() { commitDone <- tx.Commit() }()
	select {
	case err := <-commitDone:
		if err == nil {
			return nil
		}
		// pgx aborts the commit RPC itself when the tx context
		// expires ("conn closed") — but the server may have applied
		// first, so a ctx-expired commit error is AMBIGUOUS (the
		// Done branch below would reconcile it too; the race is
		// benign). Only a live-ctx error is definite.
		if ctx.Err() != nil {
			return d.reconcileCommit(version, dirty, retryAlready)
		}
		return &database.Error{OrigErr: err, Err: "transaction commit failed"}
	case <-ctx.Done():
		return d.reconcileCommit(version, dirty, retryAlready)
	}
}

// rollbackJoin aborts tx under the unit bound. Rollback has no
// ambiguity (aborting never applies): on timeout the connection is
// abandoned — the server aborts on EOF — and the ORIGINAL error
// stands (the marker is definitively unchanged). A ctx-expired
// rollback error also abandons (pgx may have destroyed the conn
// under cancel; never trust it again).
func (d *Driver) rollbackJoin(ctx context.Context, tx *sql.Tx, version int, err error) error {
	done := make(chan error, 1)
	go func() { done <- tx.Rollback() }()
	select {
	case rerr := <-done:
		if rerr != nil && ctx.Err() != nil {
			d.abandonConn(version)
		}
		if rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	case <-ctx.Done():
		d.abandonConn(version)
		return errors.Join(err, ctx.Err())
	}
}

// abandonConn tears down the dedicated connection after a wedged
// operation (conn teardown releases in-flight driver waits),
// detaches the pool for background drain (its cleaner must not leak
// — see drainPoolAsync), and marks the driver unusable. The
// session-held advisory lock dies with the session.
func (d *Driver) abandonConn(version int) {
	if d.conn != nil {
		_ = d.conn.Close()
		d.conn = nil
	}
	d.drainPoolAsync(version)
	d.locked.Store(false)
	d.poisoned.Store(true)
}

// Version reads the current version marker. Nil-version and
// missing-table map exactly like stock, as successful outcomes (an
// empty version table is normal on fresh databases, not a failure,
// and must neither poison the connection nor emit error events).
func (d *Driver) Version() (version int, dirty bool, err error) {
	query := `SELECT version, dirty FROM ` + quoteIdentifier(d.schema) + `.` + quoteIdentifier(d.table) + ` LIMIT 1`
	var empty, missing bool
	if werr := d.withDeadline("version", int(d.version.Load()), d.cfg.OpTimeout, func(ctx context.Context) error {
		err := d.conn.QueryRowContext(ctx, query).Scan(&version, &dirty)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, sql.ErrNoRows):
			empty = true
			return nil
		default:
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == sqlStateUndefinedTable {
				missing = true
				return nil
			}
			return err
		}
	}); werr != nil {
		return 0, false, &database.Error{OrigErr: werr, Query: []byte(query)}
	}
	if empty || missing {
		return database.NilVersion, false, nil
	}
	d.version.Store(int64(version))
	return version, dirty, nil
}

// Drop removes all tables in the current schema, mirroring stock.
// Each statement is bounded; the driver is left poisoned afterwards
// only if a transport failure occurred.
func (d *Driver) Drop() (err error) {
	return d.withDeadline("drop", int(d.version.Load()), d.cfg.OpTimeout, func(ctx context.Context) error {
		query := `SELECT table_name FROM information_schema.tables WHERE table_schema=(SELECT current_schema()) AND table_type='BASE TABLE'`
		rows, err := d.conn.QueryContext(ctx, query)
		if err != nil {
			return &database.Error{OrigErr: err, Query: []byte(query)}
		}
		defer func() {
			if cerr := rows.Close(); cerr != nil {
				err = errors.Join(err, cerr)
			}
		}()
		var tables []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			if name != "" {
				tables = append(tables, name)
			}
		}
		if err := rows.Err(); err != nil {
			return &database.Error{OrigErr: err, Query: []byte(query)}
		}
		for _, t := range tables {
			query = `DROP TABLE IF EXISTS ` + quoteIdentifier(t) + ` CASCADE`
			if _, err := d.conn.ExecContext(ctx, query); err != nil {
				return &database.Error{OrigErr: err, Query: []byte(query)}
			}
		}
		return nil
	})
}

// ensureVersionTable creates the version table when absent, holding
// the advisory lock like stock (deviation from caller-locks noted in
// the original source is preserved).
func (d *Driver) ensureVersionTable() error {
	if err := d.Lock(); err != nil {
		return err
	}
	defer func() {
		_ = d.Unlock()
	}()
	query := `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2 LIMIT 1`
	var err error
	werr := d.withDeadline("ensure_table", NilVersion, d.cfg.OpTimeout, func(ctx context.Context) error {
		var count int
		rowErr := d.conn.QueryRowContext(ctx, query, d.schema, d.table).Scan(&count)
		if rowErr != nil {
			err = &database.Error{OrigErr: rowErr, Query: []byte(query)}
			return err
		}
		if count == 1 {
			return nil
		}
		create := `CREATE TABLE IF NOT EXISTS ` + quoteIdentifier(d.schema) + `.` + quoteIdentifier(d.table) + ` (version bigint not null primary key, dirty boolean not null)`
		if _, rowErr = d.conn.ExecContext(ctx, create); rowErr != nil {
			err = &database.Error{OrigErr: rowErr, Query: []byte(create)}
			return err
		}
		return nil
	})
	if werr != nil {
		return werr
	}
	return err
}
