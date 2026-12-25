package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubWatchdogAdminService struct {
	AdminService
	accounts []Account
	users    []User
}

func (s *stubWatchdogAdminService) ListAccounts(_ context.Context, _, _ int, _, _, _, _ string, _ int64, _, _, _ string) ([]Account, int64, error) {
	return s.accounts, int64(len(s.accounts)), nil
}

func (s *stubWatchdogAdminService) GetAllProxies(_ context.Context) ([]Proxy, error) {
	return nil, nil
}

func (s *stubWatchdogAdminService) ListUsers(_ context.Context, _, _ int, _ UserListFilters, _, _ string) ([]User, int64, error) {
	return s.users, int64(len(s.users)), nil
}

type sentWatchdogEmail struct {
	To      string
	Subject string
	Body    string
}

type stubWatchdogEmailSender struct {
	mu             sync.Mutex
	smtpConfigured bool
	sent           []sentWatchdogEmail
}

func (s *stubWatchdogEmailSender) GetSMTPConfig(_ context.Context) (*SMTPConfig, error) {
	if !s.smtpConfigured {
		return nil, ErrEmailNotConfigured
	}
	return &SMTPConfig{Host: "smtp.test.local", Port: 587, From: "alert@test.local"}, nil
}

func (s *stubWatchdogEmailSender) SendEmail(_ context.Context, to, subject, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, sentWatchdogEmail{To: to, Subject: subject, Body: body})
	return nil
}

type stubWatchdogTrafficReader struct {
	matrix *ChannelMonitorV2Matrix
}

type watchdogMemorySettingRepo struct {
	SettingRepository
	mu     sync.Mutex
	values map[string]string
}

func (r *watchdogMemorySettingRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.values[key], nil
}

func (r *watchdogMemorySettingRepo) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.values[key] = value
	return nil
}

func (s *stubWatchdogTrafficReader) ParseFilter(rangeValue string, platforms, models []string, groupIDs []int64) (ChannelMonitorV2Filter, error) {
	return ChannelMonitorV2Filter{Range: rangeValue}, nil
}

func (s *stubWatchdogTrafficReader) Matrix(_ context.Context, _ ChannelMonitorV2Filter, _ ChannelMonitorV2GroupBy, _ bool) (*ChannelMonitorV2Matrix, error) {
	return s.matrix, nil
}

