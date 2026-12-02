# NEXORA — Authentication Security Design

**Status:** keputusan desain Fase 2.1; pedoman implementasi untuk Fase 2.2–2.7. Ini bukan klaim bahwa Authentication sudah diimplementasikan. Migration Identity/RBAC yang ditinjau adalah `backend/migrations/20261129173255_create_identity_rbac.up.sql`; desain di bawah hanya mengandalkan kolom yang benar-benar ada di sana. Tidak ada migration atau database yang diubah saat penyusunan dokumen ini.

## 1. Keputusan utama

- Browser menggunakan opaque session token acak berentropi tinggi; JWT tidak digunakan.
- Database hanya menyimpan SHA-256 hex lowercase token hash pada `auth_sessions.token_hash`. Token mentah hanya dikirim sekali saat login/rotasi dan berada di cookie browser.
- Password disimpan sebagai encoded Argon2id hash di `users.password_hash`; password plaintext tidak disimpan atau dicatat.
- `auth_sessions` mendukung expiry, generasi token, family, revocation, dan deteksi reuse. Operasi multi-row dan pemeriksaan yang harus konsisten menggunakan transaksi.
- Browser menggunakan cookie `HttpOnly`, `Secure`, dan `SameSite=Lax`; semua keputusan autentikasi dan RBAC dibuat oleh backend.
- Tidak ada self-registration publik pada MVP. Pembuatan akun biasa dilakukan administrator; Administrator pertama dibuat melalui CLI bootstrap satu kali.
- Status user yang diterima untuk login adalah `active` dan `deleted_at IS NULL`. Nilai status lain ditolak. `must_change_password=TRUE` hanya memberi akses ke alur ganti password terbatas.

## 2. Batas antara keadaan sekarang dan target

Migration identity mendefinisikan `users`, `auth_sessions`, `roles`, `permissions`, `user_roles`, dan `role_permissions`, beserta FK, unique key, indeks, serta seed role/permission. Status penerapan migration pada database tidak diverifikasi di sini. Migration tidak membuat user awal dan tidak membuat `audit_logs`.

Kode backend saat ini hanya memiliki bootstrap server, konfigurasi, database pool, router health, dan test fondasi. Belum ada model/repository/service Authentication, endpoint login, middleware identitas/RBAC, CLI bootstrap, password hashing, cookie policy, CSRF/CORS policy, login rate limiting, atau audit service. Semua flow dan kebijakan di dokumen ini masih **planned** sampai benar-benar diimplementasikan dan diverifikasi.

`auth_sessions` aktual berisi: `id`, `public_id`, `user_id`, `family_id`, `token_hash`, `expires_at`, `revoked_at`, `replaced_by_session_id`, `created_at`, dan `last_used_at`. Tidak ada kolom idle-expiry terpisah, family-expiry terpisah, alasan revoke, scope sesi, IP, atau user-agent. Desain memakai `expires_at` sebagai batas absolut yang sama pada seluruh generasi dalam satu family, `last_used_at` untuk idle timeout, dan status `users.must_change_password` untuk membatasi sesi ganti-password. Hindari mengasumsikan kolom lain tersedia.

`users` aktual memiliki email unik binary, password hash, flag forced-change, status, soft delete, dan `last_login_at`. Migration tidak membatasi nilai `status` dengan CHECK. Role, permission, dan junction memakai kunci serta relasi yang tertulis di migration; role tidak memiliki `deleted_at`. Detail skema aktual tetap bersumber dari migration, bukan ERD konseptual.

## 3. Kebijakan identitas dan password

### Email

- Terima local-part ASCII saja untuk MVP. Trim whitespace di tepi, validasi alamat, lowercase seluruh alamat, dan konversi domain internasional ke IDNA ASCII sebelum penyimpanan dan pencarian.
- `users.email` unik dengan `ascii_bin`; normalisasi konsisten adalah kewajiban aplikasi. Unique constraint menjadi pertahanan akhir terhadap duplikasi bersamaan.
- Email tetap dicadangkan setelah soft-delete; tidak dapat dipakai ulang selama baris user masih ada.
- Email tidak menjadi faktor autentikasi kedua dan tidak ditampilkan dalam log keamanan umum.

### Password

