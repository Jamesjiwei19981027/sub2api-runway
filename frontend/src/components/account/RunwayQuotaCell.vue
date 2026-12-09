<template>
  <div
    data-testid="runway-quota-cell"
    class="min-w-[190px] space-y-1 text-xs"
  >
    <!-- Plan + Workspace badge row -->
    <div class="flex flex-wrap items-center gap-1">
      <span
        v-if="planLabel"
        data-testid="runway-quota-plan"
        class="inline-block max-w-[140px] truncate rounded bg-purple-100 px-1.5 py-0.5 text-[10px] font-medium text-purple-800 dark:bg-purple-900/40 dark:text-purple-300"
        :title="workspaceTooltip"
      >
        {{ planLabel }}
      </span>
      <span
        v-if="tokenStatusLabel"
        data-testid="runway-quota-token-status"
        class="inline-block rounded px-1.5 py-0.5 text-[10px] font-medium"
        :class="tokenStatusClass"
        :title="tokenExpiryTooltip"
      >
        {{ tokenStatusLabel }}
      </span>
    </div>

    <!-- Credits balance + progress bar -->
    <div v-if="creditsDisplay" class="space-y-0.5">
      <div
        data-testid="runway-quota-credits"
        class="flex items-center justify-between gap-2 text-[11px] font-medium text-gray-800 dark:text-gray-200"
      >
        <span>{{ creditsDisplay }}</span>
        <span v-if="creditsPercent !== null" class="font-mono text-[10px] text-gray-500 dark:text-gray-400">
          {{ creditsPercent }}%
        </span>
      </div>
      <div
        v-if="creditsPercent !== null"
        class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700"
      >
        <div
          class="h-full rounded-full transition-all"
          :class="creditsBarClass"
          :style="{ width: `${creditsPercent}%` }"
        ></div>
      </div>
    </div>
    <div v-else class="text-[11px] text-gray-400 dark:text-gray-500">
      {{ text.noSnapshot }}
    </div>

    <!-- Workspace ID + Refresh button row -->
    <div class="flex flex-wrap items-center justify-between gap-1.5">
      <span
        v-if="workspaceShortLabel"
        class="max-w-[130px] truncate font-mono text-[10px] text-gray-500 dark:text-gray-400"
        :title="workspaceTooltip"
      >
        {{ workspaceShortLabel }}
      </span>
      <button
        type="button"
        data-testid="runway-quota-refresh"
        class="inline-flex items-center gap-0.5 whitespace-nowrap rounded px-1.5 py-0.5 text-[10px] font-medium leading-4 text-blue-600 transition-colors hover:bg-blue-50 disabled:cursor-not-allowed disabled:opacity-50 dark:text-blue-400 dark:hover:bg-blue-900/30"
        :disabled="loading"
        :title="text.refreshTooltip"
        @click="handleRefresh"
      >
        <svg
          class="h-2.5 w-2.5"
          :class="{ 'animate-spin': loading }"
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
          />
        </svg>
        {{ loading ? text.refreshing : text.refresh }}
      </button>
    </div>

    <div
      v-if="error"
      class="truncate text-[10px] leading-4 text-red-600 dark:text-red-400"
      :title="error"
    >
      {{ error }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { inspectRunwayAccount, type RunwayMetadata } from '@/api/admin/runway'
import type { Account } from '@/types'

const props = defineProps<{
  account: Account
}>()

const emit = defineEmits<{
  'account-updated': [account: Account]
}>()

const { locale } = useI18n()
const loading = ref(false)
const error = ref('')
const liveMeta = ref<RunwayMetadata | null>(null)
const liveExpiresAt = ref<number | null>(null)

watch(
  () => props.account.id,
  () => {
    loading.value = false
    liveMeta.value = null
    liveExpiresAt.value = null
    error.value = ''
  }
)

const boundTeamId = computed(() =>
  String(props.account.credentials?.team_id || props.account.credentials?.workspace_id || '').trim()
)

const metadata = computed<RunwayMetadata | null>(() => {
  const raw = props.account.extra?.runway_metadata
  const propMeta = raw && typeof raw === 'object' ? (raw as RunwayMetadata) : null
  let chosen: RunwayMetadata | null = null
  if (liveMeta.value && propMeta) {
    const liveTs = typeof liveMeta.value.updated_at === 'number' ? liveMeta.value.updated_at : 0
    const propTs = typeof propMeta.updated_at === 'number' ? propMeta.updated_at : 0
    chosen = propTs > liveTs ? propMeta : liveMeta.value
  } else {
    chosen = liveMeta.value || propMeta
  }
  // Never display cached plan/credits belonging to a different workspace after team_id changes.
  if (chosen && boundTeamId.value && chosen.team_id && chosen.team_id.trim() !== boundTeamId.value) {
    return null
  }
  return chosen
})

const effectiveExpiresAt = computed<number | null>(() => {
  if (liveExpiresAt.value && liveExpiresAt.value > 0) return liveExpiresAt.value
  const raw = props.account.credentials?.expires_at
  const parsed = typeof raw === 'number' ? raw : typeof raw === 'string' ? Number(raw) : NaN
  return Number.isFinite(parsed) && parsed > 0 ? parsed : null
})

const planLabel = computed(() => metadata.value?.current_plan || '')

const workspaceShortLabel = computed(() => {
  const m = metadata.value
  const teamId = String(
    m?.team_id || props.account.credentials?.team_id || props.account.credentials?.workspace_id || ''
  )
  return m?.team_name || teamId
})

const workspaceTooltip = computed(() => {
  const m = metadata.value
  const teamId = String(
    m?.team_id || props.account.credentials?.team_id || props.account.credentials?.workspace_id || ''
  )
  const parts: string[] = []
  if (m?.team_name) parts.push(m.team_name)
  if (teamId) parts.push(`Workspace: ${teamId}`)
  if (m?.current_plan) parts.push(`Plan: ${m.current_plan}`)
  if (m?.plan_expiration) parts.push(`Plan Exp: ${m.plan_expiration}`)
  return parts.join(' · ')
})

const creditsRemaining = computed<number | null>(() => {
  const val = metadata.value?.credits_remaining
  return typeof val === 'number' && Number.isFinite(val) ? val : null
})

const creditsPermitted = computed<number | null>(() => {
  const val = metadata.value?.credits_permitted
  return typeof val === 'number' && Number.isFinite(val) && val > 0 ? val : null
})

const creditsDisplay = computed(() => {
  if (creditsRemaining.value === null) return ''
  if (creditsPermitted.value !== null) {
    return `${creditsRemaining.value.toLocaleString()} / ${creditsPermitted.value.toLocaleString()} credits`
  }
  return `${creditsRemaining.value.toLocaleString()} credits`
})

const creditsPercent = computed<number | null>(() => {
  if (creditsRemaining.value === null || creditsPermitted.value === null) return null
  return Math.max(0, Math.min(100, Math.round((creditsRemaining.value / creditsPermitted.value) * 100)))
})

const creditsBarClass = computed(() => {
  if (creditsPercent.value === null) return 'bg-emerald-500'
  if (creditsPercent.value <= 10) return 'bg-red-500'
  if (creditsPercent.value <= 25) return 'bg-amber-500'
  return 'bg-emerald-500'
})

const tokenExpiryState = computed<'expired' | 'soon' | 'ok' | 'none'>(() => {
  const exp = effectiveExpiresAt.value
  if (!exp) return 'none'
  const remainMs = exp * 1000 - Date.now()
  if (remainMs <= 0) return 'expired'
  if (remainMs <= 24 * 60 * 60 * 1000) return 'soon'
  return 'ok'
})

const tokenStatusLabel = computed(() => {
  if (tokenExpiryState.value === 'expired') return text.value.tokenExpired
  if (tokenExpiryState.value === 'soon') return text.value.tokenExpiringSoon
  return ''
})

const tokenStatusClass = computed(() => {
  if (tokenExpiryState.value === 'expired') {
    return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
  }
  return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
})

const tokenExpiryTooltip = computed(() => {
  const exp = effectiveExpiresAt.value
  if (!exp) return ''
  try {
    return `${text.value.tokenExpires}: ${new Date(exp * 1000).toLocaleString()}`
  } catch {
    return ''
  }
})

async function handleRefresh() {
  if (loading.value) return
  const targetAccountId = props.account.id
  loading.value = true
  error.value = ''
  try {
    const res = await inspectRunwayAccount(targetAccountId)
    if (props.account.id !== targetAccountId) return
    let nextMeta: RunwayMetadata | null = null
    if (res.metadata) {
      nextMeta = res.metadata
    } else if (res.teams?.length) {
      const current = res.teams.find((t) => t.id === res.current_team_id) || res.teams[0]
      nextMeta = {
        team_id: current.id,
        team_name: current.team_name,
        current_plan: current.current_plan,
        plan_expiration: current.plan_expiration,
        credits_remaining: current.credits_remaining,
        credits_permitted: current.credits_permitted,
        updated_at: res.updated_at
      }
    }
    if (nextMeta) {
      liveMeta.value = nextMeta
    }
    if (res.expires_at) {
      liveExpiresAt.value = res.expires_at
    }
    if (nextMeta || res.expires_at) {
      const nextExtra = {
        ...(props.account.extra || {}),
        ...(nextMeta ? { runway_metadata: nextMeta } : {})
      }
      const nextCredentials = {
        ...(props.account.credentials || {}),
        ...(res.expires_at ? { expires_at: res.expires_at } : {})
      }
      emit('account-updated', {
        ...props.account,
        extra: nextExtra,
        credentials: nextCredentials
      })
    }
  } catch (err: unknown) {
    if (props.account.id !== targetAccountId) return
    const e = err as { message?: string; response?: { data?: { message?: string } } }
    error.value = e?.response?.data?.message || e?.message || text.value.refreshFailed
  } finally {
    if (props.account.id === targetAccountId) {
      loading.value = false
    }
  }
}

const text = computed(() =>
  locale.value.startsWith('zh')
    ? {
        noSnapshot: '未刷新积分',
        refresh: '刷新积分',
        refreshing: '刷新中',
        refreshTooltip: '在线拉取 Runway 套餐与剩余 Credits',
        refreshFailed: '刷新失败',
        tokenExpired: 'Token 已过期',
        tokenExpiringSoon: 'Token 即将过期',
        tokenExpires: 'Token 有效期至'
      }
    : {
        noSnapshot: 'No credits snapshot',
        refresh: 'Refresh',
        refreshing: 'Refreshing',
        refreshTooltip: 'Fetch live Runway plan and remaining credits',
        refreshFailed: 'Refresh failed',
        tokenExpired: 'Token Expired',
        tokenExpiringSoon: 'Expiring Soon',
        tokenExpires: 'Token expires'
      }
)
</script>
