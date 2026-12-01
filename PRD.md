# PRD ARVE Leadgen v1.2 — Mode Otonom

Tanggal: 1 Desember 2026 · Pemilik: Ardiputra614 · Status: siap dikerjakan

ARVE Leadgen adalah jasa riset prospek B2B yang berjalan sendiri. Klien memesan dan membayar lewat portal, ARVE AGENT meriset dan memverifikasi prospek, QC otomatis menyaring hasilnya, lalu laporan dikirim otomatis. Pemilik hanya menerima laporan berkala dan turun tangan saat ada **danger action**.

Yang dijual adalah riset kecocokan beserta sumbernya. ARVE Leadgen tidak menjual database kontak pribadi dan tidak menjamin prospek membeli.

## Perubahan dari v1.1

- Alur penjualan menjadi **self-serve**: klien memilih paket, mengisi brief, dan membayar sendiri lewat portal.
- **QC otomatis** menggantikan QC manual, dengan aturan ketat dan masa kalibrasi.
- **Pengiriman otomatis** laporan dan CSV ke klien.
- **Notifikasi danger action** ke pemilik lewat Telegram.
- **Portal klien** tanpa login: akses lewat link rahasia per order. Isolasi data antar-klien kembali wajib.
- Integrasi agent memakai **MCP (Streamable HTTP)**, sesuai hasil audit `arve-agent`.
- Pembayaran mengikuti **pola ARVEPoS**: isi callback hanya pemicu, status selalu ditanyakan ulang ke API iPaymu.
- Spesifikasi skill dipindah ke `AGENT.md` dan folder `skills/`.

## 1. Tujuan dan metrik

| Metrik | Target |
| --- | --- |
| Klien berbayar | 3 dalam 60 hari sejak rilis |
| Waktu pemilik per minggu | ≤ 2 jam setelah masa kalibrasi |
| Kuota Approved terpenuhi sebelum deadline | ≥ 95% campaign |
| Tingkat kesalahan QC otomatis (dari sampel yang diperiksa pemilik) | < 5% |
| Klaim garansi data | < 5% prospek terkirim |
| Permintaan hapus data diproses | ≤ 3 hari kerja, otomatis |
| Keluhan spam | 0 |

## 2. Pengguna

| Pengguna | Akses | Peran |
| --- | --- | --- |
| Pemilik (owner) | Dashboard admin, login + sesi | Menerima laporan, menangani danger action, mengubah paket dan pengaturan |
| Operator (opsional) | Dashboard admin | Menangani QC sampel dan antrean review. Tidak bisa mengubah harga, token, atau refund |
| Klien | Portal publik + link rahasia per order | Memilih paket, mengisi brief, membayar, mengunduh laporan, melapor data salah |
| ARVE AGENT | Endpoint MCP + token berizin terbatas | Mengambil job, meriset, mengirim prospek |
| iPaymu | Endpoint callback | Mengirim notifikasi pembayaran |
| Pemilik data (bisnis prospek) | Halaman opt-out publik | Meminta datanya dihapus |

## 3. Alur otonom

1. Klien membuka portal, memilih paket, mengisi data perusahaan dan brief.
2. Sistem memeriksa brief dengan aturan otomatis (kota, jenis bisnis, kuota masuk akal, tidak ada kata terlarang). Brief yang lolos membuat order. Brief yang ragu ditandai `needs_review` dan pemilik diberi notifikasi sebelum klien membayar.
3. Sistem membuat transaksi iPaymu dan mengarahkan klien ke halaman bayar.
4. Callback iPaymu masuk. Sistem menanyakan status ke API iPaymu. Order menjadi Paid hanya jika status PAID, ReferenceId cocok, dan nominal cukup.
5. Order Paid otomatis membuat campaign dan job riset.
6. ARVE AGENT (tugas terjadwal) mengambil job lewat MCP, meriset dari sumber publik, lalu mengirim prospek beserta bukti.
7. Sistem melakukan deduplikasi, cek suppression list, cek eksklusivitas, lalu QC otomatis.
8. Jika kuota Approved terpenuhi, sistem membuat CSV dan ringkasan, lalu mengirim email ke klien berisi link portal. Jika kurang, job lanjutan dibuat otomatis sampai batas percobaan.
9. Klien bisa melapor prospek yang salah dari portal. Penggantian 1:1 berjalan otomatis lewat job baru.
10. Pemilik menerima ringkasan harian lewat Telegram.

