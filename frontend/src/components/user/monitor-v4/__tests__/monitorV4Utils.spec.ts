import { describe, expect, it } from 'vitest'
import {
  buildHourlySlots,
  classifyHourlyBucket,
  formatMonthDayHourMinUTC8,
  formatResetCountdown,
  formatTTFTP50,
  supportsPelicanArtworks,
  svgToSafeDataUri,
} from '../monitorV4Utils'

describe('monitorV4Utils', () => {
  it('formats UTC timestamps cleanly in UTC+8', () => {
    expect(formatMonthDayHourMinUTC8('2026-12-10T18:52:00Z')).toBe('12/11 02:52 UTC+8')
  })

  it('formats TTFT P50 including sentinel overflow', () => {
    expect(formatTTFTP50(5000)).toBe('5 s')
    expect(formatTTFTP50(15000)).toBe('15 s')
    expect(formatTTFTP50(2147483647)).toBe('> 600 s')
    expect(formatTTFTP50(null)).toBe('—')
  })

  it('ignores zero or invalid reset timestamps instead of showing 即将重置', () => {
    const now = Date.parse('2026-12-11T03:00:00+08:00')
    expect(formatResetCountdown(0, now)).toBe('')
    expect(formatResetCountdown(-1, now)).toBe('')
    expect(formatResetCountdown('', now)).toBe('')
    expect(formatResetCountdown('2026-12-11T05:30:00+08:00', now)).toBe('2h 30m')
  })

  it('classifies hourly buckets by success_rate and ttft health shades', () => {
    expect(classifyHourlyBucket(null).tone).toBe('muted')
    expect(
      classifyHourlyBucket({
        bucket_start: '2026-12-10T16:00:00Z',
        metrics: { has_requests: true, success_rate: 0.72 },
        health: { ttft: 'healthy' },
      }).tone,
    ).toBe('critical')
    expect(
      classifyHourlyBucket({
        bucket_start: '2026-12-10T16:00:00Z',
        metrics: { has_requests: true, success_rate: 0.85 },
        health: { ttft: 'healthy' },
      }).tone,
    ).toBe('warning')
    expect(
      classifyHourlyBucket({
        bucket_start: '2026-12-10T16:00:00Z',
        metrics: { has_requests: true, success_rate: 0.99 },
        health: { ttft: 'healthy' },
      }).tone,
    ).toBe('green-deep')
    expect(
      classifyHourlyBucket({
        bucket_start: '2026-12-10T16:00:00Z',
        metrics: { has_requests: true, success_rate: 0.99 },
        health: { ttft: 'critical' },
      }).tone,
    ).toBe('green-light')
  })

  it('builds 48 hourly slots, matches artworks by hour, and marks partial current hour', () => {
    const slots = buildHourlySlots(
      {
        requested_start: '2026-12-08T19:00:00Z',
        requested_end: '2026-12-10T19:00:00Z',
        data_through: '2026-12-10T18:52:00Z',
        bucket_seconds: 3600,
      },
      [
        {
          bucket_start: '2026-12-10T18:00:00Z',
          metrics: { has_requests: true, success_rate: 0.9965, cache_rate: 0.94, ttft: { p50_ms: 5000 } },
          health: { ttft: 'healthy', cache: 'healthy', error_rate: 'healthy' },
        },
      ],
      [
        {
          id: 'a1',
          model: 'gpt-6.1-sol',
          scheduled_at: '2026-12-10T18:00:00Z',
          started_at: '2026-12-10T18:00:03Z',
          duration_ms: 78700,
          status: 'passed',
          svg_content: '<svg xmlns="http://www.w3.org/2000/svg"></svg>',
        },
      ],
    )
    expect(slots).toHaveLength(48)
    const last = slots[47]
    expect(last.partial).toBe(true)
    expect(last.artwork?.model).toBe('gpt-6.1-sol')
    expect(last.tone).toBe('green-deep')
    expect(slots[46].partial).toBe(false)
  })

  it('gates Pelican artwork gallery to openai gpt-* or non-empty artworks and builds safe data URI', () => {
    expect(
      supportsPelicanArtworks({
        monitor_id: 1,
        group_id: 2,
        monitor_name: 'gpt',
        group_name: 'gpt',
        platform: 'openai',
        models: ['gpt-6.1-sol'],
        metrics: { has_requests: true },
        buckets: [],
      }),
    ).toBe(true)
    expect(
      supportsPelicanArtworks({
        monitor_id: 2,
        group_id: 105,
        monitor_name: 'claude',
        group_name: 'claude',
        platform: 'anthropic',
        models: ['claude-opus-5-5'],
        metrics: { has_requests: true },
        buckets: [],
      }),
    ).toBe(false)
    expect(svgToSafeDataUri('<svg xmlns="http://www.w3.org/2000/svg"></svg>')).toMatch(/^data:image\/svg\+xml;charset=utf-8,/)
    expect(svgToSafeDataUri('not-an-svg')).toBe('')
  })
})
