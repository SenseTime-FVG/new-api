package common

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

var reserveRegisterIPSlotScript = redis.NewScript(`
local key = KEYS[1]
local limit = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])

local current = redis.call("GET", key)
if current and tonumber(current) >= limit then
	return {0, tonumber(current)}
end

current = redis.call("INCR", key)
if current == 1 then
	redis.call("EXPIRE", key, ttl)
end

return {1, tonumber(current)}
`)

type RegisterIPReservation struct {
	key       string
	reserved  bool
	finalized bool
}

func RegisterIPLimitEnabled() bool {
	return RegisterIPLimitCount > 0 && RegisterIPLimitWindowDays > 0
}

func registerIPLimitWindow() time.Duration {
	return time.Duration(RegisterIPLimitWindowDays) * 24 * time.Hour
}

func registerIPLimitKey(ip string) string {
	return "register:ip_limit:" + ip
}

func ReserveRegisterIPSlot(ip string) (*RegisterIPReservation, error) {
	reservation := &RegisterIPReservation{}
	if !RegisterIPLimitEnabled() {
		return reservation, nil
	}
	if ip == "" {
		return nil, errors.New("client ip is empty")
	}
	if !RedisEnabled || RDB == nil {
		return nil, errors.New("redis is required for register ip limit")
	}

	key := registerIPLimitKey(ip)
	ttlSeconds := int64(registerIPLimitWindow() / time.Second)
	ctx := context.Background()
	result, err := reserveRegisterIPSlotScript.Run(ctx, RDB, []string{key}, RegisterIPLimitCount, ttlSeconds).Result()
	if err != nil {
		return nil, fmt.Errorf("reserve register ip slot failed: %w", err)
	}

	values, ok := result.([]interface{})
	if !ok || len(values) != 2 {
		return nil, fmt.Errorf("unexpected reserve register ip slot result: %T", result)
	}

	allowed, ok := values[0].(int64)
	if !ok {
		return nil, fmt.Errorf("unexpected reserve register ip slot allowed type: %T", values[0])
	}
	if allowed == 0 {
		return nil, fmt.Errorf("同一 IP 在 %d 天内最多只能注册 %d 个用户", RegisterIPLimitWindowDays, RegisterIPLimitCount)
	}

	reservation.key = key
	reservation.reserved = true
	return reservation, nil
}

func (r *RegisterIPReservation) Commit() {
	if r == nil {
		return
	}
	r.finalized = true
}

func (r *RegisterIPReservation) Rollback() error {
	if r == nil || !r.reserved || r.finalized || !RedisEnabled || RDB == nil {
		return nil
	}

	ctx := context.Background()
	value, err := RDB.Decr(ctx, r.key).Result()
	if err != nil {
		return fmt.Errorf("rollback register ip slot failed: %w", err)
	}
	if value <= 0 {
		if err := RDB.Del(ctx, r.key).Err(); err != nil {
			return fmt.Errorf("cleanup register ip slot failed: %w", err)
		}
	}
	r.finalized = true
	return nil
}
