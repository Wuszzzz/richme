package runtimeconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

type Config struct {
	Listen  string `json:"listen"`
	WebDir  string `json:"web_dir"`
	Storage struct {
		Driver  string `json:"driver"`
		DataDir string `json:"data_dir"`
	} `json:"storage"`
	Backup struct {
		Directory     string `json:"directory"`
		IntervalHours int    `json:"interval_hours"`
		RetainDays    int    `json:"retain_days"`
		MinKeep       int    `json:"min_keep"`
	} `json:"backup"`
	Operations struct {
		MinFreeMB int `json:"min_free_mb"`
	} `json:"operations"`
	DBPath string `json:"-"`
}

func Defaults() Config {
	var c Config
	c.Listen, c.WebDir = "127.0.0.1:18770", "../web"
	c.Storage.Driver, c.Storage.DataDir = "sqlite", "./data"
	c.Backup.IntervalHours, c.Backup.RetainDays, c.Backup.MinKeep = 24, 30, 7
	c.Operations.MinFreeMB = 256
	return c
}

func Load(path string, lookup func(string) string) (Config, error) {
	c := Defaults()
	if path != "" {
		file, e := os.Open(path)
		if e != nil {
			return c, e
		}
		defer file.Close()
		decoder := json.NewDecoder(file)
		decoder.DisallowUnknownFields()
		if e = decoder.Decode(&c); e != nil {
			return c, e
		}
		var extra any
		if e = decoder.Decode(&extra); e != io.EOF {
			return c, errors.New("configuration must contain one JSON object")
		}
		for _, value := range []*string{&c.WebDir, &c.Storage.DataDir, &c.Backup.Directory} {
			if *value != "" && !filepath.IsAbs(*value) {
				*value = filepath.Join(filepath.Dir(path), *value)
			}
		}
	}
	for key, target := range map[string]*string{"LEDGER_LISTEN": &c.Listen, "LEDGER_WEB_DIR": &c.WebDir, "LEDGER_DATA_DIR": &c.Storage.DataDir, "LEDGER_BACKUP_DIR": &c.Backup.Directory} {
		if value := lookup(key); value != "" {
			*target = value
		}
	}
	for key, target := range map[string]*int{"LEDGER_BACKUP_INTERVAL_HOURS": &c.Backup.IntervalHours, "LEDGER_BACKUP_RETAIN_DAYS": &c.Backup.RetainDays, "LEDGER_BACKUP_MIN_KEEP": &c.Backup.MinKeep, "LEDGER_MIN_FREE_MB": &c.Operations.MinFreeMB} {
		if value := lookup(key); value != "" {
			n, e := strconv.Atoi(value)
			if e != nil {
				return c, fmt.Errorf("%s must be an integer", key)
			}
			*target = n
		}
	}
	c.DBPath = filepath.Join(c.Storage.DataDir, "ledger.sqlite3")
	if value := lookup("LEDGER_DB_PATH"); value != "" {
		c.DBPath, c.Storage.DataDir = value, filepath.Dir(value)
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	if c.Storage.Driver != "sqlite" {
		return fmt.Errorf("storage driver %q is not implemented; supported driver: sqlite", c.Storage.Driver)
	}
	if c.Storage.DataDir == "" || c.WebDir == "" {
		return errors.New("data_dir and web_dir are required")
	}
	if _, _, e := net.SplitHostPort(c.Listen); e != nil {
		return fmt.Errorf("invalid listen address: %w", e)
	}
	if c.Backup.IntervalHours < 0 || c.Backup.IntervalHours > 8760 {
		return errors.New("backup.interval_hours must be between 0 and 8760")
	}
	if c.Backup.RetainDays < 1 || c.Backup.RetainDays > 3650 || c.Backup.MinKeep < 1 || c.Backup.MinKeep > 1000 {
		return errors.New("backup retain_days must be 1–3650 and min_keep 1–1000")
	}
	if c.Operations.MinFreeMB < 16 || c.Operations.MinFreeMB > 1048576 {
		return errors.New("operations.min_free_mb must be 16–1048576")
	}
	return nil
}

func WriteNew(path string, c Config) error {
	if e := c.Validate(); e != nil {
		return e
	}
	for _, value := range []*string{&c.WebDir, &c.Storage.DataDir, &c.Backup.Directory} {
		if *value != "" {
			absolute, e := filepath.Abs(*value)
			if e != nil {
				return e
			}
			*value = absolute
		}
	}
	file, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if e = encoder.Encode(c); e != nil {
		file.Close()
		os.Remove(path)
		return e
	}
	return file.Close()
}
