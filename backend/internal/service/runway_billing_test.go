package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Runway 按时长（秒）算费：网站 credits/秒 × 秒数。
// 费率（任务给定）：Gen-4.5 12/s、Gen-4 Turbo 5/s。
// 费率函数在 runway.go（RunwayCreditsFor）；本测试锁定其行为。
func TestRunwayCreditsForDuration(t *testing.T) {
	t.Parallel()
	// 任务要求的三档：
	require.Equal(t, 25, RunwayCreditsFor("gen4_turbo", 5))
	require.Equal(t, 60, RunwayCreditsFor("gen4.5", 5))
	require.Equal(t, 120, RunwayCreditsFor("gen4.5", 10))

	// 边界与非法输入一律 -1（调用方 fail-closed、不扣费）：
	require.Equal(t, -1, RunwayCreditsFor("gen4.5", 0))
	require.Equal(t, -1, RunwayCreditsFor("gen4.5", 11))
	require.Equal(t, -1, RunwayCreditsFor("gen4_turbo", -5))
	require.Equal(t, -1, RunwayCreditsFor("unknown-model", 5))
	require.Equal(t, -1, RunwayCreditsFor("", 5))
}

func TestRunwayCreditsPerSecond(t *testing.T) {
	t.Parallel()
	require.Equal(t, 12, RunwayCreditsPerSecond("gen4.5"))
	require.Equal(t, 5, RunwayCreditsPerSecond("gen4_turbo"))
	require.Equal(t, -1, RunwayCreditsPerSecond("unknown-model"))
	require.Equal(t, -1, RunwayCreditsPerSecond(""))
}

// 补充 runway_test.go 未覆盖的归一化情形（精确名 gen4.5 / gen4_turbo /
// unknown 由对方的 TestCanonicalRunwayVideoPriceFamily 覆盖，不重复）。
func TestCanonicalRunwayVideoPriceFamilyAdditionalCases(t *testing.T) {
	t.Parallel()
	require.Equal(t, VideoPriceFamilyRunwayGen45, CanonicalRunwayVideoPriceFamily(" Gen4.5 "))
	require.Equal(t, VideoPriceFamilyRunwayGen4, CanonicalRunwayVideoPriceFamily("gen4"))
	require.Equal(t, VideoPriceFamilyRunwaySeedance25, CanonicalRunwayVideoPriceFamily("seedance-2-5"))
	require.Equal(t, "", CanonicalRunwayVideoPriceFamily(""))
	// 不是 Grok 族：Grok 归一化不得吞掉 Runway 模型。
	require.Equal(t, "", CanonicalGrokImagineVideoPriceFamily("gen4.5"))
}

// 分组 video_model_prices 按 runway-* 族配置的每秒单价，必须能被
// 计费路径命中：Normalize 与 Lookup 都要把 "gen4.5" / "runway-gen4.5"
// 两种写法归一到同一族；Grok 族行为不受影响。
func TestNormalizeAndLookupVideoModelPricesRunway(t *testing.T) {
	t.Parallel()
	norm := NormalizeVideoModelPrices(map[string]map[string]float64{
		"gen4.5":            {"720p": 0.02},
		"runway-gen4-turbo": {"720p": 0.01},
		"grok-imagine-video": {"480p": 0.05},
	})
	require.NotNil(t, norm)
	require.Contains(t, norm, VideoPriceFamilyRunwayGen45)
	require.Contains(t, norm, VideoPriceFamilyRunwayGen4Turbo)
	require.NotContains(t, norm, "gen4.5")

	p45 := LookupVideoModelPrice(norm, "gen4.5", "720p")
	require.NotNil(t, p45)
	require.InDelta(t, 0.02, *p45, 1e-9)
	// 已带前缀的写法命中同一族。
	p45Prefixed := LookupVideoModelPrice(norm, "runway-gen4.5", "720p")
	require.NotNil(t, p45Prefixed)
	require.InDelta(t, 0.02, *p45Prefixed, 1e-9)

	pTurbo := LookupVideoModelPrice(norm, "gen4_turbo", "720p")
	require.NotNil(t, pTurbo)
	require.InDelta(t, 0.01, *pTurbo, 1e-9)

	// 未配的分辨率档位不借用其他档位。
	require.Nil(t, LookupVideoModelPrice(norm, "gen4.5", "480p"))
	// Grok 族仍按原口径解析。
	pGrok := LookupVideoModelPrice(norm, "grok-imagine-video", "480p")
	require.NotNil(t, pGrok)
	require.InDelta(t, 0.05, *pGrok, 1e-9)
	require.Nil(t, LookupVideoModelPrice(norm, "unknown-model", "720p"))
}

// 补充 runway_test.go 未覆盖的情形：RunwayTaskKey 与 StableRunwayBillingRequestID
// 一致做幂等处理，已带 "runway:" 前缀的不再叠加（M1 修复：handler 层可能
// 已包过一次，叠加会使绑定键与 claim 键对不上）。
func TestRunwayTaskKeyDedupesPrefix(t *testing.T) {
	t.Parallel()
	require.Equal(t, "runway:abc123", RunwayTaskKey("runway:abc123"))
}

func TestStableRunwayBillingRequestID(t *testing.T) {
	t.Parallel()
	require.Equal(t, "runway:abc123", StableRunwayBillingRequestID("abc123"))
	// 幂等：已带前缀的不再叠加。
	require.Equal(t, "runway:abc123", StableRunwayBillingRequestID("runway:abc123"))
	require.Equal(t, "", StableRunwayBillingRequestID(""))
	require.Equal(t, "", StableRunwayBillingRequestID("   "))
}

