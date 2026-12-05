// Runway 计费与任务绑定（M2，户部）。
//
// 本文件只放与“钱和归属”有关的纯逻辑：任务绑定结构、Redis 键设计、
// 去重谓词、计费口径。转发与 Adapter 在 runway.go，HTTP 入口与首次扣费
// 声明在 handler/runway.go（prepareRunwayCompletionBilling）。
//
// 数据流（创建→轮询→成功扣费→去重→隔离），每一步的落地位置：
//
//	创建 POST /v1/text_to_video | /v1/image_to_video
//	  → handler/runway.go RunwayTasks（仅 Runway / composite 分组）
//	  → handler/grok_media.go handleGrokMedia：选会话型 Runway 账号
//	    （account.go SupportsOpenAIEndpointCapability，capability=runway）
//	  → service/runway.go ForwardRunway(RunwayEndpointCreate)：调 Adapter
//	    创建任务，ResponseID = RunwayTaskKey(task.ID) = "runway:<id>"
//	  → handleGrokMedia 创建成功后（isGrokVideoCreateEndpoint 含 Runway）：
//	    (a) BindGrokMediaVideoRequestAccount：任务→账号绑定，TTL ≥ 24h
//	        （grok_media.go:307，复用 sticky session 绑定）
//	    (b) StoreGrokVideoPendingBilling：创建时模型快照
//	        （GrokVideoPendingBilling，grok_media.go:453，TTL 24h）
//	    创建不扣费（shouldRecordGrokMediaUsage 对创建端点返回 false）。
//
//	轮询 GET /v1/tasks/:task_id（内容下载同路，RunwayEndpointContent）
//	  → RunwayTasks 把 :task_id 包成 RunwayTaskKey 后进 handleGrokMedia
//	  → 绑定缺失（非本人 / 非本 Key / 非本分组创建）直接 404
//	    （grok_media.go:196 ResolveGrokMediaVideoRequestAccount，
//	     sessionHash = GrokMediaVideoRequestSessionHash(requestID, userID, apiKeyID)）
//	  → ForwardRunway(RunwayEndpointStatus)：仅当上游状态 succeeded 且
//	    有 video_url 时置 VideoCount=1，并把网站 credits 数
//	    （RunwayCreditsFor，runway.go）写进 Usage.OutputTokens；
//	    queued / running / failed / cancelled 不置 VideoCount、不扣费。
//	  → prepareRunwayCompletionBilling（handler/runway.go:58）：
//	    Load pending 快照（缺失则 fail-closed、不扣费）→
//	    ClaimGrokVideoBilling（Redis SetNX，48h，首次成功才返回 true）→
//	    合并 pending 的模型快照 → recordGrokMediaUsage → RecordUsage →
//	    calculateOpenAIVideoCost → BillingService.CalculateVideoCost
//	    （按 VideoCount × 时长秒 × 分组每秒单价；单价经
//	    LookupVideoModelPrice 按 runway-* 计费族解析，见 video_billing.go）。
//	    重复轮询：claim 已存在 → 返回 nil，不再记账；用量去重另有
//	    usage_logs 对稳定 RequestID 的持久化去重。
//	  → 只用回调而不查询的任务不会自动结算；不后台轮询。
//
//	删除 DELETE /v1/tasks/:task_id
//	  → 同样先过绑定解析（非本人创建 → 404），再调 Adapter 删除；
//	    删除遵循上游语义，不自动退款。
//
//	不开放任务列表：无 list 端点，防止共享会话账号的任务泄露给其他用户。
//
// Redis 键设计：当前实现复用 Grok 视频的两个缓存方法（键里已含
// "runway:<id>"，天然与 grok/seedance 任务隔离）：
//   - 待结算快照：grok_video_pending:<userID>:<apiKeyID>:runway:<id>
//     （gateway_cache.go grokVideoPendingBillingPrefix，TTL 24h）
//   - 已扣费 claim：grok_video_billed:<userID>:<apiKeyID>:runway:<id>
//     （gateway_cache.go grokVideoBilledPrefix，SetNX，TTL 48h）
//
// 本文件另给出 Runway 专用的键前缀（RunwayTaskBindingKeyPrefix /
// RunwayBilledKeyPrefix）与完整键构造器，供后续把 Runway 绑定从 Grok
// 缓存方法拆为独立 GatewayCache 方法时直接使用；拆分前不要混用两套键，
// 否则 claim 与快照会对不上。见 M2 文档 ~/workspace/runway-sub2api/M2-billing-and-tasks.md。
package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Runway 任务绑定在 Redis 的 TTL：与 Grok 视频待结算快照一致（24h），
// 须覆盖“创建→出片（1–5 分钟）→用户轮询到 succeeded”的全程；
// 已扣费 claim 保留 48h，覆盖跨天重复轮询的去重窗口。
const (
	RunwayTaskBindingTTL = 24 * time.Hour
	RunwayBilledClaimTTL = 48 * time.Hour
)

