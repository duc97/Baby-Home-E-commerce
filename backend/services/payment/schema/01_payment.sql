-- Desired schema of `payment`, B6.5: payments and refunds, verbatim from §6.1 of docs/database-design.html (the
-- source of truth; change both in the same PR). COD settlement and reconciliation arrive with B7.3+.

CREATE TABLE payments (
  id                      uuid PRIMARY KEY,
  order_id                uuid NOT NULL,           -- tham chiếu mềm sang order
  attempt_no              smallint NOT NULL DEFAULT 1,   -- khách thử thanh toán lại sau khi thất bại
  method                  text NOT NULL CHECK (method IN ('COD','VNPAY','MOMO','ZALOPAY')),  -- ZERO_TOTAL không tạo payment
  status                  text NOT NULL CHECK (status IN (
                            'PENDING','SUCCEEDED','SUCCEEDED_ORPHAN','FAILED','EXPIRED',
                            'PENDING_COD','COD_COLLECTED','COD_FAILED')),
  amount                  bigint NOT NULL CHECK (amount > 0),
  -- Tổng đã hoàn: một cột trên đúng dòng giao dịch → DB bảo đảm "hoàn không vượt số đã trả"
  refunded_total          bigint NOT NULL DEFAULT 0 CHECK (refunded_total >= 0),
  provider_txn_ref        text,                    -- mã mình gửi cổng (vnp_TxnRef) — cổng trả lại trong IPN
  provider_transaction_no text,                    -- mã giao dịch phía cổng
  provider_transaction_date timestamptz,           -- ngày giao dịch phía cổng: querydr và hoàn tiền của VNPay cần cả hai
  expires_at              timestamptz,             -- hạn thanh toán ở cổng: 10 phút (backend-plan.html §5.1)
  succeeded_at            timestamptz,
  version                 int NOT NULL DEFAULT 0,
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (order_id, attempt_no),                   -- CreatePayment idempotent theo (order_id, attempt_no)
  UNIQUE (method, provider_txn_ref),
  CONSTRAINT payments_refund_check CHECK (refunded_total <= amount)
);
-- Tối đa một giao dịch đang mở cho mỗi đơn
CREATE UNIQUE INDEX payments_one_open_per_order_key
  ON payments (order_id) WHERE status IN ('PENDING','PENDING_COD');
-- Tối đa một giao dịch "được ghi nhận là tiền của đơn". Tiền về cho một lần thử đã bị thay thế
-- (callback trễ của lần thử 1 sau khi đã mở lần thử 2) → SUCCEEDED_ORPHAN → tự động hoàn tiền
CREATE UNIQUE INDEX payments_one_accounted_per_order_key
  ON payments (order_id) WHERE status IN ('SUCCEEDED','COD_COLLECTED');
CREATE INDEX payments_pending_expiry_idx ON payments (expires_at) WHERE status = 'PENDING';
CREATE INDEX payments_orphan_idx ON payments (created_at) WHERE status = 'SUCCEEDED_ORPHAN' AND refunded_total < amount;

-- Inbox callback (IPN): lưu MỌI callback, kể cả sai chữ ký — bằng chứng khi tranh chấp.
-- Chống trùng CHỈ tính callback có chữ ký hợp lệ: nếu tính cả callback giả, kẻ gian gửi trước một callback
-- giả với cùng mã giao dịch là callback thật bị bỏ qua (đã tái hiện trước khi sửa).
-- dedup_key = vnp_TxnRef:vnp_TransactionStatus (TxnRef là mã của mình): vnp_TransactionNo có thể bằng 0 khi khách huỷ,
-- dùng nó thì callback huỷ của hai đơn khác nhau trùng khoá.
CREATE TABLE provider_callbacks (
  id              uuid PRIMARY KEY,
  provider        text NOT NULL,
  dedup_key       text NOT NULL,                   -- mã giao dịch của mình (vnp_TxnRef) + trạng thái cổng báo
  payment_id      uuid REFERENCES payments(id),    -- NULL nếu không khớp giao dịch nào
  payload         jsonb NOT NULL,
  signature_valid boolean NOT NULL,
  amount_matches  boolean,                         -- vnp_Amount = amount × 100 (backend-plan.html §5.6)
  received_at     timestamptz NOT NULL DEFAULT now(),
  processed_at    timestamptz
);
CREATE UNIQUE INDEX provider_callbacks_dedup_key ON provider_callbacks (provider, dedup_key) WHERE signature_valid;
CREATE INDEX provider_callbacks_payment_idx ON provider_callbacks (payment_id);
-- Đếm callback sai chữ ký trong phút vừa qua (trần ghi) không quét cả bảng
CREATE INDEX provider_callbacks_rejected_idx ON provider_callbacks (received_at) WHERE NOT signature_valid;

CREATE TABLE refunds (
  id                  uuid PRIMARY KEY,
  payment_id          uuid NOT NULL REFERENCES payments(id),
  amount              bigint NOT NULL CHECK (amount > 0),
  status              text NOT NULL CHECK (status IN ('PENDING','SUCCEEDED','FAILED')),
  reason              text NOT NULL CHECK (reason IN ('ORDER_CANCELLED','OUT_OF_STOCK_AFTER_PAYMENT','ORPHAN_PAYMENT','RETURN','GOODWILL')),
  provider_refund_ref text,
  idempotency_key     uuid NOT NULL UNIQUE,        -- gửi lại yêu cầu hoàn tiền không hoàn hai lần
  created_at          timestamptz NOT NULL DEFAULT now(),
  completed_at        timestamptz
);
CREATE INDEX refunds_payment_idx ON refunds (payment_id);
-- Tạo refund: trong cùng transaction
--   UPDATE payments SET refunded_total = refunded_total + $amount WHERE id = $p   (CHECK chặn vượt amount)
-- Refund FAILED → trả lại refunded_total. Trạng thái hoàn tiền nằm ở bảng refunds, không lặp lại trong payments.status.

-- Đối soát tiền thu hộ COD với nhà vận chuyển (backend-plan.html §5.9). Cộng dồn theo đơn: một đơn có thể nằm trong nhiều
-- bảng kê (hãng trả thiếu rồi bù), đủ tiền thì COD_COLLECTED, thừa hoặc trùng thì báo OVERPAID.
CREATE TABLE cod_settlements (
  id            uuid PRIMARY KEY,
  carrier       text NOT NULL,
  statement_ref text NOT NULL,                     -- mã bảng kê của nhà vận chuyển
  period_start  date NOT NULL,
  period_end    date NOT NULL,
  total_amount  bigint NOT NULL CHECK (total_amount >= 0),
  imported_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (carrier, statement_ref)
);
CREATE TABLE cod_settlement_lines (
  settlement_id uuid NOT NULL REFERENCES cod_settlements(id),
  order_id      uuid NOT NULL,
  amount        bigint NOT NULL CHECK (amount >= 0),
  PRIMARY KEY (settlement_id, order_id)
);
CREATE INDEX cod_settlement_lines_order_idx ON cod_settlement_lines (order_id);  -- tổng đã đối soát của một đơn