- Password minimum 12 karakter Unicode; maksimum 128 byte UTF-8 sebelum hashing. Tolak input yang melampaui maksimum, jangan memotong diam-diam. Jangan lakukan trimming atau normalisasi password.
- Jangan mewajibkan aturan komposisi karakter. Tolak password yang sama dengan password yang sedang dipakai; dukung daftar password umum/bocor jika sumber lokal yang disetujui tersedia. Jangan mengirim password ke layanan eksternal untuk pemeriksaan.
- Gunakan Argon2id dengan baseline implementasi awal `memory=64 MiB`, `iterations=3`, `parallelism=1`, salt acak unik minimal 16 byte, dan output 32 byte. Simpan format encoded yang memuat algoritme, parameter, salt, dan hash di `VARCHAR(255)`. Parameter dikalibrasi dengan benchmark pada target deployment; rehash saat login jika parameter lama di bawah baseline.
- Bandingkan hash dengan fungsi library yang aman. Error atau format hash tidak dikenal gagal tertutup.
- Akun administratif yang membuat akun biasa menetapkan password sementara acak dan `must_change_password=TRUE`; salurkan password sementara dengan proses operasional privat yang ditetapkan, jangan melalui log. Tidak ada default credential. Tidak ada rotasi password berkala wajib; reset/change wajib saat kompromi atau proses pemulihan.
- Untuk user `must_change_password=TRUE`, middleware hanya mengizinkan endpoint perubahan password dan endpoint minimal yang dibutuhkan untuk menyelesaikan flow. Perubahan sukses mengubah flag menjadi `FALSE` dan mencabut seluruh sesi user.

## 4. Token, session lifetime, rotasi, dan revocation

### Token dan waktu berlaku

- Hasilkan 32 byte dari CSPRNG sistem operasi untuk setiap token, encode base64url tanpa padding. Ini memberi 256 bit entropy. Kegagalan RNG membatalkan operasi.
- Simpan SHA-256(token) sebagai 64 karakter hex lowercase dalam `token_hash`. Jangan simpan, log, atau kembalikan hash ke browser. Jangan meng-hash password dengan SHA-256.
- Batas absolut satu session family: **12 jam** sejak sesi dibuat. Batas ini tidak diperpanjang ketika token dirotasi; setiap baris generasi dalam family mempertahankan `expires_at` awal.
- Batas idle: **30 menit** sejak `last_used_at`, atau `created_at` jika belum pernah digunakan. Middleware menolak sesi yang idle melewati batas dan memperbarui `last_used_at` pada setiap request terautentikasi agar batas 30 menit tidak bergeser akibat throttling update. Ini menambah satu write per request; optimasi harus mempertahankan semantik expiry yang sama.
- Cookie expiry mengikuti sisa umur absolut; server tetap menegakkan idle timeout karena cookie tidak dapat mewakilinya.
- Nilai tersebut merupakan baseline tetap Fase 2.1; perubahan memerlukan revisi desain dan penilaian risiko.

### Rotasi dan reuse detection

- Endpoint refresh khusus merotasi token setelah generasi aktif telah berumur sekurangnya 15 menit. Rotasi wajib sebelum sesi melewati idle expiry; rotasi tidak memperpanjang batas absolut 12 jam.
- Dalam satu transaksi, lock row sesi berdasarkan hash token, validasi user/status/expiry/idle/revocation, buat row generasi baru dengan family yang sama dan `expires_at` absolut yang sama, lalu set `replaced_by_session_id` pada row lama. Commit sebelum mengirim cookie baru.
- Refresh token generasi lama yang telah diganti dianggap reuse. Dalam transaksi, lock family dan set `revoked_at` untuk semua sesi family yang masih aktif; commit pencabutan lalu kirim respons generik tidak terautentikasi. Jangan rollback perubahan revoke hanya karena request harus ditolak.
- Klien harus melakukan single-flight refresh agar dua refresh bersamaan tidak menimbulkan reuse positif palsu. Request refresh bersamaan yang benar-benar menyajikan generasi lama tetap memperlakukan family sebagai kompromi.
- Request API biasa memvalidasi sesi aktif tetapi tidak merotasi token. Ini menghindari race antartab dan replay detection yang keliru pada request paralel.

### Logout dan revoke

