package receipts

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/dbenv"
	"github.com/PithomLabs/miniapp-studio/pgutil"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrationsTable isolates this chain's version tracking; one version
// table per chain so chains never collide.
const MigrationsTable = "receipts_schema_migrations"

// Migrate applies pending receipts-chain migrations. Chain prerequisites
// (framework baseline + studio_app role) are harness-owned and fail
// loudly when missing.
func Migrate(ctx context.Context, dsn string, pol dbenv.EndpointPolicy) error {
	return pgutil.MigrateFS(ctx, dsn, pol, "receipts", migrationFiles, "migrations", MigrationsTable)
}

// MigrateOnce converges a database to the latest receipts version at most
// once per DSN per process. Test-setup use only: production and
// owner-terminal code migrate through Migrate (explicit convergence).
func MigrateOnce(ctx context.Context, dsn string, pol dbenv.EndpointPolicy) error {
	return pgutil.MigrateOnceFS(ctx, dsn, pol, "receipts", migrationFiles, "migrations", MigrationsTable)
}

// LatestVersion returns the highest embedded receipts migration version.
func LatestVersion() (uint, error) {
	return pgutil.LatestVersion(migrationFiles, "migrations")
}

// CurrentVersion reads the applied receipts-chain version (0 when never migrated).
func CurrentVersion(ctx context.Context, pool *pgxpool.Pool) (uint, bool, error) {
	return pgutil.CurrentVersion(ctx, pool, MigrationsTable)
}
