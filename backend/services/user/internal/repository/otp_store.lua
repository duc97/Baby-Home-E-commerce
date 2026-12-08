-- Stores a new OTP unless a limit says no, all or nothing. No TIME here: every duration is an argument.
-- KEYS: 1 per-phone hourly counter, 2 cooldown, 3 the OTP hash.
-- ARGV: 1 hourly cap, 2 counter ttl s, 3 cooldown s, 4 otp ttl s, 5 phone_hash, 6 code_hmac, 7 purpose.
-- Returns 0 = stored, 1 = cooling down, 2 = hourly cap reached.
if redis.call('EXISTS', KEYS[2]) == 1 then return 1 end
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[2]) end
if n > tonumber(ARGV[1]) then return 2 end
redis.call('SET', KEYS[2], '1', 'EX', ARGV[3])
redis.call('HSET', KEYS[3], 'phone_hash', ARGV[5], 'code_hmac', ARGV[6], 'attempts', 0, 'purpose', ARGV[7])
redis.call('EXPIRE', KEYS[3], ARGV[4])
return 0
