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
| JWT_SECRET | Gunakan nilai acak stabil yang dikelola server. Jika kosong, sesi berakhir setelah restart |
| VYNZA_SEED_ADMIN_PASSWORD dan VYNZA_SEED_USER_PASSWORD | Hanya dibaca saat mengisi SQLite kosong. Nilai acak digunakan bila tidak disetel |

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
| POST /admin/songs | Terbitkan lagu. Multipart menerima `audio` maksimal 128 MB, `cover` opsional maksimal 8 MB, serta judul, artis, album, durasi, dan genre |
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
