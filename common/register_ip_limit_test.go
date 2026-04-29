package common

import (
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
)

func setupRegisterIPLimitTest(t *testing.T, limitCount int, windowDays int) func() {
	t.Helper()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("failed to start miniredis: %v", err)
	}

	originalRDB := RDB
	originalRedisEnabled := RedisEnabled
	originalLimitCount := RegisterIPLimitCount
	originalWindowDays := RegisterIPLimitWindowDays

	RDB = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	RedisEnabled = true
	RegisterIPLimitCount = limitCount
	RegisterIPLimitWindowDays = windowDays

	return func() {
		if RDB != nil {
			_ = RDB.Close()
		}
		RDB = originalRDB
		RedisEnabled = originalRedisEnabled
		RegisterIPLimitCount = originalLimitCount
		RegisterIPLimitWindowDays = originalWindowDays
		mr.Close()
	}
}

func TestReserveRegisterIPSlot_EnforcesLimit(t *testing.T) {
	cleanup := setupRegisterIPLimitTest(t, 2, 7)
	defer cleanup()

	reservation1, err := ReserveRegisterIPSlot("203.0.113.10")
	if err != nil {
		t.Fatalf("first reservation failed: %v", err)
	}
	reservation1.Commit()

	reservation2, err := ReserveRegisterIPSlot("203.0.113.10")
	if err != nil {
		t.Fatalf("second reservation failed: %v", err)
	}
	reservation2.Commit()

	_, err = ReserveRegisterIPSlot("203.0.113.10")
	if err == nil {
		t.Fatal("expected third reservation to fail, got nil")
	}
	if !strings.Contains(err.Error(), "最多只能注册 2 个用户") {
		t.Fatalf("unexpected error: %v", err)
	}

	reservationOtherIP, err := ReserveRegisterIPSlot("203.0.113.11")
	if err != nil {
		t.Fatalf("reservation for different ip failed: %v", err)
	}
	reservationOtherIP.Commit()
}

func TestReserveRegisterIPSlot_RollbackReleasesSlot(t *testing.T) {
	cleanup := setupRegisterIPLimitTest(t, 1, 7)
	defer cleanup()

	reservation, err := ReserveRegisterIPSlot("198.51.100.25")
	if err != nil {
		t.Fatalf("initial reservation failed: %v", err)
	}

	if err := reservation.Rollback(); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}

	reservationAfterRollback, err := ReserveRegisterIPSlot("198.51.100.25")
	if err != nil {
		t.Fatalf("reservation after rollback failed: %v", err)
	}
	reservationAfterRollback.Commit()
}
