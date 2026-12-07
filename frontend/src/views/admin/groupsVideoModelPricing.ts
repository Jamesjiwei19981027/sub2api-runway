import {
  RUNWAY_MODEL_BY_PRICE_FAMILY,
  RUNWAY_VIDEO_MODELS,
  type RunwayModelOption
} from '@/constants/runwayModels'

export interface VideoPriceResolutionOption {
  readonly key: string
  readonly label: string
}

export interface VideoPriceFamilyOption {
  readonly key: string
  readonly label: string
  readonly platform?: 'grok' | 'runway'
  readonly provider?: string
  readonly modelId?: string
  readonly creditsPerSecond?: Readonly<Record<string, number>>
}

const grokVideoPriceResolutions: readonly VideoPriceResolutionOption[] = [
  { key: '480p', label: '480p' },
  { key: '720p', label: '720p' },
  { key: '1080p', label: '1080p' }
] as const

const resolutionLabels: Record<string, string> = {
  '360p': '360p',
  '480p': '480p',
  '720p': '720p',
  '768p': '768p',
  '1080p': '1080p',
  '1440p': '1440p',
  '2k': '2K',
  '4k': '4K'
}

function resolutionLabel(key: string): string {
  return resolutionLabels[key] ?? key
}

export function videoModelPriceResolutions(family: string): readonly VideoPriceResolutionOption[] {
  const runway = RUNWAY_MODEL_BY_PRICE_FAMILY.get(normalizeFamily(family))
  if (runway) {
    return runway.resolutions.map((key) => ({ key, label: resolutionLabel(key) }))
  }
  return grokVideoPriceResolutions
}

function toRunwayFamilyOption(model: RunwayModelOption): VideoPriceFamilyOption {
  return {
    key: model.priceFamily,
    label: `Runway · ${model.label}`,
    platform: 'runway',
    provider: model.provider,
    modelId: model.id,
    creditsPerSecond: model.creditsPerSecond
  }
}

export const grokVideoPriceFamilies: readonly VideoPriceFamilyOption[] = [
  { key: 'grok-imagine-video', label: 'grok-imagine-video', platform: 'grok', provider: 'xAI', modelId: 'grok-imagine-video' },
  { key: 'grok-imagine-video-1.5', label: 'grok-imagine-video-1.5', platform: 'grok', provider: 'xAI', modelId: 'grok-imagine-video-1.5' },
  ...RUNWAY_VIDEO_MODELS.map(toRunwayFamilyOption)
] as const

export type VideoModelPrices = Record<string, Record<string, number>>
export type VideoModelPricesForm = Record<string, Record<string, number | string | null>>

function normalizeFamily(value: string): string {
  return value.trim().toLowerCase()
}

function normalizePrice(value: unknown): number | null {
  if (value === null || value === undefined || value === '') return null
  const price = Number(value)
  return Number.isFinite(price) && price >= 0 ? price : null
}

function emptyTiers(family: string): Record<string, number | string | null> {
  return Object.fromEntries(videoModelPriceResolutions(family).map(({ key }) => [key, null]))
}

// Keep unknown families from an existing group so a future backend catalog is
// not silently discarded when an operator edits another group setting.
export function createVideoModelPricesForm(
  prices?: VideoModelPrices | null
): VideoModelPricesForm {
  const form: VideoModelPricesForm = {}

  for (const [rawFamily, rawTiers] of Object.entries(prices ?? {})) {
    const family = normalizeFamily(rawFamily)
    if (!family || !rawTiers || typeof rawTiers !== 'object') continue
    form[family] = emptyTiers(family)
    for (const [rawResolution, rawPrice] of Object.entries(rawTiers)) {
      const price = normalizePrice(rawPrice)
      if (price !== null) form[family][rawResolution.trim().toLowerCase()] = price
    }
  }

  for (const { key } of grokVideoPriceFamilies) {
    form[key] ??= emptyTiers(key)
  }
  return form
}

export function serializeVideoModelPrices(form: VideoModelPricesForm): VideoModelPrices {
  const result: VideoModelPrices = {}
  for (const [rawFamily, tiers] of Object.entries(form)) {
    const family = normalizeFamily(rawFamily)
    if (!family || !tiers || typeof tiers !== 'object') continue

    const normalizedTiers: Record<string, number> = {}
    for (const [rawResolution, rawPrice] of Object.entries(tiers)) {
      const resolution = rawResolution.trim().toLowerCase()
      const price = normalizePrice(rawPrice)
      if (resolution && price !== null) normalizedTiers[resolution] = price
    }
    if (Object.keys(normalizedTiers).length > 0) result[family] = normalizedTiers
  }
  return result
}

export function videoModelPriceFamilyRows(
  form: VideoModelPricesForm,
  platform?: string,
  searchQuery?: string
): VideoPriceFamilyOption[] {
  const known = new Set<string>(grokVideoPriceFamilies.map(({ key }) => key))
  const filteredKnown = grokVideoPriceFamilies.filter((item) => {
    if (platform === 'grok') return item.platform === 'grok'
    if (platform === 'runway') return item.platform === 'runway'
    return true
  })
  const extra: VideoPriceFamilyOption[] = Object.keys(form)
    .map(normalizeFamily)
    .filter((family) => family && !known.has(family))
    .sort()
    .map((key) => ({ key, label: key }))

  const rows = [...filteredKnown, ...extra]
  const q = (searchQuery ?? '').trim().toLowerCase()
  if (!q) return rows
  return rows.filter(
    (row) =>
      row.label.toLowerCase().includes(q) ||
      row.key.toLowerCase().includes(q) ||
      (row.provider?.toLowerCase().includes(q) ?? false) ||
      (row.modelId?.toLowerCase().includes(q) ?? false)
  )
}

export function videoModelPriceGridClass(family: string): string {
  const count = videoModelPriceResolutions(family).length
  if (count >= 4) return 'sm:grid-cols-[minmax(0,1fr)_repeat(4,minmax(0,6.5rem))]'
  if (count === 3) return 'sm:grid-cols-[minmax(0,1fr)_repeat(3,minmax(0,6.5rem))]'
  if (count === 2) return 'sm:grid-cols-[minmax(0,1fr)_repeat(2,minmax(0,6.5rem))]'
  return 'sm:grid-cols-[minmax(0,1fr)_minmax(0,6.5rem)]'
}

// Fill all 41 Runway models across every verified resolution based on USD per 100 Runway credits.
export function applyRunwayCreditsPricing(
  form: VideoModelPricesForm,
  usdPer100Credits: number
): number {
  if (!Number.isFinite(usdPer100Credits) || usdPer100Credits < 0) return 0
  const usdPerCredit = usdPer100Credits / 100
  let updated = 0
  for (const model of RUNWAY_VIDEO_MODELS) {
    form[model.priceFamily] ??= emptyTiers(model.priceFamily)
    for (const resolution of model.resolutions) {
      const credits = model.creditsPerSecond[resolution]
      if (typeof credits === 'number' && Number.isFinite(credits) && credits > 0) {
        form[model.priceFamily][resolution] = Math.round(credits * usdPerCredit * 10000) / 10000
        updated++
      }
    }
  }
  return updated
}
