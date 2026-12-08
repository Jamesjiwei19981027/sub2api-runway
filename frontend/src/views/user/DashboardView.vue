<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading && !stats" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
      <template v-else-if="stats">
        <UserDashboardStats :stats="stats" :balance="user?.balance || 0" :is-simple="authStore.isSimpleMode" :platform-quotas="platformQuotas" />
        <UserDashboardCharts v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity" :loading="loadingCharts && !trendData.length && !modelStats.length" :trend="trendData" :models="modelStats" @dateRangeChange="loadCharts" @granularityChange="loadCharts" @refresh="refreshAll(true)" />
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
          <div class="lg:col-span-2"><UserDashboardRecentUsage :data="recentUsage" :loading="loadingUsage && !recentUsage.length" /></div>
          <div class="lg:col-span-1"><UserDashboardQuickActions /></div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, defineComponent, h, onMounted, ref } from 'vue'; import { useAuthStore } from '@/stores/auth'; import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'
import AppLayout from '@/components/layout/AppLayout.vue'; import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'; import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import type { UsageLog, TrendDataPoint, ModelStat, PlatformQuotaItem } from '@/types'
import { getMyPlatformQuotas } from '@/api/user'
import { formatDateLocalInput } from '@/utils/format'
import { readViewCache, writeViewCache } from '@/utils/viewCache'

const DASHBOARD_CACHE_TTL_MS = 5 * 60 * 1000

const authStore = useAuthStore(); const user = computed(() => authStore.user)
const DashboardChartsLoading = defineComponent({
  setup: () => () => h('div', { class: 'flex h-80 items-center justify-center' }, [h(LoadingSpinner)])
})
// Keep Chart.js out of the dashboard route's critical chunk so data requests can start sooner.
const UserDashboardCharts = defineAsyncComponent({
  loader: () => import('@/components/user/dashboard/UserDashboardCharts.vue'),
  loadingComponent: DashboardChartsLoading,
  delay: 0
})

const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000))); const endDate = ref(formatDateLocalInput(new Date())); const granularity = ref('day')

const stats = ref<UserStatsType | null>(readViewCache<UserStatsType>('user.dashboard.stats', DASHBOARD_CACHE_TTL_MS))
const loading = ref(false); const loadingUsage = ref(false); const loadingCharts = ref(false)
const cachedCharts = readViewCache<{ trend: TrendDataPoint[]; models: ModelStat[] }>(`user.dashboard.charts:${startDate.value}:${endDate.value}:${granularity.value}`, DASHBOARD_CACHE_TTL_MS)
const trendData = ref<TrendDataPoint[]>(cachedCharts?.trend || [])
const modelStats = ref<ModelStat[]>(cachedCharts?.models || [])
const recentUsage = ref<UsageLog[]>(readViewCache<UsageLog[]>(`user.dashboard.recent:${startDate.value}:${endDate.value}`, DASHBOARD_CACHE_TTL_MS) || [])
const platformQuotas = ref<PlatformQuotaItem[] | null>(readViewCache<PlatformQuotaItem[]>('user.dashboard.quotas', DASHBOARD_CACHE_TTL_MS))

const loadStats = async () => {
  loading.value = !stats.value
  try {
    const data = await usageAPI.getDashboardStats()
    stats.value = data
    writeViewCache('user.dashboard.stats', data)
  } catch (error) {
    console.error('Failed to load dashboard stats:', error)
  } finally {
    loading.value = false
  }
}
const loadCharts = async () => {
  loadingCharts.value = true
  try {
    const res = await Promise.all([
      usageAPI.getDashboardTrend({ start_date: startDate.value, end_date: endDate.value, granularity: granularity.value as any }),
      usageAPI.getDashboardModels({ start_date: startDate.value, end_date: endDate.value })
    ])
    trendData.value = res[0].trend || []
    modelStats.value = res[1].models || []
    writeViewCache(`user.dashboard.charts:${startDate.value}:${endDate.value}:${granularity.value}`, {
      trend: trendData.value,
      models: modelStats.value
    })
  } catch (error) {
    console.error('Failed to load charts:', error)
  } finally {
    loadingCharts.value = false
  }
}
const loadRecent = async () => {
  loadingUsage.value = true
  try {
    const res = await usageAPI.getByDateRange(startDate.value, endDate.value)
    recentUsage.value = res.items.slice(0, 5)
    writeViewCache(`user.dashboard.recent:${startDate.value}:${endDate.value}`, recentUsage.value)
  } catch (error) {
    console.error('Failed to load recent usage:', error)
  } finally {
    loadingUsage.value = false
  }
}
const loadPlatformQuotas = async () => {
  try {
    const data = await getMyPlatformQuotas()
    platformQuotas.value = data.platform_quotas ?? []
    writeViewCache('user.dashboard.quotas', platformQuotas.value)
  } catch (error) {
    console.warn('Failed to load platform quotas:', error)
    if (platformQuotas.value === null) {
      platformQuotas.value = []
    }
  }
}
const refreshAll = (refreshUser = false) => {
  if (refreshUser) {
    authStore.refreshUser().catch((error) => console.error('Failed to refresh dashboard user:', error))
  }
  loadStats()
  loadCharts()
  loadRecent()
  loadPlatformQuotas()
}

onMounted(() => { refreshAll() })
</script>
