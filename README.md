# concurrent-wallet-engine

[![CI](https://github.com/RfadnjdExt/concurrent-wallet-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/RfadnjdExt/concurrent-wallet-engine/actions/workflows/ci.yml)

Backend e-wallet dengan double-entry ledger (Go, Fiber, PostgreSQL, Redis, Redpanda).

> **Status:** Transfer, TopUp, Payment, idempotency Redis, dan outbox relay sudah ada. Autentikasi asli belum.

## Struktur

```
cmd/api/                  entry point & dependency wiring
internal/domain/          entitas dan aturan uang (tanpa DB/HTTP)
internal/usecase/         alur bisnis
internal/repository/      adapter postgres, redis, kafka
internal/delivery/http/   router, handler, middleware
internal/config/          konfigurasi dari environment
migrations/               skema SQL
tests/                    integration & concurrency test
```

## Menjalankan

Butuh Docker + Compose v2 dan `make` (Go 1.26 hanya untuk menjalankan di host).

```bash
make up                              # membuat .env bila belum ada, lalu build & start
curl localhost:8080/readyz
make psql
make logs
make down                            # data tetap ada
make reset                           # hapus data
```

`make infra && make run` menjalankan dependensi di Docker dan app di host.

Migrasi hanya dijalankan otomatis saat volume Postgres masih kosong. Setelah mengubah
`001_init_ledger.sql` di development, jalankan `make reset && make up`.

## Double-entry bookkeeping

Setiap transaksi menulis tepat satu DEBIT dan satu CREDIT dengan nominal sama.

| Operasi  | DEBIT                     | CREDIT               |
|----------|---------------------------|----------------------|
| Top-Up   | Kas settlement (naik)     | Wallet user (naik)   |
| Transfer | Wallet pengirim (turun)   | Wallet penerima (naik) |
| Payment  | Wallet user (turun)       | Wallet merchant (naik) |

Wallet user adalah *kewajiban* platform (normal CREDIT), sedangkan kas settlement adalah *aset*
(normal DEBIT). Karena itu Top-Up menaikkan keduanya dan `CHECK (balance >= 0)` berlaku untuk semua akun.

Nominal memakai `DECIMAL(19,4)` dan `shopspring/decimal`, dikirim di JSON sebagai **string**.

Pengaman di database: zero-sum diperiksa saat `COMMIT`, jurnal append-only, mata uang harus cocok,
dan view `wallet_reconciliation` membandingkan saldo dengan jurnal.

## Race condition & deadlock

Urutan wajib dalam satu transaksi DB (`READ COMMITTED`):

```sql
BEGIN;
-- 1. Kunci KEDUA wallet lebih dulu, urutannya konsisten
SELECT id, balance FROM wallets WHERE id IN ($1, $2) ORDER BY id ASC FOR UPDATE;
-- 2. Di Go: cek saldo cukup dari nilai yang baru dikunci
-- 3. INSERT transactions
-- 4. INSERT ledger_entries (2 baris)
-- 5. UPDATE wallets.balance
-- 6. INSERT outbox_events
COMMIT;
```

- **Race condition:** request kedua menunggu lock, lalu membaca saldo terbaru.
- **Deadlock:** A→B dan B→A sama-sama mengunci ID terkecil dulu. Berlaku juga untuk Top-Up dan Payment.
- **Lock sebelum INSERT:** foreign key pada `ledger_entries` ikut mengunci baris wallet; bila INSERT
  dilakukan lebih dulu, urutan lock bisa rusak.
- **Batas tunggu:** `lock_timeout` 3 detik. Error `40P01`/`55P03` boleh di-retry terbatas.
- **Hot account:** semua Top-Up mengantre pada satu baris kas settlement (demikian juga merchant besar).
  Cukup untuk MVP; solusi lanjutannya adalah sharding akun.

## Idempotency (rancangan)

1. Header `X-Idempotency-Key` wajib pada `POST /transfer`, `/topup`, `/payment`.
2. `SET idem:{user_id}:{key} {PROCESSING, request_hash} NX EX <ttl>`.
3. Key sudah ada: hash beda → `422`; masih diproses → `409`; selesai → kirim ulang respons tersimpan.
4. `UNIQUE (initiator_user_id, idempotency_key)` di Postgres tetap mencegah potong saldo ganda
   bila Redis hilang atau app crash setelah `COMMIT`.

`user_id` harus berasal dari autentikasi, bukan dari body request. Autentikasi belum ada dalam MVP ini
dan wajib ditambahkan sebelum layanan diekspos.

## Event

Publish langsung ke Kafka setelah `COMMIT` bisa kehilangan event jika app mati di antaranya.
Karena itu event ditulis ke `outbox_events`, lalu relay mengirimnya ke `ledger.transactions.v1`.
Pengiriman bersifat *at-least-once*, jadi consumer harus dedup berdasarkan ID transaksi.

## Catatan produksi

Compose ini untuk development. Di produksi: pakai role DB non-owner tanpa hak ubah jurnal,
secret manager, TLS, dan migration tool berversi (mis. `golang-migrate`).

## Mencoba POST /transfer

Set `ENABLE_DEV_AUTH=true` di `.env` (hanya untuk lokal, header `X-User-ID` dipercaya tanpa verifikasi), jalankan `docker compose up -d --build`, lalu isi data contoh dari `scripts/dev_seed.sql`.

## Batasan TopUp

`POST /topup` belum memverifikasi pembayaran. Di produksi, Top-Up hanya boleh dipicu callback payment gateway atau bank yang tanda tangannya diverifikasi, bukan oleh user.
