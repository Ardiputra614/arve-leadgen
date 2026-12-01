# SPEC ARVE Leadgen v1.2

Spesifikasi teknis sesuai kode di repo ini. Produk dan aturan bisnis ada di `PRD.md`, integrasi agent di `AGENT.md`.

## 1. Arsitektur

```
Klien (browser) ──HTTPS──► Nginx ──► /            dist/ frontend (statis)
                                  ├─► /api/v1/*    ─┐
iPaymu ──callback──────────────► /api/v1/payments/ipaymu/callback
ARVE AGENT ──MCP (Bearer)──────► /mcp           ─┴► leadgen (Go, 127.0.0.1:8090) ──► PostgreSQL (Neon)
                                                        │
                                                        ├─► iPaymu API v2 (buat transaksi, cek status, riwayat)
                                                        ├─► SMTP (email ke klien)
                                                        └─► Telegram Bot API (notifikasi pemilik)
```

| Bagian | Teknologi | Catatan |
| --- | --- | --- |
| Backend | Go 1.24, `net/http` (router bawaan Go 1.22+), `database/sql` + pgx v5 | Satu binary, tanpa framework |
| Database | PostgreSQL 13+ (Neon) | Terpisah dari ARVEPoS. Migrasi otomatis saat start |
| Frontend | React 19 + TypeScript + Tailwind CSS 4, dibundel esbuild | Router kecil buatan sendiri |
| Agent | ARVE AGENT yang sudah ada, lewat MCP | Tidak ada agent kedua |

### Keputusan teknis dan alasannya

| Keputusan | Alasan |
| --- | --- |
| `net/http` bawaan, bukan Gin | Registry modul Go tidak bisa diakses saat pembangunan. Router Go 1.22+ sudah mendukung method + path parameter. Dependency lebih sedikit, binary lebih kecil |
| Dependency Go di-vendor (`backend/vendor/`) | Build di VPS tidak butuh internet atau proxy modul |
| esbuild + Tailwind compile API, bukan Vite | Vite tidak tersedia saat pembangunan. esbuild adalah bundler yang dipakai Vite di dalamnya. Bisa dipindah ke Vite kapan saja tanpa mengubah kode React |
| PBKDF2-SHA256 (600.000 iterasi) dari stdlib Go 1.24, bukan bcrypt | Tanpa dependency `golang.org/x/crypto` |
| MCP untuk agent | Hasil audit: ARVE AGENT tidak punya tool POST HTTP, tapi mendukung MCP |
| Portal klien tanpa login | Link rahasia per order (token 256-bit, disimpan sebagai hash SHA-256). Lebih sederhana untuk klien UMKM |

## 2. Struktur repo

```
arve-leadgen/
├── PRD.md  SPEC.md  AGENT.md  README.md  Makefile  .env.example
├── backend/
│   ├── cmd/server/main.go
│   ├── internal/
│   │   ├── config/      env
│   │   ├── ipaymu/      klien iPaymu v2 + tes signature/status
│   │   ├── payments/    keputusan pelunasan (pola ARVEPoS) + tes semua skenario callback
│   │   ├── qc/          QC otomatis, normalisasi, cek brief + tes
│   │   ├── mcp/         server MCP Streamable HTTP + tes
│   │   ├── store/       PostgreSQL, migrasi, tes integrasi alur penuh
│   │   ├── server/      HTTP API, auth, penjadwal, pengiriman
│   │   ├── mailer/      SMTP + lampiran CSV
│   │   └── notify/      Telegram
│   └── vendor/
├── frontend/   src/ (main, lib, public, admin), scripts/build.mjs
├── skills/     9 skill ARVE AGENT (SKILL.md)
└── deploy/     systemd, nginx, backup
```

## 3. Model data

Migrasi: `backend/internal/store/migrations/001_init.sql`. Semua id UUID (`gen_random_uuid()`), timestamp `timestamptz`.

| Tabel | Isi | Aturan penting |
| --- | --- | --- |
| `admins` | email, password_hash, role owner/operator | email unik |
| `sessions` | token_hash, admin_id, expires_at | token disimpan sebagai hash, 7 hari |
| `packages` | code, name, price, quota, days, active | harga hanya dibaca dari sini |
| `clients` | company, contact_name, email, phone, website | soft delete |
| `orders` | reference `LG-…` unik, access_token_hash, harga dan kuota saat order, status, brief (jsonb), brief_flags, expires_at | CHECK reference diawali `LG-` |
| `payments` | order_id unik, provider_trx_id unik, checkout_url, amount, mode, status, note | |
| `payment_events` | reference, trx_id, source (callback/reconcile/return), outcome, payload | log mentah semua sinyal |
| `campaigns` | order_id unik, niche, cities, business_types (jsonb), quota, deadline, status, pause_reason | |
| `jobs` | campaign_id, kind (research/replacement), status, target, attempts, heartbeat | indeks unik: hanya 1 job `running` |
| `prospects` | data perusahaan + name_norm, city_norm, domain_norm | unik per domain, atau per nama+kota bila tanpa domain |
| `prospect_sources` | url, evidence, verified_at | |
| `campaign_prospects` | score, criteria (jsonb), status, qc_reason, reported_at, delivery_id | unik (campaign, prospect) |
| `deliveries` | campaign_id, count, email_status | |
| `suppression` | hash SHA-256 domain atau nama+kota, reason | dicek sebelum prospek disimpan |
| `agent_tokens` | name, token_hash, last_used_at, revoked_at | |
| `settings` | key → jsonb | autonomy_level, batas job, eksklusivitas |
| `alerts` | kind, message, ref, resolved_at | danger action |
| `audit_logs` | actor, action, object, detail | trigger menolak UPDATE/DELETE |

