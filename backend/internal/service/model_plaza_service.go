package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const defaultPublicVideoPricingCacheTTL = 30 * time.Second

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	InputPrice         *float64
	OutputPrice        *float64
	CacheWritePrice    *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice  *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice *float64 // OpenAI 12h cache-write price
	CacheReadPrice     *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name            string
	Platform        string
	Pricing         *ChannelModelPricing
	OfficialPricing *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing *TimePricingSchedule
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	I18n               GroupI18n
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频独立倍率与图片独立倍率分别配置，开启时覆盖分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// ModelPlazaService 聚合模型广场数据。
//
// 模型枚举来自渠道配置；token 模型的展示单价与阶梯由 BillingService 的阶梯表
// 查询给出（与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo       ChannelRepository
	groupRepo         GroupRepository
	pricingService    *PricingService
	billingService    *BillingService
	resolver          *ModelPricingResolver
	runwayAutoPricing *RunwayAutoPricingService

	publicVideoPricingTTL    time.Duration
	publicVideoPricingMu     sync.RWMutex
	publicVideoPricingCache  map[string]map[string]float64
	publicVideoPricingExpiry time.Time
	publicVideoPricingSF     singleflight.Group
}

// SetRunwayAutoPricingService attaches the zero-multiplier Runway auto-cost pricing service
// and wires automatic cache invalidation for public video pricing.
func (s *ModelPlazaService) SetRunwayAutoPricingService(svc *RunwayAutoPricingService) {
	if s == nil {
		return
	}
	s.runwayAutoPricing = svc
	if svc != nil {
		svc.RegisterInvalidateCallback(s.InvalidatePublicVideoPricingCache)
	}
}

// InvalidatePublicVideoPricingCache clears the cached public video pricing catalog immediately.
func (s *ModelPlazaService) InvalidatePublicVideoPricingCache() {
	if s == nil {
		return
	}
	s.publicVideoPricingMu.Lock()
	s.publicVideoPricingCache = nil
	s.publicVideoPricingExpiry = time.Time{}
	s.publicVideoPricingMu.Unlock()
}

func (s *ModelPlazaService) resolveRunwaySnapshot(ctx context.Context, g *Group) RunwayGroupPricingSnapshot {
	if s != nil && s.runwayAutoPricing != nil {
		return s.runwayAutoPricing.ResolveGroupPricing(ctx, g)
	}
	return DefaultRunwayGroupPricingSnapshot(g)
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		pricingService: pricingService,
		billingService: billingService,
		resolver:       resolver,
	}
}

