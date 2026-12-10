<template>
  <section class="overflow-hidden rounded-2xl border border-gray-200/80 bg-white/95 shadow-sm dark:border-dark-700 dark:bg-dark-800/95">
    <header class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-4 dark:border-dark-700">
      <div class="space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-base font-bold text-gray-900 dark:text-white">账号池</h3>
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
            共 {{ accounts.length }} 个账号
          </span>
          <!-- Plan quick filter badges -->
          <button
            v-for="badge in planBadges"
            :key="badge.key"
            type="button"
            class="inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition"
            :class="
              planFilter === badge.key
                ? 'border-emerald-500 bg-emerald-50 text-emerald-700 dark:border-emerald-400 dark:bg-emerald-900/30 dark:text-emerald-300'
                : 'border-gray-200 bg-gray-50 text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-900/60 dark:text-gray-300 dark:hover:bg-dark-700'
            "
            @click="togglePlanFilter(badge.key)"
          >
            <span>{{ badge.label }}</span>
            <span class="tabular-nums font-semibold">{{ badge.count }}</span>
          </button>
          <button
            v-if="planFilter || statusFilter !== 'all' || searchQuery.trim()"
            type="button"
            class="text-[11px] font-medium text-emerald-600 hover:underline dark:text-emerald-400"
            @click="clearFilters"
          >
            清空筛选
          </button>
        </div>
        <p class="text-[11px] text-gray-400 dark:text-gray-500">
          仅统计本分组由管理员开放展示的账号
        </p>
      </div>

      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-xs font-medium text-emerald-700 transition hover:bg-emerald-50 dark:border-dark-600 dark:bg-dark-900/50 dark:text-emerald-400 dark:hover:bg-dark-700"
        @click="expanded = !expanded"
      >
        {{ expanded ? '收起账号' : '展开账号' }}
        <span class="text-[10px]">{{ expanded ? '▲' : '▼' }}</span>
      </button>
    </header>

    <div v-if="expanded">
      <!-- Search & status filter bar -->
      <div class="flex flex-wrap items-center gap-2.5 border-b border-gray-100 bg-gray-50/40 px-5 py-3 dark:border-dark-700 dark:bg-dark-900/30">
        <input
          v-model="searchQuery"
          type="search"
          placeholder="搜索展示名或邮箱前缀"
          class="w-full max-w-[240px] rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-xs text-gray-800 placeholder-gray-400 focus:border-emerald-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100 dark:placeholder-gray-500"
        />
        <select
          v-model="statusFilter"
          class="rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs text-gray-700 focus:border-emerald-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
        >
          <option value="all">全部状态</option>
          <option value="normal">正常</option>
          <option value="paused">暂停</option>
          <option value="unavailable">暂不可用</option>
        </select>
      </div>

      <div class="overflow-x-auto">
        <table class="min-w-full divide-y divide-gray-100 text-left text-xs dark:divide-dark-700">
          <thead class="bg-gray-50/70 text-[11px] font-medium text-gray-500 dark:bg-dark-900/50 dark:text-gray-400">
            <tr>
              <th v-if="cols.name" class="px-4 py-3">名称</th>
              <th v-if="cols.platform" class="px-4 py-3">平台/类型</th>
              <th v-if="cols.status" class="px-4 py-3">状态</th>
              <th v-if="cols.iq" class="px-4 py-3">IQ结果</th>
              <th v-if="cols.usage" class="min-w-[230px] px-4 py-3">额度用量</th>
              <th v-if="cols.source" class="px-4 py-3">数据来源</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700/80">
            <tr v-if="loading && accounts.length === 0">
              <td colspan="6" class="px-4 py-10 text-center text-gray-400 dark:text-gray-500">
                正在加载账号池...
              </td>
            </tr>
            <tr v-else-if="pagedAccounts.length === 0">
              <td colspan="6" class="px-4 py-10 text-center text-gray-400 dark:text-gray-500">
                未找到匹配的账号
              </td>
            </tr>
            <tr
              v-for="(acc, idx) in pagedAccounts"
              :key="`${acc.masked_email || acc.name || idx}-${pageStart + idx}`"
              class="transition hover:bg-gray-50/60 dark:hover:bg-dark-700/30"
            >
              <td v-if="cols.name" class="px-4 py-3 font-medium text-gray-900 dark:text-white">
                {{ acc.masked_email || acc.name || '******' }}
              </td>
              <td v-if="cols.platform" class="px-4 py-3">
                <div class="inline-flex items-center gap-1.5">
                  <span class="rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
                    {{ formatPlatformLabel(acc.platform) }}
                  </span>
                  <span
                    v-if="acc.plan"
                    class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200"
                  >
                    {{ formatPlanLabel(acc.plan) }}
                  </span>
                </div>
              </td>
              <td v-if="cols.status" class="px-4 py-3">
                <span
                  class="inline-flex rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                  :class="statusClass(acc.status)"
                >
                  {{ formatStatusLabel(acc.status) }}
                </span>
              </td>
              <td v-if="cols.iq" class="px-4 py-3 tabular-nums text-gray-700 dark:text-gray-200">
                {{ acc.iq_answer !== null && acc.iq_answer !== undefined && acc.iq_answer !== '' ? acc.iq_answer : '无结果' }}
              </td>
              <td v-if="cols.usage" class="px-4 py-3">
                <div class="space-y-1.5">
                  <div
                    v-for="win in resolvedWindows(acc)"
                    :key="win.window"
                    class="flex items-center gap-2"
                  >
                    <span class="w-10 shrink-0 text-[11px] text-gray-500 dark:text-gray-400">
                      {{ win.window === '5h' ? '5 小时' : win.window === '7d' ? '7 天' : win.window }}
                    </span>
                    <div class="h-1.5 w-20 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                      <div
                        class="h-full rounded-full transition-all"
                        :class="usageBarClass(win.used_percent)"
                        :style="{ width: `${clampPct(win.used_percent)}%` }"
                      />
                    </div>
                    <span class="w-9 shrink-0 text-right font-medium tabular-nums text-gray-800 dark:text-gray-100">
                      {{ Math.round(clampPct(win.used_percent)) }}%
                    </span>
                    <span v-if="formatResetCountdown(win.reset_at, nowMs)" class="text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
                      {{ formatResetCountdown(win.reset_at, nowMs) }}后重置
                    </span>
                  </div>
                </div>
              </td>
              <td v-if="cols.source" class="px-4 py-3 text-gray-500 dark:text-gray-400">
                {{ formatSourceLabel(acc.source) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Pagination -->
      <footer
        v-if="filteredAccounts.length > 0"
        class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 px-5 py-3 text-xs dark:border-dark-700"
      >
        <span class="tabular-nums text-gray-500 dark:text-gray-400">
          显示 {{ pageStart + 1 }} 至 {{ Math.min(pageStart + PAGE_SIZE, filteredAccounts.length) }} 共 {{ filteredAccounts.length }} 条结果
        </span>
        <div v-if="totalPages > 1" class="flex items-center gap-1">
          <button
            type="button"
            class="rounded-lg border border-gray-200 px-2.5 py-1 text-gray-600 transition hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700"
            :disabled="page <= 1"
            @click="page--"
          >
            上一页
          </button>
          <template v-for="item in visiblePages" :key="String(item)">
            <span v-if="item === '...'" class="px-1.5 text-gray-400">...</span>
            <button
              v-else
              type="button"
              class="min-w-[28px] rounded-lg border px-2 py-1 tabular-nums transition"
              :class="
                item === page
                  ? 'border-emerald-500 bg-emerald-50 font-semibold text-emerald-700 dark:border-emerald-400 dark:bg-emerald-900/30 dark:text-emerald-300'
                  : 'border-gray-200 text-gray-600 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700'
              "
              @click="page = item"
            >
              {{ item }}
            </button>
          </template>
          <button
            type="button"
            class="rounded-lg border border-gray-200 px-2.5 py-1 text-gray-600 transition hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700"
            :disabled="page >= totalPages"
            @click="page++"
          >
            下一页
          </button>
        </div>
      </footer>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { GroupAccountPoolAccount, GroupAccountPoolResponse, GroupAccountPoolWindow } from '@/api/channelMonitorV4'
import { computeEstimatedWeeklyPercent, formatResetCountdown } from './monitorV4Utils'

const PAGE_SIZE = 10

const props = defineProps<{
  pool: GroupAccountPoolResponse | null
  loading?: boolean
  defaultExpanded?: boolean
}>()

const expanded = ref(props.defaultExpanded ?? true)
const searchQuery = ref('')
const statusFilter = ref<'all' | 'normal' | 'paused' | 'unavailable'>('all')
const planFilter = ref<string>('')
const page = ref(1)
const nowMs = ref(Date.now())
let tickTimer: ReturnType<typeof setInterval> | null = null

const accounts = computed(() => props.pool?.accounts || [])
const serverTimeMs = computed(() => (props.pool?.server_time ? Date.parse(props.pool.server_time) : NaN))
const cols = computed(
  () =>
    props.pool?.columns || {
      name: true,
      platform: true,
      status: true,
      usage: true,
      iq: true,
      source: true,
    },
)

const planBadges = computed(() => {
  const counts = new Map<string, number>()
  for (const acc of accounts.value) {
    const key = normalizePlanKey(acc.plan)
    if (!key) continue
    counts.set(key, (counts.get(key) || 0) + 1)
  }
  const order = ['plus', 'pro', 'pro_max', 'team', 'enterprise', 'max', 'free']
  const list = Array.from(counts.entries()).map(([key, count]) => ({
    key,
    label: formatPlanLabel(key),
    count,
  }))
  list.sort((a, b) => {
    const ia = order.indexOf(a.key)
    const ib = order.indexOf(b.key)
    if (ia !== -1 && ib !== -1) return ia - ib
    if (ia !== -1) return -1
    if (ib !== -1) return 1
    return b.count - a.count
  })
  return list
})

const filteredAccounts = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return accounts.value.filter((acc) => {
    if (planFilter.value && normalizePlanKey(acc.plan) !== planFilter.value) {
      return false
    }
    if (statusFilter.value !== 'all' && normalizeStatusBucket(acc.status) !== statusFilter.value) {
      return false
    }
    if (q) {
      const hay = `${acc.masked_email || ''} ${acc.name || ''}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const totalPages = computed(() => Math.max(1, Math.ceil(filteredAccounts.value.length / PAGE_SIZE)))
const pageStart = computed(() => (page.value - 1) * PAGE_SIZE)
const pagedAccounts = computed(() => filteredAccounts.value.slice(pageStart.value, pageStart.value + PAGE_SIZE))

const visiblePages = computed<Array<number | '...'>>(() => {
  const total = totalPages.value
  const cur = page.value
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1)
  }
  const out: Array<number | '...'> = [1]
  if (cur > 3) out.push('...')
  for (let p = Math.max(2, cur - 1); p <= Math.min(total - 1, cur + 1); p++) {
    out.push(p)
  }
  if (cur < total - 2) out.push('...')
  out.push(total)
  return out
})

watch([searchQuery, statusFilter, planFilter], () => {
  page.value = 1
})

watch(totalPages, (tp) => {
  if (page.value > tp) page.value = tp
})

onMounted(() => {
  tickTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 15_000)
})

onBeforeUnmount(() => {
  if (tickTimer) clearInterval(tickTimer)
})

function togglePlanFilter(key: string) {
  planFilter.value = planFilter.value === key ? '' : key
}

function clearFilters() {
  planFilter.value = ''
  statusFilter.value = 'all'
  searchQuery.value = ''
}

function normalizePlanKey(plan: string | undefined): string {
  return (plan || '').trim().toLowerCase().replace(/[\s-]+/g, '_')
}

function formatPlanLabel(plan: string | undefined): string {
  const key = normalizePlanKey(plan)
  switch (key) {
    case 'plus':
      return 'Plus'
    case 'pro':
      return 'Pro'
    case 'pro_max':
    case 'promax':
      return 'Pro Max'
    case 'team':
      return 'Team'
    case 'enterprise':
      return 'Enterprise'
    case 'max':
      return 'Max'
    case 'free':
      return 'Free'
    default:
      return (plan || '').trim()
  }
}

function formatPlatformLabel(platform: string | undefined): string {
  const p = (platform || '').trim().toLowerCase()
  if (p === 'openai') return 'OpenAI'
  if (p === 'anthropic') return 'Anthropic'
  if (p === 'gemini') return 'Gemini'
  return platform || 'OpenAI'
}

function normalizeStatusBucket(status: string | undefined): 'normal' | 'paused' | 'unavailable' {
  const s = (status || '').trim().toLowerCase()
  if (s === 'paused' || s.includes('暂停')) return 'paused'
  if (s === 'normal' || s === 'active' || s === 'ok' || s.includes('正常')) return 'normal'
  return 'unavailable'
}

function formatStatusLabel(status: string | undefined): string {
  const b = normalizeStatusBucket(status)
  if (b === 'normal') return '正常'
  if (b === 'paused') return '暂停'
  return '暂不可用'
}

function statusClass(status: string | undefined): string {
  const b = normalizeStatusBucket(status)
  if (b === 'normal') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (b === 'paused') return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  return 'bg-rose-50 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
}

function formatSourceLabel(source: string | undefined): string {
  const s = (source || '').trim().toLowerCase()
  if (s === 'synced') return '账号同步'
  if (s === 'estimated') return '估算'
  return source || '账号同步'
}

function resolvedWindows(acc: GroupAccountPoolAccount): GroupAccountPoolWindow[] {
  const list = [...(acc.windows || [])]
  if (acc.estimate) {
    const estPct = computeEstimatedWeeklyPercent(acc, serverTimeMs.value, nowMs.value)
    if (estPct !== null) {
      const idx = list.findIndex((w) => w.window === '7d')
      if (idx >= 0) {
        list[idx] = { ...list[idx], used_percent: estPct }
      } else {
        list.push({ window: '7d', used_percent: estPct, reset_at: acc.estimate.reset_at })
      }
    }
  }
  return list
}

function clampPct(v: number): number {
  if (!Number.isFinite(v)) return 0
  return Math.min(100, Math.max(0, v))
}

function usageBarClass(v: number): string {
  if (v >= 85) return 'bg-amber-500'
  return 'bg-emerald-500'
}
</script>
