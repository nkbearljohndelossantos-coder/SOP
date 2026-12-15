package db

import (
	"database/sql"
	"fmt"
	"runtime"

	_ "modernc.org/sqlite"
)

func Open(dbPath string) (*sql.DB, error) {
	journalMode := "WAL"
	if runtime.GOOS == "windows" {
		// DELETE mode avoids -shm/-wal file handle drops on mapped/network Windows drives.
		journalMode = "DELETE"
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(%s)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", dbPath, journalMode)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1) // SQLite single-writer best practice
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := Migrate(conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return conn, nil
}
