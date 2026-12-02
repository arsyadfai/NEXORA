# Arsitektur NEXORA

**Status dokumen:** rancangan target. Fondasi Go/Gin, config dan koneksi MariaDB, router health, serta migration Identity/RBAC sudah tersedia. Authentication, modul domain, repository/service, middleware auth/RBAC, dan frontend masih planned. Keputusan Authentication final Fase 2.1 berada di [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md).

Dokumen ini menerjemahkan keputusan dalam `AGENTS.md` dan kebutuhan produk di `DESIGN.md` ke dalam batas sistem yang dapat dikembangkan bertahap. NEXORA menggunakan **modular monolith**: satu aplikasi backend yang dikelompokkan berdasarkan kemampuan bisnis, dengan batas dan tanggung jawab yang jelas. Rancangan ini tidak mengasumsikan layanan terdistribusi.

## Prinsip arsitektur

- Pisahkan handler HTTP, logika bisnis, dan akses data.
- Jaga modul tetap kohesif dan berkomunikasi melalui antarmuka atau layanan aplikasi yang jelas.
- Tempatkan aturan otorisasi pada backend; pembatasan tampilan frontend hanya membantu pengalaman pengguna.
- Gunakan validasi input, kueri berparameter, transaksi yang sesuai, dan audit untuk operasi penting.
- Hindari abstraksi berlebihan dan pemecahan menjadi microservices sebelum ada kebutuhan nyata.
- Bangun dan stabilkan alur ITSM inti sebelum AI dan RAG lanjutan.

## Gambaran sistem

```text
Pengguna
   │
   ▼
Frontend React (planned)
   │ HTTPS / REST API
   ▼
Backend Go + Gin (foundation implemented; Authentication planned; modular monolith)
   ├── Middleware: autentikasi, otorisasi, validasi, penanganan error (planned)
   ├── Modul domain dan layanan aplikasi (planned)
   ├── Adapter repositori / akses data (planned)
   ├── Integrasi provider LLM (di balik abstraksi provider)
   └── Pipeline RAG dan registry tool AI (tahapan lanjutan)
          │                         │
          ▼                         ▼
     MariaDB                  Provider LLM cloud
     (XAMPP)                  (opsional, planned)
```

Diagram tersebut adalah target desain, bukan gambaran komponen yang sudah berjalan.

## Backend

Backend direncanakan sebagai aplikasi Go dengan Gin yang menyediakan REST API. Handler menerjemahkan permintaan HTTP ke layanan aplikasi, tetapi tidak memuat aturan bisnis atau kueri basis data secara langsung. Layanan aplikasi mengoordinasikan aturan domain dan transaksi; adapter repositori menangani persistensi MariaDB.

Fondasi server saat ini tersedia di `backend/cmd/api`, `backend/internal/config`, `backend/internal/database`, dan `backend/internal/transport/http`; router hanya menyediakan health endpoint. Migration Identity/RBAC sudah ada, tetapi belum ada kode Authentication atau domain repository/service. Opaque session token, Argon2id, cookie browser, CSRF/Origin, rate limit, RBAC middleware, dan CLI bootstrap adalah rancangan, bukan fitur yang sudah berjalan. Rincian flow, parameter, kebijakan, dan transaksi ditetapkan dalam `AUTHENTICATION_DESIGN.md`.

Middleware dan lapisan lintas fungsi direncanakan untuk menangani autentikasi, otorisasi, validasi, batas permintaan yang sesuai, respons error yang aman, serta pencatatan aktivitas. Kontrak REST akan didokumentasikan dengan OpenAPI/Swagger.

### Batas modul domain

Pembagian berikut adalah batas konseptual yang direncanakan. Bentuk paket dan skema final ditetapkan saat implementasi, tanpa mengaburkan kepemilikan domain.

