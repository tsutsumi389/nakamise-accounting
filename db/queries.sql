-- 会計の記録はモール全体のもので、運営の経理だけが読む。請求書は、読んだ後に、注文した人か店舗で確かめる。

-- name: InsertEntry :execrows
INSERT INTO journal (id, kind, debit, credit, amount_yen, shop_id, reference, transaction_id, occurred_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (kind, reference, debit, credit) DO NOTHING;

-- name: AddBalance :exec
INSERT INTO balances (account, shop_id, amount_yen) VALUES ($1, $2, $3)
ON CONFLICT (account, shop_id) DO UPDATE SET amount_yen = balances.amount_yen + excluded.amount_yen;

-- name: ListBalances :many
SELECT * FROM balances WHERE amount_yen <> 0 ORDER BY account, shop_id;

-- name: ListJournal :many
SELECT * FROM journal WHERE occurred_at >= sqlc.arg(since) AND occurred_at < sqlc.arg(until) AND id < sqlc.arg(before)
ORDER BY id DESC LIMIT sqlc.arg(max_rows);

-- name: ExportJournal :many
SELECT * FROM journal WHERE occurred_at >= sqlc.arg(since) AND occurred_at < sqlc.arg(until) ORDER BY occurred_at, id;

-- 決済、返金、送金ごとの、記録した額の合計。1つの決済は、店舗ごとの仕訳に分かれている。
-- name: ListTransactions :many
SELECT kind, transaction_id, sum(amount_yen)::bigint AS amount_yen, min(occurred_at)::timestamptz AS occurred_at FROM journal
WHERE transaction_id <> '' AND ((occurred_at >= sqlc.arg(since) AND occurred_at < sqlc.arg(until)) OR transaction_id = ANY(sqlc.arg(ids)::text[]))
GROUP BY kind, transaction_id;

-- name: PutInvoiceOrder :exec
INSERT INTO invoices (seller_order_id, shop_id, buyer, order_number, position, shop_name, lines, shipping_fee_yen, total_yen, taxes,
                      discount_yen, mall_discount_yen, points)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (seller_order_id) DO UPDATE SET buyer = excluded.buyer, order_number = excluded.order_number, position = excluded.position,
    shop_name = excluded.shop_name, lines = excluded.lines, shipping_fee_yen = excluded.shipping_fee_yen, total_yen = excluded.total_yen, taxes = excluded.taxes,
    discount_yen = excluded.discount_yen, mall_discount_yen = excluded.mall_discount_yen, points = excluded.points
WHERE invoices.order_number = '';

-- name: PutInvoiceShipped :exec
INSERT INTO invoices (seller_order_id, shop_id, shipped_at) VALUES ($1, $2, $3)
ON CONFLICT (seller_order_id) DO UPDATE SET shipped_at = coalesce(invoices.shipped_at, excluded.shipped_at);

-- name: ListInvoicesToIssue :many
SELECT * FROM invoices WHERE number = '' AND shipped_at IS NOT NULL AND order_number <> '' ORDER BY shipped_at LIMIT $1;

-- name: IssueInvoice :exec
UPDATE invoices SET number = $2, legal_name = $3, address = $4, registration_number = $5 WHERE seller_order_id = $1 AND number = '';

-- name: GetInvoice :one
SELECT * FROM invoices WHERE seller_order_id = $1 AND number <> '';

-- name: InsertCreditNote :exec
INSERT INTO credit_notes (return_id, shop_id, seller_order_id, amount_yen, taxes, issued_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (return_id) DO NOTHING;

-- name: ListCreditNotes :many
SELECT * FROM credit_notes WHERE seller_order_id = $1 ORDER BY issued_at, return_id;

-- name: LockReconciliation :one
SELECT checked_at FROM reconciliation FOR UPDATE;

-- name: GetCheckedAt :one
SELECT checked_at FROM reconciliation;

-- name: SetCheckedAt :exec
UPDATE reconciliation SET checked_at = $1;

-- name: ClearDiscrepancies :exec
DELETE FROM discrepancies;

-- name: InsertDiscrepancies :copyfrom
INSERT INTO discrepancies (position, kind, reference, recorded_yen, other_yen, occurred_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListDiscrepancies :many
SELECT * FROM discrepancies ORDER BY position;
