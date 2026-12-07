//go:build !wasip1

// nina-host is a WASM module only (main.go): GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared ./cmd/nina-host.
package main

func main() {
	println("nina-host is a WASM module for Nina: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared")
}
