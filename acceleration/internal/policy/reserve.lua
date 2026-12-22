-- One reservation of an organization with no paid credit, checked against the holds of every
-- router and written in the same step, so two routers can never both spend the same balance.
-- The hash is the organization's from holds.lua, with the same fields and values.
--
-- KEYS[1] is the hash. ARGV[1] is the calling router's id, ARGV[2] the usage id, ARGV[3] the
-- hold as "<micros>:<ttl ms>", and ARGV[4] the room: the balance less this router's other holds.
-- Another router's field with the same usage id does not count, since it is the same work.
--
-- It drops the expired fields. It writes this router's field only when the room less what the
-- other routers hold covers the hold, and returns 1 when it wrote it, else 0, and what the
-- other routers hold.
local time = redis.call('TIME')
local now = tonumber(time[1]) * 1000 + math.floor(tonumber(time[2]) / 1000)
local me, id = ARGV[1], ARGV[2]
local micros, ttl = string.match(ARGV[3], '^(%d+):(%d+)$')
local room = tonumber(ARGV[4])
local all = redis.call('HGETALL', KEYS[1])
local others, latest = 0, 0
for i = 1, #all, 2 do
	local owner = string.match(all[i], ':([^:]*)$')
	local held, expires = string.match(all[i + 1], '^(-?%d+):(%d+)$')
	expires = tonumber(expires)
	if not expires or expires <= now then
		redis.call('HDEL', KEYS[1], all[i])
	else
		if expires > latest then
			latest = expires
		end
		if owner ~= me and string.sub(all[i], 1, #id + 1) ~= id .. ':' then
			others = others + tonumber(held)
		end
	end
end
local written = 0
if room - others >= tonumber(micros) then
	local expires = now + tonumber(ttl)
	redis.call('HSET', KEYS[1], id .. ':' .. me, micros .. ':' .. expires)
	written = 1
	if expires > latest then
		latest = expires
	end
end
if latest > 0 then
	redis.call('PEXPIREAT', KEYS[1], latest)
end
return { written, others }
