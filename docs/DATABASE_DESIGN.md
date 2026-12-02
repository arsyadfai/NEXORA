# NEXORA — Database Design

**Status:** database design untuk implementasi bertahap. Migration Identity/RBAC `backend/migrations/20261129173255_create_identity_rbac.up.sql` mendefinisikan schema Identity/RBAC; status penerapannya pada database tidak diverifikasi di sini. Fitur Authentication dan domain bisnis lain tetap planned; backend belum memiliki model domain, repository, atau service Authentication. Untuk kebijakan Authentication, lihat [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md).

## 1. Dasar rancangan dan status keputusan

### Keputusan yang sudah ditetapkan proyek

- Backend Go + Gin, REST API, modular monolith; MariaDB lokal XAMPP dan schema dikelola dengan `golang-migrate`.
- Aplikasi awal untuk satu organisasi, bukan layanan SaaS multi-tenant. Jangan menambahkan `tenant_id` ke semua tabel.
- Department wajib tersedia pada MVP sebagai informasi organisasi opsional melalui `users.department_id NULL`. Department hanya untuk konteks pengguna, filtering, dan reporting; bukan sumber authorization, tidak membatasi visibilitas ticket/aset, dan tidak memicu automatic ticket routing. Tiga role bawaan MVP adalah `administrator`, `agent`, dan `requester`. Team management dan riwayat perpindahan department ditunda.
- Autentikasi aman, RBAC yang ditegakkan server, audit aktivitas penting, data tiket/aset/knowledge, AI provider-flexible, RAG dan tool calling dengan persetujuan manusia untuk tindakan sensitif.
- Runtime memakai akun aplikasi berhak minimum dan tanpa DDL; migration dijalankan operator terpisah, tidak otomatis saat startup. Jangan gunakan akun root.
- Target lingkungan proyek menurut konteks saat ini adalah MariaDB 10.11.20. Verifikasi versi server aktual sebelum perubahan schema. Backend menggunakan `database/sql` + `go-sql-driver/mysql`, `parseTime`, lokasi parsing Go UTC, charset `utf8mb4`, timezone session UTC, dan pool kecil (maksimum 20 koneksi). Driver `Loc` sendiri tidak mengatur timezone session MariaDB.

### Rekomendasi desain dalam dokumen ini

- InnoDB, `utf8mb4`, waktu UTC, foreign key eksplisit, transaksi pada perubahan lintas tabel, normalisasi untuk entitas dan status operasional.
- PK internal `BIGINT UNSIGNED AUTO_INCREMENT`; ID publik acak UUIDv4 disimpan sebagai `CHAR(36) CHARACTER SET ascii COLLATE ascii_bin` dengan unique index. Aplikasi membuat UUID format canonical lowercase. Ini menghindari paparan ID berurutan di API dan mempertahankan indeks clustered yang ringkas. `public_id` bukan pengganti authorization.
- Nama tabel/kolom `snake_case`, singular/plural konsisten sesuai nama pada kamus (tabel plural), kolom waktu `created_at`, `updated_at`, `deleted_at`. Semua tabel menggunakan InnoDB.
- Lookup status/kategori yang dapat dikonfigurasi disimpan sebagai baris bertanda kode stabil, bukan enum SQL, agar perubahan workflow tidak memerlukan perubahan tipe kolom.

### Asumsi sementara

- Ada organisasi tunggal, mata uang/wilayah tidak memengaruhi schema inti, dan self-registration tidak tersedia; administrator pertama dibuat melalui CLI bootstrap satu kali, akun selanjutnya dibuat administrator aplikasi.
- Ticket memiliki requester wajib, assignee opsional, prioritas P1-P4 dan status Open, In Progress, Waiting for Requester, Resolved, Closed. Detail aturan transisi masih open decision; SLA dan configurable workflow adalah future scope.
- Attachment adalah future scope, ditunda dari MVP bersama Knowledge Base, Team Management, Notifications, dan AI/RAG. Saat diimplementasikan, file disimpan di private file storage di luar MariaDB; database hanya menyimpan metadata dan kunci objek acak.
- Konten AI/RAG dan log percakapan bisa berisi informasi sensitif; retensi, penghapusan, provider dan kebijakan pemrosesan belum disepakati.

### Open decisions yang perlu pemilik proyek sebelum implementasi terkait

1. MFA ditunda dari MVP; implementasi Authentication mengikuti kebijakan final di [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md), termasuk rate limiting dan masa berlaku sesi.
2. Taksonomi kategori ticket, detail aturan transisi status, SLA dan kalender kerja.
3. Apakah knowledge artikel memiliki ACL per-user/per-role, atau hanya status internal/terbit; serta apakah kategori dapat bertingkat.
4. Batas ukuran/jenis lampiran, lokasi storage, retensi dan prosedur penghapusan fisik.
5. Provider/model AI, kebutuhan menyimpan metadata penggunaan/token, kebijakan retensi chat, persetujuan untuk tool mana saja, dan batas waktu approval.
6. Mesin embedding, dimensi/model, volume dokumen, extractor yang dipercaya, dan pilihan penyimpanan indeks. Pilihan ini jangan dikunci sebelum kebutuhan diketahui.
7. Retensi data bisnis, legal hold, dan kebutuhan anonimisasi/penghapusan data pribadi.

## 2. Keputusan teknis lintas schema

### ID, nomor ticket, waktu

- Gunakan `BIGINT UNSIGNED` sebagai PK/FK internal untuk join dan indeks yang efisien. Ekspos `public_id CHAR(36)` UUIDv4 unik pada API untuk users, tickets, assets, articles, conversations dan dokumen yang direferensikan klien. UUIDv4 didukung tanpa fungsi UUID khusus. UUIDv7/ULID tidak diperlukan dan memerlukan pembangkit aplikasi yang seragam; dapat ditinjau jika perlu indeks waktu-terurut. Public ID tetap harus disertai pemeriksaan izin.
- `tickets.ticket_number` adalah nomor tampilan unik, bukan PK. Baris awal `ticket_sequences` di-seed terkendali oleh migration, atau dibuat dengan insert aman terhadap race condition. Setelah tersedia, ambil dan naikkan `next_value` dalam transaksi menggunakan `SELECT ... FOR UPDATE`, lalu insert ticket sebelum commit. Constraint `UNIQUE(ticket_number)` adalah pertahanan akhir; tangani duplicate-key dengan retry terbatas. Jangan memakai `MAX(id)+1`, timestamp saja, atau counter in-memory.
- Simpan waktu sebagai `DATETIME(3)` UTC dan kirim ISO-8601 dengan `Z`. Tetapkan session `time_zone='+00:00'` saat koneksi/konfigurasi DB dan audit ini pada implementasi; `parseTime`/`Loc: UTC` pada Go hanya menangani parsing. Jangan mengandalkan timezone mesin lokal atau MariaDB `TIMESTAMP` konversi implisit.

