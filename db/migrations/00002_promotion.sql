-- +goose Up
-- モールが負担するクーポンとポイント
ALTER TABLE journal
    DROP CONSTRAINT journal_kind_check,
    DROP CONSTRAINT journal_debit_check,
    DROP CONSTRAINT journal_credit_check,
    ADD CONSTRAINT journal_kind_check CHECK (kind IN ('sale', 'refund', 'commission', 'payout', 'promotion', 'promotion_reversal')),
    ADD CONSTRAINT journal_debit_check CHECK (debit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax', 'promotion_expense')),
    ADD CONSTRAINT journal_credit_check CHECK (credit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax', 'promotion_expense'));

-- total_yen は、店舗のクーポンを引いた後の額。モールのクーポンとポイントは引かない
ALTER TABLE invoices
    ADD COLUMN discount_yen      bigint NOT NULL DEFAULT 0,
    ADD COLUMN mall_discount_yen bigint NOT NULL DEFAULT 0,
    ADD COLUMN points            bigint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE invoices DROP COLUMN discount_yen, DROP COLUMN mall_discount_yen, DROP COLUMN points;
ALTER TABLE journal
    DROP CONSTRAINT journal_kind_check,
    DROP CONSTRAINT journal_debit_check,
    DROP CONSTRAINT journal_credit_check,
    ADD CONSTRAINT journal_kind_check CHECK (kind IN ('sale', 'refund', 'commission', 'payout')),
    ADD CONSTRAINT journal_debit_check CHECK (debit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax')),
    ADD CONSTRAINT journal_credit_check CHECK (credit IN ('provider_receivable', 'shop_deposit', 'commission_revenue', 'consumption_tax'));
