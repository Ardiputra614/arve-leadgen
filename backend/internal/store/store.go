// Package store adalah akses PostgreSQL ARVE Leadgen.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

var ErrNotFound = errors.New("tidak ditemukan")

// UserError adalah pesan yang aman ditampilkan ke pengguna.
type UserError string

func (e UserError) Error() string { return string(e) }

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("database tidak terjangkau: %w", err)
	}
	return &Store{DB: db, Now: time.Now}, nil
}

// Migrate menjalankan file migrations/*.sql yang belum pernah dijalankan, berurutan.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		var done bool
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, n).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sqlText, _ := migrationFS.ReadFile("migrations/" + n)
		err := s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(sqlText)); err != nil {
				return fmt.Errorf("migrasi %s: %w", n, err)
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, n)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Audit menambah catatan audit. Gagal mencatat tidak menggagalkan aksi, tapi dikembalikan untuk dicatat log.
func (s *Store) Audit(ctx context.Context, actor, action, object string, detail any) error {
	b, _ := json.Marshal(detail)
	if detail == nil {
		b = []byte("{}")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO audit_logs (actor, action, object, detail) VALUES ($1,$2,$3,$4)`, actor, action, object, string(b))
	return err
}

// Alert mencatat danger action yang menunggu pemilik.
func (s *Store) Alert(ctx context.Context, kind, message, ref string) {
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO alerts (kind, message, ref) VALUES ($1,$2,$3)`, kind, message, ref)
}

func (s *Store) SettingString(ctx context.Context, key, def string) string {
	var raw string
	if s.DB.QueryRowContext(ctx, `SELECT value::text FROM settings WHERE key=$1`, key).Scan(&raw) != nil {
		return def
	}
	var v string
	if json.Unmarshal([]byte(raw), &v) != nil {
		return def
	}
	return v
}

func (s *Store) SettingInt(ctx context.Context, key string, def int) int {
	var raw string
	if s.DB.QueryRowContext(ctx, `SELECT value::text FROM settings WHERE key=$1`, key).Scan(&raw) != nil {
		return def
	}
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		return n
	}
	return def
}

func (s *Store) SetSetting(ctx context.Context, key string, value any) error {
	b, _ := json.Marshal(value)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ($1,$2,now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, string(b))
	return err
}

// RandomToken menghasilkan token acak (URL-safe) dan hash SHA-256-nya untuk disimpan.
func RandomToken() (plain, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	plain = base64.RawURLEncoding.EncodeToString(b)
	return plain, HashToken(plain)
}

func HashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
