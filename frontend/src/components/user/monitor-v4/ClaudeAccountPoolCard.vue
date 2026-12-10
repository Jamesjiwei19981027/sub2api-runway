<template>
  <section class="overflow-hidden rounded-2xl border border-gray-200/80 bg-white/95 shadow-sm dark:border-dark-700 dark:bg-dark-800/95">
    <header class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-4 dark:border-dark-700">
      <div class="flex flex-wrap items-center gap-2.5">
        <h3 class="text-base font-bold text-gray-900 dark:text-white">Claude 账号池</h3>
        <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
          {{ accounts.length }} 个账号
        </span>
        <span
          v-if="pool?.sync_failed"
          class="rounded-full bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-rose-700 dark:bg-rose-900/30 dark:text-rose-300"
        >
          上游同步异常（展示缓存）
        </span>
      </div>
      <div class="text-xs tabular-nums text-gray-400 dark:text-gray-500">
        <template v-if="pool?.updated">
          数据更新于 {{ formatMonthDayTimeSecondsUTC8(pool.updated) }} UTC+8
        </template>
      </div>
    </header>

    <div class="overflow-x-auto">
      <table class="min-w-full divide-y divide-gray-100 text-left text-xs dark:divide-dark-700">
        <thead class="bg-gray-50/70 text-[11px] font-medium text-gray-500 dark:bg-dark-900/50 dark:text-gray-400">
          <tr>
            <th class="w-12 px-4 py-3">#</th>
            <th v-if="cols.name" class="px-4 py-3">名称</th>
            <th v-if="cols.platform" class="px-4 py-3">平台/类型</th>
            <th v-if="cols.status" class="px-4 py-3">状态</th>
            <th class="px-4 py-3">调度</th>
            <th v-if="cols.usage" class="min-w-[210px] px-4 py-3">用量窗口</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700/80">
          <tr v-if="loading && accounts.length === 0">
            <td colspan="6" class="px-4 py-10 text-center text-gray-400 dark:text-gray-500">
              正在加载 Claude 账号池...
            </td>
          </tr>
          <tr v-else-if="pagedAccounts.length === 0">
            <td colspan="6" class="px-4 py-10 text-center text-gray-400 dark:text-gray-500">
              暂无可展示的 Claude 账号
            </td>
          </tr>
          <tr
            v-for="(acc, idx) in pagedAccounts"
            :key="pageStart + idx"
            class="transition hover:bg-gray-50/60 dark:hover:bg-dark-700/30"
          >
            <td class="px-4 py-3.5 tabular-nums text-gray-400 dark:text-gray-500">
              {{ pageStart + idx + 1 }}
            </td>
            <td v-if="cols.name" class="px-4 py-3.5">
              <div class="font-semibold text-gray-900 dark:text-white">******@gmail.com</div>
              <div class="mt-0.5 text-[11px] text-gray-400 dark:text-gray-500">******@gmail.com</div>
            </td>
            <td v-if="cols.platform" class="px-4 py-3.5">
              <div class="flex flex-col items-start gap-1">
                <span class="inline-flex items-center gap-1 rounded-md bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300">
                  Anthropic · OAuth
                </span>
                <span
                  v-if="acc.plan"
                  class="inline-flex rounded bg-indigo-50 px-1.5 py-0.5 text-[11px] font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                >
                  {{ acc.plan }}
                </span>
              </div>
            </td>
            <td v-if="cols.status" class="px-4 py-3.5">
              <span
                class="inline-flex rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                :class="statusBadgeClass(acc.status)"
              >
                {{ acc.status || '正常' }}
              </span>
            </td>
            <td class="px-4 py-3.5">
              <span
                class="inline-flex h-5 w-9 items-center rounded-full p-0.5 transition"
                :class="acc.scheduled ? 'bg-teal-600 dark:bg-teal-500' : 'bg-gray-300 dark:bg-dark-600'"
                :aria-label="acc.scheduled ? '参与调度' : '未调度'"
              >
                <span
                  class="h-4 w-4 rounded-full bg-white shadow-xs transition-transform"
                  :class="acc.scheduled ? 'translate-x-4' : 'translate-x-0'"
                />
              </span>
            </td>
            <td v-if="cols.usage" class="px-4 py-3.5">
              <div class="space-y-1.5">
                <div class="flex items-center gap-2">
                  <span class="w-6 shrink-0 rounded bg-indigo-50 px-1 py-0.5 text-center text-[10px] font-semibold text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300">
                    5h
                  </span>
                  <div class="h-1.5 w-20 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                    <div
                      class="h-full rounded-full transition-all"
                      :class="barColorClass(acc.five)"
                      :style="{ width: `${clampPct(acc.five)}%` }"
                    />
                  </div>
                  <span class="w-9 shrink-0 text-right font-medium tabular-nums" :class="pctTextClass(acc.five)">
                    {{ Math.round(clampPct(acc.five)) }}%
                  </span>
                  <span class="text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
                    {{ formatResetCountdown(acc.five_end, nowMs) }}
                  </span>
                </div>
                <div class="flex items-center gap-2">
                  <span class="w-6 shrink-0 rounded bg-emerald-50 px-1 py-0.5 text-center text-[10px] font-semibold text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300">
                    7d
                  </span>
                  <div class="h-1.5 w-20 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                    <div
                      class="h-full rounded-full transition-all"
                      :class="barColorClass(acc.seven)"
                      :style="{ width: `${clampPct(acc.seven)}%` }"
                    />
                  </div>
                  <span class="w-9 shrink-0 text-right font-medium tabular-nums" :class="pctTextClass(acc.seven)">
                    {{ Math.round(clampPct(acc.seven)) }}%
                  </span>
                  <span class="text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
                    {{ formatResetCountdown(acc.seven_end, nowMs) }}
                  </span>
                </div>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Pagination -->
    <footer
      v-if="totalPages > 1"
      class="flex items-center justify-between border-t border-gray-100 px-5 py-3 text-xs dark:border-dark-700"
    >
      <span class="text-gray-500 dark:text-gray-400">
        共 {{ accounts.length }} 个账号
      </span>
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="rounded-lg border border-gray-200 px-2.5 py-1 text-gray-600 transition hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700"
          :disabled="page <= 1"
          @click="page--"
        >
          上一页
        </button>
        <span class="tabular-nums text-gray-600 dark:text-gray-300">{{ page }} / {{ totalPages }}</span>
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
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { ClaudeMonitorPoolResponse } from '@/api/channelMonitorV4'
import { formatMonthDayTimeSecondsUTC8, formatResetCountdown } from './monitorV4Utils'

