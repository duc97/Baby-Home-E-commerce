-- Vận chuyển (docs/database-design.html §5.2). B7.4b: nhân viên ghi tay vận đơn đã đặt trên cổng của hãng.
CREATE TABLE shipments (
  id              uuid PRIMARY KEY,
  order_id        uuid NOT NULL REFERENCES orders(id),
  carrier         text NOT NULL CHECK (carrier IN ('GHN','GHTK','VIETTEL_POST')),
  tracking_code   text,
  status          text NOT NULL CHECK (status IN (
                    'CREATED','PICKED_UP','IN_TRANSIT','DELIVERED','DELIVERY_FAILED',
                    'RETURNING_TO_SENDER','RETURNED','CANCELLED')),
  fee             bigint NOT NULL CHECK (fee >= 0),
  cod_amount      bigint NOT NULL DEFAULT 0 CHECK (cod_amount >= 0),
  weight_grams    int NOT NULL CHECK (weight_grams > 0),
  last_event_at   timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
-- Một vận đơn sống mỗi đơn, một mã vận đơn sống mỗi hãng; vận đơn đã huỷ nhả cả hai để ghi lại.
CREATE UNIQUE INDEX shipments_live_idx ON shipments (order_id) WHERE status <> 'CANCELLED';
CREATE UNIQUE INDEX shipments_tracking_idx ON shipments (carrier, tracking_code) WHERE status <> 'CANCELLED';

CREATE TABLE shipment_events (
  id                uuid PRIMARY KEY,
  shipment_id       uuid NOT NULL REFERENCES shipments(id),
  carrier_event_key text NOT NULL,
  status            text NOT NULL,
  raw               jsonb,
  raw_scrubbed_at   timestamptz,
  occurred_at       timestamptz NOT NULL,
  received_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (shipment_id, carrier_event_key),
  CONSTRAINT shipment_events_raw_check CHECK ((raw IS NULL) = (raw_scrubbed_at IS NOT NULL))
);
CREATE INDEX shipment_events_scrub_idx ON shipment_events (received_at) WHERE raw IS NOT NULL;
