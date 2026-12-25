package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/common/limiter"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	ModelRequestRateLimitCountMark        = "MRRL"
	ModelRequestRateLimitSuccessCountMark = "MRRLS"
)

// 检查Redis中的请求限制
func checkRedisRateLimit(ctx context.Context, rdb *redis.Client, key string, maxCount int, duration int64) (bool, error) {
	// 如果maxCount为0，表示不限制
	if maxCount == 0 {
		return true, nil
	}

	// 获取当前计数
	length, err := rdb.LLen(ctx, key).Result()
	if err != nil {
		return false, err
	}

	// 如果未达到限制，允许请求
	if length < int64(maxCount) {
		return true, nil
	}

	// 检查时间窗口
	// A different group may have retained a longer history in the same user bucket.
	oldTimeStr, err := rdb.LIndex(ctx, key, int64(maxCount-1)).Result()
	if err == redis.Nil {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	oldTime, err := time.Parse(timeFormat, oldTimeStr)
	if err != nil {
		return false, err
	}

	nowTimeStr := time.Now().Format(timeFormat)
	nowTime, err := time.Parse(timeFormat, nowTimeStr)
	if err != nil {
		return false, err
	}
	// 如果在时间窗口内已达到限制，拒绝请求
	subTime := nowTime.Sub(oldTime).Seconds()
	if int64(subTime) < duration {
		rdb.Expire(ctx, key, time.Duration(setting.ModelRequestRateLimitDurationMinutes)*time.Minute)
		return false, nil
	}

	return true, nil
}

// 记录Redis请求
func recordRedisRequest(ctx context.Context, rdb *redis.Client, key string, maxCount int) {
	// 如果maxCount为0，不记录请求
	if maxCount == 0 {
		return
	}

	now := time.Now().Format(timeFormat)
	rdb.LPush(ctx, key, now)
	rdb.LTrim(ctx, key, 0, int64(maxCount-1))
	rdb.Expire(ctx, key, time.Duration(setting.ModelRequestRateLimitDurationMinutes)*time.Minute)
}

// Redis限流处理器
func redisRateLimitHandler(c *gin.Context, duration int64, totalMaxCount, successMaxCount int, next func()) {
	userId := strconv.Itoa(c.GetInt("id"))
	ctx := context.Background()
	rdb := common.RDB

	// 1. 检查成功请求数限制
	successKey := fmt.Sprintf("rateLimit:%s:%s", ModelRequestRateLimitSuccessCountMark, userId)
	allowed, err := checkRedisRateLimit(ctx, rdb, successKey, successMaxCount, duration)
	if err != nil {
		fmt.Println("检查成功请求数限制失败:", err.Error())
		abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
		return
	}
	if !allowed {
		abortWithOpenAiMessage(c, http.StatusTooManyRequests, fmt.Sprintf("您已达到请求数限制：%d分钟内最多请求%d次", setting.ModelRequestRateLimitDurationMinutes, successMaxCount))
		return
	}

	//2.检查总请求数限制并记录总请求（当totalMaxCount为0时会自动跳过，使用令牌桶限流器
	if totalMaxCount > 0 {
		totalKey := fmt.Sprintf("rateLimit:%s", userId)
		// 初始化
		tb := limiter.New(ctx, rdb)
		allowed, err = tb.Allow(
			ctx,
			totalKey,
			limiter.WithCapacity(int64(totalMaxCount)*duration),
			limiter.WithRate(int64(totalMaxCount)),
			limiter.WithRequested(duration),
		)

		if err != nil {
			fmt.Println("检查总请求数限制失败:", err.Error())
			abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
			return
		}

		if !allowed {
			abortWithOpenAiMessage(c, http.StatusTooManyRequests, fmt.Sprintf("您已达到总请求数限制：%d分钟内最多请求%d次，包括失败次数，请检查您的请求是否正确", setting.ModelRequestRateLimitDurationMinutes, totalMaxCount))
			return
		}
	}

	// 4. 处理请求
	next()

	// 5. 如果请求成功，记录成功请求
	if c.Writer.Status() < 400 && !c.IsAborted() && successMaxCount > 0 {
		recordRedisRequest(ctx, rdb, successKey, successMaxCount)
	}
}

// 内存限流处理器
func memoryRateLimitHandler(c *gin.Context, duration int64, totalMaxCount, successMaxCount int, next func()) {
	inMemoryRateLimiter.Init(time.Duration(setting.ModelRequestRateLimitDurationMinutes) * time.Minute)

	userId := strconv.Itoa(c.GetInt("id"))
	totalKey := ModelRequestRateLimitCountMark + userId
	successKey := ModelRequestRateLimitSuccessCountMark + userId

	// 1. 检查总请求数限制（当totalMaxCount为0时跳过）
	if totalMaxCount > 0 && !inMemoryRateLimiter.Request(totalKey, totalMaxCount, duration) {
		abortModelRateLimit(c)
		return
	}

	// 2. 检查成功请求数限制
	if !inMemoryRateLimiter.Allows(successKey, successMaxCount, duration) {
		abortModelRateLimit(c)
		return
	}

	// 3. 处理请求
	next()

	// 4. 如果请求成功，记录到实际的成功请求计数中
	if c.Writer.Status() < 400 && !c.IsAborted() && successMaxCount > 0 {
		inMemoryRateLimiter.Request(successKey, successMaxCount, duration)
	}
}

func abortModelRateLimit(c *gin.Context) {
	if _, upgraded := c.Get(openAIAbortHandlerContextKey); upgraded {
		abortWithOpenAiMessage(c, http.StatusTooManyRequests, "rate_limit_exceeded")
		return
	}
	c.AbortWithStatus(http.StatusTooManyRequests)
}

func ModelRequestRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		WithModelRequestRateLimit(c, c.Next)
	}
}

// A Responses WebSocket has no session body until its first response.create.
// Use the same check and success accounting around its connection handler.
func WithModelRequestRateLimit(c *gin.Context, next func()) {
	if !setting.ModelRequestRateLimitEnabled {
		next()
		return
	}
	duration := int64(setting.ModelRequestRateLimitDurationMinutes * 60)
	totalMaxCount := setting.ModelRequestRateLimitCount
	successMaxCount := setting.ModelRequestRateLimitSuccessCount
	if setting.HasGroupRateLimits() {
		prepared := prepareDistribution(c)
		if prepared == nil {
			return
		}
		group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		}
		_, specified := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		dynamic := !prepared.sessionGroupSelected && (common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled) || common.GetContextKeyBool(c, constant.ContextKeyTokenSessionGroupFailoverEnabled))
		if prepared.selectChannel && !specified && (dynamic || group == "auto" || service.IsRuleAutoGroup(group) || ratio_setting.IsGroupCombination(group)) {
			if !prepared.plan(c) {
				return
			}
			group = service.RouteRateLimitGroup(routing.From(c).Decision)
		}
		if r := routing.From(c); r != nil {
			r.Decision.RateLimitGroup = group
		}
		if total, success, found := setting.GetGroupRateLimit(group); found {
			totalMaxCount, successMaxCount = total, success
		}
	}
	if common.RedisEnabled {
		redisRateLimitHandler(c, duration, totalMaxCount, successMaxCount, next)
	} else {
		memoryRateLimitHandler(c, duration, totalMaxCount, successMaxCount, next)
	}
}