func TestIsRunwayStatusBillable(t *testing.T) {
	t.Parallel()
	require.True(t, IsRunwayStatusBillable("succeeded", true))
	require.True(t, IsRunwayStatusBillable("Succeeded", true))
	require.False(t, IsRunwayStatusBillable("succeeded", false))
	require.False(t, IsRunwayStatusBillable("queued", true))
	require.False(t, IsRunwayStatusBillable("running", true))
	require.False(t, IsRunwayStatusBillable("failed", true))
	require.False(t, IsRunwayStatusBillable("cancelled", true))
	require.False(t, IsRunwayStatusBillable("", true))
}

func TestRunwayTaskBindingKey(t *testing.T) {
	t.Parallel()
	require.Equal(t, "7:9:runway:abc123", RunwayTaskBindingKey("abc123", 7, 9))
	require.Equal(t, "7:9:runway:abc123", RunwayTaskBindingKey("runway:abc123", 7, 9))
	require.Equal(t, "", RunwayTaskBindingKey("abc123", 0, 9))
	require.Equal(t, "", RunwayTaskBindingKey("abc123", 7, 0))
	require.Equal(t, "", RunwayTaskBindingKey("", 7, 9))

	require.Equal(t, "runway_task_binding:7:9:runway:abc123", RunwayTaskBindingRedisKey("abc123", 7, 9))
	require.Equal(t, "runway_billed:7:9:runway:abc123", RunwayBilledRedisKey("abc123", 7, 9))
	require.Equal(t, "", RunwayTaskBindingRedisKey("abc123", 0, 9))
	require.Equal(t, "", RunwayBilledRedisKey("abc123", 7, 0))
}

func TestRunwayTaskBindingMarshalRoundTrip(t *testing.T) {
	t.Parallel()
	binding := &RunwayTaskBinding{
		TaskKey:         RunwayTaskKey("abc123"),
		TaskID:          "abc123",
		AccountID:       11,
		UserID:          7,
		APIKeyID:        9,
		GroupID:         3,
		Model:           "gen4.5",
		BillingModel:    "gen4.5",
		UpstreamModel:   "gen4.5",
		DurationSeconds: 5,
		Resolution:      "720p",
		Ratio:           "9:16",
		CreatedAt:       RunwayTaskBindingCreatedAtNow(),
	}
	// 创建时未扣费。
	require.False(t, binding.Billed)

	payload, err := binding.Marshal()
	require.NoError(t, err)
	require.NotEmpty(t, payload)

	restored, err := ParseRunwayTaskBinding(payload)
	require.NoError(t, err)
	require.Equal(t, binding.TaskKey, restored.TaskKey)
	require.Equal(t, binding.AccountID, restored.AccountID)
	require.Equal(t, binding.UserID, restored.UserID)
	require.Equal(t, binding.APIKeyID, restored.APIKeyID)
	require.Equal(t, binding.GroupID, restored.GroupID)
	require.Equal(t, binding.Model, restored.Model)
	require.Equal(t, binding.DurationSeconds, restored.DurationSeconds)
	require.False(t, restored.Billed)

	// 模型快照 × 时长 = 应扣网站 credits。
	credits, ok := restored.Credits()
	require.True(t, ok)
	require.Equal(t, 60, credits)
}

func TestRunwayTaskBindingCreditsTurbo(t *testing.T) {
	t.Parallel()
	binding := &RunwayTaskBinding{
		TaskKey:         RunwayTaskKey("t1"),
		TaskID:          "t1",
		AccountID:       11,
		UserID:          7,
		APIKeyID:        9,
		Model:           "gen4_turbo",
		DurationSeconds: 5,
		CreatedAt:       RunwayTaskBindingCreatedAtNow(),
	}
	credits, ok := binding.Credits()
	require.True(t, ok)
	require.Equal(t, 25, credits)
}

func TestRunwayTaskBindingValidate(t *testing.T) {
	t.Parallel()
	valid := &RunwayTaskBinding{
		TaskKey:   RunwayTaskKey("abc123"),
		TaskID:    "abc123",
		AccountID: 11,
		UserID:    7,
		APIKeyID:  9,
		Model:     "gen4.5",
		CreatedAt: RunwayTaskBindingCreatedAtNow(),
	}
	require.NoError(t, valid.Validate())

	// 时长缺失不影响绑定有效性（扣费时以状态时长为准，皆无则不扣）。
	noDuration := *valid
	noDuration.DurationSeconds = 0
	require.NoError(t, noDuration.Validate())
	credits, ok := noDuration.Credits()
	require.False(t, ok)
	require.Equal(t, 0, credits)

	cases := map[string]func(b *RunwayTaskBinding){
		"missing task": func(b *RunwayTaskBinding) { b.TaskKey, b.TaskID = "", "" },
		"missing account": func(b *RunwayTaskBinding) { b.AccountID = 0 },
		"missing user": func(b *RunwayTaskBinding) { b.UserID = 0 },
		"missing api key": func(b *RunwayTaskBinding) { b.APIKeyID = 0 },
		"unknown model": func(b *RunwayTaskBinding) { b.Model, b.BillingModel = "nope", "" },
	}
	for name, mutate := range cases {
		b := *valid
		mutate(&b)
		require.Error(t, b.Validate(), name)
		require.Error(t, func() error { _, err := b.Marshal(); return err }(), name)
	}
	require.Error(t, (&RunwayTaskBinding{}).Validate())
	require.Error(t, func() error { _, err := ParseRunwayTaskBinding(nil); return err }())
	require.Error(t, func() error { _, err := ParseRunwayTaskBinding([]byte("{bad")); return err }())
}
