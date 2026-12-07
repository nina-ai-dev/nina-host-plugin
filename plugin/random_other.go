//go:build !wasip1

package plugin

import "crypto/rand"

// randomKey: the host build's (tests); the module's is random_wasip1.go.
func randomKey(b []byte) error {
	_, err := rand.Read(b)
	return err
}
