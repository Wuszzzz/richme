package runtimeconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigurationPrecedenceAndNewFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "richme.json")
	if e := os.WriteFile(path, []byte(`{"listen":"127.0.0.1:18990","web_dir":"web","storage":{"driver":"sqlite","data_dir":"data"},"backup":{"directory":"backups","interval_hours":24}}`), 0600); e != nil {
		t.Fatal(e)
	}
	env := map[string]string{"LEDGER_LISTEN": "127.0.0.1:18991", "LEDGER_DB_PATH": filepath.Join(root, "elsewhere", "index.sqlite3")}
	c, e := Load(path, func(k string) string { return env[k] })
	if e != nil {
		t.Fatal(e)
	}
	if c.Listen != "127.0.0.1:18991" || c.WebDir != filepath.Join(root, "web") || c.DBPath != env["LEDGER_DB_PATH"] || c.Backup.Directory != filepath.Join(root, "backups") {
		t.Fatal(c)
	}
	if e = WriteNew(path, c); !os.IsExist(e) {
		t.Fatal("existing configuration overwritten", e)
	}
	c.Storage.Driver = "postgresql"
	if e = c.Validate(); e == nil {
		t.Fatal("unsupported driver silently accepted")
	}
}

func TestBackupEnvironmentAndDefaults(t *testing.T) {
	c, e := Load("", func(string) string { return "" })
	if e != nil || c.Backup.IntervalHours != 24 || c.Backup.RetainDays != 30 || c.Backup.MinKeep != 7 || c.Operations.MinFreeMB != 256 {
		t.Fatal(c, e)
	}
	env := map[string]string{"LEDGER_BACKUP_INTERVAL_HOURS": "6", "LEDGER_BACKUP_RETAIN_DAYS": "60", "LEDGER_BACKUP_MIN_KEEP": "10", "LEDGER_MIN_FREE_MB": "512"}
	c, e = Load("", func(k string) string { return env[k] })
	if e != nil || c.Backup.IntervalHours != 6 || c.Backup.RetainDays != 60 || c.Backup.MinKeep != 10 || c.Operations.MinFreeMB != 512 {
		t.Fatal(c, e)
	}
	for _, value := range []string{"bad", "-1", "8761"} {
		env["LEDGER_BACKUP_INTERVAL_HOURS"] = value
		if _, e = Load("", func(k string) string { return env[k] }); e == nil {
			t.Fatal("invalid backup interval accepted")
		}
	}
}
