---
name: lead-verifier
description: Verifikasi satu kandidat prospek ARVE Leadgen dari sumber publik: nama, kategori, lokasi, website, kontak perusahaan.
---

# lead-verifier

## Langkah
1. Buka sumber dengan `fetch_url`. Bila ada website resmi, buka juga halaman beranda dan tentang/kontak.
2. Pastikan: nama usaha, kategori bisnis, kota (dan provinsi), website aktif.
3. Ambil kontak **perusahaan** saja: email umum (info@, halo@, sales@, order@) dan telepon kantor atau CS yang dipajang sebagai kontak usaha.
4. Jangan ambil nama pemilik, nomor HP pribadi, atau email gratisan (gmail, yahoo, dan sejenisnya).
5. Catat setiap URL yang benar-benar dibuka sebagai `sources`, dengan `evidence` singkat (apa yang terlihat) dan `verified_at` = waktu sekarang (RFC3339).
6. Tandai `flags` bila relevan: `large_company`, `public_institution`, `public_figure`.

## Gagal verifikasi bila
- Halaman tidak bisa dibuka atau usaha tampak tutup.
- Kategori atau kota tidak cocok dengan brief.
- Tidak ada website maupun kontak perusahaan sama sekali.
