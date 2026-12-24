BEGIN;

CREATE TABLE users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email       TEXT NOT NULL UNIQUE,
    full_name   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE wallets (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID REFERENCES users(id),
    account_type    TEXT NOT NULL CHECK (account_type IN ('USER','MERCHANT','SYSTEM')),
    normal_balance  TEXT NOT NULL CHECK (normal_balance IN ('DEBIT','CREDIT')),
    currency        CHAR(3) NOT NULL DEFAULT 'IDR',
    balance         DECIMAL(19,4) NOT NULL DEFAULT 0 CHECK (balance >= 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((account_type = 'SYSTEM') = (user_id IS NULL)),
    CHECK ((account_type = 'SYSTEM') = (normal_balance = 'DEBIT')),
    UNIQUE (user_id, currency),
    UNIQUE (id, currency)
);

CREATE TABLE transactions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    initiator_user_id  UUID NOT NULL REFERENCES users(id),
    idempotency_key    TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    request_hash       CHAR(64) NOT NULL,
    type               TEXT NOT NULL CHECK (type IN ('TOPUP','TRANSFER','PAYMENT','REVERSAL')),
    amount             DECIMAL(19,4) NOT NULL CHECK (amount > 0),
    currency           CHAR(3) NOT NULL,
    reverses_id        UUID UNIQUE REFERENCES transactions(id),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((type = 'REVERSAL') = (reverses_id IS NOT NULL)),
    UNIQUE (initiator_user_id, idempotency_key),
    UNIQUE (id, currency)
);

CREATE TABLE ledger_entries (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id  UUID NOT NULL,
    wallet_id       UUID NOT NULL,
    currency        CHAR(3) NOT NULL,
    direction       TEXT NOT NULL CHECK (direction IN ('DEBIT','CREDIT')),
    amount          DECIMAL(19,4) NOT NULL CHECK (amount > 0),
    balance_after   DECIMAL(19,4) NOT NULL CHECK (balance_after >= 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (transaction_id, currency) REFERENCES transactions(id, currency),
    FOREIGN KEY (wallet_id, currency) REFERENCES wallets(id, currency),
    UNIQUE (transaction_id, direction)
);
CREATE INDEX ledger_entries_wallet_idx ON ledger_entries (wallet_id, id DESC);

CREATE TABLE outbox_events (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id  UUID NOT NULL REFERENCES transactions(id),
    event_type      TEXT NOT NULL,
    payload         JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at    TIMESTAMPTZ
);
CREATE INDEX outbox_unpublished_idx ON outbox_events (id) WHERE published_at IS NULL;

CREATE FUNCTION assert_balanced_journal() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    tx_id UUID;
    ok    BOOLEAN;
BEGIN
    IF TG_TABLE_NAME = 'transactions' THEN tx_id := NEW.id;
    ELSE tx_id := NEW.transaction_id;
    END IF;

    SELECT count(*) = 2
           AND count(DISTINCT e.wallet_id) = 2
           AND count(DISTINCT e.direction) = 2
           AND bool_and(e.amount = t.amount)
      INTO ok
      FROM transactions t
      JOIN ledger_entries e ON e.transaction_id = t.id
     WHERE t.id = tx_id;

    IF ok IS NOT TRUE THEN
        RAISE EXCEPTION 'unbalanced journal for transaction %', tx_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER transactions_balanced AFTER INSERT ON transactions
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION assert_balanced_journal();
CREATE CONSTRAINT TRIGGER ledger_entries_balanced AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION assert_balanced_journal();

CREATE FUNCTION forbid_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END $$;

CREATE TRIGGER transactions_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON transactions
    FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER ledger_entries_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

CREATE VIEW wallet_reconciliation AS
SELECT w.id AS wallet_id,
       w.balance,
       COALESCE(SUM(CASE WHEN e.direction = w.normal_balance THEN e.amount ELSE -e.amount END), 0) AS ledger_balance,
       w.balance - COALESCE(SUM(CASE WHEN e.direction = w.normal_balance THEN e.amount ELSE -e.amount END), 0) AS difference
  FROM wallets w
  LEFT JOIN ledger_entries e ON e.wallet_id = w.id
 GROUP BY w.id;

INSERT INTO wallets (id, account_type, normal_balance, currency)
VALUES ('00000000-0000-0000-0000-000000000001', 'SYSTEM', 'DEBIT', 'IDR');

COMMIT;
