# ARVE Leadgen

Jasa riset prospek B2B yang berjalan sendiri. Klien memesan dan membayar lewat portal, ARVE AGENT meriset prospek dari sumber publik, QC otomatis menyaring, lalu laporan CSV dikirim ke klien. Pemilik hanya menerima laporan dan turun tangan saat ada danger action.

| Dokumen | Isi |
| --- | --- |
| [PRD.md](PRD.md) | Produk v1.2 mode otonom: alur, danger action, masa kalibrasi, aturan data, harga, roadmap |
| [SPEC.md](SPEC.md) | Arsitektur, model data, API, pembayaran, QC, otomasi, keamanan, pengujian |
| [AGENT.md](AGENT.md) | Hasil audit `arve-agent`, cara memasang integrasi MCP, aturan wajib agent, daftar skill |
| [skills/](skills/) | 9 skill ARVE AGENT (`SKILL.md`) |

## Status

| Bagian | Status |
| --- | --- |
| Backend Go (portal, admin, iPaymu, MCP, QC, otomasi) | Selesai. Tes unit + integrasi PostgreSQL lolos |
| Frontend (portal klien + dashboard admin) | Selesai. Diuji di browser (Playwright) |
| iPaymu | Kode mengikuti pola ARVEPoS. **Belum diuji dengan sandbox iPaymu sungguhan** |
| Email, Telegram | Kode selesai. Belum diuji dengan akun sungguhan |
| Integrasi ARVE AGENT | Endpoint MCP diuji dengan klien JSON-RPC. **Belum diuji dengan ARVE AGENT sungguhan** |
| 2FA owner | Belum. Wajib sebelum production |
| Deploy VPS | Belum. Menunggu persetujuan pemilik |

## Menjalankan secara lokal

Kebutuhan: Go 1.24+, Node 20+, PostgreSQL 13+.

```bash
# 1. Database
createdb leadgen

# 2. Backend (migrasi otomatis saat start)
export DATABASE_URL="postgres://localhost/leadgen?sslmode=disable" APP_URL="http://localhost:8090"
export ADMIN_EMAIL=owner@arvepos.com ADMIN_PASSWORD="password-minimal-12-karakter"
export LEADGEN_STATIC_DIR=../frontend/dist
make backend && ./backend/bin/leadgen

# 3. Frontend (terminal lain)
cd frontend && npm install && npm run dev     # build ulang otomatis ke dist/
```

Buka `http://localhost:8090` (portal) dan `http://localhost:8090/admin` (dashboard).

## Tes

```bash
make test                                                   # unit
LEADGEN_TEST_DATABASE_URL="postgres://…/leadgen_test" make test   # + integrasi (database KOSONG khusus tes; schema dihapus)
```

## Uji sandbox iPaymu (wajib sebelum production)

1. Isi `IPAYMU_ENV=sandbox`, `IPAYMU_VA`, `IPAYMU_API_KEY` sandbox.
2. Pastikan `APP_URL` bisa diakses iPaymu (staging dengan HTTPS).
3. Buat order dari portal, bayar di halaman sandbox iPaymu.
4. Cek di dashboard → Order → detail: log event harus berisi `callback` → `paid`.
5. Uji juga: biarkan satu order kedaluwarsa, dan cek bahwa callback ARVEPoS (reference tanpa `LG-`) tercatat `foreign` tanpa mengubah apa pun.
6. Catat di sini apakah URL callback di dashboard iPaymu atau `notifyUrl` dari kode yang dipakai bila keduanya diisi.

## Deploy ke VPS

Tidak ada langkah ini yang dijalankan otomatis. Setiap langkah di VPS butuh persetujuan pemilik.

1. **Audit read-only dulu**: `free -h`, `df -h`, `systemctl list-units --type=service --state=running`, `ss -ltnp`, `nginx -T | grep server_name`. Pastikan port 8090 kosong dan RAM cukup.
2. Database di Neon (terpisah dari ARVEPoS), region terdekat ke VPS.
3. Buat user: `useradd --system --home /opt/arve-leadgen leadgen`.
4. Build: `make build`. Rilis ke folder bertanggal, lalu symlink:
   ```
   /opt/arve-leadgen/releases/20261201-2300/{leadgen, dist/}
   /opt/arve-leadgen/current -> releases/20261201-2300
   ```
5. Env di `/etc/arve-leadgen/env` (contoh: `.env.example`), `chmod 600`, pemilik `root:leadgen`.
6. `deploy/arve-leadgen.service` → `/etc/systemd/system/`, lalu `systemctl daemon-reload && systemctl enable --now arve-leadgen`. Service dibatasi `MemoryMax=256M`, `CPUQuota=50%`.
7. `deploy/nginx-leadgen.conf` sebagai file **baru** di `sites-available`, `nginx -t`, lalu reload. Konfigurasi situs lain tidak disentuh. SSL lewat certbot.
8. Setelah owner terbuat, hapus `ADMIN_PASSWORD` dari env.
9. Backup harian: `deploy/backup.sh` lewat cron.
10. Pasang integrasi agent sesuai [AGENT.md](AGENT.md).

**Rollback**: arahkan symlink `current` ke rilis sebelumnya lalu `systemctl restart arve-leadgen`. Migrasi bersifat menambah. Untuk mengembalikan data, restore dari backup `pg_dump`.

Kebutuhan resource belum diukur di VPS. Batas systemd di atas adalah pagar pengaman, bukan hasil benchmark.

## Catatan teknis

- Dependency Go di-vendor (`backend/vendor/`), jadi build tidak butuh internet.
- Router memakai `net/http` bawaan Go dan frontend dibundel dengan esbuild + Tailwind 4 (alasan di SPEC.md).
- Akun iPaymu dipakai bersama ARVEPoS. Reference Leadgen selalu berawalan `LG-`. Jangan pakai `DEP-`.
