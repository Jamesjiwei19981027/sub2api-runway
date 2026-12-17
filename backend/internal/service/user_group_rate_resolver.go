package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

// userGroupRateUseGroupDefault is stored in cache when a user has no explicit
// per-group override, so subsequent requests always pick up the live
// groupDefaultMultiplier immediately when dynamic pricing adjusts it.
type userGroupRateUseGroupDefault struct{}

type userGroupRateResolver struct {
	repo         UserGroupRateRepository
	cache        *gocache.Cache
	cacheTTL     time.Duration
	sf           *singleflight.Group
	logComponent string

	floorMu       sync.RWMutex
	floorProvider GroupDynamicVIPFloorProvider
}

func (r *userGroupRateResolver) SetVIPFloorProvider(provider GroupDynamicVIPFloorProvider) {
	if r == nil {
		return
	}
	r.floorMu.Lock()
	r.floorProvider = provider
	r.floorMu.Unlock()
}

func (r *userGroupRateResolver) resolveEffectiveGroupRate(groupID int64, groupDefaultMultiplier float64) float64 {
	if r == nil || groupID <= 0 {
		return groupDefaultMultiplier
	}
	r.floorMu.RLock()
	provider := r.floorProvider
	r.floorMu.RUnlock()
	if effProvider, ok := provider.(GroupDynamicEffectiveRateProvider); ok && effProvider != nil {
		return effProvider.EffectiveRateForGroup(groupID, groupDefaultMultiplier)
	}
	return groupDefaultMultiplier
}

func (r *userGroupRateResolver) applyVIPFloor(groupID int64, userRate, effectiveGroupMultiplier float64) float64 {
	// Explicitly 0x (free internal/test user) is always preserved as free.
	if r == nil || groupID <= 0 || userRate <= 0 {
		return userRate
	}
	r.floorMu.RLock()
	provider := r.floorProvider
	r.floorMu.RUnlock()
	if provider == nil {
		return userRate
	}
	floor := provider.VIPFloorForGroup(groupID)
	if floor <= 0 {
		return userRate
	}
	effectiveFloor := floor
	if effectiveGroupMultiplier > 0 && effectiveFloor > effectiveGroupMultiplier {
		effectiveFloor = effectiveGroupMultiplier
	}
	if userRate < effectiveFloor {
		return effectiveFloor
	}
	return userRate
}

func newUserGroupRateResolver(repo UserGroupRateRepository, cache *gocache.Cache, cacheTTL time.Duration, sf *singleflight.Group, logComponent string) *userGroupRateResolver {
	if cacheTTL <= 0 {
		cacheTTL = defaultUserGroupRateCacheTTL
	}
	if cache == nil {
		cache = gocache.New(cacheTTL, time.Minute)
	}
	if logComponent == "" {
		logComponent = "service.gateway"
	}
	if sf == nil {
		sf = &singleflight.Group{}
	}

	return &userGroupRateResolver{
		repo:         repo,
		cache:        cache,
		cacheTTL:     cacheTTL,
		sf:           sf,
		logComponent: logComponent,
	}
}