// Runway 专用的 Redis 键前缀（目标设计；当前实现复用 Grok 前缀，见文件头）。
const (
	RunwayTaskBindingKeyPrefix = "runway_task_binding:"
	RunwayBilledKeyPrefix      = "runway_billed:"
)

// RunwayTaskBinding 是 Runway 任务创建时的归属与计费快照。
// 持久化形态为 JSON；Billed 只是记录位，不是原子去重依据——
// 真正的“只扣一次”由 Redis SetNX claim（ClaimGrokVideoBilling）与
// usage_logs 对稳定 RequestID 的去重共同保证，Billed 位只用于排障与对账。
type RunwayTaskBinding struct {
	// TaskKey 是网关内唯一任务键，"runway:<上游任务 id>"。
	TaskKey string `json:"task_key"`
	// TaskID 是上游原始任务 id（不含前缀）。
	TaskID string `json:"task_id,omitempty"`
	// AccountID 是创建时绑定的 Runway 会话账号；轮询/删除必须回到同一账号。
	AccountID int64 `json:"account_id"`
	// UserID / APIKeyID 是任务属主；键与解析都以二者界定，跨用户、跨 Key 不可见。
	UserID   int64 `json:"user_id"`
	APIKeyID int64 `json:"api_key_id"`
	// GroupID 是创建时的分组 id（0 表示未记录）；查询/删除须同一分组。
	GroupID int64 `json:"group_id,omitempty"`
	// Model / BillingModel / UpstreamModel 是创建时的模型快照：
	// Model 为下游公开名，BillingModel 为计费口径名，UpstreamModel 为
	// 账号映射后的上游名。轮询响应不带模型时以此为准。
	Model         string `json:"model"`
	BillingModel  string `json:"billing_model,omitempty"`
	UpstreamModel string `json:"upstream_model,omitempty"`
	// DurationSeconds 是创建时请求的时长（秒）；状态返回 video.duration
	// 时以状态值为准，否则以此为准。0 表示创建时未记录。
	DurationSeconds int `json:"duration_seconds,omitempty"`
	// Resolution / Ratio 是创建时的分辨率与画幅快照（网站无分辨率分档
	// 定价时仅作记录与对账用）。
	Resolution string `json:"resolution,omitempty"`
	Ratio      string `json:"ratio,omitempty"`
	// CreatedAt 是网关接受创建的时刻（RFC3339Nano UTC），用于 duration_ms
	// 的端到端计时（创建接受 → 首次发现 succeeded）。
	CreatedAt string `json:"created_at,omitempty"`
	// Billed 为 true 表示已完成一次扣费记账（记录位，见结构注释）。
	Billed bool `json:"billed,omitempty"`
}

// RunwayTaskBindingCreatedAtNow 返回创建接受时刻（RFC3339Nano UTC）。
func RunwayTaskBindingCreatedAtNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// Validate 检查绑定必填项。时长不校验：创建时可能尚未确定，
// 扣费时以状态 video.duration 为准；两者皆无则 fail-closed、不扣费。
func (b *RunwayTaskBinding) Validate() error {
	if b == nil {
		return fmt.Errorf("runway task binding is nil")
	}
	if strings.TrimSpace(b.TaskKey) == "" || strings.TrimSpace(b.TaskID) == "" {
		return fmt.Errorf("runway task binding missing task id")
	}
	if b.AccountID <= 0 {
		return fmt.Errorf("runway task binding missing account")
	}
	if b.UserID <= 0 || b.APIKeyID <= 0 {
		return fmt.Errorf("runway task binding missing owner")
	}
	if CanonicalRunwayVideoPriceFamily(firstNonEmpty(b.BillingModel, b.Model)) == "" {
		return fmt.Errorf("runway task binding has unknown model")
	}
	return nil
}

