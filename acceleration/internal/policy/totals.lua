-- This file keeps one total per router under a shared key, in a hash beside the hash of its
-- holds, so a check can read one field per router instead of one per hold. A field is the
-- router's id, and its value is "<micros>:<expires unix ms>:<version>", the expiry by Redis's
-- own clock.
--
-- writeTotal puts the router's total, given as "<micros>:<ttl ms>:<version>", into the hash at key.
-- A version lower than the stored one changes nothing, since that write is a late reply and the
-- stored total is newer. A total of 0 removes the field. It drops the expired fields of every
-- router and keeps the hash until its last field expires.
local function writeTotal(key, me, value, now)
	local micros, ttl, version = string.match(value or '', '^(%d+):(%d+):(%d+)$')
	assert(version, 'the total must be "<micros>:<ttl ms>:<version>"')
	version = tonumber(version)
	local all = redis.call('HGETALL', key)
	local latest, write = 0, true
	for i = 1, #all, 2 do
		local _, expires, stored = string.match(all[i + 1], '^(%d+):(%d+):(%d+)$')
		expires = tonumber(expires)
		if not expires or expires <= now then
			redis.call('HDEL', key, all[i])
		elseif all[i] ~= me then
			latest = math.max(latest, expires)
		elseif tonumber(stored) > version then
			write = false
			latest = math.max(latest, expires)
		end
	end
	if write and tonumber(micros) == 0 then
		redis.call('HDEL', key, me)
	elseif write then
		local expires = now + tonumber(ttl)
		redis.call('HSET', key, me, micros .. ':' .. expires .. ':' .. version)
		latest = math.max(latest, expires)
	end
	if latest > 0 then
		redis.call('PEXPIREAT', key, latest)
	end
end
