package broker

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/dbenv"
	"github.com/PithomLabs/miniapp-studio/pgutil"
	"github.com/PithomLabs/miniapp-studio/receipts"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrationsTable isolates this chain's version tracking; one version
// table per chain so chains never collide.
const MigrationsTable = "broker_schema_migrations"

// Migrate applies pending broker-chain migrations, converging the
// receipts prerequisite chain first (every broker mutation emits audit
// receipts; the ledger privileges must exist). Chain prerequisites
// (framework baseline, studio_app role) are harness-owned and fail
// loudly when missing.
func Migrate(ctx context.Context, dsn string, pol dbenv.EndpointPolicy) error {
	if err := receipts.Migrate(ctx, dsn, pol); err != nil {
		return err
	}
	return pgutil.MigrateFS(ctx, dsn, pol, "broker", migrationFiles, "migrations", MigrationsTable)
}

// MigrateOnce converges a database to the latest broker version at most
// once per DSN per process (receipts prerequisite included, same
// once-per-process bound). Test-setup use only: production and
// owner-terminal code migrate through Migrate (explicit convergence).
func MigrateOnce(ctx context.Context, dsn string, pol dbenv.EndpointPolicy) error {
	if err := receipts.MigrateOnce(ctx, dsn, pol); err != nil {
		return err
	}
	return pgutil.MigrateOnceFS(ctx, dsn, pol, "broker", migrationFiles, "migrations", MigrationsTable)
}

// LatestVersion returns the highest embedded broker migration version.
func LatestVersion() (uint, error) {
	return pgutil.LatestVersion(migrationFiles, "migrations")
}

// CurrentVersion reads the applied broker-chain version (0 when never migrated).
func CurrentVersion(ctx context.Context, pool *pgxpool.Pool) (uint, bool, error) {
	return pgutil.CurrentVersion(ctx, pool, MigrationsTable)
}
