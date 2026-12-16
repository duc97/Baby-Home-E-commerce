-- The hourly OTP send budget, database-design.html §3.2: an upsert, because a new hour has no row
-- yet (a plain UPDATE reported "exhausted" every hour). No row returned = budget spent.
-- name: ConsumeOtpBudget :one
INSERT INTO otp_send_budget (hour_bucket, sent_count) VALUES (sqlc.arg(hour_bucket), 1)
ON CONFLICT (hour_bucket) DO UPDATE SET sent_count = otp_send_budget.sent_count + 1
WHERE otp_send_budget.sent_count < sqlc.arg(max_count)::int
RETURNING sent_count;