### Referensial integrity, penghapusan, audit

- Gunakan FK `ON UPDATE RESTRICT` (PK tidak berubah). Untuk master yang direferensikan gunakan `ON DELETE RESTRICT`. `CASCADE` hanya untuk baris junction/link yang memang tidak bermakna tanpa induknya; jangan cascade seluruh histori domain atau pengguna, tiket, artikel, audit, approval, dan histori.
- Keputusan FK inti: seluruh FK domain memakai `ON DELETE RESTRICT`, kecuali actor/attributor nullable yang hanya atribusi (`ticket_comments.author_user_id`, `ticket_comments.redacted_by_user_id`, `ticket_events.actor_user_id`, `ticket_assets.linked_by_user_id`, `asset_assignments.assigned_by_user_id`, `audit_logs.actor_user_id`, `user_roles.granted_by_user_id`, `team_members.added_by_user_id`) memakai `SET NULL`. Link murni M:N (`user_roles`, `role_permissions`, `article_tags`, `ticket_assets`, `ticket_attachments`) boleh `CASCADE` dari induknya karena bukan histori; entitas utama tetap `RESTRICT`. Semua FK `ON UPDATE RESTRICT`.
- Soft delete (`deleted_at`) hanya untuk akun, artikel, kategori/master dan aset yang perlu dinonaktifkan sambil mempertahankan referensi; semua query operasional harus mengecualikan baris terhapus secara konsisten. Ticket, komentar, events, assignment history, approval dan audit tidak dihapus lunak: status/retensi atau redaksi terkontrol digunakan. Session token dicabut lalu record sesi dibersihkan menurut retensi. Hard delete hanya lewat proses retensi terotorisasi.
- `ticket_events` adalah kronologi domain ticket (status, assignment, perubahan nilai yang relevan, komentar sistem) untuk layar ticket; `article_versions` adalah revisi konten immutable. Runtime hanya mendapat `SELECT` dan `INSERT` pada keduanya, tanpa `UPDATE` atau `DELETE`. `audit_logs` adalah jejak keamanan lintas modul: actor, aksi, target, waktu, hasil dan metadata minimal. Jangan menyalin seluruh isi komentar atau payload sensitif ke audit. Keduanya bukan sumber kebenaran utama untuk keadaan terkini.
- Saat privilege migration dirancang, ganti grant DML database-level runtime dengan grant per tabel sesuai kebutuhan; `audit_logs` tetap hanya `SELECT` + `INSERT`, tanpa `UPDATE` atau `DELETE`. Ini dokumentasi saja: jangan menjalankan `REVOKE` atau `GRANT` sekarang. MariaDB tidak memberikan penyimpanan immutable absolut kepada DBA.

### Bentuk data, indeks, privasi

- Normalisasi tabel untuk hubungan, status, hak akses, workflow, versi, serta histori. JSON hanya untuk metadata provider/tool yang bervariasi, terbatasi schema aplikasi, tanpa credential dan bukan pengganti kolom yang perlu diindeks/di-FK. Tinjau perilaku `JSON` MariaDB 10.11.20 pada server target; jangan mengasumsikan perilaku JSON kolom biner MySQL.
- Indeks mengikuti filter/sort REST yang diperkirakan; FK tidak otomatis terindeks dengan urutan yang berguna. Periksa query nyata dan `EXPLAIN` sebelum menambah indeks komposit. Hindari indeks berlebihan pada text/blob dan tabel append-only.
- Gunakan `VARCHAR` berukuran eksplisit untuk kode/nama; `TEXT` untuk isi narasi; `LONGBLOB` tidak digunakan untuk dokumen. Password Argon2id disimpan sebagai encoded hash `VARCHAR(255)`, tak pernah password. Normalisasi identifier dilakukan aplikasi sebelum penyimpanan; unique constraint database adalah pertahanan akhir. Email di-trim, seluruh alamat di-lowercase, domain internasional dikonversi ke IDNA ASCII, dan MVP hanya menerima local-part ASCII. Department, role, permission, ticket category, priority, dan status memakai lowercase ASCII; asset tag dan ticket number uppercase ASCII; public UUID adalah UUIDv4 canonical lowercase; opaque session-token hash adalah SHA-256 hexadecimal lowercase. Identifier ASCII unik memakai `CHARACTER SET ascii COLLATE ascii_bin` eksplisit. Nama/deskripsi memakai `utf8mb4` dan mempertahankan kapitalisasi; nama tampilan, deskripsi, dan isi narasi bukan identifier unik. Identifier unik record soft-deleted tetap dicadangkan dan tidak bisa digunakan kembali pada MVP.
- Simpan hash SHA-256 opaque session token, jangan token bearer; jangan simpan password provider/API key dalam database. Secret provider berasal dari environment/secret manager. Redaksi prompt, isi dokumen, token, dan PII dari log. Terapkan retensi minimal yang disetujui dan penghapusan berjenjang sesuai kewajiban, setelah memastikan tidak ada legal hold. Lihat [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md) untuk kebijakan session.

### Kompatibilitas MariaDB 10.11.20

MariaDB 10.11.20 adalah target versi menurut konteks proyek; versi server runtime tetap harus diverifikasi saat implementasi migration. Gunakan sintaks dan perilaku MariaDB, bukan asumsi MySQL-only. Constraint database melengkapi validasi service; verifikasi charset, FK, `CHECK`, dan perilaku JSON pada server target saat migration dirancang. Jangan mengandalkan native vector atau generated-column/index expression sebagai prasyarat inti.

## 3. Kamus data

