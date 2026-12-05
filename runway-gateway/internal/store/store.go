// Package store 是网关的任务绑定与计费声明（内存实现，M1；
// sub2api fork 内对应 Redis 实现，见 sub2api-fork/backend/internal/service/
// runway_billing.go 与 grok_media.go 的 pending/claim 链）。
//
// 规则（仿 Seedance）：创建不扣费；首次查询到 succeeded 且有 video_url
// 才扣费（CreditsFor），重复查询去重；任务只属于创建它的调用方
// （owner key），他人查询返回 404，不开放任务列表。
package store

import (
	"fmt"
	"sync"
	"time"

	"runway-gateway/internal/adapter"
)

// Binding 是创建时的归属与计费快照。
type Binding struct {
	TaskKey         string // "runway:<上游任务 id>"
	OwnerKey        string // 调用方标识（下游 API Key 的哈希，不存原值）
	Model           string
	DurationSeconds int
	Resolution      string // 如 "720p" / "1080p"；空按 720p 计
	CreatedAt       time.Time
	Billed          bool
	Credits         int
}

// Store 是线程安全的内存任务库。
type Store struct {
	mu   sync.Mutex
	byID map[string]*Binding
}

func New() *Store { return &Store{byID: make(map[string]*Binding)} }

// Create 登记一次创建，返回网关任务键。
func (s *Store) Create(ownerKey, upstreamID, model string, durationSeconds int, resolution string) *Binding {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := &Binding{
		TaskKey:         "runway:" + upstreamID,
		OwnerKey:        ownerKey,
		Model:           model,
		DurationSeconds: durationSeconds,
		Resolution:      resolution,
		CreatedAt:       time.Now().UTC(),
	}
	s.byID[b.TaskKey] = b
	return b
}

// Get 取回绑定；owner 不符返回 nil（调用方按 404 处理，不泄露存在性）。
func (s *Store) Get(taskKey, ownerKey string) *Binding {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.byID[taskKey]
	if !ok || b.OwnerKey != ownerKey {
		return nil
	}
	return b
}

// ClaimBilling 首次 succeeded 时扣费：返回 credits 数与是否首次。
// 已扣过返回 (0, false)；模型/时长非法返回错误（fail-closed、不扣费）。
func (s *Store) ClaimBilling(taskKey, ownerKey string) (int, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.byID[taskKey]
	if !ok || b.OwnerKey != ownerKey {
		return 0, false, fmt.Errorf("task not found")
	}
	if b.Billed {
		return 0, false, nil
	}
	credits := adapter.CreditsForResolution(b.Model, b.DurationSeconds, b.Resolution)
	if credits < 0 {
		return 0, false, fmt.Errorf("cannot price model %q duration %d resolution %q", b.Model, b.DurationSeconds, b.Resolution)
	}
	b.Billed = true
	b.Credits = credits
	return credits, true, nil
}
