package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// fakeRunwayAdapter 是测试用 Adapter：返回固定任务，不触网、不花 credits。
type fakeRunwayAdapter struct {
	task RunwayTask
}

func (f *fakeRunwayAdapter) CreateTask(ctx context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error) {
	return f.task, nil
}

func (f *fakeRunwayAdapter) GetTask(ctx context.Context, session RunwaySession, taskID string) (RunwayTask, error) {
	return f.task, nil
}

func (f *fakeRunwayAdapter) DeleteTask(ctx context.Context, session RunwaySession, taskID string) error {
	return nil
}

func (f *fakeRunwayAdapter) GetCredits(ctx context.Context, session RunwaySession) (int, error) {
	return 6906, nil
}

func TestRunwayCreditsFor(t *testing.T) {
	cases := []struct {
		model    string
		duration int
		want     int
	}{
		{RunwayModelGen4Turbo, 5, 25},
		{RunwayModelGen4Turbo, 10, 50},
		{RunwayModelGen45, 5, 60},
		{RunwayModelGen45, 10, 120},
		{RunwayModelGen4, 5, 60},
		{"unknown-model", 5, -1},
		{RunwayModelGen45, 0, -1},
		{RunwayModelGen45, 11, -1},
	}
	for _, tc := range cases {
		if got := RunwayCreditsFor(tc.model, tc.duration); got != tc.want {
			t.Errorf("RunwayCreditsFor(%q, %d) = %d, want %d", tc.model, tc.duration, got, tc.want)
		}
	}
}

func TestRunwayTaskKey(t *testing.T) {
	if got := RunwayTaskKey("abc123"); got != "runway:abc123" {
		t.Errorf("RunwayTaskKey = %q", got)
	}
	if got := RunwayTaskKey("  abc123 "); got != "runway:abc123" {
		t.Errorf("RunwayTaskKey trims space: %q", got)
	}
}

func TestParseRunwayRequest(t *testing.T) {
	req, err := ParseRunwayRequest([]byte(`{"model":"gen4_turbo","prompt_text":"海浪拍打沙滩","duration":5,"ratio":"9:16"}`))
	if err != nil {
		t.Fatalf("ParseRunwayRequest: %v", err)
	}
	if req.Model != "gen4_turbo" || req.Prompt != "海浪拍打沙滩" || req.DurationSeconds != 5 || req.Ratio != "9:16" {
		t.Errorf("unexpected request: %+v", req)
	}
	// 默认时长 5 秒。
	req, err = ParseRunwayRequest([]byte(`{"model":"gen4.5","prompt":"a cat"}`))
	if err != nil || req.DurationSeconds != 5 {
		t.Errorf("default duration: req=%+v err=%v", req, err)
	}
	// 图生：image 字段。
	req, err = ParseRunwayRequest([]byte(`{"model":"gen4.5","prompt_text":"x","image":"https://example.com/first.jpg"}`))
	if err != nil || req.ImageURL != "https://example.com/first.jpg" {
		t.Errorf("image url: req=%+v err=%v", req, err)
	}
	// 非法模型与时长必须拒绝。
	if _, err := ParseRunwayRequest([]byte(`{"model":"nope","prompt_text":"x"}`)); err == nil {
		t.Error("unknown model should fail")
	}
	if _, err := ParseRunwayRequest([]byte(`{"model":"gen4.5","prompt_text":"x","duration":30}`)); err == nil {
		t.Error("duration 30 should fail")
	}
}

func TestUnverifiedRunwayAdapterFailsClosed(t *testing.T) {
	a := NewUnverifiedRunwayAdapter()
	if _, err := a.CreateTask(context.Background(), RunwaySession{}, RunwayCreateRequest{}); !errors.Is(err, ErrRunwayWebAPINotVerified) {
		t.Errorf("expected ErrRunwayWebAPINotVerified, got %v", err)
	}
}

func TestCanonicalRunwayVideoPriceFamily(t *testing.T) {
	if got := CanonicalRunwayVideoPriceFamily("gen4.5"); got != VideoPriceFamilyRunwayGen45 {
		t.Errorf("gen4.5 family = %q", got)
	}
	if got := CanonicalRunwayVideoPriceFamily("gen4_turbo"); got != VideoPriceFamilyRunwayGen4Turbo {
		t.Errorf("gen4_turbo family = %q", got)
	}
	if got := CanonicalRunwayVideoPriceFamily("nope"); got != "" {
		t.Errorf("unknown family = %q", got)
	}
}

func TestForwardRunwayWithFakeAdapter(t *testing.T) {
	old := defaultRunwayAdapter
	defer func() { defaultRunwayAdapter = old }()
	SetRunwayAdapter(&fakeRunwayAdapter{task: RunwayTask{
		ID: "task-1", Status: "succeeded", Model: "gen4_turbo",
		DurationSeconds: 5, VideoURL: "https://example.com/video.mp4",
	}})

	gin.SetMode(gin.TestMode)
	svc := &OpenAIGatewayService{}
	account := &Account{
		Platform: PlatformRunway,
		Type:     AccountTypeSession,
		Credentials: map[string]any{
			"access_token":        "PLACEHOLDER_ACCESS_TOKEN",
			"openai_capabilities": []string{"runway"},
		},
	}
	if !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityRunway) {
		t.Fatal("runway session account should support the runway capability")
	}
	// Create：不扣费，只返回任务键。
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	result, err := svc.ForwardRunway(context.Background(), c, account, RunwayEndpointCreate,
		"", []byte(`{"model":"gen4_turbo","prompt_text":"海浪","duration":5}`))
	if err != nil {
		t.Fatalf("ForwardRunway create: %v", err)
	}
	if result.ResponseID != "runway:task-1" {
		t.Errorf("create ResponseID = %q", result.ResponseID)
	}
	// Status：succeeded + video_url → VideoCount=1，credits=25（5 秒 Turbo）。
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	result, err = svc.ForwardRunway(context.Background(), c, account, RunwayEndpointStatus,
		"runway:task-1", nil)
	if err != nil {
		t.Fatalf("ForwardRunway status: %v", err)
	}
	if result.VideoCount != 1 || result.Usage.OutputTokens != 25 {
		t.Errorf("status billing: VideoCount=%d OutputTokens=%d, want 1 and 25",
			result.VideoCount, result.Usage.OutputTokens)
	}
}