Notasi umum: PK `id BIGINT UNSIGNED AUTO_INCREMENT`; waktu `DATETIME(3) NOT NULL`, UTC. Kecuali disebutkan, tabel yang dapat berubah memiliki `created_at DEFAULT CURRENT_TIMESTAMP(3)` dan `updated_at DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3)`; tabel append-only hanya `created_at`; tidak semua tabel memerlukan `deleted_at`. FK memakai `ON UPDATE RESTRICT`. Semua unique/index yang disebut eksplisit. `public_id` adalah `CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE` UUIDv4 canonical lowercase kecuali tabel internal yang tidak pernah terekspos. Semua akses tetap melalui repository modul dan authorization server.

### 3.1 Identity & RBAC — MVP

| Tabel | Tujuan dan kolom penting (tipe; null/default) | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `departments` | Unit organisasi opsional yang wajib tersedia pada MVP: `id BIGINT UNSIGNED AUTO_INCREMENT`, `code VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin` canonical lowercase ASCII, `name VARCHAR(120)`, `is_active BOOLEAN DEFAULT TRUE`, `created_at`, `updated_at`, `deleted_at DATETIME(3) NULL`. | PK; `UNIQUE(code)`; index `is_active`; soft delete; department yang masih direferensikan tidak boleh hard-delete. Department inactive tetap mempertahankan referensi pengguna sampai pengguna dipindahkan. | Identity/admin; untuk konteks pengguna, filtering, reporting; bukan authorization atau routing. |
| `users` | Identitas: `public_id`; `email VARCHAR(254) CHARACTER SET ascii COLLATE ascii_bin` canonical: trim, lowercase seluruh alamat, domain internasional ke IDNA ASCII; local-part ASCII saja pada MVP; `display_name VARCHAR(160) CHARACTER SET utf8mb4` kapitalisasi dipertahankan; `password_hash VARCHAR(255)` encoded Argon2id; `must_change_password BOOLEAN NOT NULL DEFAULT FALSE`; `status VARCHAR(20)` (`active`,`invited`,`locked`,`disabled` sebagai nilai aplikasi); `department_id BIGINT UNSIGNED NULL`; `last_login_at DATETIME(3) NULL`; timestamps, `deleted_at NULL`. Tidak simpan password/token mentah. Aplikasi tidak boleh menetapkan department inactive atau soft-deleted. | PK; unique canonical email binary; index `(status, deleted_at)` dan index `department_id`; FK department `ON DELETE RESTRICT`. Soft delete; identifier tetap dicadangkan. | Identity/admin; department hanya konteks/filter/report, tanpa permission atau pembatasan visibilitas ticket/aset. |
| `auth_sessions` | Satu baris adalah satu generasi opaque session token; rotasi membuat baris baru. Kolom aktual: `id`, `public_id`, `user_id`, `family_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin`, `token_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin` SHA-256 hex lowercase, `expires_at`, `revoked_at DATETIME(3) NULL`, `replaced_by_session_id BIGINT UNSIGNED NULL`, `created_at`, `last_used_at DATETIME(3) NULL`. Metadata perangkat tidak tersedia pada skema saat ini dan tidak diasumsikan. | PK; `UNIQUE(token_hash)`; `UNIQUE(user_id,family_id,id)` sebagai key induk; index `(user_id, revoked_at, expires_at)` dan `(family_id, revoked_at, expires_at)`; FK user `RESTRICT`; self-FK `(user_id,family_id,replaced_by_session_id)` → `(user_id,family_id,id)` `ON DELETE RESTRICT` agar replacement selalu user/family sama dan tidak mengosongkan kolom induk yang wajib. Tidak soft delete. Kebijakan expiry, rotasi, dan reuse ada di [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md). | Identity saja. Token raw hanya sekali di klien; simpan hash dari token acak berentropi tinggi. |
| `roles` | Role terkontrol: `public_id`; `code VARCHAR(60) CHARACTER SET ascii COLLATE ascii_bin` lowercase ASCII (`administrator`,`agent`,`requester`); `name VARCHAR(100) CHARACTER SET utf8mb4`; `description VARCHAR(500) CHARACTER SET utf8mb4 NULL`; `is_system BOOLEAN DEFAULT TRUE`; timestamps. | PK; `UNIQUE(code)`; role bawaan tidak di-soft-delete atau diubah melalui UI; FK referensi `RESTRICT`. | Identity/admin; assignment hanya untuk tiga role bawaan melalui UI. |
| `permissions` | Definisi permission terkontrol: `code VARCHAR(100) CHARACTER SET ascii COLLATE ascii_bin`, `description VARCHAR(500) CHARACTER SET utf8mb4 NULL`, `created_at`. | PK; `UNIQUE(code)`; definisi tidak dibuat/dihapus runtime. | Identity; pemeriksaan service layer. |
| `user_roles` | M:N user-role: `user_id`, `role_id`, `granted_by_user_id NULL`, `created_at`. | PK komposit `(user_id, role_id)`; index `(role_id,user_id)`; FK user/role `CASCADE` hanya menghapus relasi, grantor `SET NULL`. | Identity/admin; authorization membaca. |
| `role_permissions` | M:N role-permission: `role_id`, `permission_id`, `created_at`. | PK komposit `(role_id,permission_id)`; index `(permission_id,role_id)`; FK role `CASCADE`, permission `RESTRICT`. | Identity/admin; authorization membaca. |

#### Permission matrix MVP

Role dan permission adalah data terkontrol yang dibuat deterministik melalui seed migration; permission code stabil dan tidak bergantung nama tampilan. Runtime tidak dapat membuat atau menghapus definisi permission. Administrator dapat memberikan atau mencabut hanya tiga role bawaan, tetapi tidak dapat membuat permission atau mengubah mapping bawaan melalui UI. Role assignment dicatat pada `audit_logs`; perubahan role Administrator memerlukan audit yang memadai. Pengguna multi-role mendapat union semua permission; role lebih tinggi tidak dibatasi role lebih rendah. Resource authorization tetap diperiksa pada service layer.

