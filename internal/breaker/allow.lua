-- KEYS[1] state hash, KEYS[2] window hash, KEYS[3] probe key
-- ARGV[1] now_ms, ARGV[2] probe_timeout_ms
-- Returns {allowed, probe, wait_ms}
local now = tonumber(ARGV[1])
local probe_ttl = tonumber(ARGV[2])
local st = redis.call('HMGET', KEYS[1], 'state', 'open_until')
local state = st[1] or 'closed'
if state == 'closed' then
  return {1, 0, 0}
end
local open_until = tonumber(st[2]) or 0
if now < open_until then
  return {0, 0, open_until - now}
end
-- Cool-off elapsed: exactly one caller wins the probe slot.
if redis.call('SET', KEYS[3], now, 'NX', 'PX', probe_ttl) then
  redis.call('HSET', KEYS[1], 'state', 'half_open')
  return {1, 1, 0}
end
local ttl = redis.call('PTTL', KEYS[3])
if ttl < 0 then ttl = probe_ttl end
return {0, 0, ttl}