func TestUpstreamWatchdog_AlertsBelow85AndRecoversWithCooldown(t *testing.T) {
	gid := int64(10)
	traffic := &stubWatchdogTrafficReader{
		matrix: &ChannelMonitorV2Matrix{
			Items: []ChannelMonitorV2MatrixRow{
				{
					Platform:  PlatformOpenAI,
					GroupID:   &gid,
					GroupName: "OpenAI 主力池",
					Metrics: ChannelMonitorV2Metric{
						RequestCount:    20,
						SuccessRequests: 16, // 80.0% < 85%
						ErrorRequests:   4,
						SuccessRate:     0.80,
					},
				},
			},
		},
	}
	adminSvc := &stubWatchdogAdminService{
		users: []User{{ID: 1, Email: "ops-admin@example.com", Role: RoleAdmin, Status: StatusActive}},
	}
	mailer := &stubWatchdogEmailSender{smtpConfigured: true}

	currentTime := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	wd := NewUpstreamWatchdogService(adminSvc, nil, mailer, traffic, nil)
	wd.now = func() time.Time { return currentTime }

	// 1st evaluation: 80% < 85% -> must send 1 alert email to admin fallback email.
	status, err := wd.EvaluateOnce(context.Background())
	if err != nil {
		t.Fatalf("EvaluateOnce failed: %v", err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("expected 1 alert email, got %d", len(mailer.sent))
	}
	if mailer.sent[0].To != "ops-admin@example.com" || !strings.Contains(mailer.sent[0].Subject, "80.0%") {
		t.Fatalf("unexpected alert email: %+v", mailer.sent[0])
	}
	if status.AlertingCount != 1 {
		t.Fatalf("expected alerting_count=1, got %d", status.AlertingCount)
	}

	// 2nd evaluation 5 minutes later (within 30m cooldown): must NOT re-send.
	currentTime = currentTime.Add(5 * time.Minute)
	if _, err := wd.EvaluateOnce(context.Background()); err != nil {
		t.Fatalf("EvaluateOnce 2 failed: %v", err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("expected cooldown to suppress duplicate email, got %d emails", len(mailer.sent))
	}

	// 3rd evaluation: traffic recovers to 95% (>= 85%) -> must send 1 recovery email and clear alerting.
	currentTime = currentTime.Add(5 * time.Minute)
	traffic.matrix.Items[0].Metrics.SuccessRequests = 19
	traffic.matrix.Items[0].Metrics.ErrorRequests = 1
	traffic.matrix.Items[0].Metrics.SuccessRate = 0.95
	status, err = wd.EvaluateOnce(context.Background())
	if err != nil {
		t.Fatalf("EvaluateOnce 3 failed: %v", err)
	}
	if len(mailer.sent) != 2 {
		t.Fatalf("expected recovery email, got %d total emails", len(mailer.sent))
	}
	if !strings.Contains(mailer.sent[1].Subject, "恢复") || !strings.Contains(mailer.sent[1].Subject, "95.0%") {
		t.Fatalf("unexpected recovery email subject: %q", mailer.sent[1].Subject)
	}
	if status.AlertingCount != 0 {
		t.Fatalf("expected alerting_count=0 after recovery, got %d", status.AlertingCount)
	}
}

func TestUpstreamWatchdogPerAccountEmailSwitch(t *testing.T) {
	accounts := []Account{
		{ID: 1, Name: "muted-upstream", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Credentials: map[string]any{"api_key": "test-1"}},
		{ID: 2, Name: "enabled-upstream", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Credentials: map[string]any{"api_key": "test-2"}},
	}
	adminSvc := &stubWatchdogAdminService{
		accounts: accounts,
		users:    []User{{ID: 1, Email: "ops-admin@example.com", Role: RoleAdmin, Status: StatusActive}},
	}
	settingRepo := &watchdogMemorySettingRepo{values: map[string]string{}}
	settingService := NewSettingService(settingRepo, nil)
	mailer := &stubWatchdogEmailSender{smtpConfigured: true}
	groupID := int64(7)
	traffic := &stubWatchdogTrafficReader{matrix: &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{{
		Platform: PlatformOpenAI, GroupID: &groupID, GroupName: "shared-group",
		Metrics: ChannelMonitorV2Metric{RequestCount: 5, SuccessRequests: 4, ErrorRequests: 1, SuccessRate: 0.8},
	}}}}
	wd := NewUpstreamWatchdogService(adminSvc, settingService, mailer, traffic, nil)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	wd.now = func() time.Time { return now }
	for _, account := range accounts {
		for i := 0; i < 5; i++ {
			wd.recordProbePoint(account.ID, UpstreamProbePoint{CheckedAt: now.Add(time.Duration(i) * time.Second), OK: i < 4}, nil)
		}
	}

	cfg, err := wd.SetAccountEmailNotificationsEnabled(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("disable account email notifications: %v", err)
	}
	if len(cfg.EmailDisabledAccountIDs) != 1 || cfg.EmailDisabledAccountIDs[0] != 1 {
		t.Fatalf("unexpected disabled-account IDs: %+v", cfg.EmailDisabledAccountIDs)
	}
	legacyConfig := DefaultUpstreamWatchdogConfig()
	legacyConfig.EmailDisabledAccountIDs = nil // Simulate a browser with the old config shape.
	if _, err := wd.UpdateConfig(context.Background(), legacyConfig); err != nil {
		t.Fatalf("save legacy config shape: %v", err)
	}
	if got := wd.GetConfig(context.Background()).EmailDisabledAccountIDs; len(got) != 1 || got[0] != 1 {
		t.Fatalf("unrelated config save cleared account switch: %+v", got)
	}
	status, err := wd.EvaluateOnce(context.Background())
	if err != nil {
		t.Fatalf("evaluate disabled account probe: %v", err)
	}
	if len(mailer.sent) != 2 {
		t.Fatalf("disabled account switch should still allow the aggregated traffic email and another account email: %+v", mailer.sent)
	}
	var enabledAccountEmail, trafficEmail bool
	for _, sent := range mailer.sent {
		enabledAccountEmail = enabledAccountEmail || strings.Contains(sent.Subject, "enabled-upstream")
		trafficEmail = trafficEmail || strings.Contains(sent.Subject, "shared-group")
	}
	if !enabledAccountEmail || !trafficEmail {
		t.Fatalf("per-account switch did not isolate email delivery: %+v", mailer.sent)
	}
	if len(status.Events) != 3 {
		t.Fatalf("expected both account alerts and the traffic alert to be retained, got %+v", status.Events)
	}
	for _, account := range status.Accounts {
		wantEnabled := account.AccountID != 1
		if account.EmailNotificationsEnabled != wantEnabled || !account.Alerting {
			t.Fatalf("unexpected account alert settings: %+v", account)
		}
	}
	var suppressedEventFound bool
	for _, event := range status.Events {
		if event.TargetKey == "probe:1" {
			suppressedEventFound = !event.EmailSent && len(event.Recipients) == 0 && strings.Contains(event.EmailError, "已关闭")
		}
	}
	if !suppressedEventFound {
		t.Fatalf("expected a locally recorded suppressed email event: %+v", status.Events)
	}

	if _, err := wd.SetAccountEmailNotificationsEnabled(context.Background(), 1, true); err != nil {
		t.Fatalf("re-enable account email notifications: %v", err)
	}
	status, err = wd.EvaluateOnce(context.Background())
	if err != nil {
		t.Fatalf("evaluate account after re-enable: %v", err)
	}
	mutedEmailFound := false
	for _, sent := range mailer.sent {
		mutedEmailFound = mutedEmailFound || strings.Contains(sent.Subject, "muted-upstream")
	}
	if len(mailer.sent) != 3 || !mutedEmailFound {
		t.Fatalf("re-enabled account did not receive a fresh alert: %+v", mailer.sent)
	}
	if len(status.Config.EmailDisabledAccountIDs) != 0 {
		t.Fatalf("re-enabled account remained disabled in persisted config: %+v", status.Config.EmailDisabledAccountIDs)
	}
	if _, err := wd.SetAccountEmailNotificationsEnabled(context.Background(), 99, false); err == nil {
		t.Fatal("expected unknown account ID to be rejected")
	}
}

func TestNormalizeUpstreamWatchdogConfigPreservesUniqueDisabledAccountIDs(t *testing.T) {
	cfg := DefaultUpstreamWatchdogConfig()
	cfg.EmailDisabledAccountIDs = []int64{8, 3, 8}
	normalized, err := NormalizeUpstreamWatchdogConfig(cfg)
	if err != nil {
		t.Fatalf("normalize account switches: %v", err)
	}
	if len(normalized.EmailDisabledAccountIDs) != 2 || normalized.EmailDisabledAccountIDs[0] != 8 || normalized.EmailDisabledAccountIDs[1] != 3 {
		t.Fatalf("normalizer changed or duplicated account switches: %+v", normalized.EmailDisabledAccountIDs)
	}
	cfg.EmailDisabledAccountIDs = []int64{0}
	if _, err := NormalizeUpstreamWatchdogConfig(cfg); err == nil {
		t.Fatal("expected non-positive account ID to be rejected")
	}
}

func TestUpstreamWatchdog_ProbeAccountAndPublicSanitization(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-secret-probe-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.2"}]}`))
	}))
	defer srv.Close()

	adminSvc := &stubWatchdogAdminService{
		accounts: []Account{
			{
				ID:          11,
				Name:        "Secret-Upstream-Pool-A",
				Platform:    PlatformOpenAI,
				Type:        AccountTypeAPIKey,
				Status:      StatusActive,
				Schedulable: true,
				Credentials: map[string]any{
					"api_key":  "sk-secret-probe-key",
					"base_url": srv.URL,
				},
				Groups: []*Group{{ID: 4, Name: "OpenAI 公共通道"}},
			},
		},
	}

	wd := NewUpstreamWatchdogService(adminSvc, nil, &stubWatchdogEmailSender{}, nil, nil)
	statuses, err := wd.ProbeAccounts(context.Background(), 0)
	if err != nil {
		t.Fatalf("ProbeAccounts failed: %v", err)
	}
	if len(statuses) != 1 || statuses[0].ProbeStatus != "ok" || statuses[0].ProbeTotalCount != 1 {
		t.Fatalf("unexpected probe status: %+v", statuses)
	}

	// Verify public group probe summary contains group status/latency but omits secret account name.
	publicProbes, err := wd.GetPublicGroupProbes(context.Background(), []int64{4}, true)
	if err != nil {
		t.Fatalf("GetPublicGroupProbes failed: %v", err)
	}
	if len(publicProbes) != 1 || publicProbes[0].Status != "operational" || publicProbes[0].GroupName != "OpenAI 公共通道" {
		t.Fatalf("unexpected public probes: %+v", publicProbes)
	}
	if publicProbes[0].SuccessRate == nil || *publicProbes[0].SuccessRate != 100 {
		t.Fatalf("expected 100%% success rate, got %+v", publicProbes[0].SuccessRate)
	}
}