| Permission | `administrator` | `agent` | `requester` |
|---|:---:|:---:|:---:|
| `users.manage` | ✓ |  |  |
| `roles.assign` | ✓ |  |  |
| `departments.manage` | ✓ |  |  |
| `departments.read` | ✓ | ✓ |  |
| `tickets.create` | ✓ | ✓ | ✓ |
| `tickets.read_all` | ✓ | ✓ |  |
| `tickets.read_own` | ✓ |  | ✓ |
| `tickets.update` | ✓ | ✓ |  |
| `tickets.assign` | ✓ | ✓ |  |
| `tickets.transition` | ✓ | ✓ |  |
| `tickets.priority.manage` | ✓ | ✓ |  |
| `tickets.comment.public` | ✓ | ✓ | ✓ |
| `tickets.comment.internal` | ✓ | ✓ |  |
| `ticket_lookup.manage` | ✓ |  |  |
| `assets.read` | ✓ | ✓ |  |
| `assets.manage` | ✓ | ✓ |  |
| `assets.assign` | ✓ | ✓ |  |
| `audit_logs.read` | ✓ |  |  |

`tickets.read_own` wajib memeriksa `requester_user_id`; `tickets.read_all` hanya tersedia bagi Administrator dan Agent. Requester tidak dapat membaca internal comments dan hanya boleh memberi komentar publik pada tiket miliknya. Requester tidak dapat mengubah tiket atau mengubah prioritas resmi pada MVP. Administrator dan Agent menangani tiket sesuai permission. Department tidak memberi permission atau membatasi resource. Administrator tidak dapat mengubah/menghapus histori audit hanya karena role administrator; tidak ada penghapusan fisik ticket melalui endpoint normal MVP. Administrator terakhir yang aktif tidak boleh dinonaktifkan, dihapus, atau kehilangan role administrator. Pemeriksaan invariant dilakukan backend dalam transaksi dengan locking yang sesuai; perubahan status/role user diaudit. Runtime tetap tanpa `UPDATE`/`DELETE` pada `audit_logs`, `ticket_events`, dan `article_versions`.

#### Bootstrap administrator dan perubahan password

Migration menyiapkan roles dan permissions tetapi tidak menyisipkan user dengan password bawaan. Administrator pertama dibuat satu kali melalui CLI bootstrap khusus yang akan dibuat pada fase authentication. Email, display name, dan password dimasukkan interaktif; password tidak menjadi command-line argument, tidak masuk history, dan tidak dicetak ke log. Password di-hash dengan Argon2id sebagai encoded hash. Bootstrap gagal tertutup jika Administrator sudah tersedia. Pembuatan `users` dan `user_roles` dilakukan atomik dan melindungi invariant administrator terakhir. Tidak ada default username/password. Setelah bootstrap, akun berikutnya dibuat administrator aplikasi menggunakan password sementara dan `must_change_password=TRUE`; login akun tersebut hanya memberi akses terbatas untuk mengganti password. Setelah pergantian berhasil flag menjadi `FALSE`. Administrator wajib menggunakan mekanisme password sementara dan pemaksaan penggantian yang sama saat membuat akun biasa.

Department tidak memberi permission dan tidak membatasi visibilitas ticket/aset. Tidak direkomendasikan `team_permissions`; hindari mengubah RBAC menjadi sistem policy generik.

### 3.2 ITSM & ticketing — MVP

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `ticket_sequences` | Counter transaksi: `sequence_key VARCHAR(40)` (mis. scope prefix/tahun), `next_value BIGINT UNSIGNED`, `updated_at`. | PK `sequence_key`; satu baris per sequence; lock `FOR UPDATE`; bukan API. | Service Management saja. |
| `ticket_categories` | Kategori: `public_id`, `code VARCHAR(60) CHARACTER SET ascii COLLATE ascii_bin` lowercase ASCII, `name VARCHAR(120) CHARACTER SET utf8mb4`, `parent_id BIGINT UNSIGNED NULL`, `is_active BOOLEAN DEFAULT TRUE`, timestamps, `deleted_at NULL`. | PK, unique code; index parent; self-FK `RESTRICT`; soft delete; identifier tetap dicadangkan. | Service Management/admin. |
| `ticket_priorities` | Prioritas seed dengan code lowercase ASCII `p1`-`p4` pada `VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin`, display name `P1`-`P4` dalam utf8mb4 dan `rank SMALLINT UNSIGNED`; timestamps. | PK; unique code dan rank; referensi `RESTRICT`. | Service Management/admin; perubahan resmi memakai `tickets.priority.manage`. |
| `ticket_statuses` | Status seed Open, In Progress, Waiting for Requester, Resolved, Closed dengan code lowercase ASCII `VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin`, nama utf8mb4, `is_terminal BOOLEAN DEFAULT FALSE`, `sort_order SMALLINT UNSIGNED`, timestamps. | PK; unique code dan order; referensi `RESTRICT`. | Service Management; detail workflow masih open decision. |
| `tickets` | Aggregate utama: `public_id`; `ticket_number VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin` uppercase ASCII; `requester_user_id`, `assignee_user_id NULL`, `category_id NULL`, `priority_id`, `status_id`, `subject VARCHAR(240) CHARACTER SET utf8mb4`, `description TEXT`, `resolution TEXT NULL`, timestamps, `resolved_at`,`closed_at`. Aset terkait hanya melalui `ticket_assets`; tidak ada `asset_id` pada tickets. | PK; unique public_id & ticket_number; index `(status_id,priority_id,created_at)`, `(assignee_user_id,status_id,updated_at)`, `(requester_user_id,created_at)`, `(category_id,created_at)`; FK user/category/priority/status `RESTRICT`; tidak soft delete. | Service Management; identity membatasi; audit hanya metadata. |
| `ticket_comments` | Percakapan: `public_id`, `ticket_id`, `author_user_id NULL` untuk catatan sistem, `body TEXT`, `visibility VARCHAR(20)` (`public`,`internal`), `created_at`,`updated_at` bila dapat diedit; `redacted_at DATETIME(3) NULL`,`redacted_by_user_id BIGINT UNSIGNED NULL`. Redaksi mempertahankan record dan mengganti konten sensitif sesuai kebijakan. | PK; index `(ticket_id,created_at,id)`, `(author_user_id,created_at)`; FK ticket `RESTRICT`; author dan redactor `SET NULL` untuk mempertahankan komentar setelah identitas dihapus. Tidak memakai `deleted_at` untuk redaksi. | Service Management; pembaca komentar mengikuti izin ticket + visibility. |
| `ticket_events` | History spesifik ticket: `ticket_id`, `actor_user_id NULL`, `event_type VARCHAR(40)`, `from_status_id NULL`,`to_status_id NULL`,`from_assignee_user_id NULL`,`to_assignee_user_id NULL`,`details_json JSON NULL` hanya perubahan yang aman, `created_at`. | PK; index `(ticket_id,created_at,id)`, `(actor_user_id,created_at)`; FK ticket `RESTRICT`; actor `SET NULL` untuk menghapus identitas tanpa menghapus event; status dan assignee lama/baru `RESTRICT` agar makna sejarah tetap utuh. Append-only; no updated/deleted. | Service Management insert/read sesuai akses ticket; tidak ada update/delete runtime. |
| `ticket_assets` | Relasi tiket ke nol/banyak aset: `ticket_id`,`asset_id`,`linked_by_user_id NULL`,`created_at`. | PK komposit `(ticket_id,asset_id)`; index `(asset_id,ticket_id)`; FK ticket/asset `RESTRICT`, actor `SET NULL`. | Ticket dan Asset via layanan; authorization gabungan. |

