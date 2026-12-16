-- docs/database-design.html §6.3, the source of truth. One row per message to send; nothing personal is kept: the phone is
-- asked of `user` and the order's data of `order` at the moment of sending, and no text that was filled in is stored.
CREATE TABLE notifications (
  id                  uuid PRIMARY KEY,
  event_id            uuid NOT NULL,               -- the event that asked for it
  order_id            uuid NOT NULL,               -- what the message is about (support looks messages up by order)
  template_key        text NOT NULL CHECK (template_key IN ('order_confirmed','order_cancelled','payment_refunded')),
  channel             text NOT NULL CHECK (channel IN ('ZNS')),
  params              jsonb NOT NULL DEFAULT '{}', -- values that are not personal: the reason code, the refund's amount
  status              text NOT NULL CHECK (status IN ('QUEUED','FAILED','SENT','SKIPPED','DEAD')),
  attempts            smallint NOT NULL DEFAULT 0, -- failed sends: only the provider's errors count
  claims              int NOT NULL DEFAULT 0,      -- how many times a sender took it: fences a slow sender's late result
  next_attempt_at     timestamptz NOT NULL DEFAULT now(),
  provider_message_id text,
  last_error          text CONSTRAINT notifications_last_error_length CHECK (length(last_error) <= 100), -- a short code, never a phone
  created_at          timestamptz NOT NULL DEFAULT now(),
  sent_at             timestamptz,
  UNIQUE (event_id, template_key, channel)         -- one event never makes two messages of a kind
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
CREATE INDEX notifications_due_idx ON notifications (next_attempt_at) WHERE status IN ('QUEUED','FAILED');
CREATE INDEX notifications_order_idx ON notifications (order_id);
