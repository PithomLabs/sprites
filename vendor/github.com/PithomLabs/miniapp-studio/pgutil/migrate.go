package pgutil

import (
	"context"
	"fmt"
	"io/fs"
	"sync"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/PithomLabs/miniapp-studio/dbenv"
	"github.com/PithomLabs/miniapp-studio/migratedb"
)

// MigrateFS applies the migration chain in fs/dir to the database at dsn,
// tracking state in table (one version table per chain, so chains never
// collide). Chain prerequisites (roles, extensions) are the harness's job;
// failures name the chain for diagnosis. Execution runs through the bounded
// migratedb adapter (never the stock driver); ctx is the overall deadline
// parent, and pol binds the endpoint + pins TLS.
func MigrateFS(ctx context.Context, dsn string, pol dbenv.EndpointPolicy, chain string, files fs.FS, dir, table string) error {
	return migrateToFS(ctx, dsn, pol, chain, files, dir, table, nil)
}

var (
	migrateOnceMu   sync.Mutex
	migrateOnceDone = map[string]bool{}
)

// MigrateOnceFS converges a database to the latest version of one chain at
// most once per (DSN, chain) per process. Rationale: migration state cannot
// regress within a process (same run database, forward-only Migrate), while
// a fresh version check costs ~10s over Neon latency on every test setup.
// The key includes the chain: sharing one entry across chains would skip
// real work. Callers staging explicit versions must keep using MigrateToFS.
func MigrateOnceFS(ctx context.Context, dsn string, pol dbenv.EndpointPolicy, chain string, files fs.FS, dir, table string) error {
	key := dsn + "\x00" + chain
	migrateOnceMu.Lock()
	if migrateOnceDone[key] {
		migrateOnceMu.Unlock()
		return nil
	}
	migrateOnceMu.Unlock()
	if err := MigrateFS(ctx, dsn, pol, chain, files, dir, table); err != nil {
		return err
	}
	migrateOnceMu.Lock()
	migrateOnceDone[key] = true
	migrateOnceMu.Unlock()
	return nil
}

// MigrateToFS migrates one chain to a target version (nil means latest).
// Tests use it to stage databases at older versions; production always
// migrates to latest. The database driver is the bounded migratedb adapter,
// constructed here (never scheme-resolved stock), so every operation
// inherits deadlines, pinned TLS, and instrumentation.
func MigrateToFS(ctx context.Context, dsn string, pol dbenv.EndpointPolicy, chain string, files fs.FS, dir, table string, target *uint) error {
	return migrateToFS(ctx, dsn, pol, chain, files, dir, table, target)
}

func migrateToFS(ctx context.Context, dsn string, pol dbenv.EndpointPolicy, chain string, files fs.FS, dir, table string, target *uint) error {
	src, err := iofs.New(files, dir)
	if err != nil {
		return fmt.Errorf("pgutil: %s: migrate source: %w", chain, err)
	}
	poolCfg, err := dbenv.PoolConfig(dsn, pol)
	if err != nil {
		return err
	}
	sink, phases := migratedb.CaptureSink(12)
	drv, err := migratedb.Open(ctx, migratedb.Config{
		ConnConfig: *poolCfg.ConnConfig,
		Table:      table,
		Sink:       sink,
	})
	if err != nil {
		return fmt.Errorf("pgutil: %s: migrate driver: %w (phases: %s)", chain, err, phases())
	}
	m, err := migrate.NewWithInstance("iofs", src, "migratedb", drv)
	if err != nil {
		_ = drv.Close()
		return fmt.Errorf("pgutil: %s: migrate instance: %w", chain, err)
	}
	defer func() { _, _ = m.Close() }()
	if target == nil {
		if err := m.Up(); err != nil && err != migrate.ErrNoChange {
			return fmt.Errorf("%w (phases: %s)", diagnoseMigrateErr(m, files, dir, "up", err), phases())
		}
	} else if err := m.Migrate(*target); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("%w (phases: %s)", diagnoseMigrateErr(m, files, dir, fmt.Sprintf("to v%d", *target), err), phases())
	}
	if _, _, err := m.Version(); err != nil {
		return fmt.Errorf("pgutil: %s: migrate version: %w", chain, err)
	}
	return nil
}
