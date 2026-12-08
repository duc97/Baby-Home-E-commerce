-- Counts one OTP request from an IP. KEYS[1] counter; ARGV[1] limit, ARGV[2] window in seconds.
-- Returns 0 = allowed, 1 = over the limit. The window starts at the first request and is never
-- extended (a fixed window: the cost of the burst at its edge is twice the limit, once).
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[2]) end
if n > tonumber(ARGV[1]) then return 1 end
return 0