Relasi attachment ticket adalah future scope dan dijelaskan pada bagian lampiran umum; status history selalu dicatat dalam transaksi yang sama dengan update `tickets.status_id`. Insert event juga dalam transaksi. Transition allowlist harus ditegakkan pada service layer; tabel transisi khusus ditambahkan bila workflow admin-konfigurabel dibutuhkan, bukan diasumsikan MVP.

### 3.3 Asset Management — MVP

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `asset_categories` | Jenis aset: `public_id`, `code VARCHAR(60)`, `name VARCHAR(120)`, `parent_id NULL`, `is_active BOOLEAN`, timestamps, `deleted_at NULL`. | PK; unique code; index parent; FK self RESTRICT; soft delete. | Asset/admin. |
| `asset_statuses` | Lookup lifecycle status (`in_stock`,`assigned`,`repair`,`retired` hanya contoh): `code VARCHAR(30)`, `name VARCHAR(60)`, `is_terminal BOOLEAN`, timestamps. | PK; unique code; referensi RESTRICT. | Asset/admin. |
| `assets` | Inventaris: `public_id`, `asset_tag VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin` uppercase ASCII unik, `name VARCHAR(160) CHARACTER SET utf8mb4`, `category_id`, `status_id`, `manufacturer VARCHAR(120) NULL`,`model VARCHAR(120) NULL`,`serial_number VARCHAR(160) NULL`,`location VARCHAR(160) NULL`,`purchase_date DATE NULL`,`warranty_until DATE NULL`,`notes TEXT NULL`, timestamps, `deleted_at NULL`. | PK; unique public_id, asset_tag; unique serial_number bila kebijakan menganggap serial non-null unik (open decision; rekomendasi index non-unique dulu); index `(status_id,category_id)`, `(assigned current handled via history query)`, `serial_number`; FK lookup RESTRICT; soft delete/retire. | Asset; ticket baca/link melalui service. |
| `asset_assignments` | Histori penempatan: `asset_id`,`user_id`,`assigned_by_user_id NULL`,`assigned_at`,`returned_at DATETIME(3) NULL`,`notes VARCHAR(500) NULL`. | PK; index `(asset_id,assigned_at)`, `(user_id,returned_at)`; FK asset dan user `RESTRICT`, actor `SET NULL`; no soft delete. Setiap assign, return, reassign membuka transaksi, mengunci parent `assets` dengan `SELECT ... FOR UPDATE`, memeriksa assignment aktif, menambah/menutup history dan mengubah status asset secara atomik. Row locking serializes semua operasi untuk aset sama; aplikasi wajib menolak assignment aktif kedua. | Asset saja; user dapat melihat assignment yang diizinkan. |

Status current assignment ditentukan oleh assignment terbuka terbaru; update asset status dan assignment history atomik. Bila query ini terlalu mahal, evaluasi kolom `current_assignee_user_id` pada assets dengan invariant transaksi, tetapi jangan menggandakan state di awal.

### 3.4 Organisasi opsional, audit dan lampiran

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `audit_logs` | Audit lintas modul: `id`, `occurred_at DATETIME(3)`, `actor_user_id NULL`, `action VARCHAR(100)`, `target_type VARCHAR(80)`, `target_public_id CHAR(36) NULL`, `outcome VARCHAR(20)`, `request_id CHAR(36) NULL`, `metadata_json JSON NULL` (allowlist field names, tanpa rahasia/isi payload). | PK; index `(occurred_at,id)`, `(actor_user_id,occurred_at)`, `(target_type,target_public_id,occurred_at)`; actor `SET NULL`; append-only, retensi terkontrol; grant runtime hanya SELECT/INSERT, tanpa UPDATE/DELETE. | Audit writer; admin read via permission; module service mengirim event minimal. |
| `attachments` *(future scope; bukan MVP)* | Metadata file privat reusable: `public_id`,`storage_key VARCHAR(500)` acak (bukan path dari pengguna), `original_name VARCHAR(255)`, `media_type VARCHAR(120)`, `size_bytes BIGINT UNSIGNED`, `sha256 CHAR(64)`, `uploaded_by_user_id NULL`,`created_at`,`deleted_at NULL`. Simpan file di luar DB; validasi ukuran, ekstensi dan MIME aktual, malware scan bila tersedia. Implementasi menunggu private file storage serta kebijakan validasi, ukuran, retensi, dan penghapusan file tersedia. | PK; unique public_id dan storage_key; index uploader/time; FK uploader SET NULL; soft-delete metadata lalu hapus blob sesuai retensi. | Attachment service; parent module menerapkan akses sebelum upload/download. |
| `ticket_attachments` *(future scope; bukan MVP)* | Link lampiran: `ticket_id`,`attachment_id`,`created_at`. Implementasi menunggu private file storage serta kebijakan validasi, ukuran, retensi, dan penghapusan file tersedia. | PK komposit; index attachment; FK ticket RESTRICT, attachment RESTRICT; unlink tidak menghapus file otomatis. | Service Management + attachment service. |