// Marshal 序列化绑定（写 Redis 前校验）。
func (b *RunwayTaskBinding) Marshal() ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(b)
}

// ParseRunwayTaskBinding 反序列化绑定（读 Redis 后校验）。
func ParseRunwayTaskBinding(payload []byte) (*RunwayTaskBinding, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("runway task binding payload is empty")
	}
	var b RunwayTaskBinding
	if err := json.Unmarshal(payload, &b); err != nil {
		return nil, err
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return &b, nil
}

// Credits 返回任务成功时应消耗的网站 credits 数（费率 × 时长秒）。
// 模型未知或时长非法时返回 false，调用方必须 fail-closed、不扣费。
// 注意：费率取自 runway.go 的 RunwayCreditsFor；其中 Seedance 2.5 的
// 720p 档（30/s）已由 M0 实核，1080p 档（68/s）仅为 UI 报价、未实测，
// Gen-4.5/Gen-4（12/s）与 Turbo（5/s）亦未实核（见 M2 文档），
// 未实核的档位不得把 credits 数当作已核实的账。
func (b *RunwayTaskBinding) Credits() (int, bool) {
	if b == nil {
		return 0, false
	}
	credits := RunwayCreditsFor(firstNonEmpty(b.BillingModel, b.Model), b.DurationSeconds)
	if credits < 0 {
		return 0, false
	}
	return credits, true
}

// RunwayTaskBindingKey 构造归属限定的复合键，与
// grokVideoPendingBillingKey（grok_media.go）同形：
// "<userID>:<apiKeyID>:<taskKey>"。任一入参非法返回 ""。
// 同一任务在不同用户 / 不同 Key 下键不同，天然隔离。
func RunwayTaskBindingKey(taskKey string, userID, apiKeyID int64) string {
	taskKey = StableRunwayBillingRequestID(taskKey)
	if taskKey == "" || userID <= 0 || apiKeyID <= 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d:%s", userID, apiKeyID, taskKey)
}

// RunwayTaskBindingRedisKey 返回专用的待结算快照完整 Redis 键。
func RunwayTaskBindingRedisKey(taskKey string, userID, apiKeyID int64) string {
	key := RunwayTaskBindingKey(taskKey, userID, apiKeyID)
	if key == "" {
		return ""
	}
	return RunwayTaskBindingKeyPrefix + key
}

// RunwayBilledRedisKey 返回专用的已扣费 claim 完整 Redis 键（SetNX 用）。
func RunwayBilledRedisKey(taskKey string, userID, apiKeyID int64) string {
	key := RunwayTaskBindingKey(taskKey, userID, apiKeyID)
	if key == "" {
		return ""
	}
	return RunwayBilledKeyPrefix + key
}

// IsRunwayStatusBillable 判定一次轮询结果是否可扣费：
// 仅当上游状态为 succeeded 且拿到了成片 URL。queued / running /
// failed / cancelled 一律不扣费。
// 状态词表取自方案状态机（queued/running/succeeded/failed/cancelled），
// M0 抓包确认上游实际状态字符串后须复核此处。
func IsRunwayStatusBillable(status string, hasVideoURL bool) bool {
	return strings.EqualFold(strings.TrimSpace(status), "succeeded") && hasVideoURL
}

// StableRunwayBillingRequestID 是 Runway 任务的稳定用量去重键，
// 直接取任务键本身（"runway:<id>"，幂等：已带前缀的不再叠加）。
// handler/runway.go 的 prepareRunwayCompletionBilling 已统一用本函数；
// claim 与用量去重必须用同一把键，不得混用 "grok-video:runway:<id>"。
func StableRunwayBillingRequestID(taskKey string) string {
	taskKey = strings.TrimSpace(taskKey)
	if taskKey == "" {
		return ""
	}
	if strings.HasPrefix(taskKey, "runway:") {
		return taskKey
	}
	return "runway:" + taskKey
}