Status:

- `orders.status`: `needs_review` → `awaiting_payment` → `paid`, atau `expired`, `cancelled`, `refunded`, `review_required`
- `campaigns.status`: `running` → `awaiting_delivery` → `delivered`, atau `paused`
- `jobs.status`: `queued` → `running` → `done`, atau `failed`
- `campaign_prospects.status`: `approved` / `needs_review` / `rejected` → `delivered`

Prospek yang ditolak QC tidak disimpan (minimisasi data). Hanya hitungannya yang dikembalikan ke agent.

## 4. API

Semua respons JSON. Error: `{"error": "pesan yang aman ditampilkan"}`.

### Publik dan portal

| Method | Path | Keterangan |
| --- | --- | --- |
| GET | `/api/v1/health` | |
| GET | `/api/v1/public/packages` | paket aktif |
| POST | `/api/v1/public/orders` | buat order + checkout iPaymu. Rate limit 5/jam/IP. Mengembalikan `reference`, `token`, `portal_url`, `checkout_url` |
| POST | `/api/v1/public/optout` | hapus data usaha + suppression. 10/jam/IP |
| GET | `/api/v1/portal/orders/{ref}` | token via header `X-Order-Token` atau `?t=`. `?check=1` menanyakan status ke iPaymu |
| POST | `/api/v1/portal/orders/{ref}/pay` | link bayar (buat ulang bila belum ada) |
| GET | `/api/v1/portal/orders/{ref}/prospects` | prospek terkirim |
| GET | `/api/v1/portal/orders/{ref}/report.csv` | CSV (BOM UTF-8, anti CSV injection) |
| POST | `/api/v1/portal/orders/{ref}/prospects/{id}/report` | klaim garansi 14 hari |

### iPaymu

| POST | `/api/v1/payments/ipaymu/callback` | lihat bagian 5 |
| --- | --- | --- |

### Admin (cookie `lg_session`, Origin wajib sama dengan `APP_URL` untuk non-GET)

`POST /login`, `POST /logout`, `GET /me`, `GET /overview`, `GET /orders`, `GET /orders/{ref}`, `POST /orders/{ref}/approve|cancel|recheck`, `POST /orders/{ref}/refund` (owner), `GET /campaigns`, `GET /campaigns/{id}`, `POST /campaigns/{id}/deliver|pause|resume`, `GET /prospects?campaign=&status=&q=&page=`, `POST /prospects/{id}/status`, `GET /alerts`, `POST /alerts/{id}/resolve`, `GET /settings`, `PUT /settings` (owner), `PUT /packages/{id}` (owner), `POST /agent-tokens` (owner), `POST /agent-tokens/{id}/revoke` (owner), `GET|POST /suppression`, `GET /audit`. Semua di bawah `/api/v1/admin`.

### Agent

`POST /mcp`: JSON-RPC 2.0, metode `initialize`, `tools/list`, `tools/call`, `ping`. Header `Authorization: Bearer <token>`. Detail tool di `AGENT.md`.

## 5. Pembayaran (pola ARVEPoS)

1. `POST /api/v2/payment` dengan `referenceId` = `LG-` + 10 karakter acak, `notifyUrl`, `returnUrl`, `cancelUrl` dari kode, `expired` 24 jam.
2. Callback hanya dibaca `reference_id` dan `trx_id` (JSON atau form). Body maks 64 KB, rate limit 30/menit per reference.
3. `payments.Service.Settle`:
   - Reference tanpa `LG-` atau tidak ada di DB → `foreign`, balas 200, iPaymu tidak dipanggil.
   - Order sudah `paid` → `duplicate`, balas 200.
   - `POST /api/v2/transaction` → status, ReferenceId, nominal.
   - PAID + ReferenceId cocok + nominal ≥ harga → `MarkPaid` (satu transaksi DB: order, payment, campaign, job pertama).
   - PAID tapi ReferenceId kosong/beda, nominal kurang, atau order batal/refund → `review_required` + alert. Order tidak berubah.
   - iPaymu tidak bisa dihubungi → balas 502 agar dikirim ulang.
