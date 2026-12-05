package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"local/ledger/internal/instance"
	"local/ledger/internal/ledger"
	"local/ledger/internal/runtimeconfig"
	"os"
	"path/filepath"
)

func runMaintenance(command string, args []string) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	config := flags.String("config", os.Getenv("LEDGER_CONFIG"), "configuration file")
	data := flags.String("data-dir", "", "existing data directory")
	backup := flags.String("backup-dir", "", "backup output directory (offline backup only)")
	if e := flags.Parse(args); e != nil {
		return e
	}
	c, e := runtimeconfig.Load(*config, os.Getenv)
	if e != nil {
		return e
	}
	if *data != "" {
		c.Storage.DataDir = *data
		c.DBPath = filepath.Join(*data, "ledger.sqlite3")
	}
	if *backup != "" {
		c.Backup.Directory = *backup
	}
	if command == "verify" {
		v, e := ledger.VerifyDatabase(context.Background(), c.DBPath)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(v)
	}
	if _, e := os.Stat(c.DBPath); e != nil {
		return fmt.Errorf("existing database is required for backup")
	}
	unlock, e := instance.Lock(c.Storage.DataDir)
	if e != nil {
		return e
	}
	defer unlock()
	s, e := ledger.Open(c.DBPath, "")
	if e != nil {
		return e
	}
	defer s.Close()
	s.Version = version
	s.BackupRetainDays, s.BackupMinKeep = c.Backup.RetainDays, c.Backup.MinKeep
	if c.Backup.Directory != "" {
		s.BackupDir = c.Backup.Directory
	}
	name, e := s.Backup(context.Background())
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "ok", "archive": filepath.Join(s.BackupDir, name)})
}