- Logout mencabut sesi/family browser saat ini dengan mengisi `revoked_at`, lalu menghapus cookie dengan atribut yang sama seperti saat cookie dibuat.
- Endpoint revoke-all mencabut semua sesi user yang belum dicabut dalam satu transaksi. Gunakan setelah password berubah/reset, user dinonaktifkan/locked, atau administrator memilih revoke semua sesi.
- Login baru membuat family baru. Sesi expired/revoked ditolak tanpa memperlihatkan alasan sensitif kepada klien. Pembersihan row lama dilakukan oleh proses retensi terpisah setelah kebijakan retensi ditetapkan; jangan menghapus histori family yang masih diperlukan untuk reuse detection.

## 5. HTTP browser, CSRF, CORS, dan Origin

- Nama cookie produksi: `__Host-nexora_session`; set `HttpOnly`, `Secure`, `Path=/`, tanpa atribut `Domain`, dan `SameSite=Lax`. Development HTTP lokal memakai konfigurasi cookie development terpisah yang tidak dibawa ke produksi.
- Jangan simpan session token di `localStorage`, `sessionStorage`, JavaScript state persisten, URL, atau log. Frontend hanya menyimpan state tampilan; credential dikelola cookie browser.
- Endpoint login, logout, refresh, dan semua operasi state-changing yang menggunakan cookie memvalidasi `Origin` terhadap allowlist origin frontend yang dikonfigurasi. Tolak Origin yang tidak ada/tidak cocok pada request browser state-changing; jangan membentuk allowlist dari header `Host` request.
- Terapkan CSRF token synchronizer yang terikat ke sesi dan dikirim pada header khusus untuk operasi state-changing; validasi juga Origin. Token dapat diturunkan deterministik dengan HMAC-SHA-256 menggunakan raw session token sebagai key dan konteks tetap `nexora-csrf-v1` sebagai message; bandingkan constant-time. Endpoint CSRF hanya mengembalikan token untuk sesi valid. Metode aman hanya `GET`, `HEAD`, dan `OPTIONS`; jangan mengubah state pada metode tersebut.
- CORS default ditolak. Izinkan hanya origin frontend eksplisit, method/header minimum, dan `Access-Control-Allow-Credentials` hanya untuk origin tersebut; tidak pernah wildcard dengan credentials. Tambahkan `Vary: Origin` saat respons bervariasi berdasar Origin.
- HTTPS wajib di deployment. Proxy TLS hanya dipercaya dari proxy yang dikonfigurasi; jangan percaya `X-Forwarded-*` dari sumber sembarang. Tidak ada konfigurasi CORS/cookie/auth yang saat ini diimplementasikan.

## 6. Login, status akun, error, dan rate limiting

- Login menerima email dan password melalui HTTPS POST dengan batas ukuran body. Normalisasi email seperti kebijakan di atas.
- Berikan pesan dan status generik yang sama untuk email tidak dikenal, password salah, akun tidak aktif, soft-deleted, atau locked. Jangan mengungkap apakah akun ada. Catat kategori internal tanpa email/password/token mentah.
- Validasi `status='active'` dan `deleted_at IS NULL` pada login, setiap request authenticated, refresh, dan perubahan password. Nilai status yang tidak dikenal ditolak. Jangan mengandalkan enum dokumentasi karena migration tidak menegakkannya.
- `must_change_password=TRUE` membatasi authorization ke flow ganti-password; jangan menerbitkan hak aplikasi penuh.
- Terapkan rate limit berlapis per IP sumber tepercaya dan per identifier email ternormalisasi: maksimal 5 kegagalan per 15 menit per bucket, lalu progressive delay sampai 30 detik. Jangan mengunci akun permanen otomatis berdasarkan request publik karena dapat digunakan untuk denial-of-service. Reset/decay bucket setelah jendela berakhir dan keberhasilan login sesuai kebijakan implementasi.
- Rate limit harus bekerja lintas instance bila deployment memiliki lebih dari satu instance; backend MVP satu instance dapat memakai penyimpanan proses sementara hanya jika deployment membatasi satu instance dan batasan ini terdokumentasi. Limit belum ada dalam implementasi.

## 7. Audit dan logging

