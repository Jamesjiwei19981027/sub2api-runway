import type {
  ChannelMonitorV4Artwork,
  ChannelMonitorV4Bucket,
  ChannelMonitorV4Coverage,
  ChannelMonitorV4Item,
  GroupAccountPoolAccount,
} from '@/api/channelMonitorV4'

export type HourlyHealthState = 'unknown' | 'critical' | 'warning' | 'healthy'
export type HourlyColorTone = 'muted' | 'critical' | 'warning' | 'green-deep' | 'green-medium' | 'green-light'

export interface HourlySlot {
  index: number
  startMs: number
  endMs: number
  hourLabel: string // "04", "06", ...
  dayMonthHour: string // "11/12, 03:00"
  partial: boolean
  bucket: ChannelMonitorV4Bucket | null
  artwork: ChannelMonitorV4Artwork | null
  state: HourlyHealthState
  tone: HourlyColorTone
  successRate: number | null
  cacheRate: number | null
  ttftP50Ms: number | null
}

const SHANGHAI_OFFSET_MS = 8 * 3600 * 1000
const HOUR_MS = 3600 * 1000
const SENTINEL_TTFT_OVERFLOW_MS = 2147483647

function pad2(n: number): string {
  return n < 10 ? `0${n}` : String(n)
}

function toShanghaiParts(ms: number) {
  const d = new Date(ms + SHANGHAI_OFFSET_MS)
  return {
    year: d.getUTCFullYear(),
    month: pad2(d.getUTCMonth() + 1),
    day: pad2(d.getUTCDate()),
    hour: pad2(d.getUTCHours()),
    minute: pad2(d.getUTCMinutes()),
    second: pad2(d.getUTCSeconds()),
  }
}

export function formatMonthDayHourMinUTC8(isoOrMs: string | number | null | undefined): string {
  if (isoOrMs === null || isoOrMs === undefined || isoOrMs === '') return '—'
  const ms = typeof isoOrMs === 'number' ? isoOrMs : Date.parse(isoOrMs)
  if (!Number.isFinite(ms)) return '—'
  const p = toShanghaiParts(ms)
  return `${p.month}/${p.day} ${p.hour}:${p.minute} UTC+8`
}

export function formatMonthDayTimeSecondsUTC8(unixSecondsOrIso: string | number | null | undefined): string {
  if (unixSecondsOrIso === null || unixSecondsOrIso === undefined || unixSecondsOrIso === '') return '—'
  let ms: number
  if (typeof unixSecondsOrIso === 'number') {
    ms = unixSecondsOrIso > 1e12 ? unixSecondsOrIso : unixSecondsOrIso * 1000
  } else {
    ms = Date.parse(unixSecondsOrIso)
  }
  if (!Number.isFinite(ms)) return '—'
  const p = toShanghaiParts(ms)
  return `${p.month}/${p.day} ${p.hour}:${p.minute}:${p.second}`
}

export function formatDayMonthHour(ms: number): string {
  if (!Number.isFinite(ms)) return '—'
  const p = toShanghaiParts(ms)
  return `${p.day}/${p.month}, ${p.hour}:00`
}

export function formatPercent(rate: number | null | undefined): string {
  if (rate === null || rate === undefined || !Number.isFinite(rate)) return '—'
  return `${(rate * 100).toFixed(2)}%`
}

export function formatTTFTP50(p50Ms: number | null | undefined): string {
  if (p50Ms === null || p50Ms === undefined || !Number.isFinite(p50Ms) || p50Ms <= 0) {
    return '—'
  }
  if (p50Ms >= SENTINEL_TTFT_OVERFLOW_MS || p50Ms > 600_000) {
    return '> 600 s'
  }
  const sec = p50Ms / 1000
  if (sec < 1) {
    return `${Math.round(p50Ms)} ms`
  }
  if (sec < 10) {
    return `${Number.isInteger(sec) ? sec : sec.toFixed(1).replace(/\.0$/, '')} s`
  }
  return `${Math.round(sec)} s`
}

