# THIS MY WEBSITE — Backend

Backend untuk aplikasi **membuat website dengan AI**. Seseorang menuliskan website yang ia
inginkan; backend meminta model AI menulis website itu, memeriksa dan membangunnya di
sandbox, menjalankan pratinjaunya, lalu menerbitkannya ke alamat publik.

| Repositori | Isi |
| --- | --- |
| `agentic-ai-fe` | Aplikasi pengguna (React) |
| `agentic-ai-be` (ini) | API, pekerja AI, pemeriksa build, penjalan website |
| `admin-agentic-ai` | Konsol admin |

Rencana dan semua keputusan produk ada di `WEBSITE-BUILDER.md` di repositori frontend.
Aturan keamanan ada di [`SECURITY.md`](SECURITY.md) dan
[`docs/phase7-public-readiness.md`](docs/phase7-public-readiness.md).

## Teknologi

- Go (versi di `go.mod`), Gin untuk HTTP, GORM dengan PostgreSQL
- JWT dan refresh token untuk sesi; masuk dengan Google
- Resend untuk e-mail (kode, lupa sandi, pemberitahuan)
- Docker untuk sandbox build dan untuk menjalankan website yang dibuat
- Website yang dibuat: React, Vite, Tailwind, Node dengan Hono, SQLite (`internal/sitebuilder/template`)

## Program

Satu repositori, beberapa program. Hanya pekerja eksekusi dan penjalan website yang
menyalakan container; API tidak pernah menjalankan kode website.

| Program | Tugas |
| --- | --- |
| `go run .` | API server (port `PORT`, bawaan 8081) |
| `cmd/agent-worker` | Mengerjakan pembuatan dan perubahan website dengan model AI |
| `cmd/execution-worker` | Memeriksa dan membangun website di sandbox Docker |
| `cmd/site-runner` | Menjalankan pratinjau dan website yang terbit, dengan gateway di port 8090 |
| `cmd/builder-samples` | Membuat contoh website untuk setiap tampilan (sekali saja) |
| `cmd/registry-proxy` | Satu-satunya jalan keluar internet untuk job instalasi paket |
| `cmd/workspace-janitor` | Melaporkan, dan bila diminta menghapus, workspace yang lama tidak dipakai |

## Susunan folder

```
main.go                 Startup: konfigurasi, middleware, server
routes.go               Semua route API dan batas lajunya
routes_admin_features.go Daftar agent untuk admin (/api/admin/agent-catalog)
cmd/                    Program lain (lihat tabel di atas)
config/                 Koneksi dan migrasi database, cek konfigurasi produksi
middleware/             Cek login (JWT) dan peran admin
handlers/               Handler HTTP, satu file per bagian; awalan nama menunjukkan bagiannya:
                          auth*, google, email_otp, password_reset, me, delete_me  akun dan sesi
                          sites*, site_*                                          pembuat website
                          credits, topups, promo                                  kredit dan top-up
                          admin_*                                                 konsol admin
                          provider_*, model_*, combo                              memanggil model AI
                          feedback, notifications, maintenance, audit_logs        lain-lain
                          request.go                                              bantuan bersama (id pengguna, :id)
internal/
  sitebuilder/          Inti pembuat website: brief, tampilan, prompt, cek teks, template website
  siterunner/           Menyalakan dan mematikan container website, gateway
  cloudexec/            Antrean job dan sandbox Docker untuk build
  cloudworkspace/       Penyimpanan file website (workspace) dan cek path aman
  jobspec/              Jenis job yang boleh dijalankan
  httpguard/            CORS, header keamanan, batas laju, batas ukuran body, log
  safehttp/             Klien HTTP yang menolak alamat internal
  emailpolicy/          Aturan alamat e-mail untuk akun baru
  registryproxy/        Proxy registry paket
  cloudjanitor/         Pembersih workspace lama
  testdb/               Bantuan database untuk pengujian
models/                 Tabel database (GORM). Model fitur yang sudah dihapus tetap ada
                        agar tabel dan datanya tidak hilang
services/               Layanan bersama: e-mail, pemilihan model, kesehatan model, kebijakan sandi
utils/                  JWT dan enkripsi kunci provider
deploy/                 Docker, Caddy, compose staging, backup, image website (site-image)
docs/                   Dokumen arsitektur dan operasional
```

Berkas uji (`*_test.go`) berada di sebelah kode yang diuji. Uji yang memakai database
diberi akhiran `_integration_test.go` dan dilewati bila `SKILLS_TEST_DATABASE_URL` kosong.

## Menjalankan di komputer sendiri

Butuh Go, PostgreSQL, dan Docker Desktop (untuk membuat website).

```bash
cp .env.example .env        # Windows PowerShell: Copy-Item .env.example .env
# isi .env: database, JWT_ACCESS_SECRET, JWT_REFRESH_SECRET, AI_ENCRYPTION_KEY, dll.
go run .                    # API, cek http://localhost:8081/api/health
```

Untuk membuat website, jalankan juga (masing-masing di terminal sendiri):

```bash
docker build -t agentic-site-node:1 deploy/site-image      # sekali, dan setelah site-image berubah
CLOUD_EXECUTION_ENABLED=true go run ./cmd/execution-worker
go run ./cmd/agent-worker
go run ./cmd/site-runner
```

API juga perlu `CLOUD_EXECUTION_ENABLED=true`. Penjelasan setiap pengaturan ada di
`.env.example`. Langkah lengkap, termasuk domain asli, ada di `WEBSITE-BUILDER.md`
bagian 16 dan [`docs/website-builder-real-domain.md`](docs/website-builder-real-domain.md).

## Pengujian

```bash
go build ./...
go vet ./...
go test ./...
```

Uji database butuh PostgreSQL kosong khusus pengujian, misalnya:

```bash
SKILLS_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/agentic_ai_test?sslmode=disable go test ./...
```

CI (`.github/workflows/go-ci.yml`) menjalankan semuanya dengan database seperti itu.

## Dokumen

| Dokumen | Isi |
| --- | --- |
| `docs/phase6-cloud-workspace.md` | Rancangan workspace dan sandbox build (catatan sejarah di atasnya) |
| `docs/phase7-public-readiness.md` | Syarat sebelum aplikasi dibuka untuk umum |
| `docs/website-builder-real-domain.md` | Menyajikan website di domain asli lewat Cloudflare Tunnel |
| `docs/backup-restore.md` | Cadangan dan pemulihan database |
| `docs/incident-response.md` | Langkah saat ada insiden keamanan |
| `docs/forgot-password-resend.md` | Lupa sandi dengan Resend |

Jangan commit `.env`, kunci API, sandi database, atau secret JWT.
