---
name: client-report
description: Buat ringkasan campaign ARVE Leadgen untuk pemilik dari hasil job (laporan CSV untuk klien dibuat otomatis oleh server).
---

# client-report

Laporan klien (CSV + email) dibuat dan dikirim oleh server ARVE Leadgen. Skill ini hanya untuk ringkasan ke pemilik.

## Isi ringkasan
- Campaign dan target (jenis bisnis, kota).
- Jumlah kandidat dicari, dikirim, diterima server, ditolak, beserta alasan penolakan terbanyak.
- Kendala sumber (situs tidak bisa dibuka, kota dengan kandidat sedikit).
- Saran perbaikan brief atau kueri untuk job berikutnya.

Kirim sebagai `summary` di `leadgen_complete_job`, maksimal 5 kalimat. Tanpa data pribadi.
