// verify-pixiu verifies all imported table contents in a disposable local database.
package main

import (
	"context"
	"encoding/json"
	"local/ledger/internal/pixiucore"
	"log"
	"os"
	"path/filepath"
)

func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	snap, e := pixiucore.DecodeSnapshot(os.Stdin)
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "ledger-verify-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	s, e := pixiucore.Create(filepath.Join(dir, "book.db"), false)
	if e != nil {
		return e
	}
	defer s.DB.Close()
	report, e := s.Import(context.Background(), snap, "verification")
	if e != nil {
		return e
	}
	_, e = s.Analytics(context.Background(), "2026-12-01", "2026-12-31")
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"import": report, "analytics_ready": true})
}
