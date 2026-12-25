# concurrent-wallet-engine

[![CI](https://github.com/RfadnjdExt/concurrent-wallet-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/RfadnjdExt/concurrent-wallet-engine/actions/workflows/ci.yml)

Backend e-wallet dengan **double-entry ledger** yang tetap akurat saat ratusan request datang bersamaan: tanpa saldo minus, tanpa transaksi ganda.

**Stack:** Go, Fiber, PostgreSQL, Redis, Redpanda (Kafka API), Docker Compose.

> Proyek portofolio. **Belum ada autentikasi**, jadi jangan di-deploy ke server publik.

## Yang diselesaikan

| Masalah | Solusi |
|---|---|
| Dua request memotong saldo yang sama | `SELECT ... FOR UPDATE` |
| A ke B dan B ke A saling menunggu | Lock selalu berurutan berdasarkan ID wallet |
| Client mengulang request karena jaringan | `X-Idempotency-Key` di Redis, plus `UNIQUE` di PostgreSQL |
| Uang tercipta atau hilang | Jurnal debit/kredit, zero-sum diperiksa saat `COMMIT` |
| Event hilang saat broker mati | Transactional outbox |

## Arsitektur

```mermaid
flowchart LR
    C[Client] --> H[HTTP + idempotency]
    H <--> R[(Redis)]
    H --> U[Usecase ledger]
    U --> P[(PostgreSQL)]
    P --> O[Outbox relay]
    O --> K[(Redpanda)]
```

```
cmd/api/              wiring aplikasi
internal/domain/      entitas dan aturan uang
internal/usecase/     posting ledger dan outbox relay
internal/repository/  adapter PostgreSQL, Redis, Kafka
internal/delivery/    HTTP handler dan middleware
migrations/           skema dan constraint
tests/                integration dan concurrency test
```

## Menjalankan

Butuh Docker dengan Compose v2.

1. Salin `.env.example` menjadi `.env`.
2. Ubah `ENABLE_DEV_AUTH=true`. Tanpa ini endpoint transaksi tidak didaftarkan.
3. Jika port 8080 terpakai, ubah `APP_HOST_PORT`.
4. Jalankan:

```bash
docker compose up -d --build
docker compose exec -T postgres psql -U ledger -d ledger < scripts/dev_seed.sql
```

Di PowerShell, perintah seed menjadi:

```powershell
Get-Content scripts\dev_seed.sql -Raw | docker compose exec -T postgres psql -U ledger -d ledger
```

## API

Semua endpoint butuh header `X-User-ID` (pengganti autentikasi, khusus lokal) dan `X-Idempotency-Key` (8-128 karakter). Nominal dikirim sebagai **string**.

| Endpoint | Body |
|---|---|
| `POST /topup` | `wallet_id`, `amount` |
| `POST /transfer` | `source_wallet_id`, `destination_wallet_id`, `amount` |
| `POST /payment` | `source_wallet_id`, `merchant_wallet_id`, `amount` |

```bash
curl -i http://localhost:8080/transfer \
  -H "X-User-ID: aaaaaaaa-0000-0000-0000-000000000000" \
  -H "X-Idempotency-Key: demo-transfer-001" \
  -d '{"source_wallet_id":"aaaaaaaa-1111-0000-0000-000000000000","destination_wallet_id":"bbbbbbbb-1111-0000-0000-000000000000","amount":"25000"}'
```

Kirim dua kali: respons kedua sama dan berheader `Idempotent-Replayed: true`.

| Status | Arti |
|---|---|
| 201 | Berhasil |
| 400, 401 | Request atau identitas tidak valid |
| 403, 404 | Wallet bukan milik user, atau tidak ada |
| 409 | Key yang sama masih diproses |
| 422 | Saldo kurang, mata uang beda, atau key dipakai untuk request lain |
| 503 | Sedang sibuk, ulangi dengan key yang sama |

## Desain

### Double-entry

| Operasi | DEBIT | CREDIT |
|---|---|---|
| Top-Up | Kas settlement (naik) | Wallet user (naik) |
| Transfer | Pengirim (turun) | Penerima (naik) |
| Payment | Wallet user (turun) | Merchant (naik) |

Wallet user adalah kewajiban platform (normal CREDIT), kas settlement adalah aset (normal DEBIT). Karena itu `CHECK (balance >= 0)` berlaku untuk semua akun. Uang memakai `DECIMAL(19,4)` dan `shopspring/decimal`, bukan `float64`. Jurnal bersifat append-only.

### Alur posting

```mermaid
sequenceDiagram
    participant S as Service
    participant DB as PostgreSQL
    S->>DB: BEGIN
    S->>DB: SELECT wallets ORDER BY id FOR UPDATE
    S->>DB: cari idempotency key
    S->>S: validasi pemilik dan saldo
    S->>DB: batch transaksi, 2 jurnal, saldo, outbox
    S->>DB: COMMIT
```

`CHECK (balance >= 0)` saja tidak cukup. Saat `FOR UPDATE` dihapus sebagai percobaan, 100 dari 100 transfer berhasil dari saldo yang hanya cukup untuk 50, karena tiap request menimpa saldo dari data usang.

### Event

Event ditulis ke `outbox_events` dalam transaksi yang sama, lalu relay mengirimnya ke topik `ledger.transactions.v1`. Pengiriman bersifat **at-least-once**: consumer harus membuang duplikat berdasarkan `transaction_id`.

## Test

```bash
docker compose up -d postgres redis
go test -tags=integration -count=1 -v ./...
```

Test memakai schema sementara dan mencakup:

- 100 transfer dan payment bersamaan dari saldo terbatas.
- Transfer berlawanan arah dan operasi campuran (deadlock).
- 100 request dengan idempotency key yang sama.
- Top-Up bersamaan yang mengantre di akun kas.
- Broker mati dan beberapa relay berjalan bersamaan.

## Pelajaran: lock dan latensi

Test operasi campuran sempat gagal dengan `statement_timeout`, padahal bukan deadlock. Lock ditahan selama banyak bolak-balik ke database sehingga antrean pada satu wallet terlalu lama. Solusinya: seluruh penulisan dikirim dalam satu batch, dan timeout dipetakan ke `503`.

## Batasan

- Belum ada autentikasi, dan belum ada endpoint untuk membuat user atau wallet.
- `POST /topup` tidak memverifikasi pembayaran. Di produksi harus dipicu callback payment gateway yang terverifikasi.
- Satu wallet yang sangat ramai (termasuk kas settlement) membatasi throughput karena transaksinya antre.
- Urutan event per wallet tidak dijamin, karena key Kafka adalah ID transaksi.
- Reversal baru tersedia di skema, belum di API.
- Migrasi hanya berjalan saat volume database masih kosong.
