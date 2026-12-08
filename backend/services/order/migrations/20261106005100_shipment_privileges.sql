-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- Shipments are never deleted, and a shipment's money and weight never change after it is written; shipment_events are
-- append-only (the column grant for the raw-payload scrub arrives with the webhook, B7.4c). Conditional on the role: the
-- throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'order_app') THEN
    REVOKE DELETE ON shipments, shipment_events FROM order_app;
    REVOKE UPDATE ON shipments, shipment_events FROM order_app;
    GRANT UPDATE (status, last_event_at, updated_at) ON shipments TO order_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'order_app') THEN
    GRANT UPDATE ON shipments, shipment_events TO order_app;
    GRANT DELETE ON shipments, shipment_events TO order_app;
  END IF;
END
$$;
-- +goose StatementEnd
