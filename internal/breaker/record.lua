-- KEYS[1] state hash, KEYS[2] window hash, KEYS[3] probe key
-- ARGV: now_ms, success(0/1), probe(0/1), window_s, min_attempts, initial_cool_ms, max_cool_ms
-- Returns the transition: '', 'opened', 'closed' or 'reopened'.
local now = tonumber(ARGV[1])
local success = ARGV[2] == '1'
local probe = ARGV[3] == '1'
local window = tonumber(ARGV[4])
local min_attempts = tonumber(ARGV[5])
local initial = tonumber(ARGV[6])
local maxcool = tonumber(ARGV[7])

local st = redis.call('HMGET', KEYS[1], 'state', 'cool')
local state = st[1] or 'closed'
local cool = tonumber(st[2]) or initial

if probe then
  redis.call('DEL', KEYS[3])
  if success then
    redis.call('HSET', KEYS[1], 'state', 'closed', 'cool', initial, 'open_until', 0)
    redis.call('DEL', KEYS[2])
    return 'closed'
  end
  cool = math.min(cool * 2, maxcool)
  redis.call('HSET', KEYS[1], 'state', 'open', 'cool', cool, 'open_until', now + cool)
  return 'reopened'
end

-- One-second buckets: t:<sec> = attempts, f:<sec> = failures.
local sec = math.floor(now / 1000)
redis.call('HINCRBY', KEYS[2], 't:' .. sec, 1)
if not success then
  redis.call('HINCRBY', KEYS[2], 'f:' .. sec, 1)
end
redis.call('HDEL', KEYS[2], 't:' .. (sec - window), 'f:' .. (sec - window))
redis.call('PEXPIRE', KEYS[2], (window + 5) * 1000)

if state ~= 'closed' then
  return ''
end
local fields = {}
for s = sec - window + 1, sec do
  fields[#fields + 1] = 't:' .. s
  fields[#fields + 1] = 'f:' .. s
end
local vals = redis.call('HMGET', KEYS[2], unpack(fields))
local total, fails = 0, 0
for i = 1, #vals, 2 do
  total = total + (tonumber(vals[i]) or 0)
  fails = fails + (tonumber(vals[i + 1]) or 0)
end
if total >= min_attempts and fails * 2 >= total then
  redis.call('HSET', KEYS[1], 'state', 'open', 'cool', cool, 'open_until', now + cool)
  return 'opened'
end
return ''
