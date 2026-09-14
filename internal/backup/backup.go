// Package backup runs periodic, consistent SQLite snapshots in the background.
//
// It uses `VACUUM INTO`, which produces a complete, consistent copy of the database
// even while the app is actively reading and writing — unlike a plain file copy of a
// WAL-mode database, which can be torn or missing recent commits.
package backup

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Dir      string        // where snapshots are written
	Keep     int           // how many snapshots to retain
	Interval time.Duration // time between snapshots
}

// ConfigFromEnv reads BACKUP_DIR, BACKUP_KEEP, BACKUP_INTERVAL_HOURS with sane defaults.
func ConfigFromEnv() Config {
	cfg := Config{Dir: "/data/backups", Keep: 14, Interval: 24 * time.Hour}
	if v := os.Getenv("BACKUP_DIR"); v != "" {
		cfg.Dir = v
	}
	if n, err := strconv.Atoi(os.Getenv("BACKUP_KEEP")); err == nil && n > 0 {
		cfg.Keep = n
	}
	if n, err := strconv.Atoi(os.Getenv("BACKUP_INTERVAL_HOURS")); err == nil && n > 0 {
		cfg.Interval = time.Duration(n) * time.Hour
	}
	return cfg
}

// Start takes one snapshot shortly after boot, then one every cfg.Interval.
func Start(db *sql.DB, cfg Config) {
	if err := os.MkdirAll(cfg.Dir, 0755); err != nil {
		log.Printf("backup: cannot create dir %s: %v", cfg.Dir, err)
		return
	}
	log.Printf("backup: enabled — dir=%s keep=%d every=%s", cfg.Dir, cfg.Keep, cfg.Interval)
	go func() {
		run(db, cfg)
		ticker := time.NewTicker(cfg.Interval)
		defer ticker.Stop()
		for range ticker.C {
			run(db, cfg)
		}
	}()
}

func run(db *sql.DB, cfg Config) {
	name := fmt.Sprintf("room9-%s.db", time.Now().Format("2006-01-02-150405"))
	path := filepath.Join(cfg.Dir, name)
	// VACUUM INTO takes a string literal, not a bound parameter. The path is
	// server-generated (no user input); escape single quotes just in case.
	safe := strings.ReplaceAll(path, "'", "''")
	if _, err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", safe)); err != nil {
		log.Printf("backup: snapshot failed: %v", err)
		return
	}
	log.Printf("backup: wrote %s", path)
	prune(cfg)
}

func prune(cfg Config) {
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "room9-") && strings.HasSuffix(e.Name(), ".db") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files) // timestamped names sort oldest-first
	for len(files) > cfg.Keep {
		os.Remove(filepath.Join(cfg.Dir, files[0]))
		files = files[1:]
	}
}
