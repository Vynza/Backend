# VYNZA Backend

REST API Go untuk katalog, streaming, akun, playlist, favorit, riwayat, rekomendasi dan posisi terakhir. Modul ini menggunakan Go 1.27.3, net/http, JWT dan bcrypt.

## Jalankan

```powershell
go mod download
go test -count=1 ./...
go run -buildvcs=false ./cmd/api
```

Gunakan `GET /api/v1/health` di port 8085. File audio dan sampul lokal berada di uploads/audio dan uploads/covers. Jangan menjalankan API dari direktori lain jika menggunakan path relatif.

| Variabel | Perilaku |
| --- | --- |
| PORT | Default 8085 |
| DATABASE_URL | URL PostgreSQL. Ketika kosong, backend memakai SQLite |
| DB_PATH | Lokasi SQLite, default vynza.db |
| VYNZA_UPLOAD_DIR | Direktori persisten berisi audio, covers dan profiles. Default uploads |
| JWT_SECRET | Gunakan nilai acak stabil yang dikelola server. Jika kosong, sesi berakhir setelah restart |
| VYNZA_SEED_ADMIN_PASSWORD dan VYNZA_SEED_USER_PASSWORD | Hanya dibaca saat mengisi SQLite kosong. Nilai acak digunakan bila tidak disetel |

## Render Free

Pilih Blueprint dari repo Vynza/Backend dengan render.yaml di root. Masukkan DATABASE_URL Supabase dengan TLS melalui dashboard Render saat setup. Gunakan session pooler yang mendukung IPv4. Render membuat JWT_SECRET. Pastikan migrasi 002_playback dan 003_licenses tersedia sebelum deploy. Verifikasi /api/v1/ready menghasilkan 204. Simpan audio dan gambar di storage persisten karena disk lokal Render Free bersifat sementara.

## Rilis Windows dan monitoring

Letakkan WebApp dan Backend berdampingan. Jalankan `npm.cmd ci` di WebApp, lalu `.\release.ps1` di Backend. Paket di releases berisi vynza.exe, web dan serve.ps1. Gunakan folder rilis baru untuk setiap versi. Simpan JWT_SECRET stabil melalui lingkungan server. Untuk SQLite baru, tetapkan VYNZA_SEED_ADMIN_PASSWORD sebelum startup pertama.

Jalankan `.\serve.ps1` dari folder paket. Alamat awal http://127.0.0.1:8085 melayani WebApp dan API di origin yang sama. PORT dan VYNZA_BIND mengatur listener. Untuk akses publik, pasang proxy HTTPS di depan listener lokal. Atur DATABASE_URL di lingkungan proses jika menggunakan PostgreSQL dan jalankan migrasi sebelum beralih versi. File .env di repo tidak ikut dikemas.

SQLite dan unggahan default berada di folder data di samping folder versi. Saat mengganti versi, pertahankan folder data serta variabel lingkungan. Cadangkan data sebelum upgrade. Untuk rollback ke rilis dengan skema kompatibel, hentikan server dan jalankan serve.ps1 versi sebelumnya. Server memberi waktu 30 detik untuk menyelesaikan permintaan saat menerima sinyal penghentian.

- GET /api/v1/health memeriksa proses. GET /api/v1/ready mengembalikan 204 jika tabel lisensi dapat diakses dalam dua detik, atau 503 jika gagal.
- GET /api/v1/admin/metrics membutuhkan Bearer admin. Format teks Prometheus memuat jumlah permintaan API dan unggahan, respons 5xx, permintaan aktif, total durasi dalam detik, dan koneksi DB yang dipakai. Penghitung kembali ke nol saat restart. Durasi mencakup streaming. Gunakan pemantau eksternal untuk menyimpan riwayat dan memberi peringatan saat readiness gagal atau 5xx meningkat.
- Server memuat bundel JS dan CSS saat startup, mengompresnya sekali untuk klien gzip, dan memberi cache satu tahun pada aset dengan hash. HTML dan sw.js selalu memerlukan validasi ulang.

## Katalog permanen dan izin streaming

Simpan DB_PATH dan VYNZA_UPLOAD_DIR di volume persisten dan cadangkan keduanya bersama. PostgreSQL menyimpan metadata dan izin. Audio yang diunggah sebagai file tetap berada di volume server. Untuk sumber URL, ketersediaan file bergantung pada penyedia asal. Gunakan penyimpanan privat untuk materi yang aksesnya perlu dibatasi. Jangan sajikan direktori audio melalui server statis.

SQLite membuat tabel izin saat startup. Untuk PostgreSQL/Supabase, siapkan migrasi tambahan dari direktori Backend sebelum menggunakan versi ini. Perintah berikut mengubah database tujuan DATABASE_URL.

```powershell
go run -buildvcs=false ./cmd/migrate 003_licenses
```

Backend utama memerlukan tabel song_licenses. Semua lagu, termasuk entri lama, mulai dengan status pending jika belum ada catatan izin. Siapkan bukti sebelum beralih versi. AdminDashboard memakai katalog publik untuk daftar lagunya. Kelola entri pending melalui API admin dengan Authorization Bearer dan awalan /api/v1.