// ListGroups 返回模型广场数据：每个活跃分组附带其可用模型与定价。
//
// 模型枚举口径与 ListAvailable 一致（Active 渠道、SupportedModels ∪ 全局定价回落、
// 平台隔离），仅把顶层从渠道换成分组：
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 同分组同名模型「先见者胜」，仅当已存条目无定价而新条目有定价时升级替换；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		rateMult := g.RateMultiplier
		videoIndep := g.VideoRateIndependent
		videoMult := g.VideoRateMultiplier
		if g.Platform == PlatformRunway {
			// Runway 视频定价恒为一口价（1.0x，无文本/用户倍率叠加）。
			rateMult = 1
			videoIndep = true
			videoMult = 1
		}
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            rateMult,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      videoIndep,
			VideoRateMultiplier:       videoMult,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// modelIdx[groupID][platform+modelName] = index into byGroup[groupID].Models
	modelIdx := make(map[int64]map[modelKey]int, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			idx := modelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				modelIdx[gid] = idx
			}
			for j := range supported {
				m := supported[j]
				if pg.Platform == PlatformComposite {
					if !isConcreteRequestPlatform(m.Platform) {
						continue
					}
				} else if m.Platform != pg.Platform {
					continue
				}
				key := modelKey{platform: m.Platform, name: m.Name}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if pg.Models[at].Pricing == nil && m.Pricing != nil {
						pg.Models[at].Pricing = m.Pricing
					}
					continue
				}
				idx[key] = len(pg.Models)
				pg.Models = append(pg.Models, PlazaModel{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  m.Pricing,
				})
			}
		}
	}

	// 补充视频模型（Runway 41 个自动成本核算/特价覆写模型 + Grok 视频模型），
	// 使模型广场完整展示视频按秒分辨率分档一口价，哪怕 Runway 分组未手工填写静态单价表也能即刻展示。
	for _, gid := range order {
		g := groupEnt[gid]
		pg := byGroup[gid]
		if g == nil || pg == nil {
			continue
		}
		isRunway := g.Platform == PlatformRunway
		isComposite := g.Platform == PlatformComposite
		isGrok := g.Platform == PlatformGrok
		if !isRunway && !isComposite && !isGrok {
			continue
		}
		idx := modelIdx[gid]
		if idx == nil {
			idx = make(map[modelKey]int)
			modelIdx[gid] = idx
		}
		allowlistOn := g.ModelAllowlistEnabled()
		upsertVideoModel := func(platform, modelID string, intervals []PricingInterval) {
			if len(intervals) == 0 {
				return
			}
			pricing := &ChannelModelPricing{
				BillingMode: BillingModeVideo,
				Intervals:   intervals,
			}
			key := modelKey{platform: platform, name: modelID}
			if at, seen := idx[key]; seen {
				pg.Models[at].Pricing = pricing
				return
			}
			idx[key] = len(pg.Models)
			pg.Models = append(pg.Models, PlazaModel{
				Name:     modelID,
				Platform: platform,
				Pricing:  pricing,
			})
		}

		if isRunway || isComposite {
			snap := s.resolveRunwaySnapshot(ctx, g)
			shouldExposeRunway := isRunway || CountRunwayOverrideModels(g.VideoModelPrices) > 0 || snap.TotalRunwayAccountCount > 0
			if shouldExposeRunway {
				normGroup := *g
				normGroup.VideoModelPrices = NormalizeVideoModelPrices(g.VideoModelPrices)
				for _, spec := range AllRunwayModelSpecs() {
					if allowlistOn && !g.ModelAllowlist.Allows(spec.ID) {
						continue
					}
					perSec, _ := ResolveRunwayModelPricingWithSnapshot(spec, &normGroup, &snap)
					if len(perSec) == 0 {
						continue
					}
					intervals := make([]PricingInterval, 0, len(spec.Resolutions))
					for i, res := range spec.Resolutions {
						v, exists := perSec[res]
						if !exists || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
							continue
						}
						val := v
						intervals = append(intervals, PricingInterval{
							TierLabel:       res,
							PerRequestPrice: &val,
							SortOrder:       i,
						})
					}
					upsertVideoModel(PlatformRunway, spec.ID, intervals)
				}
			}
		}

		if (isGrok || isComposite) && len(g.VideoModelPrices) > 0 {
			normPrices := NormalizeVideoModelPrices(g.VideoModelPrices)
			for _, grokModel := range []string{VideoPriceFamilyGrokImagineVideo, VideoPriceFamilyGrokImagineVideo15} {
				if allowlistOn && !g.ModelAllowlist.Allows(grokModel) {
					continue
				}
				tierMap, ok := normPrices[grokModel]
				if !ok || len(tierMap) == 0 {
					continue
				}
				intervals := make([]PricingInterval, 0, 3)
				for i, res := range []string{VideoBillingResolution480P, VideoBillingResolution720P, VideoBillingResolution1080P} {
					p, exists := tierMap[res]
					if !exists || p < 0 || math.IsNaN(p) || math.IsInf(p, 0) {
						continue
					}
					v := p
					intervals = append(intervals, PricingInterval{
						TierLabel:       res,
						PerRequestPrice: &v,
						SortOrder:       i,
					})
				}
				upsertVideoModel(PlatformGrok, grokModel, intervals)
			}
		}
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			if pg.Models[i].Name != pg.Models[j].Name {
				return pg.Models[i].Name < pg.Models[j].Name
			}
			return pg.Models[i].Platform < pg.Models[j].Platform
		})
		g := groupEnt[gid]
		for j := range pg.Models {
			s.fillDisplayPricing(ctx, &pg.Models[j], g)
			pg.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, pg.Models[j].Name, officialMemo)
		}
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// ListPublicVideoPricing 返回所有公开（非专属）、活跃余额分组的视频模型最低生效按秒单价（USD/s），
// 供公开开发文档（/docs、/api/v1/docs/catalog、/llms.txt）实时展示，绝不泄露专属分组定价。
// 内置短 TTL（默认 30s）内存缓存与 singleflight 防并发穿透，避免公开文档请求放大 DB 负载。
func (s *ModelPlazaService) ListPublicVideoPricing(ctx context.Context) map[string]map[string]float64 {
	if s == nil || s.groupRepo == nil {
		return nil
	}
	now := time.Now()
	s.publicVideoPricingMu.RLock()
	if !s.publicVideoPricingExpiry.IsZero() && now.Before(s.publicVideoPricingExpiry) {
		cached := clonePublicVideoPricingMap(s.publicVideoPricingCache)
		s.publicVideoPricingMu.RUnlock()
		return cached
	}
	s.publicVideoPricingMu.RUnlock()

	val, _, _ := s.publicVideoPricingSF.Do("public_video_pricing", func() (any, error) {
		nowInner := time.Now()
		s.publicVideoPricingMu.RLock()
		if !s.publicVideoPricingExpiry.IsZero() && nowInner.Before(s.publicVideoPricingExpiry) {
			cached := clonePublicVideoPricingMap(s.publicVideoPricingCache)
			s.publicVideoPricingMu.RUnlock()
			return cached, nil
		}
		stale := clonePublicVideoPricingMap(s.publicVideoPricingCache)
		s.publicVideoPricingMu.RUnlock()

		baseCtx := context.Background()
		if ctx != nil {
			baseCtx = context.WithoutCancel(ctx)
		}
		queryCtx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
		defer cancel()

		groups, err := s.groupRepo.ListActive(queryCtx)
		if err != nil {
			// 查询失败时不写入空缓存，若存在历史快照则短暂兜底返回。
			return stale, nil
		}
		result := s.computePublicVideoPricing(queryCtx, groups)
		ttl := s.publicVideoPricingTTL
		if ttl <= 0 {
			ttl = defaultPublicVideoPricingCacheTTL
		}
		s.publicVideoPricingMu.Lock()
		s.publicVideoPricingCache = result
		s.publicVideoPricingExpiry = time.Now().Add(ttl)
		s.publicVideoPricingMu.Unlock()
		return clonePublicVideoPricingMap(result), nil
	})
	if res, ok := val.(map[string]map[string]float64); ok {
		return res
	}
	return nil
}

