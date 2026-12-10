<template>
  <AppLayout>
    <div class="v4-monitor-page mx-auto max-w-[1320px] space-y-5 pb-12">
      <!-- Top Toolbar -->
      <section class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2.5">
          <input
            v-model="groupSearch"
            type="search"
            placeholder="搜索分组名称"
            class="w-48 rounded-xl border border-gray-200 bg-white px-3.5 py-2 text-xs text-gray-800 shadow-xs placeholder-gray-400 transition focus:border-emerald-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100 dark:placeholder-gray-500 sm:w-56"
          />
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-gray-200 bg-white px-3.5 py-2 text-xs font-medium text-gray-700 shadow-xs transition hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
            :disabled="loading || refreshing"
            @click="refreshAll"
          >
            <Icon name="refresh" size="xs" :class="loading || refreshing ? 'animate-spin' : ''" />
            <span>刷新</span>
          </button>
          <RouterLink
            v-if="isAdmin"
            to="/admin/channels/monitor?tab=upstream-sync"
            class="inline-flex items-center gap-1 rounded-xl border border-emerald-200 bg-emerald-50/70 px-3 py-2 text-xs font-medium text-emerald-700 transition hover:bg-emerald-100/80 dark:border-emerald-800/60 dark:bg-emerald-900/20 dark:text-emerald-300 dark:hover:bg-emerald-900/40"
          >
            上游同步设置
          </RouterLink>
        </div>

        <div class="flex flex-wrap items-center gap-3 text-xs tabular-nums text-gray-500 dark:text-gray-400">
          <span
            v-if="matrix?.sync_meta?.stale"
            class="rounded-full bg-amber-50 px-2.5 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
          >
            数据同步延迟（展示缓存）
          </span>
          <span v-if="matrix?.coverage?.data_through">
            数据更新至 {{ formatMonthDayHourMinUTC8(matrix.coverage.data_through) }}
          </span>
          <span v-else-if="loading">加载中...</span>
        </div>
      </section>

      <!-- Group Tabs -->
      <nav
        v-if="filteredItems.length > 0"
        class="flex flex-wrap items-center gap-2"
        aria-label="渠道分组"
      >
        <button
          v-for="item in filteredItems"
          :key="itemKey(item)"
          type="button"
          :aria-pressed="activeKey === itemKey(item)"
          class="rounded-xl border px-3.5 py-1.5 text-xs font-medium shadow-2xs transition"
          :class="
            activeKey === itemKey(item)
              ? 'border-emerald-500 bg-white font-semibold text-emerald-700 ring-1 ring-emerald-500/30 dark:border-emerald-400 dark:bg-dark-800 dark:text-emerald-300'
              : 'border-gray-200 bg-white/80 text-gray-600 hover:bg-white hover:text-gray-900 dark:border-dark-700 dark:bg-dark-800/70 dark:text-gray-300 dark:hover:bg-dark-800'
          "
          @click="selectGroup(itemKey(item))"
        >
          {{ item.monitor_name }}
        </button>
      </nav>

      <!-- Loading Skeleton -->
      <section v-if="loading && !activeItem" class="space-y-4" aria-hidden="true">
        <div class="h-12 animate-pulse rounded-2xl bg-gray-100 dark:bg-dark-800" />
        <div class="h-32 animate-pulse rounded-2xl bg-gray-100 dark:bg-dark-800" />
        <div class="h-64 animate-pulse rounded-2xl bg-gray-100 dark:bg-dark-800" />
      </section>

      <!-- Error State -->
      <section
        v-else-if="errorMessage && !activeItem"
        class="rounded-2xl border border-rose-200 bg-rose-50/70 p-6 text-center text-sm text-rose-700 dark:border-rose-900/50 dark:bg-rose-950/30 dark:text-rose-300"
      >
        <p>{{ errorMessage }}</p>
        <button
          type="button"
          class="mt-3 rounded-lg bg-rose-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-rose-700"
          @click="refreshAll"
        >
          重新加载
        </button>
      </section>

      <!-- Empty State -->
      <section
        v-else-if="!activeItem"
        class="rounded-2xl border border-gray-200/80 bg-white/95 p-10 text-center shadow-xs dark:border-dark-700 dark:bg-dark-800/95"
      >
        <p class="text-sm font-medium text-gray-700 dark:text-gray-200">
          {{ groupSearch.trim() ? '暂无可见分组' : '暂未同步到上游渠道状态数据' }}
        </p>
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{
            groupSearch.trim()
              ? '请清空搜索关键词后查看全部分组'
              : '管理员配置上游渠道同步后，每小时 :10 / :40 会自动更新 48 小时状态、鹈鹕测试记录与号池明细。'
          }}
        </p>
        <RouterLink
          v-if="isAdmin && !groupSearch.trim()"
          to="/admin/channels/monitor?tab=upstream-sync"
          class="mt-4 inline-flex items-center rounded-xl bg-emerald-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-emerald-700"
        >
          前往配置上游渠道同步
        </RouterLink>
      </section>

      <!-- Active Group Content -->
      <template v-else>
        <!-- Group Header -->
        <header class="flex flex-wrap items-end justify-between gap-4 pt-1">
          <div class="min-w-0">
            <h2 class="text-xl font-black tracking-tight text-gray-900 dark:text-white">
              {{ activeItem.monitor_name }}
            </h2>
            <p class="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400">
              <span>{{ activeItem.platform }}</span>
              <span aria-hidden="true">·</span>
              <span>{{ activeItem.group_name }}</span>
              <template v-if="activeItem.models && activeItem.models.length > 0">
                <span aria-hidden="true">·</span>
                <span class="font-mono text-[11px]">{{ activeItem.models.join(' / ') }}</span>
              </template>
              <span aria-hidden="true">·</span>
              <span>最近 48 小时</span>
            </p>
          </div>
          <div class="flex items-baseline gap-2 text-xs">
            <span class="text-gray-500 dark:text-gray-400">请求成功率</span>
            <span
              class="text-base font-black tabular-nums"
              :class="successRateTextClass(activeItem.metrics?.success_rate)"
            >
              {{ formatPercent(activeItem.metrics?.success_rate) }}
            </span>
          </div>
        </header>

        <!-- 48-Hour Status Strip -->
        <HourlyStatusStrip
          :key="`strip-${itemKey(activeItem)}`"
          :slots="activeSlots"
          :selected-index="selectedSlotIndex"
          :has-artworks="showPelicanGallery"
          @select="selectedSlotIndex = $event"
        />

        <!-- Pelican Hourly Artworks Gallery (OpenAI GPT groups) -->
        <PelicanArtworkGallery
          v-if="showPelicanGallery"
          :key="`gallery-${itemKey(activeItem)}`"
          :slots="activeSlots"
          :selected-index="selectedSlotIndex"
          :primary-model="activeItem.primary_model || activeItem.models?.[0]"
          :group-title="activeItem.group_name || activeItem.monitor_name"
          @select="selectedSlotIndex = $event"
        />

        <!-- Claude Pool Card -->
        <ClaudeAccountPoolCard
          v-if="showClaudePool"
          :key="`claude-pool-${activeItem.group_id}`"
          :pool="claudePool"
          :loading="claudePoolLoading"
        />

        <!-- Generic / OpenAI Group Account Pool Card -->
        <GroupAccountPoolCard
          v-else-if="showGroupPool"
          :key="`group-pool-${activeItem.group_id}`"
          :pool="activeGroupPool"
          :loading="groupPoolLoading"
          :default-expanded="activeItem.platform.toLowerCase() === 'openai'"
        />
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAuthStore } from '@/stores/auth'
import {
  channelMonitorV4API,
  type ChannelMonitorV4Item,
  type ChannelMonitorV4MatrixResponse,
  type ClaudeMonitorPoolResponse,
  type GroupAccountPoolResponse,
} from '@/api/channelMonitorV4'
import HourlyStatusStrip from '@/components/user/monitor-v4/HourlyStatusStrip.vue'
import PelicanArtworkGallery from '@/components/user/monitor-v4/PelicanArtworkGallery.vue'
import ClaudeAccountPoolCard from '@/components/user/monitor-v4/ClaudeAccountPoolCard.vue'
import GroupAccountPoolCard from '@/components/user/monitor-v4/GroupAccountPoolCard.vue'
import {
  buildHourlySlots,
  formatMonthDayHourMinUTC8,
  formatPercent,
  supportsPelicanArtworks,
} from '@/components/user/monitor-v4/monitorV4Utils'

