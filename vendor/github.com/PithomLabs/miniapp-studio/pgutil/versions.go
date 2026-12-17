package pgutil

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LatestVersion returns the highest migration version in the embedded
// chain at dir.
func LatestVersion(files fs.FS, dir string) (uint, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return 0, fmt.Errorf("pgutil: list migrations: %w", err)
	}
	var latest uint
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		base := strings.TrimSuffix(name, ".up.sql")
		num := base
		if i := strings.IndexByte(base, '_'); i >= 0 {
			num = base[:i]
		}
		v, err := strconv.ParseUint(num, 10, 32)
		if err != nil {
			continue
		}
		if uint(v) > latest {
			latest = uint(v)
		}
	}
	return latest, nil
}

// CurrentVersion reads the applied version of one chain's version table.
// It reports version 0 (not an error) when the table does not exist yet —
// that database was never migrated for this chain. The table name must be
// a plain identifier (schema-qualified allowed); anything else refuses
// rather than interpolating untrusted SQL.
func CurrentVersion(ctx context.Context, pool *pgxpool.Pool, table string) (version uint, dirty bool, err error) {
	if !validTableName(table) {
		return 0, false, fmt.Errorf("pgutil: refusing non-identifier table %q", table)
	}
	err = pool.QueryRow(ctx,
		`SELECT version, dirty FROM `+table,
	).Scan(&version, &dirty)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return 0, false, nil
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("read schema version: %w", err)
	}
	return version, dirty, nil
}

func validTableName(table string) bool {
	if table == "" || len(table) > 128 {
		return false
	}
	for i := 0; i < len(table); i++ {
		c := table[i]
		if c != '.' && c != '_' && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// FrameworkVersion reads the applied Miniapp-runtime baseline version. It
// reports version 0 (not an error) when the framework table does not
// exist yet — that database was never migrated.
func FrameworkVersion(ctx context.Context, pool *pgxpool.Pool) (uint, bool, error) {
	var version uint
	var dirty bool
	err := pool.QueryRow(ctx, `SELECT version, dirty FROM public.schema_migrations`).Scan(&version, &dirty)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return 0, false, nil
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("read framework schema version: %w", err)
	}
	return version, dirty, nil
}
