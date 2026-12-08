-- Checks a code, counting the attempt BEFORE comparing: if a write fails (Dragonfly OOM) the script
-- errors and nothing was compared, so a guess can never go uncounted. Atomic: two parallel guesses
-- cannot both be the 5th. The HMACs are compared with ==, here in the script: the attacker has no
-- key to time against.
-- KEYS: 1 the OTP hash. ARGV: 1 phone_hash, 2 code_hmac, 3 max attempts per request.
-- The `purpose` field is not read here: a code of another purpose fails because its HMAC covers the
-- purpose (service.codeHMAC), so it never equals the stored one.
-- Returns 0 = match (request used up), 1 = no such request (or used up), 2 = wrong.
-- A phone that does not match the request costs the request an attempt like a wrong code. There
-- is no per-phone failure counter or block: it would let anyone keep any number locked out.
local stored = redis.call('HMGET', KEYS[1], 'phone_hash', 'code_hmac')
if not stored[1] then return 1 end
local n = redis.call('HINCRBY', KEYS[1], 'attempts', 1)
if n > tonumber(ARGV[3]) then redis.call('DEL', KEYS[1]) return 1 end
if stored[1] == ARGV[1] and stored[2] == ARGV[2] then
  redis.call('DEL', KEYS[1])
  return 0
end
if n >= tonumber(ARGV[3]) then redis.call('DEL', KEYS[1]) end
return 2