4. Rekonsiliasi tiap 5 menit: order belum lunas ≤ 48 jam. Pakai `trx_id` bila ada, kalau tidak cocokkan `/api/v2/history` sampai habis (maks 50 halaman).
5. Signature request: `HMAC-SHA256(apiKey, "POST:" + VA + ":" + hex(sha256(body)) + ":" + apiKey)`, header `va`, `signature`, `timestamp` (WIB, `YYYYMMDDhhmmss`). Sama dengan ARVEPoS yang sudah berjalan.

Wajib diuji ulang di sandbox sebelum production (lihat README, Uji sandbox).

## 6. QC otomatis (`internal/qc`)

Urutan per prospek kiriman agent:

1. Pembersihan: email gratisan dibuang, URL sumber divalidasi, teks dipangkas.
2. Suppression (hash domain dan nama+kota) → `suppressed`, tidak disimpan.
3. Data wajib (nama, kategori, kota) → `data_incomplete`.
4. Minimal satu sumber dengan `verified_at` ≤ 30 hari dan tidak di masa depan → `no_verified_source`.
5. Ada website atau kontak perusahaan → `no_company_contact`.
6. Kota termasuk kota brief → `out_of_area`.
7. Flag `large_company` / `public_institution` / `public_figure` → `needs_review` + alert.
8. Ada kriteria tanpa bukti → `missing_evidence`.
9. Skor < 80 → `below_threshold`. Selain itu `approved`.
10. Eksklusivitas: sudah approved/terkirim di campaign lain dengan niche sama dalam 90 hari → `exclusive`.
11. Duplikat dalam campaign → `duplicate`.

Brief order (`qc.CheckBrief`): permintaan data pribadi, target sensitif (instansi pemerintah dan sejenisnya), atau penggunaan terlarang (blast, judi, pinjol) membuat order `needs_review` sebelum bisa dibayar.

## 7. Otomasi (`internal/server/jobs.go`)

| Interval | Pekerjaan |
| --- | --- |
| 1 menit | kirim alert baru ke Telegram (penanda di `settings.alerts_pushed_until`) |
| 5 menit | kedaluwarsakan order, rekonsiliasi iPaymu, timeout job tanpa heartbeat (2× batas), kirim campaign `awaiting_delivery` sesuai tingkat otonomi |
| 1 jam | bersihkan sesi kedaluwarsa |
| 07.00 WIB | ringkasan harian ke Telegram |

Tingkat otonomi (`settings.autonomy_level`): `calibration` (pengiriman menunggu pemilik, ada alert `delivery_approval`), `semi` dan `autonomous` (dikirim otomatis). Hanya owner yang bisa mengubah.

Siklus campaign: job pertama target = kuota × 1,6. Job selesai → bila Approved ≥ kebutuhan, `awaiting_delivery`; bila kurang, job lanjutan sampai `max_jobs_per_campaign` (4); bila habis, `paused` + alert. Klaim garansi membuka lagi campaign dengan job `replacement`. Klaim > 10% menjeda campaign.

## 8. Keamanan

- Sesi: token acak 256-bit, cookie HttpOnly + Secure (bila HTTPS) + SameSite=Lax, **tanpa atribut Domain** (host-only, tidak terbawa ke `arvepos.com`).
- CSRF: header Origin wajib sama dengan `APP_URL` untuk login dan semua request admin non-GET.
- Rate limit dalam memori: login (20/15 menit per IP, 8 per email), order, opt-out, portal, callback.
- Role: owner (semua), operator (tanpa harga, token, refund, pengaturan).
- Token agent: hash SHA-256, bisa dicabut, scope hanya 5 tool MCP.
- Header: `X-Content-Type-Options`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Cache-Control: no-store` untuk API. Body maks 2 MB.
- Audit log append-only (trigger database).
- Secret hanya di env. Tidak ada secret di repo.

Belum ada (wajib sebelum production, lihat PRD Roadmap fase 3): 2FA TOTP untuk owner.

## 9. Pengujian

| Tes | Perintah | Cakupan |
| --- | --- | --- |
| Unit | `make test` | signature dan parsing status iPaymu, semua skenario pelunasan (asing, duplikat, nominal kurang, ReferenceId beda/kosong, iPaymu down, bayar terlambat, order batal), QC dan brief, MCP (auth, initialize, batas submit) |
| Integrasi | `LEADGEN_TEST_DATABASE_URL=… make test` | alur penuh di PostgreSQL: order → review → lunas → campaign/job → opt-out → claim (1 job) → QC → kirim → CSV → klaim garansi → eksklusivitas → audit append-only → hapus data; login, sesi, token agent |
| UI | Playwright (dijalankan saat pembangunan) | landing, order, portal, opt-out, login, semua halaman admin, ponsel |

Database tes harus kosong dan khusus tes: tes menghapus schema `public`.
