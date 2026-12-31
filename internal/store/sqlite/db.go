package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/store"
	_ "modernc.org/sqlite"
)

//go:embed migrations/server/*.sql
var serverMigrationsFS embed.FS

//go:embed migrations/local/*.sql
var localMigrationsFS embed.FS

type sqlExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ServerStore implements store.Store backed by modernc.org/sqlite in WAL mode
// with a dedicated single-writer pool (MaxOpenConns=1) and concurrent read pool.
type ServerStore struct {
	wdb    *sql.DB
	rdb    *sql.DB
	tx     *sql.Tx
	shared bool // true for :memory: where wdb == rdb
}

// Compile-time check that *ServerStore implements store.Store.
var _ store.Store = (*ServerStore)(nil)

// OpenServerDB opens (or creates) the remote server SQLite database, applies PRAGMAs,
// and runs idempotent embedded server schema migrations.
func OpenServerDB(dbPath string) (*ServerStore, error) {
	wdb, rdb, shared, err := openPools(dbPath)
	if err != nil {
		return nil, err
	}
	if err := runMigrations(context.Background(), wdb, dbPath, serverMigrationsFS, "migrations/server"); err != nil {
		_ = closePools(wdb, rdb, shared)
		return nil, err
	}
	return &ServerStore{wdb: wdb, rdb: rdb, shared: shared}, nil
}

// LocalStore implements store.LocalStore backed by ~/.devsite/local.db.
type LocalStore struct {
	wdb    *sql.DB
	rdb    *sql.DB
	shared bool
}

// Compile-time check that *LocalStore implements store.LocalStore.
var _ store.LocalStore = (*LocalStore)(nil)

// OpenLocalDB opens (or creates) the local daemon SQLite database and runs embedded local migrations.
func OpenLocalDB(dbPath string) (*LocalStore, error) {
	wdb, rdb, shared, err := openPools(dbPath)
	if err != nil {
		return nil, err
	}
	if err := runMigrations(context.Background(), wdb, dbPath, localMigrationsFS, "migrations/local"); err != nil {
		_ = closePools(wdb, rdb, shared)
		return nil, err
	}
	return &LocalStore{wdb: wdb, rdb: rdb, shared: shared}, nil
}

func (s *ServerStore) writeExec() sqlExecutor {
	if s.tx != nil {
		return s.tx
	}
	return s.wdb
}

func (s *ServerStore) readExec() sqlExecutor {
	if s.tx != nil {
		return s.tx
	}
	return s.rdb
}

// Tx runs fn inside a BEGIN IMMEDIATE transaction. Nested Tx calls reuse the active transaction.
func (s *ServerStore) Tx(ctx context.Context, fn func(tx store.Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	sqlTx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin sqlite tx: %w", err)
	}
	txStore := &ServerStore{
		wdb:    s.wdb,
		rdb:    s.rdb,
		tx:     sqlTx,
		shared: s.shared,
	}
	if err := fn(txStore); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return fmt.Errorf("commit sqlite tx: %w", err)
	}
	return nil
}

func (s *ServerStore) Ping(ctx context.Context) error {
	return s.readExec().QueryRowContext(ctx, "SELECT 1").Scan(new(int))
}

func (s *ServerStore) JournalMode(ctx context.Context) (string, error) {
	var mode string
	if err := s.readExec().QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(mode)), nil
}

func (s *ServerStore) Close() error {
	if s.tx != nil {
		return nil
	}
	return closePools(s.wdb, s.rdb, s.shared)
}

func (l *LocalStore) Ping(ctx context.Context) error {
	return l.rdb.QueryRowContext(ctx, "SELECT 1").Scan(new(int))
}

func (l *LocalStore) Close() error {
	return closePools(l.wdb, l.rdb, l.shared)
}

func openPools(dbPath string) (wdb *sql.DB, rdb *sql.DB, shared bool, err error) {
	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if !isMemory {
		if mkErr := os.MkdirAll(filepath.Dir(dbPath), 0o750); mkErr != nil {
			return nil, nil, false, fmt.Errorf("create db directory: %w", mkErr)
		}
	}

	writeDSN := buildDSN(dbPath, isMemory, true)
	wdb, err = sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, nil, false, fmt.Errorf("open sqlite write pool: %w", err)
	}
	wdb.SetMaxOpenConns(1)
	wdb.SetMaxIdleConns(1)
	wdb.SetConnMaxLifetime(0)

	if err := applyPragmas(wdb, isMemory); err != nil {
		_ = wdb.Close()
		return nil, nil, false, fmt.Errorf("init sqlite write pragmas: %w", err)
	}

	if isMemory {
		return wdb, wdb, true, nil
	}

	readDSN := buildDSN(dbPath, false, false)
	rdb, err = sql.Open("sqlite", readDSN)
	if err != nil {
		_ = wdb.Close()
		return nil, nil, false, fmt.Errorf("open sqlite read pool: %w", err)
	}
	maxReaders := runtime.NumCPU()
	if maxReaders > 4 {
		maxReaders = 4
	}
	if maxReaders < 1 {
		maxReaders = 1
	}
	rdb.SetMaxOpenConns(maxReaders)
	rdb.SetMaxIdleConns(maxReaders)
	rdb.SetConnMaxLifetime(0)

	if err := rdb.Ping(); err != nil {
		_ = rdb.Close()
		_ = wdb.Close()
		return nil, nil, false, fmt.Errorf("ping sqlite read pool: %w", err)
	}
	return wdb, rdb, false, nil
}

