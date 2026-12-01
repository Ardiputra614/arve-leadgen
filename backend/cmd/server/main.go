// Command server menjalankan API ARVE Leadgen (bind ke localhost, di belakang Nginx).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/config"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/server"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("konfigurasi", "err", err)
		os.Exit(1)
	}
	st, err := store.Open(cfg.DatabaseURL)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := st.Migrate(ctx); err != nil {
		slog.Error("migrasi", "err", err)
		os.Exit(1)
	}
	if created, err := st.EnsureOwner(ctx, cfg.BootstrapAdminEmail, cfg.BootstrapAdminPassword); err != nil {
		slog.Error("akun owner", "err", err)
		os.Exit(1)
	} else if created {
		slog.Info("akun owner dibuat; hapus ADMIN_PASSWORD dari env sekarang", "email", cfg.BootstrapAdminEmail)
	}
	if err := st.EnsureAgentToken(ctx, "bootstrap", cfg.BootstrapAgentToken); err != nil {
		slog.Error("token agent", "err", err)
		os.Exit(1)
	}
	if !cfg.IpaymuReady() {
		slog.Warn("iPaymu belum dikonfigurasi: pesanan bisa dibuat, tapi belum bisa dibayar")
	}

	srv := server.New(cfg, st)
	go srv.RunScheduler(ctx)
	httpSrv := &http.Server{Addr: cfg.Addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
	}()
	slog.Info("ARVE Leadgen berjalan", "addr", cfg.Addr, "ipaymu", cfg.IpaymuEnv)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("http", "err", err)
		os.Exit(1)
	}
}
