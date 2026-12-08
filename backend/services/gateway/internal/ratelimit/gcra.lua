-- GCRA (a token bucket kept as one number): KEYS[1] holds the time, in ms, at which the bucket
-- is full again. ARGV[1] = ms per request, ARGV[2] = burst x ms per request.
-- Returns 0 if the request may go, else the ms to wait. Reading and writing in one script is
-- what keeps two gateways from both spending the last token.
local t = redis.call('TIME') -- the cache's clock: one clock for every gateway
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local every, burst = tonumber(ARGV[1]), tonumber(ARGV[2])
local full = math.max(tonumber(redis.call('GET', KEYS[1])) or now, now) + every
local wait = full - burst - now
if wait > 0 then
  return wait
end
redis.call('SET', KEYS[1], full, 'PX', full - now) -- gone once the bucket is full again
return 0