## 4. Danger action (pemilik turun tangan)

Sistem berhenti di titik ini dan mengirim notifikasi Telegram:

| Kejadian | Tindakan otomatis sebelum notifikasi |
| --- | --- |
| Pembayaran tidak cocok (ReferenceId beda atau kosong, nominal kurang) | Status Review Required, order tidak berubah |
| Permintaan refund, keluhan, ancaman hukum, tuduhan spam | Campaign terkait dijeda |
| Brief ragu atau berisiko | Order ditahan sebelum pembayaran |
| Job agent gagal ≥ 3 kali, atau tidak ada heartbeat > 2× batas waktu | Job ditandai failed |
| Campaign diperkirakan tidak memenuhi kuota sebelum deadline | Tidak ada, hanya peringatan |
| Klaim garansi data > 10% untuk satu campaign | Pengiriman campaign itu dijeda |
| Prospek berupa perusahaan besar, instansi publik, atau figur publik | Prospek ditahan di antrean review |
| Permintaan hapus data yang disengketakan | Data tetap dihapus, notifikasi untuk dicek |
| Biaya model atau jumlah job melewati batas harian | Job baru tidak dibuat sampai besok |

## 5. Masa kalibrasi

Mode otonom penuh tidak langsung aktif.

| Tahap | Syarat masuk | Perilaku |
| --- | --- | --- |
| Kalibrasi | Default | QC otomatis berjalan, tapi pengiriman menunggu persetujuan pemilik. Pemilik memeriksa 100% untuk 3 campaign pertama |
| Semi-otonom | 3 campaign selesai, kesalahan QC < 5% | Pengiriman otomatis. Pemilik memeriksa sampel acak 20% |
| Otonom | 10 campaign selesai, kesalahan QC < 5%, klaim garansi < 5% | Pengiriman otomatis tanpa sampel wajib |

Tahap disimpan di pengaturan `autonomy_level` dan hanya bisa dinaikkan oleh pemilik.

## 6. Niche dan harga

Niche awal: supplier kemasan makanan, dengan prospek bakery, katering, restoran, dan produsen makanan. Niche lain dibuka setelah 3 klien.

| Paket | Harga | Prospek Approved | Masa layanan |
| --- | --- | --- | --- |
| Pilot | Rp400.000 | 25 | Sekali |
| Starter | Rp750.000 | 50 | 30 hari |
| Business | Rp1.500.000 | 100 | 30 hari |
| Growth | Rp2.500.000 | 200 | 30 hari, nonaktif sampai kapasitas terbukti |

Harga uji pasar, bisa diubah dari dashboard. Tidak ada recurring charge otomatis.

## 7. Aturan data dan kepatuhan

Dasar: UU 27/2022 tentang Pelindungan Data Pribadi dan PP 33/2026. Bagian ini bukan nasihat hukum dan wajib ditinjau konsultan sebelum klien berbayar pertama.

- Klien hanya menerima **data perusahaan**: nama usaha, kategori, alamat usaha, website, email umum, telepon kantor yang dipajang usaha, dan tautan sumber.
- **Kontak perorangan** (nama pemilik, HP atau WA pribadi, email pribadi) tidak dikumpulkan dan tidak disimpan.
- Sumber yang diizinkan: situs resmi, direktori yang syaratnya mengizinkan, profil publik. Dilarang scraping Google Maps, menyimpan konten Places API selain place_id, melewati login atau CAPTCHA atau robots.txt, dan membeli database.
- Setiap prospek punya `source_url` dan `verified_at`.
- **Suppression list global**, lintas klien. Opt-out lewat halaman publik diproses otomatis.
- Retensi 12 bulan setelah pengiriman terakhir, lalu dihapus atau dianonimkan (asumsi, konfirmasi ke konsultan).
- Syarat layanan klien: data hanya untuk penawaran B2B yang sah, dilarang spam, blast, atau menjual ulang, wajib menghormati permintaan berhenti.
- Agent **tidak pernah** mengirim pesan ke prospek. Outreach ke calon klien ARVE Leadgen sendiri tidak masuk v1.2 (lihat Roadmap).

