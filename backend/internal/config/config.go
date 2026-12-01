// Package config membaca konfigurasi dari environment. Rahasia tidak pernah ditulis ke log.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr        string // alamat bind API, default 127.0.0.1:8090
	AppURL      string // URL publik tanpa garis miring akhir, mis. https://leadgen.arvepos.com
	DatabaseURL string
	StaticDir   string // hasil build frontend (opsional)

	IpaymuVA      string
	IpaymuAPIKey  string
	IpaymuEnv     string // sandbox | production
	IpaymuBaseURL string

	TelegramToken  string
	TelegramChatID string

	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	MailFrom string

	BootstrapAdminEmail    string
	BootstrapAdminPassword string
	BootstrapAgentToken    string

	CookieSecure bool
}

func Load() (*Config, error) {
	c := &Config{
		Addr:                   env("LEADGEN_ADDR", "127.0.0.1:8090"),
		AppURL:                 strings.TrimRight(env("APP_URL", ""), "/"),
		DatabaseURL:            env("DATABASE_URL", ""),
		StaticDir:              env("LEADGEN_STATIC_DIR", ""),
		IpaymuVA:               strings.TrimSpace(os.Getenv("IPAYMU_VA")),
		IpaymuAPIKey:           strings.TrimSpace(os.Getenv("IPAYMU_API_KEY")),
		IpaymuEnv:              env("IPAYMU_ENV", "sandbox"),
		TelegramToken:          os.Getenv("LEADGEN_TELEGRAM_BOT_TOKEN"),
		TelegramChatID:         os.Getenv("LEADGEN_TELEGRAM_CHAT_ID"),
		SMTPHost:               os.Getenv("SMTP_HOST"),
		SMTPUser:               os.Getenv("SMTP_USER"),
		SMTPPass:               os.Getenv("SMTP_PASS"),
		MailFrom:               os.Getenv("MAIL_FROM"),
		BootstrapAdminEmail:    strings.ToLower(strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))),
		BootstrapAdminPassword: os.Getenv("ADMIN_PASSWORD"),
		BootstrapAgentToken:    os.Getenv("AGENT_BOOTSTRAP_TOKEN"),
	}
	c.SMTPPort, _ = strconv.Atoi(env("SMTP_PORT", "587"))
	c.IpaymuBaseURL = "https://sandbox.ipaymu.com"
	if c.IpaymuEnv == "production" {
		c.IpaymuBaseURL = "https://my.ipaymu.com"
	} else {
		c.IpaymuEnv = "sandbox"
	}
	c.CookieSecure = strings.HasPrefix(c.AppURL, "https://")
	if c.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL wajib diisi")
	}
	if c.AppURL == "" {
		return nil, errors.New("APP_URL wajib diisi")
	}
	return c, nil
}

func (c *Config) IpaymuReady() bool { return c.IpaymuVA != "" && c.IpaymuAPIKey != "" }

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}
