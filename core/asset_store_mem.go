package core

import (
	"fmt"
	"sync"
	"time"
)

// memoryStoreSweepInterval 限制过期清理的频率，避免每次写入都全表扫描。
const memoryStoreSweepInterval = 30 * time.Second

type MemoryAssetStore struct {
	mu        sync.Mutex
	assets    map[string]Asset
	clock     func() time.Time
	lastSweep time.Time
}

func NewMemoryAssetStore() *MemoryAssetStore {
	return &MemoryAssetStore{
		assets: make(map[string]Asset),
		clock:  time.Now,
	}
}

func (s *MemoryAssetStore) Save(asset Asset) (string, error) {
	if len(asset.Bytes) == 0 {
		return "", fmt.Errorf("asset bytes 为空")
	}
	if asset.ExpiresAt.IsZero() {
		return "", fmt.Errorf("asset expiresAt 为空")
	}
	key := asset.Key
	if key == "" {
		key = randomKey(16)
		if key == "" {
			return "", fmt.Errorf("生成 asset key 失败")
		}
	}
	asset.Key = key
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	s.assets[key] = asset
	return key, nil
}

// sweepLocked 删除已过期的资产。过期项只在同 key 再次访问时才会被 Get 清理，
// 而 asset key 随机、几乎不会被二次访问，不主动清扫会让内存持续增长。
func (s *MemoryAssetStore) sweepLocked() {
	now := s.clock()
	if now.Sub(s.lastSweep) < memoryStoreSweepInterval {
		return
	}
	s.lastSweep = now
	for key, asset := range s.assets {
		if !asset.ExpiresAt.IsZero() && now.After(asset.ExpiresAt) {
			delete(s.assets, key)
		}
	}
}

func (s *MemoryAssetStore) Get(key string) (Asset, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	asset, ok := s.assets[key]
	if !ok {
		return Asset{}, false
	}
	if !asset.ExpiresAt.IsZero() && s.clock().After(asset.ExpiresAt) {
		delete(s.assets, key)
		return Asset{}, false
	}
	return asset, true
}

func (s *MemoryAssetStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.assets, key)
	return nil
}
