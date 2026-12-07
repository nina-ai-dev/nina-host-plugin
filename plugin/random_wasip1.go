//go:build wasip1

package plugin

import (
	"errors"
	"unsafe"
)

// randomKey fills b from the host's random source (WASI random_get) directly: crypto/rand brings math/big, and with
// it fmt, into the module (CI's check: no fmt, reflect, os, encoding/json or net/http in it).
func randomKey(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	if randomGet(unsafe.Pointer(&b[0]), uint32(len(b))) != 0 {
		return errors.New("random_get failed")
	}
	return nil
}

//go:wasmimport wasi_snapshot_preview1 random_get
//go:noescape
func randomGet(buf unsafe.Pointer, n uint32) uint32
