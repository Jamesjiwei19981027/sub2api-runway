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

export function getVideoModelPriceInput(
  form: VideoModelPricesForm,
  family: string,
  resolution: string
): string {
  const normFamily = normalizeFamily(family)
  const normRes = resolution.trim().toLowerCase()
  const val = form[normFamily]?.[normRes]
  if (val === null || val === undefined || val === '') return ''
  return String(val)
}

export function setVideoModelPriceInput(
  form: VideoModelPricesForm,
  family: string,
  resolution: string,
  rawValue: string
): void {
  const normFamily = normalizeFamily(family)
  const normRes = resolution.trim().toLowerCase()
  if (!normFamily || !normRes) return
  if (!form[normFamily]) {
    form[normFamily] = emptyTiers(normFamily)
  }
  const trimmed = rawValue.trim()
  if (trimmed === '') {
    form[normFamily][normRes] = null
    return
  }
  const parsed = Number(trimmed)
  if (Number.isFinite(parsed) && parsed >= 0) {
    form[normFamily][normRes] = parsed
  }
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
  usdPer100Credits: number,
  opsCostPerSecond = 0
): number {
  if (!Number.isFinite(usdPer100Credits) || usdPer100Credits < 0) return 0
  const safeOps = Number.isFinite(opsCostPerSecond) && opsCostPerSecond > 0 ? opsCostPerSecond : 0
  const usdPerCredit = usdPer100Credits / 100
  let updated = 0
  for (const model of RUNWAY_VIDEO_MODELS) {
    form[model.priceFamily] ??= emptyTiers(model.priceFamily)
    for (const resolution of model.resolutions) {
      const credits = model.creditsPerSecond[resolution]
      if (typeof credits === 'number' && Number.isFinite(credits) && credits > 0) {
        form[model.priceFamily][resolution] =
          Math.round((credits * usdPerCredit + safeOps) * 10000) / 10000
        updated++
      }
    }
  }
  return updated
}

export interface RunwayAccountBudgetInput {
  accountCredits: number
  targetAccountTotalUsd: number
  opsCostPerSecond?: number
  effectiveMultiplier?: number
}

export interface RunwayAccountBudgetSummary {
  valid: boolean
  effectiveMultiplier: number
  /** Final user-facing USD per 100 credits (after effectiveMultiplier) */
  finalUsdPer100Credits: number
  /** Pre-multiplier table base USD per 100 credits written into video_model_prices */
  baseUsdPer100Credits: number
  /** Pre-multiplier table ops add-on ($/s) */
  baseOpsPerSecond: number
  /** Sample final user-facing price for Seedance 2.5 720p (30 credits/s) */
  seedance720FinalPerSecond: number
  /** Sample final user-facing price for Seedance 2.5 1080p (68 credits/s) */
  seedance1080FinalPerSecond: number
  /** Estimated total final revenue if the full account runs Seedance 2.5 720p */
  seedance720TotalRevenue: number
}

export function calculateRunwayAccountBudget(
  input: RunwayAccountBudgetInput
): RunwayAccountBudgetSummary {
  const credits = Number(input.accountCredits)
  const targetTotal = Number(input.targetAccountTotalUsd)
  const ops = Number(input.opsCostPerSecond ?? 0)
  const multRaw = Number(input.effectiveMultiplier ?? 1)
  const effectiveMultiplier = Number.isFinite(multRaw) && multRaw > 0 ? multRaw : 1

  if (!Number.isFinite(credits) || credits <= 0 || !Number.isFinite(targetTotal) || targetTotal < 0) {
    return {
      valid: false,
      effectiveMultiplier,
      finalUsdPer100Credits: 0,
      baseUsdPer100Credits: 0,
      baseOpsPerSecond: 0,
      seedance720FinalPerSecond: 0,
      seedance1080FinalPerSecond: 0,
      seedance720TotalRevenue: 0
    }
  }
  const safeOps = Number.isFinite(ops) && ops > 0 ? ops : 0
  const finalUsdPer100Credits = (targetTotal / credits) * 100
  const baseUsdPer100Credits = finalUsdPer100Credits / effectiveMultiplier
  const baseOpsPerSecond = safeOps / effectiveMultiplier
  const round4 = (n: number) => Math.round(n * 10000) / 10000
  const seedance720Base = round4(30 * (baseUsdPer100Credits / 100) + baseOpsPerSecond)
  const seedance1080Base = round4(68 * (baseUsdPer100Credits / 100) + baseOpsPerSecond)
  const seedance720FinalPerSecond = round4(seedance720Base * effectiveMultiplier)
  const seedance1080FinalPerSecond = round4(seedance1080Base * effectiveMultiplier)
  const seedance720TotalRevenue = Math.round((credits / 30) * seedance720FinalPerSecond * 100) / 100

  return {
    valid: true,
    effectiveMultiplier,
    finalUsdPer100Credits: round4(finalUsdPer100Credits),
    baseUsdPer100Credits: round4(baseUsdPer100Credits),
    baseOpsPerSecond: round4(baseOpsPerSecond),
    seedance720FinalPerSecond,
    seedance1080FinalPerSecond,
    seedance720TotalRevenue
  }
}

// Fill all 41 Runway models directly from an account's total credits + target total revenue,
// automatically compensating for the active group/video multiplier and optional ops cost per second.
export function applyRunwayAccountBudgetPricing(
  form: VideoModelPricesForm,
  input: RunwayAccountBudgetInput
): { updated: number; summary: RunwayAccountBudgetSummary } {
  const summary = calculateRunwayAccountBudget(input)
  if (!summary.valid) {
    return { updated: 0, summary }
  }
  const updated = applyRunwayCreditsPricing(
    form,
    summary.baseUsdPer100Credits,
    summary.baseOpsPerSecond
  )
  return { updated, summary }
}
