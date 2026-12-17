package dbenv

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MigrationFingerprint hashes a migration chain: sorted file names +
// contents of every *.up.sql and *.down.sql in dir. Pure (no DB).
// The local test runner and testdb each compute this independently;
// disagreement fails closed, so a tree mutated mid-run can never
// silently reuse a template built from older migrations.
func MigrationFingerprint(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("dbenv: fingerprint read %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasSuffix(n, ".up.sql") || strings.HasSuffix(n, ".down.sql") {
			files = append(files, n)
		}
	}
	if len(files) == 0 {
		return "", fmt.Errorf("dbenv: fingerprint %s: no migration files", dir)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return "", fmt.Errorf("dbenv: fingerprint read %s: %w", f, err)
		}
		fmt.Fprintf(h, "%s\x00%x\n", f, sha256.Sum256(raw))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