| Metode dan jalur | Fungsi |
| --- | --- |
| GET /admin/licenses | Lihat ID lagu, judul, pemegang hak, referensi bukti, masa berlaku dan status pending, active, expired atau revoked |
| PUT /admin/licenses/{id} | Catat atau perbarui izin streaming aktif setelah admin memeriksa kontrak. Pengajuan ulang mengaktifkan kembali izin yang dicabut |
| DELETE /admin/licenses/{id} | Cabut izin dengan mempertahankan referensi bukti |

Kirim JSON berisi holder (nama pemegang hak), evidence (referensi dokumen internal) dan expires_at (detik Unix UTC di masa depan). Admin bertanggung jawab memverifikasi cakupan izin. Model ini berlaku untuk seluruh pengguna tanpa pembatasan wilayah. Gunakan hanya untuk materi yang haknya mencakup seluruh wilayah layanan dan fitur aplikasi, termasuk unduhan jika tersedia.

Pemutar memakai GET /songs/{id}/stream. Setiap permintaan baru memerlukan izin aktif. Pencabutan tidak menarik kembali salinan yang sudah diunduh, memutus respons yang sedang berjalan, atau menonaktifkan URL publik penyedia asal. Katalog preview sintetis di bawah memakai database terpisah untuk pengujian.

Uji dengan `go test -count=1 -run TestAdminCatalogUpload ./cmd/api` untuk memeriksa unggahan, hak akses, persistensi setelah membuka ulang database, streaming Range, pencabutan dan kedaluwarsa.

## Katalog uji

```powershell
$env:VYNZA_PREVIEW='1'
go test -run '^TestPreview$' -count=1 -timeout=13m -v ./cmd/api
```

Server ini hanya mendengarkan 127.0.0.1:18887 selama 12 menit. Empat WAV sintetis berdurasi 14 detik dibuat di direktori sementara. Database berada di memori dan terpisah dari .env. Di terminal WebApp setel `$env:VITE_API_BASE='http://127.0.0.1:18887/api/v1'` sebelum build. Tutup terminal uji untuk melepas variabel.

## PostgreSQL dan Supabase

Gunakan DATABASE_URL di lingkungan server atau .env yang diabaikan Git. File supabase_schema.sql untuk instalasi bersih menghapus tabel lama. Jangan menjalankannya untuk upgrade. Pada database yang sudah memiliki songs.lyrics, users, dan listening_history, migrasi tambahan berikut membuat playback_state dan indeks riwayat.

```powershell
go run -buildvcs=false ./cmd/migrate 002_playback
$env:VYNZA_CHECK_SCHEMA='1'
go test -run '^TestDeploymentSchema$' -count=1 ./cmd/api
```

Jalankan migrasi dari root Backend setelah memastikan target benar. Migrasi ditujukan untuk Supabase dengan role anon dan authenticated. Akses langsung kedua role itu ke playback_state dicabut. Backend harus memakai role server yang dapat mengakses tabel. Pemeriksaan skema hanya membaca metadata.

## Endpoint utama

Semua jalur diawali /api/v1. Gunakan Authorization Bearer untuk permintaan milik akun. Registrasi dan login memiliki batas masing-masing 20 permintaan per IP per menit per proses.

| Metode dan jalur | Fungsi |
| --- | --- |
| POST /auth/register, POST /auth/login, GET /auth/me | Akun dan sesi |
| PUT /profile | Mengubah username dan avatar_url HTTPS atau kosong |
| GET /songs, /artists, /albums | Katalog dan filter |
| GET /artists/{id}, /albums/{id} | Detail artis, album dan daftar lagu |
| PUT /admin/songs/{id} | Judul dan genre wajib, lirik LRC opsional |
| POST /admin/songs | Tambahkan lagu untuk ditinjau. Multipart menerima `audio` maksimal 128 MB, `cover` opsional maksimal 8 MB, serta judul, artis, album, durasi, dan genre |
| POST /admin/artists, POST /admin/albums | Tambah artis dan album |
| PUT /admin/artists/{id}, PUT /admin/albums/{id} | Perbarui metadata artis dan album |
| GET /songs/{id}/stream | Range dan pilihan quality untuk varian yang tersedia |
| GET /discovery | Tren tujuh hari serta rekomendasi bila token valid |
| GET, POST /history | Riwayat dan pencatatan pemutaran |
| GET, PUT /playback | Posisi dan antrean dengan nomor revisi |
| GET, POST /playlists | Koleksi pribadi |
| GET /playlists/{id} | Isi playlist pemilik |
| POST /playlists/{id}/songs, DELETE /playlists/{id}/songs/{songId} | Mengatur isi playlist |
| GET /favorites, POST atau DELETE /favorites/{id} | Favorit |

Rute admin, impor, pemindaian dan penghapusan katalog membutuhkan peran admin. Lihat LICENSE untuk lisensi.