export function formatDurationSeconds(durationMs: number | null | undefined): string {
  if (durationMs === null || durationMs === undefined || !Number.isFinite(durationMs) || durationMs <= 0) {
    return '—'
  }
  return `${(durationMs / 1000).toFixed(1)} s`
}

export function formatResetCountdown(resetAt: string | number | null | undefined, nowMs: number): string {
  if (resetAt === null || resetAt === undefined || resetAt === '') return ''
  let targetMs: number
  if (typeof resetAt === 'number') {
    if (!Number.isFinite(resetAt) || resetAt <= 0) return ''
    targetMs = resetAt > 1e12 ? resetAt : resetAt * 1000
  } else {
    targetMs = Date.parse(resetAt)
  }
  if (!Number.isFinite(targetMs)) return ''
  const diffSec = Math.max(0, Math.floor((targetMs - nowMs) / 1000))
  if (diffSec === 0) return '即将重置'
  const days = Math.floor(diffSec / 86400)
  const hours = Math.floor((diffSec % 86400) / 3600)
  const mins = Math.floor((diffSec % 3600) / 60)
  if (days > 0) {
    return `${days}d ${hours}h`
  }
  if (hours > 0) {
    return `${hours}h ${mins}m`
  }
  return `${Math.max(1, mins)}m`
}

export function classifyHourlyBucket(bucket: ChannelMonitorV4Bucket | null): {
  state: HourlyHealthState
  tone: HourlyColorTone
  successRate: number | null
  cacheRate: number | null
  ttftP50Ms: number | null
} {
  if (!bucket || !bucket.metrics?.has_requests) {
    return { state: 'unknown', tone: 'muted', successRate: null, cacheRate: null, ttftP50Ms: null }
  }
  const sr = typeof bucket.metrics.success_rate === 'number' && Number.isFinite(bucket.metrics.success_rate)
    ? bucket.metrics.success_rate
    : typeof bucket.metrics.error_rate === 'number' && Number.isFinite(bucket.metrics.error_rate)
      ? 1 - bucket.metrics.error_rate
      : null
  const cr = typeof bucket.metrics.cache_rate === 'number' && Number.isFinite(bucket.metrics.cache_rate)
    ? bucket.metrics.cache_rate
    : null
  const p50 = typeof bucket.metrics.ttft?.p50_ms === 'number' && Number.isFinite(bucket.metrics.ttft.p50_ms)
    ? bucket.metrics.ttft.p50_ms
    : null

  if (sr === null) {
    return { state: 'unknown', tone: 'muted', successRate: null, cacheRate: cr, ttftP50Ms: p50 }
  }
  if (sr < 0.8) {
    return { state: 'critical', tone: 'critical', successRate: sr, cacheRate: cr, ttftP50Ms: p50 }
  }
  if (sr < 0.9) {
    return { state: 'warning', tone: 'warning', successRate: sr, cacheRate: cr, ttftP50Ms: p50 }
  }
  const ttftHealth = (bucket.health?.ttft || '').toLowerCase()
  const tone: HourlyColorTone =
    ttftHealth === 'healthy'
      ? 'green-deep'
      : ttftHealth === 'critical'
        ? 'green-light'
        : 'green-medium'
  return { state: 'healthy', tone, successRate: sr, cacheRate: cr, ttftP50Ms: p50 }
}

