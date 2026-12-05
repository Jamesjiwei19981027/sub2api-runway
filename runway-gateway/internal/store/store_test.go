package store

import "testing"

func TestStoreClaimBillingResolution(t *testing.T) {
	s := New()
	// Seedance 2.5、1080p、10 秒 = 680 credits（UI 报价口径）。
	b := s.Create("owner-A", "task-seed", "seedance-2-5", 10, "1080p")
	if credits, first, err := s.ClaimBilling(b.TaskKey, "owner-A"); err != nil || !first || credits != 680 {
		t.Fatalf("1080p claim: credits=%d first=%v err=%v", credits, first, err)
	}
	// 同模型 720p、5 秒 = 150 credits（HAR 实测口径）。
	b2 := s.Create("owner-A", "task-seed-720", "seedance-2-5", 5, "720p")
	if credits, first, err := s.ClaimBilling(b2.TaskKey, "owner-A"); err != nil || !first || credits != 150 {
		t.Fatalf("720p claim: credits=%d first=%v err=%v", credits, first, err)
	}
	// 空分辨率按 720p 计。
	b3 := s.Create("owner-A", "task-seed-empty", "seedance-2-5", 5, "")
	if credits, first, err := s.ClaimBilling(b3.TaskKey, "owner-A"); err != nil || !first || credits != 150 {
		t.Fatalf("empty-resolution claim: credits=%d first=%v err=%v", credits, first, err)
	}
}

func TestStoreOwnerIsolation(t *testing.T) {
	s := New()
	b := s.Create("owner-A", "task-1", "gen4_turbo", 5, "720p")
	if got := s.Get(b.TaskKey, "owner-A"); got == nil {
		t.Fatal("owner should see own task")
	}
	if got := s.Get(b.TaskKey, "owner-B"); got != nil {
		t.Fatal("other owner must not see the task")
	}
	if credits, first, err := s.ClaimBilling(b.TaskKey, "owner-A"); err != nil || !first || credits != 25 {
		t.Fatalf("first claim: credits=%d first=%v err=%v", credits, first, err)
	}
	if credits, first, err := s.ClaimBilling(b.TaskKey, "owner-A"); err != nil || first || credits != 0 {
		t.Fatalf("second claim must not bill again: credits=%d first=%v err=%v", credits, first, err)
	}
	if _, _, err := s.ClaimBilling(b.TaskKey, "owner-B"); err == nil {
		t.Fatal("other owner must not be able to claim billing")
	}
}
