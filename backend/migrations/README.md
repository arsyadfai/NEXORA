# Database Migrations

Dokumentasi ini menetapkan cara mengelola perubahan schema database NEXORA dengan **golang-migrate v4.20.1**. Migration adalah perubahan schema/data yang tersimpan sebagai SQL berurutan dan dapat ditinjau serta dilacak versinya.

## Tujuan direktori

Direktori `migrations/` menyimpan berkas SQL migration yang menjadi sumber perubahan schema database NEXORA. Setiap perubahan harus memiliki pasangan berkas **up** dan **down**. Berkas ini dijalankan secara terkontrol oleh operator menggunakan CLI golang-migrate, bukan oleh proses aplikasi.

## Konvensi nama

Gunakan format berikut:

```text
<timestamp>_<description>.up.sql
<timestamp>_<description>.down.sql
```

Timestamp memberi urutan migration. Description harus singkat, jelas, dan menggunakan `snake_case`; misalnya `20261129103000_create_tickets_table.up.sql` beserta pasangan `20261129103000_create_tickets_table.down.sql`.

Buat pasangan berkas dengan CLI:

```sh
migrate create -ext sql -dir migrations <description>
```

Contoh penggunaan CLI di Windows PowerShell:

```powershell
& "$env:USERPROFILE\go\bin\migrate.exe" create -ext sql -dir migrations create_initial_schema
```

Jalankan perintah dari direktori backend. Periksa nama dan urutan berkas yang dihasilkan sebelum menulis SQL.

## Aturan penulisan dan perubahan

- Migration yang sudah diterapkan pada database mana pun **tidak boleh diedit**, termasuk untuk memperbaiki kesalahan. Buat migration baru untuk perubahan berikutnya atau koreksi.
- Setiap migration harus menyertakan operasi `up` dan `down` yang sesuai. Tinjau SQL untuk ketepatan, dampak pada data, kompatibilitas, locking/downtime, dan hak akses yang dibutuhkan.
- Uji jalur `up` dan `down` pada database pengujian yang dapat dibuang dan sesuai versi database sebelum penerapan. Pastikan kondisi schema dan data setelah kedua arah sesuai harapan. Jangan memakai database produksi sebagai lingkungan uji.
- Buat dan verifikasi backup database sebelum migration yang mengubah schema. Pastikan prosedur pemulihan dan backup dapat digunakan sebelum melanjutkan.

## Akun dan kredensial

Akun `nexora_app` hanya untuk runtime aplikasi dan harus memiliki izin CRUD yang diperlukan aplikasi. Akun ini tidak boleh memiliki izin DDL.

Migration harus dijalankan memakai akun terpisah dengan izin DDL yang dibatasi hanya pada database NEXORA dan hanya pada operasi yang diperlukan. Jangan gunakan akun root atau akun runtime untuk migration. Simpan kredensial melalui mekanisme konfigurasi/secret yang sesuai di lingkungan eksekusi; **jangan menaruh password, DSN yang memuat credential, atau secret di README maupun source control**.

## Menjalankan migration

Environment variable `NEXORA_MIGRATION_DSN` harus disiapkan secara aman oleh operator di lingkungan eksekusi dan menyertakan parameter system variable `time_zone=%27%2B00%3A00%27`. Driver MySQL golang-migrate menerapkan parameter system variable pada setiap koneksi yang dibuat. Jangan pernah menampilkan nilainya di terminal atau log, atau menyimpannya dalam source control.

Migration tidak boleh berjalan otomatis saat aplikasi NEXORA startup. Jalankan CLI secara eksplisit dan terkontrol setelah review serta backup. Sebelum migration dijalankan, verifikasi bahwa `SELECT @@session.time_zone;` menghasilkan `+00:00` menggunakan koneksi uji yang dikonfigurasi dengan `NEXORA_MIGRATION_DSN` yang sama. Pastikan DSN tersebut menyertakan parameter timezone `time_zone=%27%2B00%3A00%27`. Jangan menampilkan DSN di terminal atau log, atau menyimpannya dalam source control.

Driver MySQL golang-migrate menangani opsi `multiStatements` secara internal untuk mengeksekusi berkas migration. Operator tidak perlu menambahkan atau mengaktifkan opsi `multiStatements` secara manual pada CLI.

```sh
migrate -path migrations -database "$NEXORA_MIGRATION_DSN" up
```

Perintah arah balik untuk migration terakhir:

```sh
migrate -path migrations -database "$NEXORA_MIGRATION_DSN" down 1
```

Contoh menjalankan migration pada Windows PowerShell:

Apply:

```powershell
& "$env:USERPROFILE\go\bin\migrate.exe" -path .\migrations -database "$env:NEXORA_MIGRATION_DSN" up
```

Rollback satu migration:

```powershell
& "$env:USERPROFILE\go\bin\migrate.exe" -path .\migrations -database "$env:NEXORA_MIGRATION_DSN" down 1
```

Sebelum menjalankan perintah pada lingkungan bersama atau produksi, verifikasi target database, versi migration saat ini, backup, dan rencana pemulihan. Batasi akses CLI dan credential migration kepada operator yang berwenang.

## Perintah pemulihan berisiko

- `migrate drop` bersifat **destruktif**: perintah ini menghapus seluruh isi database yang ditargetkan, bukan hanya objek yang dibuat atau dikelola oleh migration. Perintah ini tidak boleh digunakan sebagai prosedur normal. Tinjau target dan dampaknya dengan saksama serta pastikan backup yang dapat dipulihkan tersedia.
- `migrate force <version>` mengubah catatan versi migration tanpa menjalankan SQL. Gunakan **hanya** untuk pemulihan migration state setelah pemeriksaan manual terhadap schema dan data aktual serta penentuan versi yang benar. Perintah ini tidak memperbaiki schema dan versi yang keliru dapat membuat status migration tidak sesuai dengan database.
