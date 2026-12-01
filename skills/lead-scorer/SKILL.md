---
name: lead-scorer
description: Isi rubrik skor kecocokan ICP ARVE Leadgen (0–100) dengan bukti per kriteria untuk satu prospek terverifikasi.
---

# lead-scorer

Skor mengukur kecocokan dengan ICP klien, bukan peluang membeli.

| Kriteria (`criteria`) | Bobot | Contoh bukti |
| --- | --- | --- |
| `business_type` | 30 | "Halaman tentang menyebut bakery dengan produksi harian" |
| `product_need` | 25 | "Menjual kue dalam box untuk dibawa pulang" (untuk klien kemasan) |
| `location` | 20 | "Alamat usaha di Jl. ..., Bandung" |
| `data_validity` | 15 | "Website aktif, email umum tercantum" |
| `activity` | 10 | "Unggahan bisnis 6 hari lalu" |

## Aturan
- Setiap kriteria: `{score, evidence}`. `evidence` harus fakta yang terlihat di sumber.
- Tidak ada bukti = `evidence` kosong. Jangan menebak. Server menolak prospek dengan bukti kosong.
- Skor tidak melebihi bobot. Server membatasi otomatis.
- Server hanya menerima total ≥ 80 (High Fit). Jangan menaikkan skor agar lolos.