func (s *ModelPlazaService) computePublicVideoPricing(ctx context.Context, groups []Group) map[string]map[string]float64 {
	if len(groups) == 0 {
		return nil
	}
	specs := AllRunwayModelSpecs()
	result := make(map[string]map[string]float64)
	for i := range groups {
		g := &groups[i]
		if g.IsExclusive || g.IsSubscriptionType() {
			continue
		}
		if g.Platform != PlatformRunway && g.Platform != PlatformComposite {
			continue
		}
		snap := s.resolveRunwaySnapshot(ctx, g)
		if g.Platform == PlatformComposite && CountRunwayOverrideModels(g.VideoModelPrices) == 0 && snap.TotalRunwayAccountCount == 0 {
			continue
		}
		normGroup := *g
		normGroup.VideoModelPrices = NormalizeVideoModelPrices(g.VideoModelPrices)
		allowlistOn := normGroup.ModelAllowlistEnabled()
		for _, spec := range specs {
			if allowlistOn && !normGroup.ModelAllowlist.Allows(spec.ID) {
				continue
			}
			effMap, _ := ResolveRunwayModelPricingWithSnapshot(spec, &normGroup, &snap)
			if len(effMap) == 0 {
				continue
			}
			dst := result[spec.ID]
			if dst == nil {
				dst = make(map[string]float64, len(effMap))
				result[spec.ID] = dst
			}
			for res, price := range effMap {
				if existing, ok := dst[res]; !ok || price < existing {
					dst[res] = price
				}
			}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func clonePublicVideoPricingMap(src map[string]map[string]float64) map[string]map[string]float64 {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]float64, len(src))
	for model, tiers := range src {
		if len(tiers) == 0 {
			continue
		}
		inner := make(map[string]float64, len(tiers))
		for res, price := range tiers {
			inner[res] = price
		}
		out[model] = inner
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 视频模型沿用分组 video_model_prices 按秒分档单价，
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) {
	if m.Pricing != nil && m.Pricing.BillingMode == BillingModeVideo && len(m.Pricing.Intervals) > 0 {
		return
	}
	if groupPricing := matchGroupModelPricing(g, m.Name); groupPricing != nil {
		m.Pricing = groupPricing
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest {
			return
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:          t.MinTokens,
			MaxTokens:          t.MaxTokens,
			TierLabel:          t.Label,
			InputPrice:         t.Input,
			OutputPrice:        t.Output,
			CacheWritePrice:    t.CacheWrite,
			CacheWrite1hPrice:  t.CacheWrite1h,
			CacheWrite12hPrice: t.CacheWrite12h,
			CacheReadPrice:     t.CacheRead,
			SortOrder:          i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
// 每档（1K/2K/4K）单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价，无价的档不展示。
// 分组未配任何图片价、或定价非图片模式时原样返回。返回克隆，不修改入参
// （渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil {
		return p
	}
	channelTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label      string
		groupPrice *float64
	}{
		{"1K", g.ImagePrice1K},
		{"2K", g.ImagePrice2K},
		{"4K", g.ImagePrice4K},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			price = channelTierPrice(t.label)
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	if cached, ok := memo[modelName]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	if mp, err := s.billingService.GetModelPricing(modelName); err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:      nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:     nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice: nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:  nonZeroPtr(mp.CacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	memo[modelName] = result
	return result
}