- Security event yang perlu diaudit: login berhasil/gagal (tanpa credential), logout, revoke-all, refresh/reuse detection, bootstrap Administrator, pembuatan/disable user, perubahan password/reset, perubahan role, dan penolakan authorization sensitif.
- `audit_logs` belum dibuat oleh migration identity yang diperiksa. Migration audit berpasangan dan schema audit yang direview adalah prasyarat sebelum Authentication endpoints atau operasi sensitif yang mewajibkan audit persisten diaktifkan; jangan mengubah migration identity yang telah diterapkan. Tulis record audit dalam transaksi yang sama dengan perubahan domain yang diaudit. Skema audit harus mendukung event login gagal tanpa user yang diketahui (actor nullable), kategori event, outcome, waktu UTC, dan metadata minimal tersanitasi; detail schema perlu review tersendiri.
- Request logger saat ini mencatat method/route/status/latency, bukan audit trail. Pertahankan larangan mencatat password, raw token, token hash, cookie, Authorization header, CSRF token, query sensitif, dan body login. Log keamanan umum harus memakai request ID dan kategori hasil; batasi IP/user-agent dan retensinya jika akhirnya diperlukan.
- Kegagalan penulisan audit untuk login sukses, bootstrap, pembuatan/perubahan user, password change, role change, session rotation/revocation, atau operasi sensitif lain harus menggagalkan transaksi yang mengubah state (fail closed). Login gagal selalu menolak login; catat secara terstruktur ke security logger walaupun audit storage gagal, tanpa membocorkan detail atau credential.
- Login gagal dicatat di audit sebagai event tanpa actor user yang diketahui saat email tidak cocok atau credential invalid; insert audit dilakukan dalam transaksi pencatatan tersendiri setelah keputusan login ditolak. Jika pencatatan gagal, login tetap ditolak dan security logger mencatat kegagalan audit tanpa password/email/token mentah.

## 8. Komponen dan tanggung jawab

| Komponen | Tanggung jawab |
|---|---|
| HTTP handler | Decode dan validasi request/response, batas body, cookie/header/CSRF/Origin transport, pemetaan error generik. Tidak menjalankan query atau aturan bisnis. |
| Authentication service | Normalisasi input, password verify/hash, kebijakan status, orkestrasi login/bootstrap/registrasi/refresh/logout/change-password, aturan lifecycle dan transaksi. |
| Identity repository | Kueri `users`, email canonical, status/soft-delete, password hash, forced-change, update `last_login_at`; menyediakan operasi transaksi/locking yang dibutuhkan. |
| Session repository | Kueri dan mutasi `auth_sessions` melalui hash token; insert generasi, lock sesi/family, update last-used/replacement/revocation, validasi expiry. Tidak pernah mengembalikan token raw. |
| Authentication middleware | Baca cookie, hash token, validasi sesi + user aktif, terapkan idle/absolute expiry, pasang principal terverifikasi di request context. Tidak mengambil permission dari input klien. |
| Authorization/RBAC service | Muat role/permission dari `user_roles` + `role_permissions`, hitung union permission, enforce permission dan resource ownership di server. Perubahan role efektif pada request berikutnya; tidak memakai role claim JWT/cache stale. |

Semua query menggunakan parameter. Handler memanggil service; service menggunakan repository; tidak ada akses SQL langsung dari handler atau middleware. Transaksi memakai context request dengan batas waktu dan durasi singkat.

## 9. Transaction boundaries

Semua operasi di bawah memakai transaksi InnoDB dan commit sebagai satu unit. Password hashing mahal dilakukan di luar transaksi, lalu hash/status dibaca ulang atau dilindungi lock sebelum perubahan agar transaksi tetap pendek dan data tidak stale.

