BEGIN;
INSERT INTO users (id, email, full_name) VALUES
  ('aaaaaaaa-0000-0000-0000-000000000000', 'alice@dev.local', 'Alice'),
  ('bbbbbbbb-0000-0000-0000-000000000000', 'bob@dev.local', 'Bob'),
  ('dddddddd-0000-0000-0000-000000000000', 'kopi@dev.local', 'Toko Kopi')
ON CONFLICT DO NOTHING;
INSERT INTO wallets (id, user_id, account_type, normal_balance) VALUES
  ('aaaaaaaa-1111-0000-0000-000000000000', 'aaaaaaaa-0000-0000-0000-000000000000', 'USER', 'CREDIT'),
  ('bbbbbbbb-1111-0000-0000-000000000000', 'bbbbbbbb-0000-0000-0000-000000000000', 'USER', 'CREDIT'),
  ('dddddddd-1111-0000-0000-000000000000', 'dddddddd-0000-0000-0000-000000000000', 'MERCHANT', 'CREDIT')
ON CONFLICT DO NOTHING;
DO $$
DECLARE
  tx UUID := 'cccccccc-0000-0000-0000-000000000000';
  alice UUID := 'aaaaaaaa-1111-0000-0000-000000000000';
  cash UUID := '00000000-0000-0000-0000-000000000001';
BEGIN
  IF NOT EXISTS (SELECT 1 FROM transactions WHERE id = tx) THEN
    INSERT INTO transactions (id, initiator_user_id, idempotency_key, request_hash, type, amount, currency)
    VALUES (tx, 'aaaaaaaa-0000-0000-0000-000000000000', 'dev-seed-topup', repeat('0', 64), 'TOPUP', 100000, 'IDR');
    UPDATE wallets SET balance = balance + 100000 WHERE id IN (alice, cash);
    INSERT INTO ledger_entries (transaction_id, wallet_id, currency, direction, amount, balance_after)
    SELECT tx, id, currency, CASE WHEN id = alice THEN 'CREDIT' ELSE 'DEBIT' END, 100000, balance
      FROM wallets WHERE id IN (alice, cash);
  END IF;
END $$;
COMMIT;