const authStore = useAuthStore()
const isAdmin = computed(() => authStore.isAdmin)

const loading = ref(true)
const refreshing = ref(false)
const errorMessage = ref('')
const groupSearch = ref('')
const activeKey = ref('')
const selectedSlotIndex = ref(47)

const matrix = ref<ChannelMonitorV4MatrixResponse | null>(null)
const poolVisible = ref(false)
const claudePool = ref<ClaudeMonitorPoolResponse | null>(null)
const claudePoolLoading = ref(false)
const groupPools = ref<Record<number, GroupAccountPoolResponse>>({})
const groupPoolLoading = ref(false)

let matrixPollTimer: ReturnType<typeof setInterval> | null = null

function itemKey(item: ChannelMonitorV4Item): string {
  return `${item.monitor_id}-${item.group_id}-${item.monitor_name}`
}

const filteredItems = computed(() => {
  const items = matrix.value?.items || []
  const q = groupSearch.value.trim().toLowerCase()
  if (!q) return items
  return items.filter((item) => {
    const fields = [item.monitor_name, item.group_name, item.platform, ...(item.models || [])]
    return fields.some((f) => (f || '').toLowerCase().includes(q))
  })
})

const activeItem = computed<ChannelMonitorV4Item | null>(() => {
  if (filteredItems.value.length === 0) return null
  return filteredItems.value.find((it) => itemKey(it) === activeKey.value) || filteredItems.value[0]
})

