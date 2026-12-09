import { describe, expect, it } from 'vitest'

import { RUNWAY_VIDEO_MODELS } from '@/constants/runwayModels'
import {
  applyRunwayAccountBudgetPricing,
  applyRunwayCreditsPricing,
  calculateRunwayAccountBudget,
  createVideoModelPricesForm,
  serializeVideoModelPrices,
  videoModelPriceFamilyRows,
  videoModelPriceResolutions
} from '../groupsVideoModelPricing'

describe('Grok and Runway video model pricing form', () => {
  it('provides editable rows for Grok and all 41 Runway video families', () => {
    const form = createVideoModelPricesForm()
    const allKeys = videoModelPriceFamilyRows(form).map(({ key }) => key)

    expect(allKeys.slice(0, 4)).toEqual([
      'grok-imagine-video',
      'grok-imagine-video-1.5',
      'runway-seedance-2-5',
      'runway-seedance-2-5-flash'
    ])
    expect(allKeys).toContain('runway-kling-4')
    expect(allKeys).toContain('runway-gen4.5')
    expect(allKeys).toContain('runway-veo3-1')
    expect(allKeys).toContain('runway-flux-3-video')
    expect(allKeys).toHaveLength(2 + RUNWAY_VIDEO_MODELS.length)

    // Platform filtering keeps Grok and Runway lists clean.
    expect(videoModelPriceFamilyRows(form, 'grok').map(({ key }) => key)).toEqual([
      'grok-imagine-video',
      'grok-imagine-video-1.5'
    ])
    expect(videoModelPriceFamilyRows(form, 'runway')).toHaveLength(RUNWAY_VIDEO_MODELS.length)
    expect(videoModelPriceFamilyRows(form, 'runway').map(({ key }) => key)).not.toContain(
      'grok-imagine-video'
    )

    // Model-specific resolution tiers match upstream schema.
    expect(videoModelPriceResolutions('runway-seedance-2-5').map((r) => r.key)).toEqual([
      '480p',
      '720p',
      '1080p',
      '4k'
    ])
    expect(videoModelPriceResolutions('runway-gemini-omni-1-2-flash').map((r) => r.key)).toEqual([
      '360p',
      '720p',
      '1080p',
      '4k'
    ])
    expect(videoModelPriceResolutions('runway-minimax-hailuo-3-0').map((r) => r.key)).toEqual([
      '768p',
      '2k'
    ])
    expect(videoModelPriceResolutions('runway-ltx-2-5-fast').map((r) => r.key)).toEqual([
      '720p',
      '1080p',
      '1440p',
      '4k'
    ])

    expect(form['grok-imagine-video']['480p']).toBeNull()
    expect(form['grok-imagine-video-1.5']['1080p']).toBeNull()
  })

  it('fills all Runway model resolutions from USD per 100 credits', () => {
    const form = createVideoModelPricesForm()
    const count = applyRunwayCreditsPricing(form, 1) // $0.01 per credit
    expect(count).toBeGreaterThan(80)
    expect(form['runway-seedance-2-5']['720p']).toBe(0.3)
    expect(form['runway-seedance-2-5']['4k']).toBe(1.1)
    expect(form['runway-kling-4']['720p']).toBe(0.158)
    expect(form['runway-gen4.5']['720p']).toBe(0.12)
    expect(form['runway-xai-video-1-5-lite']['480p']).toBe(0.02)
    // Grok families remain untouched.
    expect(form['grok-imagine-video']['480p']).toBeNull()
  })

  it('serializes only finite non-negative prices and preserves future families', () => {
    const form = createVideoModelPricesForm({
      'grok-imagine-video-2': { '1080p': 0.4 }
    })
    form['grok-imagine-video']['480p'] = 0.05
    form['grok-imagine-video']['720p'] = ''
    form['grok-imagine-video-1.5']['1080p'] = -1

    expect(serializeVideoModelPrices(form)).toEqual({
      'grok-imagine-video': { '480p': 0.05 },
      'grok-imagine-video-2': { '1080p': 0.4 }
    })
  })

  it('round-trips unknown model families so editing does not discard them', () => {
    const form = createVideoModelPricesForm({
      'grok-imagine-video-2': { '480p': 0.2 }
    })

    expect(videoModelPriceFamilyRows(form).map(({ key }) => key)).toContain(
      'grok-imagine-video-2'
    )
    expect(serializeVideoModelPrices(form)).toMatchObject({
      'grok-imagine-video-2': { '480p': 0.2 }
    })
  })

  it('calculates and fills all 41 Runway models from account total target price, ops fee, and multiplier', () => {
    const form = createVideoModelPricesForm()
    // 10,000 credits -> $380 target total + $0.02/s ops at 1x multiplier
    const { updated, summary } = applyRunwayAccountBudgetPricing(form, {
      accountCredits: 10000,
      targetAccountTotalUsd: 380,
      opsCostPerSecond: 0.02,
      effectiveMultiplier: 1
    })
    expect(updated).toBeGreaterThan(80)
    expect(summary.valid).toBe(true)
    expect(summary.finalUsdPer100Credits).toBe(3.8)
    expect(summary.baseUsdPer100Credits).toBe(3.8)
    // Seedance 2.5 720p = 30 * 0.038 + 0.02 = 1.16
    expect(form['runway-seedance-2-5']['720p']).toBe(1.16)
    // Seedance 2.5 1080p = 68 * 0.038 + 0.02 = 2.604
    expect(form['runway-seedance-2-5']['1080p']).toBe(2.604)

    // With 2x effective multiplier, table base prices are halved so final charged stays identical
    const form2x = createVideoModelPricesForm()
    const res2x = applyRunwayAccountBudgetPricing(form2x, {
      accountCredits: 10000,
      targetAccountTotalUsd: 400,
      opsCostPerSecond: 0.02,
      effectiveMultiplier: 2
    })
    expect(res2x.summary.baseUsdPer100Credits).toBe(2)
    expect(form2x['runway-seedance-2-5']['720p']).toBe(0.61) // 0.61 * 2 = 1.22 (1.20 + 0.02)
    expect(res2x.summary.seedance720FinalPerSecond).toBe(1.22)

    // Invalid credits returns valid=false safely
    expect(calculateRunwayAccountBudget({ accountCredits: 0, targetAccountTotalUsd: 380 }).valid).toBe(false)
  })
})
