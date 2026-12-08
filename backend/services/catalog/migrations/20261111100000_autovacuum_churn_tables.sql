-- Hand-written: pg-schema-diff does not model storage parameters (it reports no change, so it never resets them either; the
-- same options are in schema/*.sql as the record). Tables that are inserted into and deleted from all day: the default 20% dead rows
-- is far too late for them. SHARE UPDATE EXCLUSIVE, instant; the timeout keeps it from queueing behind a long transaction.

-- +goose Up
SET LOCAL lock_timeout = '3s';
ALTER TABLE outbox SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
ALTER TABLE processed_events SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
ALTER TABLE stock_reservations SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);

-- +goose Down
ALTER TABLE outbox RESET (autovacuum_vacuum_scale_factor, autovacuum_analyze_scale_factor);
ALTER TABLE processed_events RESET (autovacuum_vacuum_scale_factor, autovacuum_analyze_scale_factor);
ALTER TABLE stock_reservations RESET (autovacuum_vacuum_scale_factor, autovacuum_analyze_scale_factor);
