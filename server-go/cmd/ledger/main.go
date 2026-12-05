package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"local/ledger/internal/buildinfo"
	"local/ledger/internal/instance"
	"local/ledger/internal/ledger"
	"local/ledger/internal/runtimeconfig"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"
)

// A release may override this through -X main.version; normal builds use the
// same canonical VERSION file as Compose, packaging and CI.
var version string

func init() {
	if version == "" {
		version = buildinfo.Version()
	}
}

func main() {
	syscall.Umask(0077)
	if e := run(os.Args[1:]); e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
func run(args []string) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	switch command {
	case "verify", "backup":
		return runMaintenance(command, args)
	case "mcp-stdio":
		return runMCP(args)
	case "mcp-token":
		return runMCPKey(args, true)
	case "mcp-key":
		return runMCPKey(args, false)
	case "version":
		fmt.Println("RICHME " + version)
		return nil
	case "init":
		flags := flag.NewFlagSet(command, flag.ContinueOnError)
		output := flags.String("config", "richme.json", "new configuration file")
		data := flags.String("data-dir", "./data", "database directory")
		web := flags.String("web-dir", "./web", "H5 directory")
		listen := flags.String("listen", "127.0.0.1:18770", "listen address")
		backup := flags.String("backup-dir", "", "directory for complete server archives")
		hours := flags.Int("backup-interval-hours", 24, "automatic backup interval; 0 disables automatic backups")
		storage := flags.String("storage", "sqlite", "database driver (sqlite)")
		if e := flags.Parse(args); e != nil {
			return e
		}
		c := runtimeconfig.Defaults()
		c.Listen, c.WebDir = *listen, *web
		c.Storage.Driver, c.Storage.DataDir = *storage, *data
		c.Backup.Directory, c.Backup.IntervalHours = *backup, *hours
		if e := runtimeconfig.WriteNew(*output, c); e != nil {
			return e
		}
		fmt.Println("Created " + *output + ". Start with: ledger serve --config " + *output)
		return nil
	case "restore":
		flags := flag.NewFlagSet(command, flag.ContinueOnError)
		archive := flags.String("archive", "", "complete RICHME server archive")
		target := flags.String("data-dir", "", "empty destination directory")
		if e := flags.Parse(args); e != nil {
			return e
		}
		if *archive == "" || *target == "" {
			return errors.New("--archive and --data-dir are required")
		}
		if e := ledger.RestoreBackup(context.Background(), *archive, *target); e != nil {
			return e
		}
		fmt.Println("Restored to " + *target)
		return nil
	case "healthcheck":
		flags := flag.NewFlagSet(command, flag.ContinueOnError)
		target := flags.String("url", "http://127.0.0.1:8080/healthz", "health endpoint")
		if e := flags.Parse(args); e != nil {
			return e
		}
		client := http.Client{Timeout: 3 * time.Second}
		r, e := client.Get(*target)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("healthcheck returned HTTP %d", r.StatusCode)
		}
		return nil
	case "serve":
		flags := flag.NewFlagSet(command, flag.ContinueOnError)
		config := flags.String("config", os.Getenv("LEDGER_CONFIG"), "configuration file")
		data := flags.String("data-dir", "", "override database directory")
		web := flags.String("web-dir", "", "override H5 directory")
		listen := flags.String("listen", "", "override listen address")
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
		if *web != "" {
			c.WebDir = *web
		}
		if *listen != "" {
			c.Listen = *listen
		}
		if e = c.Validate(); e != nil {
			return e
		}
		return serve(c)
	default:
		return fmt.Errorf("unknown command %q; use serve, init, restore, backup, verify, healthcheck, mcp-stdio, mcp-key or version", command)
	}
}
func serve(c runtimeconfig.Config) error {
	if e := os.MkdirAll(filepath.Dir(c.DBPath), 0700); e != nil {
		return e
	}
	unlock, e := instance.Lock(c.Storage.DataDir)
	if e != nil {
		return e
	}
	defer unlock()
	if info, e := os.Stat(filepath.Join(c.WebDir, "index.html")); e != nil || !info.Mode().IsRegular() {
		return errors.New("web_dir does not contain index.html")
	}
	s, e := ledger.Open(c.DBPath, c.WebDir)
	if e != nil {
		return e
	}
	if c.Backup.Directory != "" {
		s.BackupDir = c.Backup.Directory
	}
	s.Version = version
	s.BackupInterval = time.Duration(c.Backup.IntervalHours) * time.Hour
	s.BackupRetainDays, s.BackupMinKeep = c.Backup.RetainDays, c.Backup.MinKeep
	s.MinFreeBytes = uint64(c.Operations.MinFreeMB) << 20
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer s.Close()
	var workers sync.WaitGroup
	workers.Add(3)
	go func() { defer workers.Done(); s.RunSchedules(ctx) }()
	go func() { defer workers.Done(); s.RunWebPush(ctx) }()
	go func() { defer workers.Done(); s.RunBackups(ctx, time.Duration(c.Backup.IntervalHours)*time.Hour) }()
	server := http.Server{Addr: c.Listen, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 120 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("RICHME %s listening on %s (storage: sqlite)", version, c.Listen)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	e = server.ListenAndServe()
	stop()
	<-stopped
	workers.Wait()
	if e != nil && !errors.Is(e, http.ErrServerClosed) {
		return e
	}
	return nil
}
