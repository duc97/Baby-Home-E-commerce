-- Điểm thưởng (docs/database-design.html §5.4): sổ cái + các lô có hạn dùng.
-- Bất biến: loyalty_accounts.balance = Σ loyalty_ledger.delta = Σ loyalty_lots.points_remaining.
CREATE TABLE loyalty_accounts (
  user_id    uuid PRIMARY KEY,
  balance    int  NOT NULL DEFAULT 0 CHECK (balance >= 0),
  tier       text NOT NULL DEFAULT 'MEMBER' CHECK (tier IN ('MEMBER','SILVER','GOLD')),
  version    int  NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- Mỗi lần tích điểm là một "lô" có hạn dùng; tiêu điểm trừ lô hết hạn sớm nhất trước. UNIQUE (order_id): một đơn một lô, tích hai lần không được
CREATE TABLE loyalty_lots (
  id               uuid PRIMARY KEY,
  user_id          uuid NOT NULL REFERENCES loyalty_accounts(user_id),
  order_id         uuid UNIQUE REFERENCES orders(id),
  points_earned    int  NOT NULL CHECK (points_earned > 0),
  points_remaining int  NOT NULL CHECK (points_remaining >= 0),
  expires_at       timestamptz NOT NULL,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT loyalty_lots_remaining_check CHECK (points_remaining <= points_earned)
);
CREATE INDEX loyalty_lots_spend_idx ON loyalty_lots (user_id, expires_at) WHERE points_remaining > 0;
CREATE INDEX loyalty_lots_expiry_idx ON loyalty_lots (expires_at) WHERE points_remaining > 0;

-- Sổ cái chỉ ghi thêm (role runtime không UPDATE). Hai index UNIQUE một phần chặn làm hai lần cùng một việc cho một đơn;
-- ADJUST và EXPIRE không bị chặn (có thể có nhiều dòng)
CREATE TABLE loyalty_ledger (
  id         uuid PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES loyalty_accounts(user_id),
  delta      int  NOT NULL CHECK (delta <> 0),
  reason     text NOT NULL CHECK (reason IN ('EARN_ORDER','REDEEM_ORDER','REVERSE_EARN','REVERSE_REDEEM','EXPIRE','ADJUST')),
  order_id   uuid REFERENCES orders(id),
  lot_id     uuid REFERENCES loyalty_lots(id),
  note       text,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX loyalty_ledger_once_idx ON loyalty_ledger (order_id, reason) WHERE reason IN ('EARN_ORDER','REVERSE_EARN');
CREATE UNIQUE INDEX loyalty_ledger_lot_once_idx ON loyalty_ledger (order_id, reason, lot_id) WHERE reason IN ('REDEEM_ORDER','REVERSE_REDEEM');
CREATE INDEX loyalty_ledger_user_idx ON loyalty_ledger (user_id, created_at DESC);
