-- KEYS[1] bucket key; ARGV: rate per sec, burst, now_ms
-- Returns {wait_ms, remaining}: wait_ms is 0 when a token was taken, otherwise the ms until
-- one is available; remaining is the whole tokens left (for RateLimit-Remaining headers).
local b = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local rate, burst, now = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
local tokens = tonumber(b[1]) or burst
local ts = tonumber(b[2]) or now
local elapsed = now - ts
if elapsed < 0 then elapsed = 0 end
tokens = math.min(burst, tokens + elapsed * rate / 1000)
if tokens < 1 then
  redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', now)
  redis.call('PEXPIRE', KEYS[1], 60000)
  return {math.ceil((1 - tokens) * 1000 / rate), 0}
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens - 1), 'ts', now)
redis.call('PEXPIRE', KEYS[1], 60000)
return {0, math.floor(tokens - 1)}
