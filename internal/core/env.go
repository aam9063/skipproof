package core

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// HashEnv hashes the declared variables, so that their values are never stored.
// An unset variable differs from an empty one.
func HashEnv(names []string, lookup func(string) (string, bool)) []EnvHash {
	hashes := []EnvHash{}
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	for _, name := range slices.Compact(sorted) {
		value, set := lookup(name)
		state := "unset"
		if set {
			sum := sha256.Sum256([]byte(name + "\x00" + value))
			state = hex.EncodeToString(sum[:])
		}
		hashes = append(hashes, EnvHash{Name: name, Hash: state})
	}
	return hashes
}