func (r *userGroupRateResolver) Resolve(ctx context.Context, userID, groupID int64, groupDefaultMultiplier float64) float64 {
	if r == nil || groupID <= 0 {
		return groupDefaultMultiplier
	}
	effectiveGroupMultiplier := r.resolveEffectiveGroupRate(groupID, groupDefaultMultiplier)
	if userID <= 0 {
		return effectiveGroupMultiplier
	}

	key := fmt.Sprintf("%d:%d", userID, groupID)
	if r.cache != nil {
		if cached, ok := r.cache.Get(key); ok {
			switch v := cached.(type) {
			case userGroupRateUseGroupDefault:
				userGroupRateCacheHitTotal.Add(1)
				return effectiveGroupMultiplier
			case float64:
				userGroupRateCacheHitTotal.Add(1)
				return r.applyVIPFloor(groupID, v, effectiveGroupMultiplier)
			}
		}
	}
	if r.repo == nil {
		return effectiveGroupMultiplier
	}
	userGroupRateCacheMissTotal.Add(1)

	value, err, shared := r.sf.Do(key, func() (any, error) {
		if r.cache != nil {
			if cached, ok := r.cache.Get(key); ok {
				switch v := cached.(type) {
				case userGroupRateUseGroupDefault:
					userGroupRateCacheHitTotal.Add(1)
					return v, nil
				case float64:
					userGroupRateCacheHitTotal.Add(1)
					return v, nil
				}
			}
		}

		userGroupRateCacheLoadTotal.Add(1)
		userRate, repoErr := r.repo.GetByUserAndGroup(ctx, userID, groupID)
		if repoErr != nil {
			return nil, repoErr
		}

		if userRate == nil {
			if r.cache != nil {
				r.cache.Set(key, userGroupRateUseGroupDefault{}, r.cacheTTL)
			}
			return userGroupRateUseGroupDefault{}, nil
		}
		multiplier := *userRate
		if r.cache != nil {
			r.cache.Set(key, multiplier, r.cacheTTL)
		}
		return multiplier, nil
	})
	if shared {
		userGroupRateCacheSFSharedTotal.Add(1)
	}
	if err != nil {
		userGroupRateCacheFallbackTotal.Add(1)
		logger.LegacyPrintf(r.logComponent, "get user group rate failed, fallback to group default: user=%d group=%d err=%v", userID, groupID, err)
		return effectiveGroupMultiplier
	}

	switch v := value.(type) {
	case userGroupRateUseGroupDefault:
		return effectiveGroupMultiplier
	case float64:
		return r.applyVIPFloor(groupID, v, effectiveGroupMultiplier)
	default:
		userGroupRateCacheFallbackTotal.Add(1)
		return effectiveGroupMultiplier
	}
}

// ResolveStatic resolves the user's display/static group multiplier without applying
// admin-only dynamic billing rates or dynamic VIP floors. Used by user-facing endpoints
// (such as /v1/sub2api/billing) so internal dynamic rates are never leaked to end users.
func (r *userGroupRateResolver) ResolveStatic(ctx context.Context, userID, groupID int64, groupDefaultMultiplier float64) float64 {
	if r == nil || userID <= 0 || groupID <= 0 {
		return groupDefaultMultiplier
	}

	key := fmt.Sprintf("%d:%d", userID, groupID)
	if r.cache != nil {
		if cached, ok := r.cache.Get(key); ok {
			switch v := cached.(type) {
			case userGroupRateUseGroupDefault:
				userGroupRateCacheHitTotal.Add(1)
				return groupDefaultMultiplier
			case float64:
				userGroupRateCacheHitTotal.Add(1)
				return v
			}
		}
	}
	if r.repo == nil {
		return groupDefaultMultiplier
	}
	userGroupRateCacheMissTotal.Add(1)

	value, err, shared := r.sf.Do(key, func() (any, error) {
		if r.cache != nil {
			if cached, ok := r.cache.Get(key); ok {
				switch v := cached.(type) {
				case userGroupRateUseGroupDefault:
					userGroupRateCacheHitTotal.Add(1)
					return v, nil
				case float64:
					userGroupRateCacheHitTotal.Add(1)
					return v, nil
				}
			}
		}

		userGroupRateCacheLoadTotal.Add(1)
		userRate, repoErr := r.repo.GetByUserAndGroup(ctx, userID, groupID)
		if repoErr != nil {
			return nil, repoErr
		}

		if userRate == nil {
			if r.cache != nil {
				r.cache.Set(key, userGroupRateUseGroupDefault{}, r.cacheTTL)
			}
			return userGroupRateUseGroupDefault{}, nil
		}
		multiplier := *userRate
		if r.cache != nil {
			r.cache.Set(key, multiplier, r.cacheTTL)
		}
		return multiplier, nil
	})
	if shared {
		userGroupRateCacheSFSharedTotal.Add(1)
	}
	if err != nil {
		userGroupRateCacheFallbackTotal.Add(1)
		logger.LegacyPrintf(r.logComponent, "get static user group rate failed, fallback to group default: user=%d group=%d err=%v", userID, groupID, err)
		return groupDefaultMultiplier
	}

	switch v := value.(type) {
	case userGroupRateUseGroupDefault:
		return groupDefaultMultiplier
	case float64:
		return v
	default:
		userGroupRateCacheFallbackTotal.Add(1)
		return groupDefaultMultiplier
	}
}
