package core

import (
	"testing"
	"time"
)

// TestMemoryAssetStoreSweepExpires 验证写入时按节流间隔清扫过期资产，
// 而不是只能等同 key 再次访问时被懒清理。
func TestMemoryAssetStoreSweepExpires(t *testing.T) {
	store := NewMemoryAssetStore()
	now := time.Now()
	store.clock = func() time.Time { return now }

	key, err := store.Save(Asset{Bytes: []byte("img"), ExpiresAt: now.Add(time.Minute)})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	// 推进到资产过期但未到清扫间隔：资产仍占着内存（这正是增长点）。
	now = now.Add(2 * time.Minute)
	store.mu.Lock()
	_, exists := store.assets[key]
	store.mu.Unlock()
	if !exists {
		t.Fatal("未到清扫间隔时过期资产应仍在内存")
	}

	// 推进到下一个清扫窗口，写入新资产时应清掉已过期的旧资产。
	now = now.Add(memoryStoreSweepInterval)
	if _, err := store.Save(Asset{Bytes: []byte("next"), ExpiresAt: now.Add(time.Minute)}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	store.mu.Lock()
	_, exists = store.assets[key]
	store.mu.Unlock()
	if exists {
		t.Error("expired asset should be swept on next save")
	}
}

// TestMemorySessionStoreSweepExpires 验证写入时清扫过期与次数用尽的 session，
// 并同步清理 IP 索引与 single-use 记录。
func TestMemorySessionStoreSweepExpires(t *testing.T) {
	store := NewMemorySessionStore()
	now := time.Now()
	store.clock = func() time.Time { return now }

	mkSession := func(id string, expiresAt time.Time, attempts, maxAttempts int) ChallengeSession {
		return ChallengeSession{
			ID:          id,
			Challenge:   &ChallengeInternal{},
			CreatedAt:   now,
			ExpiresAt:   expiresAt,
			Attempts:    attempts,
			MaxAttempts: maxAttempts,
			IP:          "1.2.3.4",
		}
	}

	if err := store.Save(mkSession("expired", now.Add(time.Minute), 0, 3)); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Save(mkSession("exhausted", now.Add(time.Hour), 1, 1)); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Save(mkSession("alive", now.Add(time.Hour), 0, 3)); err != nil {
		t.Fatalf("Save: %v", err)
	}
	store.spent["used"] = now.Add(time.Minute)

	now = now.Add(2 * time.Minute)
	if err := store.Save(mkSession("trigger", now.Add(time.Hour), 0, 3)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	store.mu.Lock()
	_, expiredLeft := store.sessions["expired"]
	_, exhaustedLeft := store.sessions["exhausted"]
	_, aliveLeft := store.sessions["alive"]
	_, triggerLeft := store.sessions["trigger"]
	_, spentLeft := store.spent["used"]
	ipSet := store.byIP["1.2.3.4"]
	store.mu.Unlock()

	if expiredLeft || exhaustedLeft {
		t.Error("过期或次数用尽的 session 应被清扫")
	}
	if !aliveLeft || !triggerLeft {
		t.Error("未过期的 session 不应被清扫")
	}
	if spentLeft {
		t.Error("过期的 single-use 记录应被清扫")
	}
	if len(ipSet) != 2 {
		t.Errorf("IP 索引应只剩 2 个 session，实际 %d", len(ipSet))
	}
}