### 3.5 Knowledge Base — tahap lanjutan

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `knowledge_categories` | Kategori: `public_id`,`code`,`name`,`parent_id NULL`,`timestamps`,`deleted_at`. | PK; unique code; index parent; self-FK RESTRICT; soft delete. | Knowledge/admin. |
| `articles` | Identitas artikel stabil: `public_id`,`slug VARCHAR(180)`,`category_id NULL`,`status VARCHAR(20)` (`draft`,`published`,`archived`), `created_by_user_id`,`current_version_id BIGINT UNSIGNED NULL`,`published_at NULL`, timestamps, `deleted_at NULL`. | PK; unique public_id/slug; index `(status,published_at)`, category; FK category/user RESTRICT. Composite FK `(id,current_version_id)` → `article_versions(article_id,id)` memastikan versi milik artikel yang sama. Buat kedua tabel terlebih dahulu, lalu tambahkan FK ini melalui `ALTER TABLE` karena referensinya sirkular. Soft delete setelah retention. | Knowledge; akses artikel memakai status + ACL. |
| `article_versions` | Konten immutable per revisi: `article_id`,`version_number INT UNSIGNED`,`title VARCHAR(240)`,`body MEDIUMTEXT`,`change_note VARCHAR(500) NULL`,`created_by_user_id`,`created_at`. | PK; unique `(article_id,version_number)` dan `(article_id,id)` (parent key untuk citation composite FK); FK article dan author RESTRICT; index `(article_id,created_at)`. No update; koreksi jadi versi baru. | Knowledge; publication service. |
| `knowledge_tags` | Tag: `code VARCHAR(80)`,`label VARCHAR(100)`,`created_at`. | PK; unique code; index label. | Knowledge/admin. |
| `article_tags` | M:N article/tag: `article_id`,`tag_id`; PK komposit; index tag/article; FK cascade untuk link saja. | Tidak soft delete. | Knowledge. |
| `article_access` | ACL opsional bila status internal/public tidak cukup: `article_id`,`user_id NULL`,`role_id NULL`,`created_at`. Tepat satu principal per row. | PK `id`; `UNIQUE(article_id,user_id)` dan `UNIQUE(article_id,role_id)` terpisah; index lookup per principal; FK article/user/role `RESTRICT`. Dengan satu kolom principal NULL, MariaDB mengizinkan beberapa NULL pada unique index; CHECK `((user_id IS NOT NULL AND role_id IS NULL) OR (user_id IS NULL AND role_id IS NOT NULL))` mencegah row tanpa principal atau dua principal, ditambah validasi aplikasi. | Authorization/Knowledge; RAG harus memakai aturan yang sama. |

Kategori hierarkis dan ACL rinci opsional; jangan menganggap publik berarti Internet. Artikel publik berarti dapat dibaca pengguna terautentikasi sesuai kebijakan akses aplikasi.

### 3.6 AI & RAG — fase AI

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `ai_conversations` | Chat milik user: `public_id`,`user_id`,`title VARCHAR(200) NULL`,`status VARCHAR(20) DEFAULT 'active'`,`created_at`,`updated_at`,`deleted_at NULL`. | PK; unique public_id; index `(user_id,updated_at)`; FK user RESTRICT; soft-delete/retensi. | AI; pemilik dan administrator berizin terbatas. |
| `ai_messages` | Urutan percakapan: `conversation_id`,`sequence_no BIGINT UNSIGNED`,`role VARCHAR(20)` (`user`,`assistant`,`tool`,`system` dibatasi service), `content MEDIUMTEXT`, `provider_code VARCHAR(60) NULL`,`model_code VARCHAR(100) NULL`,`created_at`,`redacted_at NULL`. Jangan simpan hidden system prompt/secret tanpa kebutuhan. | PK; unique `(conversation_id,sequence_no)`; index `(conversation_id,created_at)`; FK conversation RESTRICT; retention/redaction, bukan log umum. | AI; hanya pemilik/authorized support. |
| `ai_tool_executions` | Catatan setiap pemanggilan tool: `public_id`,`conversation_id NULL`,`requested_by_user_id`,`tool_code VARCHAR(80)`,`status VARCHAR(20)`,`arguments_json JSON` tervalidasi dan disanitasi, `result_summary TEXT NULL` tanpa data sensitif, `started_at`,`finished_at NULL`,`request_id CHAR(36) NULL`. | PK; unique public_id; index `(requested_by_user_id,started_at)`,`(status,started_at)`,`(conversation_id,started_at)`; FK user/conversation RESTRICT; retained, tidak soft-delete. | AI Tools; audit read terpisah. |
| `ai_approval_requests` | Persetujuan sebelum tool sensitif: `public_id`,`execution_id`,`requested_approver_user_id NULL` (NULL = policy-defined eligible approver), `decision_by_user_id NULL`,`status VARCHAR(20)` (`pending`,`approved`,`rejected`,`expired`,`cancelled`), `request_summary VARCHAR(1000)`,`requested_at`,`expires_at`,`decided_at NULL`,`decision_note VARCHAR(500) NULL`. | PK; unique public_id; unique execution_id (satu approval per execution versi awal); index `(status,expires_at)`,`(requested_approver_user_id,status)`; FK execution/user RESTRICT. Immutable decision history disarankan melalui audit; status transitions service-only. | AI Tools; approver sesuai permission, bukan pemohon sendiri kecuali kebijakan eksplisit. |
| `rag_documents` | Sumber dokumen: `public_id`,`title VARCHAR(240)`,`source_name VARCHAR(255)`,`storage_key VARCHAR(500)`,`mime_type VARCHAR(120)`,`size_bytes BIGINT UNSIGNED`,`sha256 CHAR(64)`,`status VARCHAR(20)` (`queued`,`processing`,`ready`,`failed`,`deleted`), `uploaded_by_user_id`,`created_at`,`updated_at`,`deleted_at NULL`,`metadata_json JSON NULL` allowlist. | PK; unique public_id/storage_key; index `(status,created_at)`,`(uploaded_by_user_id,created_at)`; FK uploader RESTRICT; soft-delete logical lalu hapus file/index sesuai retention. | RAG; ingestion worker terbatas; access check sebelum download/retrieval. |
| `rag_document_access` | ACL dokumen: `document_id`,`user_id NULL`,`role_id NULL`,`created_at`; tepat satu principal per row. | PK; `UNIQUE(document_id,user_id)` dan `UNIQUE(document_id,role_id)` terpisah; index lookup per principal; FK document/user/role `RESTRICT`. NULL pada kolom principal alternatif diperbolehkan unique index, sedangkan CHECK `(user_id IS NOT NULL AND role_id IS NULL) OR (user_id IS NULL AND role_id IS NOT NULL)` memastikan tepat satu; validasi aplikasi juga wajib. | Authorization/RAG. Enforce at retrieval time. |
| `rag_document_chunks` | Potongan hasil ekstraksi: `document_id`,`chunk_index INT UNSIGNED`,`content MEDIUMTEXT`,`page_number INT UNSIGNED NULL`,`section_path VARCHAR(500) NULL`,`content_sha256 CHAR(64)`,`created_at`. Tidak menyalin file. | PK; unique `(document_id,chunk_index)` dan `(document_id,id)` (parent key untuk citation composite FK); FK document RESTRICT; index document/chunk; lifecycle ikut document. | RAG ingestion/retrieval, akses selalu dibatasi ACL dokumen. |
| `rag_embeddings` | Metadata embedding tanpa memaksa tipe vector: `chunk_id`,`embedding_provider VARCHAR(60)`,`embedding_model VARCHAR(100)`,`dimensions INT UNSIGNED` (> 0),`vector_ref VARCHAR(500) NULL`,`embedding_blob LONGBLOB NULL`,`created_at`. Tepat satu dari `vector_ref` dan `embedding_blob` harus terisi. | PK; unique `(chunk_id,embedding_provider,embedding_model)`; FK chunk RESTRICT; CHECK `((vector_ref IS NOT NULL AND embedding_blob IS NULL) OR (vector_ref IS NULL AND embedding_blob IS NOT NULL))` dan `dimensions > 0`; validasi yang sama tetap wajib di service layer. | RAG saja. |
| `ai_message_citations` | Citation jawaban ke sumber: `message_id`,`document_id NULL`,`chunk_id NULL`,`article_id NULL`,`article_version_id NULL`,`citation_order SMALLINT UNSIGNED`,`quote_excerpt VARCHAR(1000) NULL`,`locator VARCHAR(200) NULL`. RAG wajib mengisi document+chunk bersamaan; artikel wajib mengisi article+version bersamaan; jenis sumber tidak boleh tercampur. | PK; unique `(message_id,citation_order)`; FK biasa ke message dan composite FK `(document_id,chunk_id)` → `rag_document_chunks(document_id,id)` serta `(article_id,article_version_id)` → `article_versions(article_id,id)`; parent table perlu unique key yang cocok. CHECK source XOR: pasangan RAG lengkap dengan pasangan article NULL, atau pasangan article lengkap dengan RAG NULL. CHECK + validasi service. Composite FK menjaga chunk/version milik parent yang disebut; NULL pair tidak mencocokkan FK di MariaDB. Semua delete `RESTRICT`. | AI/RAG; response hanya berisi sumber yang masih authorized. |

