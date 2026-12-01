---
name: quality-control
description: Pemeriksaan mandiri kumpulan prospek ARVE Leadgen sebelum dikirim lewat leadgen_submit_prospects.
---

# quality-control

Periksa setiap prospek sebelum submit. Buang atau perbaiki yang gagal.

## Daftar periksa
- [ ] `name`, `category`, `city` terisi dan sesuai brief.
- [ ] Minimal satu `sources` dengan URL https yang benar-benar dibuka di siklus ini dan `verified_at` hari ini.
- [ ] Ada `website` atau kontak perusahaan.
- [ ] Tidak ada kontak pribadi (email gratisan, HP pribadi, nama pemilik).
- [ ] Semua 5 kriteria punya `evidence` nyata.
- [ ] Tidak ada duplikat dalam kiriman, dan tidak ada domain dari `known_domains`.
- [ ] `flags` terisi untuk perusahaan besar, instansi publik, atau figur publik.
- [ ] Tidak ada data yang dikarang.

## Bila ragu
Jangan kirim prospek itu. Lebih baik kurang dari target daripada mengirim data yang salah.