| Modul | Tanggung jawab yang direncanakan |
|---|---|
| Identity & Access | Pengguna, sesi/autentikasi, peran, izin, pemeriksaan akses server |
| Service Management | Tiket insiden dan permintaan, penugasan, komentar, status, SLA, riwayat terkait |
| IT Operations / Assets | Aset, kategori, kepemilikan/penempatan, pemeliharaan, hubungan ke tiket |
| Knowledge | Artikel, kategori, status publikasi, pencarian dan izin akses |
| Analytics | Agregasi dan laporan operasional yang bersumber dari data aplikasi |
| Audit | Catatan operasi sensitif dan perubahan penting yang terlindungi dari perubahan tidak sah |
| AI | Orkestrasi percakapan dan abstraksi provider; tidak memiliki jalan pintas untuk melewati otorisasi domain |
| RAG | Pemrosesan dokumen dan pengambilan potongan dokumen yang hanya dapat diakses pemohon |
| AI Tools | Registry allowlist, skema argumen, pemeriksaan izin, persetujuan, eksekusi melalui layanan domain, dan audit |

Modul AI, RAG, dan tool calling dibangun setelah alur ITSM inti stabil. AI Tools memanggil layanan domain yang ada; ia tidak mengakses basis data secara arbitrer dan tidak mengeksekusi shell.

## Frontend

Frontend direncanakan menggunakan React dan TypeScript dengan Vite, Tailwind CSS, shadcn/ui, dan TanStack Query. Komposisi halaman dipisahkan dari komponen UI yang dapat digunakan kembali. TanStack Query mengelola state server/API, sedangkan state interaksi lokal tetap berada pada UI yang relevan.

Shell produk mengikuti `docs/DESIGN.md`: sidebar dan topbar, tema gelap premium dengan aksen cyan terkendali, responsif, serta navigasi yang peka izin. Frontend dapat menyembunyikan navigasi yang tidak relevan, tetapi setiap endpoint dan operasi tetap memeriksa izin di server.

Halaman direncanakan mengikuti kebutuhan kerja nyata: dashboard operasional, tiket, aset, pengetahuan, analitik, administrasi, dan pengalaman AI. Prinsip **Editorial Enterprise / Anti-Generic Product Design** tetap menjadi batas desain: hindari dashboard SaaS generik, dekorasi tanpa fungsi, kartu membulat atau grafik berlebihan, angka palsu, dan penggunaan efek visual sebagai pengganti hierarki informasi. Data, status, dan visualisasi harus membantu keputusan operasional.

## Aliran data

### Permintaan aplikasi biasa

1. Pengguna berinteraksi dengan halaman frontend.
2. Frontend mengirim permintaan REST dan menampilkan status loading, hasil, atau error secara jelas.
3. Backend mengautentikasi pemanggil, memvalidasi input, dan memeriksa izin serta cakupan akses.
4. Handler meneruskan permintaan kepada layanan aplikasi modul yang berwenang.
5. Layanan menjalankan aturan bisnis dan menggunakan repositori untuk membaca atau menulis data secara aman.
6. Transaksi digunakan ketika beberapa perubahan harus konsisten; operasi penting menghasilkan catatan audit.
7. Backend mengembalikan respons yang tidak membocorkan detail internal, lalu frontend memperbarui tampilan.

### Contoh alur tiket

Permintaan pembuatan atau perubahan tiket masuk melalui REST, diperiksa oleh middleware dan layanan Service Management, lalu dipersistenkan melalui repositori MariaDB. Perubahan status, komentar, penugasan, dan SLA mengikuti aturan domain serta izin pemanggil. Riwayat status dan audit dicatat sesuai kebutuhan; pengguna menerima konfirmasi dan data terbaru.

## MariaDB dan migrasi

MariaDB adalah basis data relasional yang direncanakan, menggunakan instalasi XAMPP yang sudah tersedia. Backend akan menjadi jalur akses aplikasi ke data. Gunakan kueri berparameter atau operasi ORM yang aman, validasi data, transaksi saat diperlukan, serta akun aplikasi dengan hak minimum; konfigurasi aplikasi tidak boleh menggunakan akun root.