export function buildHourlySlots(
  coverage: ChannelMonitorV4Coverage | null | undefined,
  buckets: ChannelMonitorV4Bucket[] | undefined,
  artworks: ChannelMonitorV4Artwork[] | undefined,
): HourlySlot[] {
  const dataThroughMs = coverage?.data_through ? Date.parse(coverage.data_through) : Date.now()
  let endMs = coverage?.requested_end ? Date.parse(coverage.requested_end) : NaN
  if (!Number.isFinite(endMs)) {
    const base = Number.isFinite(dataThroughMs) ? dataThroughMs : Date.now()
    endMs = Math.floor(base / HOUR_MS) * HOUR_MS + HOUR_MS
  }
  const slotCount = 48
  const startMs = endMs - slotCount * HOUR_MS

  const bucketByHour = new Map<number, ChannelMonitorV4Bucket>()
  for (const b of buckets || []) {
    const ts = Date.parse(b.bucket_start)
    if (Number.isFinite(ts)) {
      const key = Math.floor(ts / HOUR_MS) * HOUR_MS
      bucketByHour.set(key, b)
    }
  }

  const artworkByHour = new Map<number, ChannelMonitorV4Artwork>()
  for (const art of artworks || []) {
    const rawTs = art.scheduled_at || art.started_at || ''
    const ts = Date.parse(rawTs)
    if (Number.isFinite(ts)) {
      const key = Math.floor(ts / HOUR_MS) * HOUR_MS
      artworkByHour.set(key, art)
    }
  }

  const slots: HourlySlot[] = []
  for (let i = 0; i < slotCount; i++) {
    const s = startMs + i * HOUR_MS
    const e = s + HOUR_MS
    const bucket = bucketByHour.get(s) ?? null
    const artwork = artworkByHour.get(s) ?? null
    const classified = classifyHourlyBucket(bucket)
    const parts = toShanghaiParts(s)
    slots.push({
      index: i,
      startMs: s,
      endMs: e,
      hourLabel: parts.hour,
      dayMonthHour: `${parts.day}/${parts.month}, ${parts.hour}:00`,
      partial: Number.isFinite(dataThroughMs) && e > dataThroughMs,
      bucket,
      artwork,
      state: classified.state,
      tone: classified.tone,
      successRate: classified.successRate,
      cacheRate: classified.cacheRate,
      ttftP50Ms: classified.ttftP50Ms,
    })
  }
  return slots
}

export function supportsPelicanArtworks(item: ChannelMonitorV4Item | null | undefined): boolean {
  if (!item) return false
  if (item.artworks && item.artworks.length > 0) return true
  if (item.platform.toLowerCase() !== 'openai') return false
  const candidates = [...(item.models || []), item.primary_model || '']
  return candidates.some((m) => /^gpt-.+/i.test(m.trim()))
}

export function svgToSafeDataUri(svgContent: string | null | undefined): string {
  const trimmed = (svgContent || '').trim()
  if (!trimmed || !trimmed.toLowerCase().includes('<svg')) return ''
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`
}

export function hourlyStateLabel(state: HourlyHealthState): string {
  switch (state) {
    case 'healthy':
      return '服务正常'
    case 'warning':
      return '服务降级'
    case 'critical':
      return '服务异常'
    default:
      return '暂无数据'
  }
}

export function artworkStatusLabel(status: string | undefined): string {
  switch ((status || '').toLowerCase()) {
    case 'passed':
    case 'success':
    case 'ok':
      return '作品正常'
    case 'failed':
    case 'error':
      return '作品异常'
    case 'running':
    case 'pending':
      return '生成中'
    default:
      return ''
  }
}

export function computeEstimatedWeeklyPercent(
  account: GroupAccountPoolAccount,
  serverTimeMs: number,
  nowMs: number,
): number | null {
  const est = account.estimate
  if (!est || !est.starts_at) return null
  const startsMs = Date.parse(est.starts_at)
  if (!Number.isFinite(startsMs)) return null
  const baseNow = Number.isFinite(serverTimeMs) ? Math.max(serverTimeMs, nowMs) : nowMs
  const elapsedMin = Math.max(0, (baseNow - startsMs) / 60000)
  const minRate = typeof est.min_per_minute === 'number' ? est.min_per_minute : 0.005
  const maxRate = typeof est.max_per_minute === 'number' ? est.max_per_minute : minRate
  const seed = typeof est.seed === 'number' ? est.seed : 0.5
  const frac = Math.abs(Math.sin(seed * 9301 + 49297) % 1)
  const rate = minRate + (maxRate - minRate) * frac
  const init = typeof est.initial_weekly_percent === 'number' ? est.initial_weekly_percent : 0
  return Math.min(100, Math.max(0, Math.round(init + elapsedMin * rate)))
}
