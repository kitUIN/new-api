package model

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/go-redis/redis/v8"
)

// An asynchronous cache fill from before a group edit must not undo the edit.
var cacheTokenScript = redis.NewScript(`
local revision = redis.call('HGET', KEYS[1], 'GroupRevision')
if revision and tonumber(revision) > tonumber(ARGV[1]) then return 0 end
redis.call('HSET', KEYS[1], unpack(ARGV, 3))
if tonumber(ARGV[2]) > 0 then redis.call('EXPIRE', KEYS[1], ARGV[2]) end
return 1`)

// Snapshot the group and revision together before the caller edits the token.
func cacheTokenAsync(token Token) {
	gopool.Go(func() {
		if err := cacheSetToken(token); err != nil {
			common.SysLog("failed to update token cache: " + err.Error())
		}
	})
}

func cacheSetToken(token Token) error {
	key := common.GenerateHMAC(token.Key)
	token.Clean()
	args := []any{token.GroupRevision, common.RedisKeyCacheSeconds()}
	for field, value := range common.RedisHashFields(&token) {
		args = append(args, field, value)
	}
	return cacheTokenScript.Run(context.Background(), common.RDB, []string{"usd:token:" + key}, args...).Err()
}

func cacheDeleteToken(key string) error {
	key = common.GenerateHMAC(key)
	err := common.RedisDelKey(fmt.Sprintf("usd:token:%s", key))
	if err != nil {
		return err
	}
	return nil
}

func cacheIncrTokenQuota(key string, increment int64) error {
	key = common.GenerateHMAC(key)
	err := common.RedisHIncrBy(fmt.Sprintf("usd:token:%s", key), constant.TokenFiledRemainQuota, increment)
	if err != nil {
		return err
	}
	return nil
}

func cacheDecrTokenQuota(key string, decrement int64) error {
	return cacheIncrTokenQuota(key, -decrement)
}

func cacheSetTokenField(key string, field string, value string) error {
	key = common.GenerateHMAC(key)
	err := common.RedisHSetField(fmt.Sprintf("usd:token:%s", key), field, value)
	if err != nil {
		return err
	}
	return nil
}

// CacheGetTokenByKey 从缓存中获取 token，如果缓存中不存在，则从数据库中获取
func cacheGetTokenByKey(key string) (*Token, error) {
	if !common.RedisEnabled {
		return nil, fmt.Errorf("redis is not enabled")
	}
	hmacKey := common.GenerateHMAC(key)
	var token Token
	err := common.RedisHGetObj(fmt.Sprintf("usd:token:%s", hmacKey), &token)
	if err != nil {
		return nil, err
	}
	if token.Id <= 0 || token.UserId <= 0 {
		return nil, fmt.Errorf("incomplete token cache")
	}
	token.Key = key
	return &token, nil
}