const activeSlots = computed(() => {
  if (!activeItem.value) return []
  return buildHourlySlots(matrix.value?.coverage, activeItem.value.buckets, activeItem.value.artworks)
})

const showPelicanGallery = computed(() => supportsPelicanArtworks(activeItem.value))

const isClaudeGroup = computed(() => {
  const item = activeItem.value
  if (!item) return false
  if (item.has_claude_pool) return true
  return item.platform.toLowerCase() === 'anthropic' && item.monitor_name.trim().toLowerCase() === 'claude'
})

const showClaudePool = computed(() => {
  if (!poolVisible.value || !isClaudeGroup.value) return false
  return claudePoolLoading.value || (claudePool.value?.accounts?.length ?? 0) > 0
})

const activeGroupPool = computed<GroupAccountPoolResponse | null>(() => {
  const gid = activeItem.value?.group_id
  if (!gid) return null
  return groupPools.value[gid] ?? null
})

const showGroupPool = computed(() => {
  if (!poolVisible.value || !activeItem.value || isClaudeGroup.value) return false
  if (activeItem.value.has_group_pool) return true
  return Boolean(activeGroupPool.value?.configured && activeGroupPool.value.accounts.length > 0)
})

watch(filteredItems, (list) => {
  if (list.length === 0) return
  if (!list.some((it) => itemKey(it) === activeKey.value)) {
    activeKey.value = itemKey(list[0])
  }
})

watch(
  activeKey,
  () => {
    selectedSlotIndex.value = Math.max(0, activeSlots.value.length - 1)
    if (activeItem.value && poolVisible.value) {
      void loadPoolForItem(activeItem.value, false)
    }
  },
  { immediate: false },
)

function selectGroup(key: string) {
  activeKey.value = key
}

async function loadPoolForItem(item: ChannelMonitorV4Item, force: boolean) {
  if (!poolVisible.value) return
  if (item.has_claude_pool || (item.platform.toLowerCase() === 'anthropic' && item.monitor_name.trim().toLowerCase() === 'claude')) {
    if (!force && claudePool.value && claudePool.value.accounts.length > 0) return
    claudePoolLoading.value = true
    try {
      claudePool.value = await channelMonitorV4API.getClaudePool()
    } catch {
      // Keep previous cached pool on transient error
    } finally {
      claudePoolLoading.value = false
    }
    return
  }
  if (item.group_id > 0) {
    if (!force && groupPools.value[item.group_id]) return
    groupPoolLoading.value = true
    try {
      const data = await channelMonitorV4API.getGroupPool(item.group_id)
      groupPools.value = { ...groupPools.value, [item.group_id]: data }
    } catch {
      // Keep previous cached pool on transient error
    } finally {
      groupPoolLoading.value = false
    }
  }
}

async function loadAll(isManualRefresh: boolean) {
  if (isManualRefresh) {
    refreshing.value = true
  } else if (!matrix.value) {
    loading.value = true
  }
  errorMessage.value = ''
  try {
    const [matrixResp, accessResp] = await Promise.all([
      channelMonitorV4API.getMatrix(isAdmin.value),
      channelMonitorV4API.getAccountPoolAccess().catch(() => ({ visible: false })),
    ])
    const wasEmpty = !matrix.value
    matrix.value = matrixResp
    poolVisible.value = Boolean(accessResp?.visible)
    if (!activeKey.value && matrixResp.items.length > 0) {
      activeKey.value = itemKey(matrixResp.items[0])
    }
    const maxIdx = Math.max(0, activeSlots.value.length - 1)
    if (wasEmpty || selectedSlotIndex.value > maxIdx) {
      selectedSlotIndex.value = maxIdx
    }
    if (activeItem.value && poolVisible.value) {
      await loadPoolForItem(activeItem.value, isManualRefresh)
    }
  } catch (err: any) {
    errorMessage.value = err?.message || '加载渠道状态失败，请稍后重试'
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

function refreshAll() {
  void loadAll(true)
}

function handleVisibilityChange() {
  if (!document.hidden) {
    void loadAll(false)
  }
}

onMounted(() => {
  void loadAll(false)
  matrixPollTimer = setInterval(() => {
    if (!document.hidden) {
      void loadAll(false)
    }
  }, 60_000)
  document.addEventListener('visibilitychange', handleVisibilityChange)
})

onBeforeUnmount(() => {
  if (matrixPollTimer) clearInterval(matrixPollTimer)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
})

function successRateTextClass(rate: number | null | undefined): string {
  if (rate === null || rate === undefined || !Number.isFinite(rate)) {
    return 'text-gray-400 dark:text-gray-500'
  }
  if (rate < 0.8) return 'text-rose-600 dark:text-rose-400'
  if (rate < 0.9) return 'text-amber-600 dark:text-amber-300'
  return 'text-emerald-600 dark:text-emerald-400'
}
</script>
