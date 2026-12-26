//go:build ignore

// Run with go run ./scripts/codex-helper-keygen.go <new private env file>.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./scripts/codex-helper-keygen.go <new private env file>")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	// Only the public key belongs in build logs or GitHub Actions.
	out, err := os.OpenFile(os.Args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		log.Fatal(err)
	}
	_, err = fmt.Fprintln(out, "CODEX_HELPER_SIGNING_SEED="+base64.StdEncoding.EncodeToString(priv.Seed()))
	closeErr := out.Close()
	if err != nil {
		log.Fatal(err)
	}
	if closeErr != nil {
		log.Fatal(closeErr)
	}
	fmt.Println("CODEX_HELPER_PUBLIC_KEY=" + base64.StdEncoding.EncodeToString(pub))
}
