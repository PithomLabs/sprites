package pgutil

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// RandomHex returns n random bytes as lowercase hex.
func RandomHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("pgutil: random: %w", err)
	}
	return hex.EncodeToString(raw), nil
}