func buildDSN(dbPath string, isMemory bool, isWriter bool) string {
	params := url.Values{}
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "temp_store(MEMORY)")
	params.Add("_pragma", "cache_size(-16000)")
	if !isMemory {
		params.Add("_pragma", "journal_mode(WAL)")
	}
	if isWriter {
		params.Set("_txlock", "immediate")
	}

	if isMemory {
		if strings.HasPrefix(dbPath, "file:") {
			if strings.Contains(dbPath, "?") {
				return dbPath + "&" + params.Encode()
			}
			return dbPath + "?" + params.Encode()
		}
		return "file::memory:?" + params.Encode()
	}

	clean := filepath.ToSlash(dbPath)
	return "file:" + clean + "?" + params.Encode()
}

func applyPragmas(db *sql.DB, isMemory bool) error {
	stmts := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA temp_store = MEMORY;",
		"PRAGMA cache_size = -16000;",
	}
	if !isMemory {
		stmts = append([]string{"PRAGMA journal_mode = WAL;"}, stmts...)
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

func closePools(wdb, rdb *sql.DB, shared bool) error {
	var firstErr error
	if !shared && rdb != nil {
		if err := rdb.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if wdb != nil {
		_, _ = wdb.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
		if err := wdb.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type migrationFile struct {
	version     int
	name        string
	sql         string
	checksum    string
	rawChecksum string
}

func runMigrations(ctx context.Context, db *sql.DB, dbPath string, fsys embed.FS, dir string) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return fmt.Errorf("read embedded migrations %s: %w", dir, err)
	}

	var migrations []migrationFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		ver, err := parseMigrationVersion(entry.Name())
		if err != nil {
			return err
		}
		raw, err := fs.ReadFile(fsys, dir+"/"+entry.Name())
		if err != nil {
			return fmt.Errorf("read migration %s: %w", entry.Name(), err)
		}
		rawSum := sha256.Sum256(raw)
		normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
		normSum := sha256.Sum256([]byte(normalized))
		migrations = append(migrations, migrationFile{
			version:     ver,
			name:        entry.Name(),
			sql:         normalized,
			checksum:    hex.EncodeToString(normSum[:]),
			rawChecksum: hex.EncodeToString(rawSum[:]),
		})
	}
	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	if len(migrations) == 0 {
		return nil
	}

	// Ensure schema_migrations exists before inspecting applied versions.
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version     INTEGER PRIMARY KEY,
			name        TEXT    NOT NULL,
			checksum    TEXT    NOT NULL,
			applied_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		);
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	var userVersion int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return fmt.Errorf("read PRAGMA user_version: %w", err)
	}
	maxEmbedded := migrations[len(migrations)-1].version
	if userVersion > maxEmbedded {
		return fmt.Errorf("database schema version (%d) is newer than binary (%d); please upgrade devsite", userVersion, maxEmbedded)
	}

	applied := make(map[int]string)
	rows, err := db.QueryContext(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("query schema_migrations: %w", err)
	}
	for rows.Next() {
		var v int
		var cs string
		if err := rows.Scan(&v, &cs); err != nil {
			_ = rows.Close()
			return err
		}
		applied[v] = cs
	}
	if err := rows.Close(); err != nil {
		return err
	}

	var pending []migrationFile
	for _, m := range migrations {
		if existingCS, ok := applied[m.version]; ok {
			if existingCS != m.checksum && existingCS != m.rawChecksum {
				return fmt.Errorf("migration %04d (%s) checksum mismatch: db=%s embedded=%s", m.version, m.name, existingCS, m.checksum)
			}
			continue
		}
		pending = append(pending, m)
	}
	if len(pending) == 0 {
		return nil
	}

	// Create hot backup before migrating an existing non-empty database (user_version > 0).
	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if !isMemory && userVersion > 0 {
		backupDir := filepath.Join(filepath.Dir(dbPath), "backups")
		if err := os.MkdirAll(backupDir, 0o750); err != nil {
			return fmt.Errorf("create backups directory: %w", err)
		}
		backupName := fmt.Sprintf("%s-v%04d-%s.db", strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath)), userVersion, time.Now().UTC().Format("20060102T150405Z"))
		backupPath := filepath.ToSlash(filepath.Join(backupDir, backupName))
		escaped := strings.ReplaceAll(backupPath, "'", "''")
		if _, err := db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
			return fmt.Errorf("pre-migration backup failed: %w", err)
		}
	}

	for _, m := range pending {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
			m.version, m.name, m.checksum, formatTimeUTC(time.Now()),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("update user_version to %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", m.name, err)
		}
	}
	return nil
}

func parseMigrationVersion(filename string) (int, error) {
	parts := strings.SplitN(filename, "_", 2)
	if len(parts) < 2 {
		return 0, fmt.Errorf("invalid migration filename %q", filename)
	}
	v, err := strconv.Atoi(parts[0])
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid migration version prefix in %q", filename)
	}
	return v, nil
}

func formatTimeUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatNullTimeUTC(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339), Valid: true}
}

func parseTimeUTC(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func parseNullTimeUTC(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || strings.TrimSpace(ns.String) == "" {
		return nil, nil
	}
	t, err := parseTimeUTC(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func ptrToNullString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

func nullFloat64Ptr(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

func ptrToNullFloat64(f *float64) sql.NullFloat64 {
	if f == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *f, Valid: true}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed: UNIQUE")
}