| Operasi | Batas transaksi dan locking |
|---|---|
| Bootstrap Administrator | Hash password sebelum membuka transaksi. Lock row `roles` untuk kode `administrator` (`SELECT ... FOR UPDATE`) sebagai mutex bersama, pastikan belum ada user aktif yang memiliki role tersebut, insert `users`, insert `user_roles`, tulis audit persisten; commit. Mutex role mencegah dua bootstrap bersamaan saat belum ada row Administrator user. Jika role seed atau audit schema tidak ada, gagal tertutup. |
| User registration/admin create | Self-registration publik tidak tersedia. Hash password sementara sebelum transaksi. Lock/validasi admin pelaku dan target department/role, insert user, insert assignment `user_roles`, tulis audit persisten, commit. Kegagalan audit atau salah satu insert rollback seluruh operasi. |
| Login + session creation | Baca kandidat user dan verifikasi password di luar transaksi. Jika valid, mulai transaksi, lock user row, ulangi pemeriksaan status/deleted dan pastikan password hash belum berubah; bila berubah, tolak dan minta login ulang. Buat token random, insert hash/session, update `last_login_at`, audit keberhasilan, commit, baru set cookie. Token yang gagal commit tidak pernah dikirim. Kegagalan login tidak membuat session. |
| Session rotation | Lock row generasi saat ini lalu periksa status user dan expiry. Insert generasi baru dengan expiry absolut/family sama; set `replaced_by_session_id` sesi lama; catat event; commit sebelum mengganti cookie. Unique hash dan FK family menjadi pertahanan database. |
| Token reuse dan family revoke | Lock row lama dan semua row family secara konsisten; bila generasi lama sudah replaced, set `revoked_at` untuk semua row family aktif dan catat reuse/audit dalam transaksi yang sama. Commit pencabutan, kemudian kembalikan unauthorized generik. Jangan rollback revoke karena respons HTTP adalah error. |
| Password change + revoke | Validasi password baru dan hitung Argon2id hash sebelum transaksi. Lock user row; cek current password/hash tidak berubah dan account masih aktif; update `password_hash`, set `must_change_password=FALSE`, revoke semua sesi aktif user, tulis audit dalam transaksi; commit. Cookie sesi peminta ikut dihapus; user harus login kembali. |

Logout sesi tunggal dan revoke-all juga mengunci row target yang relevan, mengubah `revoked_at`, serta menulis audit dalam satu transaksi. Update `last_used_at` dilakukan atomik pada setiap request authenticated dan tidak pernah memperpanjang `expires_at`.

## 10. Bootstrap CLI

- Hanya satu kali membuat Administrator pertama; tidak ada username/password default.
- Input email, display name, password dilakukan interaktif. Password tidak boleh menjadi argumen CLI, environment variable, shell history, atau output.
- Gunakan role seeded `administrator`; jangan membuat role/permission baru pada bootstrap.
- Gagal tertutup bila Administrator sudah ada atau seed role tidak tersedia. Atomicity user + `user_roles` mengikuti transaction table di atas.
- CLI tidak memulai HTTP server dan hanya menggunakan koneksi aplikasi yang dibatasi pada operasi yang dibutuhkan. Runtime API tidak otomatis membuat Administrator.

## 11. Kebutuhan schema dan migration

Skema `auth_sessions` saat ini cukup untuk baseline expiry absolut (`expires_at`), idle (`last_used_at`/`created_at`), family, replacement, token hash, dan revocation. Skema `users` cukup untuk email, password hash, forced change, status, soft-delete, dan last-login. Tidak diperlukan migration auth tambahan hanya untuk kebijakan tersebut.

Namun audit persisten belum memiliki tabel karena migration identity tidak mencakup `audit_logs`. Buat dan review migration audit terpisah sebagai prasyarat mengaktifkan Authentication endpoints. Kolom tambahan session tidak ditambahkan dalam desain ini; bila kelak ada kebutuhan scope, alasan revoke, metadata perangkat, atau expiry family yang berbeda, lakukan review desain dan migration baru. Jangan mengedit migration identity yang telah dirilis; status penerapannya pada database harus diverifikasi terpisah sebelum perubahan schema.

Migration yang diterapkan tidak boleh dimodifikasi. Semua schema change harus berupa pasangan migration baru, direview, dicadangkan, dan dijalankan operator sesuai `backend/migrations/README.md`.

## 12. Urutan implementasi dan acceptance

Fase 2.2–2.7 harus mengimplementasikan serta menguji setidaknya: password hashing/verification; bootstrap race; login generik/rate limited; session cookie dan middleware; idle/absolute expiry; refresh single-flight/rotation/reuse family revoke; logout/revoke-all; forced password change dan invalidate sessions; RBAC server-side/resource checks; CSRF/Origin/CORS; audit dan redaksi log; status user dan soft-delete; transaksi dan rollback; serta kegagalan dependency.

Desain Fase 2.1 diterima jika implementasi berikutnya mengikuti keputusan bagian 1–11, seluruh operasi transaksional diuji untuk concurrency dan rollback, skema audit disediakan sebelum diwajibkan, dan dokumentasi arsitektur/database/ERD menyatakan status actual versus planned secara konsisten.