Schema target MariaDB tidak mengasumsikan vector type native. Simpan chunk dan metadata di MariaDB; embedding dapat berupa blob berformat terdokumentasi untuk volume kecil atau disimpan dalam index lokal/layanan terpisah setelah evaluasi. Hindari perbandingan vector SQL buatan, pencarian brute-force tak terbatas, dan vector DB sebelum skala/operasional membenarkannya. Perubahan ke vector database bukan keputusan yang sudah ditetapkan.

### 3.7 Notification dan workflow lanjutan

| Tabel | Tujuan dan kolom penting | Kunci, indeks, penghapusan | Akses modul |
|---|---|---|---|
| `notifications` | Inbox user: `public_id`,`user_id`,`event_type VARCHAR(80)`,`source_type VARCHAR(80)`,`source_public_id CHAR(36) NULL`,`title VARCHAR(200)`,`body VARCHAR(1000) NULL`,`created_at`,`read_at NULL`,`archived_at NULL`. Simpan referensi, bukan snapshot sensitif. | PK; unique public_id; index `(user_id,read_at,created_at)`,`(source_type,source_public_id)`; FK user RESTRICT; retention/soft archive. | Notification writer; user baca miliknya; admin policy. |
| `ticket_status_transitions` (lanjutan) | Allowlist workflow konfigurabel: `from_status_id`,`to_status_id`,`is_active BOOLEAN DEFAULT TRUE`,`created_at`. | PK; `UNIQUE(from_status_id,to_status_id)`; FK status `RESTRICT`. | Service Management/admin; tahap lanjutan, bukan MVP. |
| `ticket_status_transition_roles` (lanjutan) | Junction role yang diizinkan untuk satu transisi: `transition_id`,`role_id`,`created_at`. | PK komposit `(transition_id,role_id)`; FK transition `CASCADE` dan role `RESTRICT`. Tidak ada row role untuk suatu transisi berarti tidak ada pembatasan role khusus pada transisi tersebut; authorization dasar dan validasi status tetap berlaku. | Service Management/admin; tahap lanjutan, bukan MVP. |
| `ticket_sla_records` | SLA terukur jika definisi disepakati: `ticket_id`,`policy_code VARCHAR(60)`,`response_due_at DATETIME(3) NULL`,`resolution_due_at DATETIME(3) NULL`,`first_response_at NULL`,`breached_at NULL`,`created_at`,`updated_at`. | PK; unique ticket/policy; index due dates/status yang diperlukan; FK ticket RESTRICT. Kalender/jeda memerlukan desain terpisah. | Service Management/reporting. |

## 4. Relasi dan konsistensi status

- User 1:M tickets sebagai requester maupun assignee; User M:N roles via `user_roles`, Role M:N permissions via `role_permissions`.
- Ticket 1:M comments/events; Ticket M:N assets via `ticket_assets`; lookup category/priority/status 1:M tickets. Relasi attachment melalui `ticket_attachments` adalah future scope, bukan bagian MVP.
- Asset M:1 category/status, 1:M assignment history; assignment aktif paling banyak satu menurut transaksi service.
- Article 1:M immutable versions, M:N tags; artikel dan dokumen opsional punya ACL user/role.
- Conversation 1:M messages; message citation menunjuk sumber yang diizinkan. Tool execution dapat terkait conversation dan memiliki paling banyak satu approval dalam rancangan awal.
- RAG document 1:M chunks; chunk M:1 embedding per model/provider; retrieval harus terlebih dahulu membatasi dokumen berdasarkan ACL user/role.