const PAGE_SIZE = 20

const props = defineProps<{
  pool: ClaudeMonitorPoolResponse | null
  loading?: boolean
}>()

const page = ref(1)
const nowMs = ref(Date.now())
let tickTimer: ReturnType<typeof setInterval> | null = null

const accounts = computed(() => props.pool?.accounts || [])
const cols = computed(() => props.pool?.columns || { name: true, platform: true, status: true, usage: true })
const totalPages = computed(() => Math.max(1, Math.ceil(accounts.value.length / PAGE_SIZE)))
const pageStart = computed(() => (page.value - 1) * PAGE_SIZE)
const pagedAccounts = computed(() => accounts.value.slice(pageStart.value, pageStart.value + PAGE_SIZE))

watch(totalPages, (tp) => {
  if (page.value > tp) page.value = tp
})

onMounted(() => {
  tickTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 30_000)
})

onBeforeUnmount(() => {
  if (tickTimer) clearInterval(tickTimer)
})

function clampPct(v: number): number {
  if (!Number.isFinite(v)) return 0
  return Math.min(100, Math.max(0, v))
}

function barColorClass(v: number): string {
  if (v >= 90) return 'bg-rose-500'
  if (v >= 75) return 'bg-amber-500'
  return 'bg-emerald-500'
}

function pctTextClass(v: number): string {
  if (v >= 90) return 'text-rose-600 dark:text-rose-400'
  if (v >= 75) return 'text-amber-600 dark:text-amber-400'
  return 'text-gray-700 dark:text-gray-200'
}

function statusBadgeClass(status: string): string {
  const s = (status || '').toLowerCase()
  if (s.includes('正常') || s === 'active' || s === 'normal') {
    return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  }
  if (s.includes('暂停') || s === 'paused') {
    return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}
</script>