Perubahan skema dikelola melalui berkas migrasi versi menggunakan `golang-migrate`. Jangan menganggap basis data kosong atau mengubah basis data XAMPP yang ada tanpa persetujuan eksplisit. Sebelum perubahan kompatibilitas, versi basis data harus diperiksa. Migrasi destruktif memerlukan backup yang ditinjau dan persetujuan eksplisit; migrasi yang dapat dibalik lebih disukai.

Target database proyek menurut konteks saat ini adalah MariaDB 10.11.20. Server aktual tetap diverifikasi sebelum perubahan schema. Skema identity aktual mengikuti migration `backend/migrations/20261129173255_create_identity_rbac.up.sql`; rancangan domain lain berada di `DATABASE_DESIGN.md`. Migration tidak berjalan otomatis saat startup.

## Rancangan integrasi AI dan RAG

Integrasi AI menggunakan provider LLM cloud yang dapat diganti melalui abstraksi provider. Backend mengoordinasikan permintaan, konteks yang diizinkan, penanganan error, dan keluaran. Detail provider, format streaming, model, serta penyimpanan riwayat belum ditetapkan.

RAG direncanakan untuk memproses dokumen yang diizinkan, mengambil konteks relevan, lalu menyertakan rujukan sumber pada jawaban bila tersedia. Otorisasi dokumen harus diterapkan saat retrieval, bukan hanya saat unggah atau di UI. Konten dokumen dan prompt diperlakukan sebagai input tidak tepercaya; mitigasi prompt injection diperlukan. Dokumen, indeks/embedding, pipeline ekstraksi, dan teknologi penyimpanan belum diputuskan.

Alur AI yang direncanakan:

1. Backend memastikan identitas dan izin pengguna.
2. Bila dibutuhkan, lapisan RAG mencari hanya dokumen yang dapat diakses pengguna.
3. Backend mengirim pertanyaan dan konteks terpilih ke provider melalui antarmuka provider.
4. Respons dikembalikan dengan sumber yang tersedia dan ketidakpastian yang disampaikan secara jelas.
5. Jika model mengusulkan tindakan, permintaan diteruskan hanya ke tool dalam allowlist dengan argumen tervalidasi.
6. Tool memanggil layanan domain biasa, yang kembali memeriksa otorisasi server.
7. Tindakan sensitif menunggu persetujuan manusia; keputusan dan eksekusi diaudit.

Tidak ada eksekusi SQL atau shell arbitrer oleh AI. AI tidak dapat melewati otorisasi backend, mengungkap prompt internal, rahasia, atau dokumen yang tidak berhak diakses pengguna.

## Struktur direktori yang dituju

Paket domain backend dan struktur frontend belum dibuat. Peta berikut hanya menunjukkan ruang tanggung jawab berdasarkan struktur proyek saat ini:

```text
backend/          # fondasi Go/Gin, config, database, health, migration identity; modul auth/domain planned
frontend/         # aplikasi React/TypeScript (planned)
infrastructure/   # artefak infrastruktur/config yang kelak diperlukan (planned)
scripts/          # skrip pendukung proyek (planned)
docs/
  DESIGN.md       # baseline produk dan UI/UX
  ARCHITECTURE.md # rancangan arsitektur
  DATABASE_DESIGN.md # rancangan schema dan operasional database
  ERD.md          # diagram relasi target
  AUTHENTICATION_DESIGN.md # keputusan keamanan Authentication
```

## Tahapan implementasi

Urutan implementasi mengikuti roadmap proyek: fondasi dan konektivitas (sebagian tersedia); middleware, autentikasi, RBAC serta validasi; tiket dan operasi inti; frontend untuk alur inti; provider LLM; RAG; tool calling dengan persetujuan dan audit; kemudian penguatan pengujian, keamanan, logging, evaluasi, deployment, dan CI/CD. Setiap komponen tetap berstatus planned sampai benar-benar dibangun dan diverifikasi.
