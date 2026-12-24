-- One operation per request transition. All scopes share a ticket order;
-- a waiter never reserves a running slot in another scope.
redis.replicate_commands()
local stream, live, leases, all, own, queued, sequence = unpack(KEYS)
local action, id, uid, group, user, channel, body, account = unpack(ARGV)
local now = tonumber(redis.call('TIME')[1])
local expires = now + 120

local function drop(scope)
    if not scope or scope == '' then return end
    local running = redis.call('ZREM', scope..':run', id)
    redis.call('ZREM', scope..':wait', id)
    local waiting = redis.call('ZREM', scope..':order', id)
    if running + waiting > 0 then
        local head = redis.call('ZRANGE', scope..':order', 0, 0)[1]
        if head then redis.pcall('PUBLISH', 'new-api:{relay}:wake', head) end
    end
end

-- Secondary indexes refer only to active rows. The reverse mapping lets a
-- lease expiry clean up without knowing its former channel or group.
local routes = live..':routes'
local function unindex()
    local route = redis.call('HGET', routes, id)
    if not route then return end
    local sep = string.find(route, '|', 1, true)
    redis.call('ZREM', string.sub(route, 1, sep-1)..':live', id)
    redis.call('ZREM', string.sub(route, sep+1)..':live', id)
    redis.call('HDEL', routes, id)
end

local function hide()
    unindex()
    redis.call('HDEL', live, id)
    redis.call('HDEL', queued, id)
    redis.call('ZREM', leases, id)
    redis.call('ZREM', all, id)
    redis.call('ZREM', own, id)
end

local function emit(kind, data, ...)
    redis.call('XADD', stream, '*', 'kind', kind, 'id', id, 'user', uid, 'data', data, ...)
end

local function interrupt()
    local snapshot = redis.call('HGET', live, id)
    if snapshot then emit('expired', snapshot, 'reason', action) end
end

if action == 'expire' then
    local deadline = redis.call('ZSCORE', leases, id)
    if deadline and tonumber(deadline) <= now then
        interrupt()
        hide()
    end
    return 1
end

if action == 'finish' or action == 'interrupt' then
    -- Shutdown knows the actual route even for reservations without a log.
    -- Use expiry semantics so a racing settlement always wins.
    if action == 'interrupt' then interrupt()
    elseif body ~= '' then emit('finished', body)
    elseif redis.call('HEXISTS', live, id) == 1 then emit('discarded', '') end
    drop(group)
    drop(user)
    drop(channel)
    drop(account)
    if ARGV[9] then drop(ARGV[9]); drop(ARGV[10]); drop(ARGV[11]) end
    hide()
    return 1
end

if action == 'renew' then
    for _,scope in ipairs({group,user,channel,account}) do
        if scope ~= '' and redis.call('ZSCORE', scope..':run', id) then
            redis.call('ZADD', scope..':run', expires, id)
            redis.call('EXPIRE', scope..':run', 150)
        end
    end
    if redis.call('ZSCORE', leases, id) then redis.call('ZADD', leases, expires, id) end
    return 1
end

local gl, ul, cl = tonumber(ARGV[9]), tonumber(ARGV[10]), tonumber(ARGV[11])
local oldGroup, oldChannel, queuedAt, createdAt = unpack(ARGV, 12)
local queueLimit, al = tonumber(ARGV[17]), tonumber(ARGV[18])
if oldGroup ~= '' then
    drop(oldGroup)
    drop(oldChannel)
    drop(ARGV[19])
    drop(user)
end

local function tracked(scope, limit)
    return limit > 0 or (scope == channel and string.sub(scope, -2) ~= ':0')
end

local function check(scope, limit)
    if not tracked(scope, limit) then return 1 end
    local run, wait, order = scope..':run', scope..':wait', scope..':order'
    redis.call('ZREMRANGEBYSCORE', run, '-inf', now)
    for _,expired in ipairs(redis.call('ZRANGEBYSCORE', wait, '-inf', now)) do
        redis.call('ZREM', order, expired)
    end
    redis.call('ZREMRANGEBYSCORE', wait, '-inf', now)
    if limit == 0 or redis.call('ZSCORE', run, id) then return 1 end
    local count = redis.call('ZCARD', run)
    local queued = redis.call('ZCARD', wait)
    if count + queued >= limit + queueLimit and not redis.call('ZSCORE', wait, id) then
        return -1
    end
    local ahead = redis.call('ZRANK', order, id) or queued
    if count + ahead >= limit then return 0 end
    return 1
end

local g = check(group, gl)
if g < 0 then return -1 end
local u = check(user, ul)
if u < 0 then return -2 end
local ch = check(channel, cl)
if ch < 0 then return -3 end
-- A first-pass miss must not leave any user/group/channel tickets behind.
local ac = check(account, al)
if ac < 0 then return -4 end
if ARGV[16] == '1' and al > 0 then
    local depth = redis.call('ZCARD', account..':run') + redis.call('ZCARD', account..':wait') - al
    if depth >= 0 then return -5 - depth end
end
if ARGV[16] == '1' and cl > 0 then
    local depth = redis.call('ZCARD', channel..':run') + redis.call('ZCARD', channel..':wait') - cl
    if depth >= 0 then return -5 - depth end
end
local waiting = g == 0 or u == 0 or ch == 0 or ac == 0
local ticket
local function reserve(scope, limit)
    -- Uncapped channels still contribute to the shared health snapshot.
    if not tracked(scope, limit) then return end
    local run, wait, order = scope..':run', scope..':wait', scope..':order'
    if not waiting then
        redis.call('ZREM', wait, id)
        redis.call('ZREM', order, id)
        redis.call('ZADD', run, expires, id)
        redis.call('EXPIRE', run, 150)
    else
        redis.call('ZADD', wait, expires, id)
        redis.call('EXPIRE', wait, 150)
        -- One FIFO position across all capped scopes, even if just one is full.
        if limit > 0 then
            ticket = ticket or redis.call('ZSCORE', order, id) or redis.call('INCR', sequence)
            redis.call('ZADD', order, ticket, id)
            redis.call('EXPIRE', order, 150)
        end
    end
end
reserve(group, gl)
reserve(user, ul)
reserve(channel, cl)
reserve(account, al)

if body ~= '' then
    local first = redis.call('HEXISTS', live, id) == 0
    if first then
        -- Keep the start second directly range-queryable. The low digits
        -- distinguish requests starting within the same second.
        local seq = tonumber(createdAt) * 1000000 + redis.call('INCR', sequence) % 1000000
        redis.call('ZADD', all, seq, id)
        redis.call('ZADD', own, seq, id)
    end
    if first or oldGroup ~= '' then
        if not first then unindex() end
        local score = redis.call('ZSCORE', all, id)
        if score then
            redis.call('HSET', routes, id, channel..'|'..group)
            redis.call('ZADD', channel..':live', score, id)
            redis.call('ZADD', group..':live', score, id)
        end
    end
    redis.call('ZADD', leases, expires, id)
    if waiting then
        if redis.call('HSETNX', queued, id, queuedAt) == 1 then
            redis.call('HSET', live, id, body)
            emit('queued', '')
        end
    else
        redis.call('HDEL', queued, id)
        redis.call('HSET', live, id, body)
        emit('started', '')
    end
end
if waiting then return 0 end
return 1
