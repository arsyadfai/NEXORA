# NEXORA

NEXORA adalah platform **IT Operations** dan **IT Service Management (ITSM)** berbantuan AI yang dirancang untuk membantu organisasi mengelola layanan TI, insiden, aset, dan pengetahuan dalam satu workspace.

Proyek ini dibangun sebagai portofolio yang berorientasi pada praktik produksi: rekayasa perangkat lunak yang terstruktur, keamanan, keandalan, auditabilitas, serta integrasi AI yang terkendali. AI dirancang sebagai pendamping operasional; keputusan dan tindakan sensitif tetap berada di bawah kendali pengguna.

## Tujuan

- Memusatkan pengelolaan insiden dan permintaan layanan TI.
- Menyediakan pengelolaan aset dan basis pengetahuan yang terstruktur.
- Menampilkan visibilitas operasional melalui dashboard dan laporan yang bermakna.
- Menambahkan bantuan AI berbasis konteks dengan sumber yang dapat ditelusuri.
- Menjaga autentikasi, otorisasi, privasi, dan jejak audit pada seluruh alur.

## Cakupan fitur

Seluruh kemampuan produk di bawah ini merupakan **rencana**, bukan klaim bahwa fitur sudah tersedia.

| Area | Status | Rencana kemampuan |
|---|---|---|
| Fondasi aplikasi | Planned | Konfigurasi, konektivitas basis data, shell aplikasi, autentikasi |
| ITSM | Planned | Tiket insiden dan permintaan layanan, penugasan, komentar, riwayat status, SLA, audit |
| Operasi TI | Planned | Inventaris aset, kategori, penempatan, dan pemeliharaan |
| Pengetahuan | Planned | Artikel, kategori, pencarian, serta pengaturan akses |
| Dashboard dan analitik | Planned | Ringkasan operasional, tren tiket, kepatuhan SLA, laporan |
| Integrasi LLM | Planned | Abstraksi provider cloud, percakapan, keluaran terstruktur dan penanganan kegagalan |
| RAG | Planned | Pemrosesan dokumen, pengambilan informasi berizin, jawaban berbasis sumber |
| Pemanggilan tool AI | Planned | Tool yang diizinkan, validasi, otorisasi server, persetujuan tindakan sensitif, audit |

Urutan pengembangan mengikuti roadmap di `AGENTS.md`: stabilkan fondasi dan alur ITSM inti sebelum kemampuan AI lanjutan.

## Tech stack yang disepakati

- **Backend:** Go, Gin, REST API, arsitektur modular monolith, OpenAPI/Swagger, dan `golang-migrate`.
- **Frontend:** React, TypeScript, Vite, Tailwind CSS, shadcn/ui, dan TanStack Query.
- **Database:** MariaDB menggunakan instalasi XAMPP yang sudah tersedia; perubahan skema dikelola melalui migrasi.
- **AI:** integrasi LLM cloud yang fleksibel terhadap provider, abstraksi provider, RAG, serta function/tool calling dengan persetujuan manusia untuk operasi sensitif.
- **Arah UI:** tema gelap premium, aksen cyan yang terkendali, tata letak sidebar dan topbar, responsif, serta hierarki visual yang jelas.

Keputusan stack ini merupakan baseline proyek dan tidak diganti tanpa persetujuan eksplisit.

## Struktur proyek saat ini

```text
NEXORA/
├── backend/          # ruang untuk backend Go (belum berisi implementasi)
├── frontend/         # ruang untuk frontend React (belum berisi implementasi)
├── infrastructure/   # ruang untuk artefak infrastruktur (belum berisi implementasi)
├── scripts/          # ruang untuk skrip proyek (belum berisi implementasi)
├── docs/
│   ├── DESIGN.md     # baseline produk dan desain UI/UX
│   └── ARCHITECTURE.md # rancangan batas modul dan aliran sistem
├── AGENTS.md         # instruksi proyek, keamanan, dan roadmap
└── README.md
```

Direktori aplikasi tersebut saat ini masih kosong. `docs/ARCHITECTURE.md` mendokumentasikan rancangan arsitektur; berkas implementasi dapat ditambahkan bertahap sesuai roadmap.

## Prasyarat

Untuk implementasi dan pengembangan berikutnya, lingkungan yang dituju adalah:

- Windows 10/11.
- Go untuk backend.
- Node.js dan npm untuk frontend berbasis Vite.
- Instalasi MariaDB XAMPP yang telah tersedia.
- Git untuk pengelolaan versi.

Versi minimum dan instruksi instalasi belum ditetapkan dalam baseline dokumentasi ini. Jangan memasang layanan tambahan atau runtime LLM lokal sebagai asumsi; lingkungan pengembangan mengutamakan perangkat ringan.

## Status pengembangan

**Status: tahap dokumentasi fondasi.** Struktur direktori proyek tersedia, tetapi belum ada kode aplikasi maupun implementasi fitur. Roadmap mencakup fondasi, backend, ITSM inti, frontend, integrasi LLM, RAG, pemanggilan tool AI, dan profesionalisasi. Semua item roadmap harus dianggap planned sampai implementasinya benar-benar tersedia dan diverifikasi.

## Dokumentasi

- [`AGENTS.md`](AGENTS.md) — keputusan teknologi, prinsip keamanan, workflow, dan roadmap.
- [`docs/DESIGN.md`](docs/DESIGN.md) — identitas produk serta baseline pengalaman dan desain UI/UX.
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — rancangan batas modul dan aliran sistem.
