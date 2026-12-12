-- One operation per request transition. All scopes share a ticket order;
-- a waiter never reserves a running slot in another scope.
redis.replicate_commands()
local stream, live, leases, all, own, queued, sequence = unpack(KEYS)
local action, id, uid, group, user, channel, body = unpack(ARGV)
local now = tonumber(redis.call('TIME')[1])
local expires = now + 120

local function drop(scope)
    redis.call('ZREM', scope..':run', id)
    redis.call('ZREM', scope..':wait', id)
    redis.call('ZREM', scope..':order', id)
end

local function hide()
    redis.call('HDEL', live, id)
    redis.call('HDEL', queued, id)
    redis.call('ZREM', leases, id)
    redis.call('ZREM', all, id)
    redis.call('ZREM', own, id)
end

local function emit(kind, data)
    redis.call('XADD', stream, '*', 'kind', kind, 'id', id, 'user', uid, 'data', data)
end

if action == 'expire' then
    local deadline = redis.call('ZSCORE', leases, id)
    if deadline and tonumber(deadline) <= now then
        local snapshot = redis.call('HGET', live, id)
        if snapshot then emit('expired', snapshot) end
        hide()
    end
    return 1
end

if action == 'finish' then
    if body ~= '' then emit('finished', body)
    elseif redis.call('HEXISTS', live, id) == 1 then emit('discarded', '') end
    drop(group)
    drop(user)
    drop(channel)
    if ARGV[8] then drop(ARGV[8]); drop(ARGV[9]) end
    hide()
    return 1
end

if action == 'renew' then
    for _,scope in ipairs({group,user,channel}) do
        if redis.call('ZSCORE', scope..':run', id) then
            redis.call('ZADD', scope..':run', expires, id)
            redis.call('EXPIRE', scope..':run', 150)
        end
    end
    if redis.call('ZSCORE', leases, id) then redis.call('ZADD', leases, expires, id) end
    return 1
end

local gl, ul, cl = tonumber(ARGV[8]), tonumber(ARGV[9]), tonumber(ARGV[10])
local oldGroup, oldChannel, queuedAt, createdAt = unpack(ARGV, 11)
if oldGroup ~= '' then
    drop(oldGroup)
    drop(oldChannel)
    drop(user)
end

local function check(scope, limit)
    if limit == 0 then return 1 end
    local run, wait, order = scope..':run', scope..':wait', scope..':order'
    redis.call('ZREMRANGEBYSCORE', run, '-inf', now)
    for _,expired in ipairs(redis.call('ZRANGEBYSCORE', wait, '-inf', now)) do
        redis.call('ZREM', order, expired)
    end
    redis.call('ZREMRANGEBYSCORE', wait, '-inf', now)
    if redis.call('ZSCORE', run, id) then return 1 end
    local count = redis.call('ZCARD', run)
    if not redis.call('ZSCORE', wait, id) and count + redis.call('ZCARD', wait) >= limit * 2 then
        return -1
    end
    local ahead = redis.call('ZRANK', order, id) or redis.call('ZCARD', order)
    if count + ahead >= limit then return 0 end
    return 1
end

local g = check(group, gl)
if g < 0 then return -1 end
local u = check(user, ul)
if u < 0 then return -2 end
local ch = check(channel, cl)
if ch < 0 then return -3 end
local waiting = g == 0 or u == 0 or ch == 0
local ticket
local function reserve(scope, limit, blocked)
    if limit == 0 then
        -- Count active group traffic for health, without imposing a queue or cap.
        if scope ~= group or waiting then return end
        redis.call('ZREMRANGEBYSCORE', scope..':run', '-inf', now)
    end
    local run, wait, order = scope..':run', scope..':wait', scope..':order'
    if not waiting then
        redis.call('ZREM', wait, id)
        redis.call('ZREM', order, id)
        redis.call('ZADD', run, expires, id)
        redis.call('EXPIRE', run, 150)
    else
        redis.call('ZADD', wait, expires, id)
        redis.call('EXPIRE', wait, 150)
        if blocked then
            if not redis.call('ZSCORE', order, id) then
                ticket = ticket or redis.call('INCR', sequence)
                redis.call('ZADD', order, ticket, id)
            end
            redis.call('EXPIRE', order, 150)
        else
            redis.call('ZREM', order, id)
        end
    end
end
-- Only retain priority on the last blocking scope, as in tryLocal.
reserve(group, gl, g == 0 and u ~= 0 and ch ~= 0)
reserve(user, ul, u == 0 and ch ~= 0)
reserve(channel, cl, ch == 0)

if body ~= '' then
    local first = redis.call('HEXISTS', live, id) == 0
    if first then
        -- Keep the start second directly range-queryable. The low digits
        -- distinguish requests starting within the same second.
        local seq = tonumber(createdAt) * 1000000 + redis.call('INCR', sequence) % 1000000
        redis.call('ZADD', all, seq, id)
        redis.call('ZADD', own, seq, id)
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
