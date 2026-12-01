package store

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Hash password memakai PBKDF2-SHA256 dari pustaka standar Go (tanpa dependency luar).
const pbkdfIter = 600_000

func HashPassword(pw string) (string, error) {
	if len(pw) < 12 {
		return "", UserError("Password minimal 12 karakter.")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pbkdfIter, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdfIter, base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func CheckPassword(stored, pw string) bool {
	p := strings.Split(stored, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(p[1])
	if err != nil || iter < 100_000 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(p[2])
	want, err2 := base64.RawStdEncoding.DecodeString(p[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

type Admin struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// EnsureOwner membuat akun owner pertama dari env bila belum ada admin sama sekali.
func (s *Store) EnsureOwner(ctx context.Context, email, password string) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM admins`).Scan(&n); err != nil || n > 0 {
		return false, err
	}
	if email == "" || password == "" {
		return false, nil
	}
	h, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO admins (email, password_hash, role) VALUES ($1,$2,'owner')`, strings.ToLower(email), h)
	return err == nil, err
}

// Login mengembalikan token sesi (plain, untuk cookie) bila email dan password cocok.
func (s *Store) Login(ctx context.Context, email, password string) (string, *Admin, error) {
	var a Admin
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT id, email, role, password_hash FROM admins WHERE email=$1`, strings.ToLower(strings.TrimSpace(email))).
		Scan(&a.ID, &a.Email, &a.Role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		CheckPassword("pbkdf2-sha256$600000$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", password) // samakan waktu
		return "", nil, UserError("Email atau password salah.")
	}
	if err != nil {
		return "", nil, err
	}
	if !CheckPassword(hash, password) {
		return "", nil, UserError("Email atau password salah.")
	}
	plain, th := RandomToken()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (token_hash, admin_id, expires_at) VALUES ($1,$2,$3)`,
		th, a.ID, s.Now().Add(7*24*time.Hour)); err != nil {
		return "", nil, err
	}
	return plain, &a, nil
}

func (s *Store) AdminBySession(ctx context.Context, token string) (*Admin, error) {
	var a Admin
	err := s.DB.QueryRowContext(ctx, `SELECT a.id, a.email, a.role FROM sessions s JOIN admins a ON a.id=s.admin_id
		WHERE s.token_hash=$1 AND s.expires_at > now()`, HashToken(token)).Scan(&a.ID, &a.Email, &a.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (s *Store) Logout(ctx context.Context, token string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, HashToken(token))
}

func (s *Store) CleanupSessions(ctx context.Context) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
}

// ---------- token agent ----------

// EnsureAgentToken mendaftarkan token bootstrap dari env (sekali) agar agent bisa langsung tersambung.
func (s *Store) EnsureAgentToken(ctx context.Context, name, plain string) error {
	if plain == "" {
		return nil
	}
	if len(plain) < 32 {
		return UserError("AGENT_BOOTSTRAP_TOKEN minimal 32 karakter.")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_tokens (name, token_hash) VALUES ($1,$2) ON CONFLICT (token_hash) DO NOTHING`, name, HashToken(plain))
	return err
}

func (s *Store) AgentByToken(ctx context.Context, plain string) (string, bool) {
	var name string
	err := s.DB.QueryRowContext(ctx, `UPDATE agent_tokens SET last_used_at=now() WHERE token_hash=$1 AND revoked_at IS NULL RETURNING name`, HashToken(plain)).Scan(&name)
	return name, err == nil
}

func (s *Store) CreateAgentToken(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return "", UserError("Nama token 1–60 karakter.")
	}
	plain, h := RandomToken()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_tokens (name, token_hash) VALUES ($1,$2)`, name, h)
	return plain, err
}

func (s *Store) RevokeAgentToken(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_tokens SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	return err
}

func (s *Store) ListAgentTokens(ctx context.Context) ([]map[string]any, error) {
	return s.rows(ctx, `SELECT id, name, created_at, last_used_at, revoked_at FROM agent_tokens ORDER BY created_at DESC`)
}