Perubahan status ticket dilakukan dalam transaksi: lock/load current ticket, validasi transisi dan permission, update current `status_id` + waktu terminal, insert `ticket_events`, insert `audit_logs` untuk aksi sensitif. Pastikan event tidak menjadi satu-satunya state. Penutupan/penyelesaian semantik dan reopening masih open decision.

## 5. Indeks dan query utama

Indeks kamus data melayani: ticket queue per status/prioritas/waktu; tiket saya berdasarkan assignee/status; ticket requester terbaru; histori ticket berurutan; pencarian aset berdasarkan tag/kategori/status/serial; assignment aktif oleh user; users aktif; ACL lookup; artikel terbit per kategori; chat terbaru per user; approval pending/expired; notification unread; audit berdasarkan waktu/actor/target. Untuk isi artikel/dokumen, awali dengan pencarian MariaDB FULLTEXT yang diuji bahasa/kualitasnya atau pencarian sederhana; pilihan search engine lanjutan belum ditetapkan.

MariaDB InnoDB mendukung FULLTEXT pada konfigurasi yang sesuai, tetapi stopword/min token dan bahasa perlu diuji. Jangan membuat indeks pada `TEXT` biasa tanpa alasan. Query pagination gunakan keyset (`created_at`,`id`) untuk daftar besar dan urutan stabil. Tinjau `EXPLAIN` dengan data representatif sebelum optimasi produksi.

## 6. Scope dan dependency implementasi

### MVP — fondasi operasional

1. Identity schema telah dibuat oleh migration `20261129173255_create_identity_rbac`: departments (informasi organisasi opsional), users, auth_sessions, roles, permissions, user_roles, role_permissions; migration membuat `departments` sebelum `users`. Authentication runtime dan CLI bootstrap tetap planned. Tiga role seed MVP: Administrator, Agent, Requester. Department tidak mengotorisasi, membatasi visibilitas, atau melakukan automatic ticket routing.
2. Ticket lookup/counter, categories, priorities, statuses, tickets, comments, events.
3. Asset categories/statuses/assets/assignment history dan `ticket_assets`.
4. `audit_logs`, termasuk audit perubahan role, akun, assignment/status ticket, dan lifecycle asset.

Dependensi migration MVP: departments → users/identity/RBAC (sudah ada) → audit schema/writer + lookup data → service ticket dan asset → link ticket-asset. `audit_logs` belum terdapat pada migration Identity/RBAC dan memerlukan migration baru sebelum operasi yang mewajibkan audit persisten diaktifkan. `attachments` dan `ticket_attachments` tidak termasuk tabel MVP dan tidak memiliki dependency dalam urutan migration MVP. Tiga role awal adalah seed migration, bukan hard-coded SQL enum; permission names dikelola terkontrol. Laporan MVP yang dikelompokkan per department menggunakan department pengguna saat ini; histori perpindahan department dan snapshot department pada ticket belum tersedia.

Attachment baru diimplementasikan setelah private file storage tersedia dan kebijakan validasi (termasuk ekstensi serta MIME aktual), batas ukuran, retensi, dan penghapusan file ditetapkan. Sampai prasyarat tersebut tersedia, kedua tabel attachment tetap future scope.

### Tahap lanjutan

Knowledge categories/articles/versions/tags dan ACL bila kebijakan tersedia → notifications dari event domain → SLA/workflow transisi setelah rule bisnis dikonfirmasi → reporting melalui query/projection read-only sesuai kebutuhan. Team management tetap ditunda; department sudah tersedia pada MVP dan tidak menjadi dasar routing otomatis.

### Fase AI

Provider config melalui secret manager/environment (database hanya boleh menyimpan metadata non-secret bila dibutuhkan) → conversations/messages → RAG document ingestion + ACL + chunks/citations → embedding storage/index setelah evaluasi → tool executions melalui service domain → approval sebelum aksi sensitif → audit/review dan retensi AI. RAG authorization harus ada sebelum retrieval dipakai; approval harus diselesaikan sebelum tool write dijalankan.

## 7. Migration dan operasional

Buat migration berpasangan up/down sesuai `backend/migrations/README.md`; jangan mengedit migration yang sudah diterapkan. Pada migration MVP, buat `departments` sebelum `users`, lalu buat FK nullable `users.department_id` dengan `ON DELETE RESTRICT`; jangan menunda tabel atau FK department ke fase lanjutan. Tinjau lock/downtime, backup dan jalur rollback sebelum menjalankan. Jalankan secara manual dengan akun DDL khusus database proyek; akun runtime CRUD tidak punya DDL. Migration ini hanya rancangan, tidak menghasilkan SQL atau mengubah DB. Urutkan migration menurut dependency FK dan pecah tahap agar review mudah. Schema saat ini tidak boleh diasumsikan kosong.

Penerapan harus memverifikasi versi server yang benar-benar berjalan, collation/charset, FK, perilaku JSON/CHECK, timezone session dan strategi backup. Pool Go yang sekarang dibatasi 20; batasi transaksi pendek, jangan menahan koneksi saat memanggil LLM atau storage eksternal.

## 8. Catatan implementasi privasi

- Jangan menaruh API key/provider secret, raw session token, password, prompt rahasia, atau file di DB/log. Batasi akses PII dan isi ticket/chat berdasarkan role dan kebutuhan kerja.
- Hash token refresh dengan SHA-256 hanya untuk token acak kuat; masa berlaku, rotasi satu kali, reuse detection, revoke per sesi/user, dan penghapusan token expired adalah aturan service.
- Hindari menyimpan IP/user-agent penuh kecuali ada kebutuhan keamanan dan retensi yang disetujui; bila disimpan, minimalkan dan batasi akses.
- Soft delete bukan penghapusan privasi. Tetapkan proses purge/anonymization yang menjaga FK dan audit, serta perlakuan backup. Jangan menghapus data audit secara ad hoc.
- Dokumen/chunk/embedding mewarisi kontrol akses dokumen. Saat ACL berubah atau dokumen dihapus, retrieval index harus diperbarui/diinvalidasi agar chunk lama tidak bocor.
