---
name: prospect-finder
description: Cari bisnis yang cocok dengan brief ARVE Leadgen (jenis bisnis, kota, ICP) dari sumber publik yang diizinkan.
---

# prospect-finder

## Input
Brief: produk klien, jenis bisnis target, kota, ICP, pengecualian. Daftar `known_domains`. Target jumlah.

## Langkah
1. Susun kueri `web_search` per kombinasi jenis bisnis × kota, misalnya "bakery Bandung", "katering Cimahi pesan antar". Variasikan kata (toko kue, pastry, catering harian).
2. Ambil kandidat dari hasil yang mengarah ke situs resmi bisnis, direktori yang mengizinkan, atau profil bisnis publik.
3. Buang: domain di `known_domains`, duplikat, waralaba nasional besar (atau beri flag `large_company`), yang jelas di luar kota target, dan yang masuk pengecualian brief.
4. Simpan per kandidat: nama usaha, URL sumber pertama, alasan singkat kenapa terlihat cocok.
5. Cari 1,5× target karena sebagian akan gugur di verifikasi.

## Dilarang
- Scraping Google Maps atau menyimpan data Places.
- Melewati login, CAPTCHA, paywall, robots.txt.
- Membeli atau memakai database kontak.

## Output
Daftar kandidat: `{name, source_url, reason}`.