## 8. Kebijakan layanan

- Pembayaran di muka. Riset mulai setelah Paid.
- Kuota dihitung dari prospek Approved.
- Kuota kurang saat deadline: perpanjangan otomatis maksimal 7 hari. Masih kurang: refund pro-rata atau kredit, diproses pemilik (danger action).
- Garansi: prospek tutup, salah kategori, atau tidak bisa diverifikasi yang dilaporkan dalam 14 hari diganti 1:1.
- Eksklusivitas: prospek tidak dikirim ke dua klien di niche dan kota yang sama dalam 90 hari.
- Tidak ada jaminan respons atau penjualan.

## 9. Pembayaran

Mengikuti pola ARVEPoS. Detail di `SPEC.md` bagian Pembayaran.

- `notifyUrl` diisi dari kode di setiap request. Reference berawalan `LG-`. Awalan `DEP-` dilarang (dipakai ARVEPoS).
- Isi callback hanya dipakai untuk `reference_id` dan `trx_id`. Status, ReferenceId, dan nominal ditanyakan ke API iPaymu.
- Callback milik proyek lain dicatat sebagai `foreign` dan dibalas 200.
- Rekonsiliasi berkala 48 jam ke belakang. Order Pending kedaluwarsa setelah 24 jam.

## 10. Lingkup v1.2

Masuk:
- Portal publik: landing paket, form order + brief, halaman status order, unduh laporan, lapor data salah, opt-out, kebijakan privasi.
- Dashboard admin: ringkasan, order, campaign, prospek dan QC, antrean review, pengaturan (paket, autonomy level, suppression, token agent), audit log.
- iPaymu Redirect Payment, callback, rekonsiliasi.
- Endpoint MCP untuk ARVE AGENT.
- QC otomatis, pengiriman otomatis, notifikasi Telegram.

Ditunda: 2FA TOTP (wajib sebelum production, lihat Roadmap), outreach email otomatis ke calon klien, akun operator, pembayaran berulang, multi-niche.

## 11. Roadmap

| Fase | Isi | Gerbang |
| --- | --- | --- |
| 0 | Audit `arve-agent` (selesai: integrasi lewat MCP) | — |
| 1 | Repo ini: backend, portal, dashboard, MCP, iPaymu sandbox | Tes lolos, build lolos |
| 2 | Deploy staging di VPS setelah persetujuan pemilik, uji sandbox end-to-end | 1 order sandbox sampai laporan terkirim |
| 3 | 2FA owner, konsultasi hukum, iPaymu production | Persetujuan pemilik |
| 4 | Kalibrasi dengan 3 klien nyata | Kesalahan QC < 5% |
| 5 | Outreach email otomatis ke calon klien (domain terpisah, batas harian, opt-out) | Review hukum |

## 12. Risiko

| Risiko | Mitigasi |
| --- | --- |
| Pelanggaran data pribadi | Hanya data perusahaan, suppression, kontrak, konsultasi hukum |
| Klien menyalahgunakan data | Syarat layanan, layanan dihentikan |
| Agent mengarang data | Bukti wajib, QC otomatis ketat, masa kalibrasi |
| Beban VPS mengganggu ARVEPoS | Database di Neon, 1 job aktif, `MemoryMax` systemd |
| Callback salah proyek | Awalan reference + cek ulang ke API |
| Hanya satu pemilik | Notifikasi terfokus, sistem berhenti aman saat ragu |
