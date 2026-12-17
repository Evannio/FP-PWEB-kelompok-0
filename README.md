# Website Sistem Informasi & Peminjaman Buku Perpustakaan

Website ini dirancang untuk mengelola katalog informasi buku secara terstruktur serta mengatur hak akses sirkulasi berdasarkan status keanggotaan pengguna berbasi *Go* dan *MySql*. 
Pengguna *Member* dapat meminjam buku untuk dibawa pulang (take-home loan), sedangkan pengguna *Non-Member* dibatasi hanya untuk membaca buku di perpustakaan (on-site reading).

## Fitur Website

| Fitur | Deskripsi | Admin | Member | Non-Member |
| :--- | :--- | :---: | :---: | :---: |
| *Login & Logout* | Masuk dan keluar dari sesi aplikasi dengan manajemen session yang aman | Ya | Ya | Ya |
| *Manajemen Pengguna* | Menambah akun pengguna dan mengatur peran (admin, member, non_member) | Ya | Tidak | Tidak |
| *Katalog & Detail Buku* | Melihat daftar buku, kategori, penulis, ISBN, sinopsis, dan stok tersedia | Ya | Tidak | Tidak |
| *CRUD Kategori & Buku* | Menambah, mengubah, dan menghapus data kategori serta informasi buku | Ya | Tidak | Tidak |
| *Integrasi Metadata Buku* | Mengambil informasi/metadata buku tambahan dari API eksternal (Open Library) | Ya | Ya | Ya |
| *Pinjam Dibawa Pulang (*Take-Home)** | Meminjam buku untuk dibawa pulang dengan batas waktu dan pengurangan stok | Ya | Ya | Tidak |
| *Baca di Tempat (*On-Site)** | Mencatat penggunaan buku untuk dibaca di area perpustakaan | Ya | Ya | Ya |
| *Pengembalian & Riwayat Sirkulasi* | Memperbarui status pengembalian buku dan mengembalikan stok yang tersedia | Ya | Terbatas (milik sendiri) | Terbatas (baca di tempat) |
| *Penghitungan Jatuh Tempo* | Menyesuaikan tanggal jatuh tempo pengembalian dengan kalender hari libur eksternal | Ya | Ya | Tidak |
| *REST JSON API & Keamanan* | Akses endpoint JSON terproteksi autentikasi, otorisasi peran, CSRF, validasi, dan hardening | Ya | Terbatas sesuai peran | Terbatas sesuai peran |


## Relasi Antarfile
<img width="800" height="720" alt="relasi_file_go_perpustakaan" src="https://github.com/user-attachments/assets/cb907211-6bc2-4d1f-8d87-288bce61b0dc" />


## Cara Menjalankan Program & Web

1. **Jalankan MySQL & import database ke XAMPP**
   * Nyalakan layanan **MySQL** di XAMPP.
   * Buka **phpMyAdmin** (atau MySQL CLI), buat database `db_library` (jika belum ada), lalu *import* file `database/db_library.sql` ke database tersebut.

2. **Sinkronisasi dependensi Go (`go mod tidy`)**
   * Buka terminal di folder direktori proyek (`FP-PWEB-kelompok-0`) dan jalankan:
     ```bash
     go mod tidy
     ```

3. **Buat akun `admin` pertama kali**
   * Jalankan perintah berikut di terminal:
     ```bash
     go run . --create-admin
     ```
   * Masukkan **username** dan **password** untuk akun `admin` saat diminta.

4. **Jalankan aplikasi web**
   * Jalankan server Go di terminal:
     ```bash
     go run .
     ```

5. **Buka di browser**
   * Akses `http://localhost:8080` pada browser Anda, lalu *login* menggunakan akun `admin` yang baru dibuat.
