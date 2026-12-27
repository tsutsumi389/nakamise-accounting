-- +goose Up
-- 仕訳。追記だけを許す。間違いは、逆の仕訳を足して直す。
CREATE TABLE journal (
    id             uuid PRIMARY KEY,
    kind           text NOT NULL CHECK (kind IN ('sale', 'refund', 'commission', 'payout')),
    debit          text NOT NULL CHECK (debit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax')),
    credit         text NOT NULL CHECK (credit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax')),
    amount_yen     bigint NOT NULL CHECK (amount_yen > 0),
    shop_id        text NOT NULL,
    reference      text NOT NULL,
    -- 突き合わせに使う、payment の決済、返金、送金のID。手数料では空
    transaction_id text NOT NULL DEFAULT '',
    occurred_at    timestamptz NOT NULL,
    CHECK (debit <> credit),
    -- 同じ取引を2回記録しない
    UNIQUE (kind, reference, debit, credit)
);
CREATE INDEX journal_time ON journal (occurred_at, id);
CREATE INDEX journal_transaction ON journal (transaction_id) WHERE transaction_id <> '';

-- +goose StatementBegin
CREATE FUNCTION journal_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '仕訳は、変更も削除もできません';
END $$;
-- +goose StatementEnd
CREATE TRIGGER journal_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON journal FOR EACH STATEMENT EXECUTE FUNCTION journal_append_only();

-- 勘定科目と店舗ごとの残高。仕訳と同じトランザクションで変える。
CREATE TABLE balances (
    account    text NOT NULL,
    shop_id    text NOT NULL,
    amount_yen bigint NOT NULL,
    PRIMARY KEY (account, shop_id)
);

-- 店舗別注文の請求書。成立と発送のどちらのイベントが先に届いてもよい。両方そろうと、番号を付けて発行する。
CREATE TABLE invoices (
    seller_order_id     uuid PRIMARY KEY,
    shop_id             text NOT NULL,
    buyer               text NOT NULL DEFAULT '',
    order_number        text NOT NULL DEFAULT '',
    -- 1つの注文の中での、店舗別注文の順番
    position            integer NOT NULL DEFAULT 0,
    shop_name           text NOT NULL DEFAULT '',
    lines               jsonb NOT NULL DEFAULT '[]',
    shipping_fee_yen    bigint NOT NULL DEFAULT 0,
    total_yen           bigint NOT NULL DEFAULT 0,
    taxes               jsonb NOT NULL DEFAULT '[]',
    shipped_at          timestamptz,
    -- 発行するまで空
    number              text NOT NULL DEFAULT '',
    legal_name          text NOT NULL DEFAULT '',
    address             text NOT NULL DEFAULT '',
    registration_number text NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX invoices_number ON invoices (number) WHERE number <> '';
CREATE INDEX invoices_waiting ON invoices (shipped_at) WHERE number = '' AND shipped_at IS NOT NULL;

CREATE TABLE credit_notes (
    return_id       uuid PRIMARY KEY,
    shop_id         text NOT NULL,
    seller_order_id uuid NOT NULL,
    amount_yen      bigint NOT NULL CHECK (amount_yen > 0),
    taxes           jsonb NOT NULL,
    issued_at       timestamptz NOT NULL
);
CREATE INDEX credit_notes_order ON credit_notes (seller_order_id);

-- 突き合わせの結果。1行だけの reconciliation を占有してから書き換える。
CREATE TABLE reconciliation (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    checked_at timestamptz
);
INSERT INTO reconciliation DEFAULT VALUES;
CREATE TABLE discrepancies (
    position     integer PRIMARY KEY,
    kind         text NOT NULL,
    reference    text NOT NULL,
    recorded_yen bigint NOT NULL,
    other_yen    bigint NOT NULL,
    occurred_at  timestamptz NOT NULL
);

-- +goose Down
DROP TABLE discrepancies, reconciliation, credit_notes, invoices, balances, journal;
DROP FUNCTION journal_append_only;
