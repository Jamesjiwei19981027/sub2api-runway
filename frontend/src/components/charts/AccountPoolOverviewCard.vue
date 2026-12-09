<template>
  <div class="card p-4" data-testid="account-pool-overview-card">
    <!-- Header -->
    <div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.dashboard.accountPoolOverview.title') }}
          </h3>
          <span
            v-if="summary"
            class="inline-flex items-center rounded-full bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
          >
            {{
              t('admin.dashboard.accountPoolOverview.summaryTotal', {
                active: summary.active_accounts,
                total: summary.total_accounts
              })
            }}
          </span>
          <span
            v-if="summary && summary.api_key_accounts > 0"
            class="inline-flex items-center rounded-full bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300"
          >
            {{
              t('admin.dashboard.accountPoolOverview.summaryProbed', {
                probed: summary.probed_api_key_accounts,
                apiKey: summary.api_key_accounts
              })
            }}
          </span>
          <span
            v-if="summary"
            class="inline-flex items-center rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium dark:bg-emerald-900/20"
            :class="netRevenueTextClass(summary.total_actual_cost, summary.total_account_cost)"
            :title="
              t('admin.dashboard.netRevenueMargin', {
                amount: formatSignedNetRevenue(summary.total_actual_cost, summary.total_account_cost),
                margin: formatProfitMargin(summary.total_actual_cost, summary.total_account_cost)
              })
            "
          >
            {{
              t('admin.dashboard.accountPoolOverview.summaryNetRevenue', {
                amount: formatSignedNetRevenue(summary.total_actual_cost, summary.total_account_cost)
              })
            }}
          </span>
        </div>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.dashboard.accountPoolOverview.subtitle') }}
        </p>
      </div>

      <!-- Controls -->
      <div class="flex flex-wrap items-center gap-2">
        <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300">
          <input
            v-model="onlyWithTraffic"
            type="checkbox"
            class="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 dark:border-dark-600 dark:bg-dark-800"
          />
          <span>{{ t('admin.dashboard.accountPoolOverview.onlyWithTraffic') }}</span>
        </label>

        <button
          v-if="eligibleBatchProbeIds.length > 0"
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1.5 px-2.5 py-1 text-xs"
          :disabled="batchProbing || loading"
          data-testid="account-pool-batch-probe"
          @click="handleBatchProbe"
        >
          <Icon name="refresh" size="xs" :class="{ 'animate-spin': batchProbing }" />
          <span>
            {{
              batchProbing
                ? t('admin.dashboard.accountPoolOverview.probing')
                : t('admin.dashboard.accountPoolOverview.batchProbe')
            }}
          </span>
        </button>

        <button
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1.5 px-2.5 py-1 text-xs"
          :disabled="loading"
          data-testid="account-pool-open-recalc"
          @click="openRecalcModal()"
        >
          <span>校准历史成本</span>
        </button>

        <button
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1 px-2.5 py-1 text-xs"
          :disabled="loading"
          @click="emit('refresh')"
        >
          <Icon name="refresh" size="xs" :class="{ 'animate-spin': loading }" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>
    </div>

    <!-- 上游倍率偏差预警横幅：防止账号倍率停留在 1.000x 而上游实际是 0.06x/0.08x 导致账面假亏 -->
    <div
      v-if="mismatchedItems.length > 0"
      data-testid="account-pool-rate-mismatch-banner"
      class="mb-3 flex flex-col gap-2.5 rounded-xl border border-amber-300 bg-amber-50/90 px-3.5 py-2.5 text-xs text-amber-950 dark:border-amber-700/70 dark:bg-amber-950/35 dark:text-amber-200 sm:flex-row sm:items-center sm:justify-between"
    >
      <div class="space-y-1">
        <p class="font-semibold">
          检测到 {{ mismatchedItems.length }} 个上游账号的「本机倍率」与上游真实倍率不一致（例如上游为
          {{ formatMultiplier(mismatchedItems[0].probe_resolved_rate ?? 1) }}x，本机记账为
          {{ formatMultiplier(mismatchedItems[0].rate_multiplier) }}x）
        </p>
        <p class="text-[11px] opacity-90">
          这会导致系统把上游成本算高数倍甚至十几倍、面板实际营收失真；点击右侧一键对齐并开启自动同步，随后可校准历史账单。
        </p>
        <label
          v-if="hasOpenAIMismatchWithoutLongContext"
          class="inline-flex cursor-pointer items-center gap-1.5 pt-0.5 text-[11px] font-medium"
        >
          <input
            v-model="enableOpenAILongContextOnSync"
            data-testid="account-pool-enable-openai-long-context"
            type="checkbox"
            class="h-3.5 w-3.5 rounded border-amber-400 text-amber-600 focus:ring-amber-500"
          />
          <span>同时开启 OpenAI 长上下文计费（&gt;272K 请求的用户账单与上游成本均按官方 2x/1.5x 计费，按需勾选）</span>
        </label>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2">
        <button
          type="button"
          data-testid="account-pool-sync-mismatched-rates"
          class="rounded-lg bg-amber-600 px-3 py-1.5 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-amber-700 disabled:opacity-60"
          :disabled="syncingRates"
          @click="handleSyncUpstreamRates(mismatchedItems.map((i) => i.account_id))"
        >
          {{ syncingRates ? '同步中...' : `一键同步全部偏差倍率 (${mismatchedItems.length})` }}
        </button>
      </div>
    </div>

    <!-- Platform Filter Pills -->
    <div v-if="platformTabs.length > 1" class="mb-3 flex flex-wrap items-center gap-1.5">
      <button
        type="button"
        class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
        :class="
          selectedPlatform === 'all'
            ? 'bg-blue-600 text-white'
            : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
        "
        @click="selectedPlatform = 'all'"
      >
        {{ t('admin.dashboard.accountPoolOverview.allPlatforms') }} ({{ items.length }})
      </button>
      <button
        v-for="tab in platformTabs"
        :key="tab.platform"
        type="button"
        class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
        :class="
          selectedPlatform === tab.platform
            ? 'bg-blue-600 text-white'
            : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
        "
        @click="selectedPlatform = tab.platform"
      >
        {{ formatPlatformLabel(tab.platform) }} ({{ tab.count }})
      </button>
    </div>

    <!-- Body -->
    <div v-if="loading && items.length === 0" class="flex h-40 items-center justify-center">
      <LoadingSpinner />
    </div>

    <div v-else-if="filteredItems.length > 0" class="overflow-x-auto">
      <table class="w-full text-xs">
        <thead>
          <tr class="whitespace-nowrap border-b border-gray-200 text-gray-500 dark:border-dark-700 dark:text-gray-400">
            <th class="pb-2 pr-3 text-left font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colAccount') }}
            </th>
            <th class="pb-2 pr-3 text-left font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colGroups') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colRequests') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colTokens') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium" :title="t('admin.dashboard.actualTooltip')">
              {{ t('admin.dashboard.accountPoolOverview.colActualCost') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium" :title="t('admin.dashboard.accountCostTooltip')">
              {{ t('admin.dashboard.accountPoolOverview.colAccountCost') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium" :title="t('admin.dashboard.netRevenueTooltip')">
              {{ t('admin.dashboard.accountPoolOverview.colNetRevenue') }}
            </th>
            <th class="pb-2 pr-3 text-right font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colLocalRate') }}
            </th>
            <th class="pb-2 pr-3 text-left font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colUpstreamRate') }}
            </th>
            <th class="pb-2 text-right font-medium">
              {{ t('admin.dashboard.accountPoolOverview.colActions') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <template v-for="item in filteredItems" :key="item.account_id">
            <tr
              class="border-t border-gray-100 transition-colors hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-700/40"
              :data-testid="`account-pool-row-${item.account_id}`"
            >
              <!-- Account Name + Status + Platform -->
              <td class="py-2 pr-3 align-middle">
                <button
                  type="button"
                  class="flex max-w-[240px] items-center gap-1.5 text-left"
                  :data-testid="`account-pool-expand-${item.account_id}`"
                  @click="toggleBreakdown(item.account_id)"
                >
                  <svg
                    v-if="expandedAccountId === item.account_id"
                    class="h-3.5 w-3.5 shrink-0 text-blue-600 dark:text-blue-400"
                    fill="none"
                    stroke="currentColor"
                    viewBox="0 0 24 24"
                  >
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7" />
                  </svg>
                  <svg
                    v-else
                    class="h-3.5 w-3.5 shrink-0 text-gray-400"
                    fill="none"
                    stroke="currentColor"
                    viewBox="0 0 24 24"
                  >
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7" />
                  </svg>
                  <span
                    class="h-2 w-2 shrink-0 rounded-full"
                    :class="statusDotClass(item)"
                    :title="item.error_message || item.status"
                  />
                  <span class="min-w-0 truncate font-medium text-blue-600 hover:text-blue-800 dark:text-blue-400 dark:hover:text-blue-300" :title="item.name">
                    {{ item.name }}
                  </span>
                </button>
                <div class="mt-0.5 flex flex-wrap items-center gap-1 pl-5">
                  <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                    {{ formatPlatformLabel(item.platform) }}
                  </span>
                  <span class="rounded bg-gray-50 px-1 py-0.5 font-mono text-[10px] text-gray-500 dark:bg-dark-800 dark:text-gray-400">
                    {{ item.type }}
                  </span>
                  <span
                    v-if="!item.schedulable"
                    class="rounded bg-amber-50 px-1 py-0.5 text-[10px] text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                  >
                    {{ t('admin.dashboard.accountPoolOverview.unschedulable') }}
                  </span>
                </div>
                <p
                  v-if="item.status === 'error' && item.error_message"
                  class="mt-0.5 max-w-[240px] truncate pl-5 text-[10px] text-red-500"
                  :title="item.error_message"
                >
                  {{ item.error_message }}
                </p>
              </td>

              <!-- Bound Groups -->
              <td class="py-2 pr-3 align-middle">
                <div v-if="item.groups && item.groups.length > 0" class="flex max-w-[220px] flex-wrap gap-1">
                  <span
                    v-for="g in item.groups"
                    :key="g.id"
                    class="inline-flex items-center gap-1 rounded border border-gray-200 bg-gray-50 px-1.5 py-0.5 text-[11px] text-gray-700 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
                  >
                    <span class="max-w-[110px] truncate" :title="g.name">{{ g.name }}</span>
                    <span class="font-mono text-[10px] text-gray-400 dark:text-gray-500">
                      {{ formatMultiplier(g.rate_multiplier) }}x
                    </span>
                  </span>
                </div>
                <span v-else class="text-gray-400 dark:text-gray-500">
                  {{ t('admin.dashboard.accountPoolOverview.unassignedGroup') }}
                </span>
              </td>

              <!-- Requests -->
              <td class="py-2 pr-3 text-right align-middle font-mono text-gray-700 dark:text-gray-300">
                {{ formatNumber(item.requests) }}
              </td>

              <!-- Tokens / Credits -->
              <td class="py-2 pr-3 text-right align-middle font-mono text-gray-700 dark:text-gray-300">
                {{ formatTokens(item.total_tokens) }}
              </td>

              <!-- Actual Cost -->
              <td class="py-2 pr-3 text-right align-middle font-mono text-green-600 dark:text-green-400">
                ${{ formatCost(item.actual_cost) }}
              </td>

              <!-- Account Cost -->
              <td class="py-2 pr-3 text-right align-middle font-mono text-orange-500 dark:text-orange-400">
                ${{ formatCost(item.account_cost) }}
              </td>

              <!-- Net Revenue (User Paid - Upstream Cost) -->
              <td
                class="py-2 pr-3 text-right align-middle font-mono"
                :class="netRevenueTextClass(item.actual_cost, item.account_cost)"
                :title="
                  t('admin.dashboard.netRevenueMargin', {
                    amount: formatSignedNetRevenue(item.actual_cost, item.account_cost),
                    margin: formatProfitMargin(item.actual_cost, item.account_cost)
                  })
                "
              >
                {{ formatSignedNetRevenue(item.actual_cost, item.account_cost) }}
              </td>

              <!-- Local Account Rate Multiplier -->
              <td class="whitespace-nowrap py-2 pr-3 text-right align-middle">
                <div class="inline-flex flex-col items-end gap-0.5">
                  <div class="inline-flex items-center gap-1 whitespace-nowrap">
                    <span
                      class="font-mono font-medium"
                      :class="
                        item.rate_mismatch
                          ? 'text-amber-700 dark:text-amber-300'
                          : 'text-gray-800 dark:text-gray-200'
                      "
                    >
                      {{ formatMultiplier(item.rate_multiplier) }}x
                    </span>
                    <span
                      v-if="item.upstream_billing_rate_sync_enabled && !item.rate_mismatch"
                      class="whitespace-nowrap rounded bg-emerald-50 px-1 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                    >
                      {{ t('admin.dashboard.accountPoolOverview.rateSyncTag') }}
                    </span>
                    <button
                      v-if="item.rate_mismatch && item.probe_resolved_rate != null"
                      type="button"
                      :data-testid="`account-pool-sync-one-${item.account_id}`"
                      class="whitespace-nowrap rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800 hover:bg-amber-200 disabled:opacity-50 dark:bg-amber-900/40 dark:text-amber-200 dark:hover:bg-amber-900/70"
                      :disabled="syncingRates"
                      :title="`同步本机倍率为上游探测值 ${formatMultiplier(item.probe_resolved_rate)}x 并开启自动同步`"
                      @click="handleSyncUpstreamRates([item.account_id])"
                    >
                      同步为 {{ formatMultiplier(item.probe_resolved_rate) }}x
                    </button>
                  </div>
                  <span
                    v-if="item.platform === 'openai' && item.type === 'apikey' && item.openai_long_context_billing_enabled === false"
                    class="whitespace-nowrap rounded bg-gray-100 px-1 py-0.5 text-[10px] text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                    title="该 OpenAI 上游账号未开启长上下文计费：开启后 >272K 请求的用户账单与上游成本将同步按官方 2x/1.5x 阶梯价计费"
                  >
                    未开长上下文
                  </span>
                </div>
              </td>

              <!-- Upstream Billing Rate or Runway Quota -->
              <td class="py-2 pr-3 align-middle">
                <UpstreamBillingRateCell
                  v-if="item.type === 'apikey'"
                  :account="asRateCellAccount(item)"
                  :now="nowTs"
                  :probing="Boolean(probingIds[item.account_id])"
                  :global-probe-enabled="summary?.global_upstream_billing_probe_enabled ?? true"
                  @probe="handleSingleProbe(item)"
                />
                <div
                  v-else-if="item.platform === 'runway'"
                  class="flex flex-wrap items-center gap-1"
                >
                  <span
                    v-if="formatRunwaySummary(item)?.plan"
                    class="rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                  >
                    {{ formatRunwaySummary(item)?.plan }}
                  </span>
                  <span
                    v-if="formatRunwaySummary(item)?.credits != null"
                    class="font-mono text-[11px] text-gray-700 dark:text-gray-300"
                  >
                    {{
                      t('admin.dashboard.accountPoolOverview.runwayCredits', {
                        credits: formatNumber(formatRunwaySummary(item)?.credits ?? 0)
                      })
                    }}
                  </span>
                  <span
                    v-if="item.runway_cost_basis"
                    class="rounded bg-emerald-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                    :title="`$${item.runway_cost_basis.account_cost_usd} / ${item.runway_cost_basis.total_credits.toLocaleString()} credits`"
                  >
                    {{
                      t('admin.dashboard.accountPoolOverview.runwayOwnCostTag', {
                        rate: item.runway_cost_basis.cost_per_credit_usd.toFixed(4)
                      })
                    }}
                  </span>
                  <span
                    v-else
                    class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                  >
                    {{ t('admin.dashboard.accountPoolOverview.runwayDefaultCostTag') }}
                  </span>
                </div>
                <span v-else class="text-gray-400 dark:text-gray-500">-</span>
              </td>

              <!-- Quick Link -->
              <td class="whitespace-nowrap py-2 text-right align-middle">
                <button
                  type="button"
                  class="whitespace-nowrap rounded px-2 py-0.5 text-[11px] font-medium text-blue-600 transition-colors hover:bg-blue-50 dark:text-blue-400 dark:hover:bg-blue-900/30"
                  @click="emit('view-usage', item)"
                >
                  {{ t('admin.dashboard.accountPoolOverview.viewLogs') }}
                </button>
              </td>
            </tr>

            <!-- User Breakdown Sub-row -->
            <tr v-if="expandedAccountId === item.account_id">
              <td colspan="10" class="p-0">
                <UserBreakdownSubTable
                  :items="breakdownItems"
                  :loading="breakdownLoading"
                  :show-account-cost="true"
                />
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>

    <div
      v-else
      class="flex h-32 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.accountPoolOverview.emptyFiltered') }}
    </div>

    <RecalculateAccountCostModal
      :show="showRecalcModal"
      :start-date="startDate"
      :end-date="endDate"
      :account-ids="recalcAccountIds"
      @close="showRecalcModal = false"
      @recalculated="emit('refresh')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import UpstreamBillingRateCell from '@/components/account/UpstreamBillingRateCell.vue'
import UserBreakdownSubTable from './UserBreakdownSubTable.vue'
import RecalculateAccountCostModal from '@/components/admin/usage/RecalculateAccountCostModal.vue'
import {
  getUserBreakdown,
  type AccountPoolOverviewItem,
  type AccountPoolOverviewSummary
} from '@/api/admin/dashboard'
import {
  probeUpstreamBilling,
  probeUpstreamBillingBatch,
  syncUpstreamRates
} from '@/api/admin/accounts'
import { formatMultiplier } from '@/utils/formatters'
import { formatProfitMargin, formatSignedNetRevenue, netRevenueTextClass } from '@/utils/revenueFormat'
import type { Account, UpstreamBillingProbeSnapshot, UserBreakdownItem } from '@/types'

const { t } = useI18n()
const appStore = useAppStore()

const props = withDefaults(
  defineProps<{
    items: AccountPoolOverviewItem[]
    summary: AccountPoolOverviewSummary | null
    loading?: boolean
    startDate?: string
    endDate?: string
    billingMode?: '' | 'token' | 'image' | 'video'
  }>(),
  {
    loading: false,
    billingMode: ''
  }
)

const emit = defineEmits<{
  refresh: []
  'view-usage': [item: AccountPoolOverviewItem]
  'snapshot-updated': [payload: { accountId: number; snapshot: UpstreamBillingProbeSnapshot | null }]
}>()

const selectedPlatform = ref<string>('all')
const onlyWithTraffic = ref(false)
const expandedAccountId = ref<number | null>(null)
const breakdownItems = ref<UserBreakdownItem[]>([])
const breakdownLoading = ref(false)
let breakdownSeq = 0

const nowTs = ref(Date.now())
let clockTimer: ReturnType<typeof setInterval> | null = null
const probingIds = reactive<Record<number, boolean>>({})
const batchProbing = ref(false)
const syncingRates = ref(false)
const enableOpenAILongContextOnSync = ref(false)
const showRecalcModal = ref(false)
const recalcAccountIds = ref<number[]>([])

onMounted(() => {
  clockTimer = setInterval(() => {
    nowTs.value = Date.now()
  }, 30_000)
})

onUnmounted(() => {
  if (clockTimer) {
    clearInterval(clockTimer)
    clockTimer = null
  }
})

// Reset expanded user breakdown when time range changes so stale breakdown rows never linger.
watch(
  () => [props.startDate, props.endDate, props.billingMode],
  () => {
    expandedAccountId.value = null
    breakdownItems.value = []
  }
)

const platformTabs = computed(() => {
  const counts = new Map<string, number>()
  for (const item of props.items) {
    const key = item.platform || 'unknown'
    counts.set(key, (counts.get(key) || 0) + 1)
  }
  return Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([platform, count]) => ({ platform, count }))
})

const filteredItems = computed(() => {
  return props.items.filter((item) => {
    if (selectedPlatform.value !== 'all' && item.platform !== selectedPlatform.value) {
      return false
    }
    if (onlyWithTraffic.value && item.requests <= 0) {
      return false
    }
    return true
  })
})

const eligibleBatchProbeIds = computed(() =>
  filteredItems.value
    .filter((item) => item.type === 'apikey')
    .slice(0, 20)
    .map((item) => item.account_id)
)

const mismatchedItems = computed(() =>
  props.items.filter(
    (item) => item.type === 'apikey' && Boolean(item.rate_mismatch) && item.probe_resolved_rate != null
  )
)

const hasOpenAIMismatchWithoutLongContext = computed(() =>
  mismatchedItems.value.some(
    (item) => item.platform === 'openai' && item.openai_long_context_billing_enabled === false
  )
)

const openRecalcModal = (accountIds: number[] = []) => {
  recalcAccountIds.value = accountIds
  showRecalcModal.value = true
}

const handleSyncUpstreamRates = async (accountIds: number[]) => {
  if (syncingRates.value || accountIds.length === 0) return
  syncingRates.value = true
  try {
    const res = await syncUpstreamRates({
      account_ids: accountIds,
      enable_auto_sync: true,
      enable_openai_long_context: enableOpenAILongContextOnSync.value
    })
    if (res.synced_count > 0) {
      appStore.showSuccess(
        `已将 ${res.synced_count} 个上游账号的本机倍率同步为上游真实倍率并开启自动同步，接下来可点击「校准历史成本」修正历史账单`
      )
      emit('refresh')
    } else if (res.failed_count > 0) {
      appStore.showError(`有 ${res.failed_count} 个账号倍率同步失败，请稍后重试`)
    } else {
      appStore.showInfo('目标账号倍率已与上游一致，无需变更')
    }
  } catch (error) {
    console.error('Failed to sync upstream billing rates:', error)
    appStore.showError('同步上游倍率失败')
  } finally {
    syncingRates.value = false
  }
}

const formatPlatformLabel = (platform: string): string => {
  const map: Record<string, string> = {
    runway: 'Runway',
    openai: 'OpenAI',
    anthropic: 'Anthropic',
    gemini: 'Gemini',
    antigravity: 'Antigravity',
    grok: 'Grok',
    deepseek: 'DeepSeek',
    kimi: 'Kimi',
    zhipu: 'Zhipu'
  }
  return map[platform] || platform
}

const statusDotClass = (item: AccountPoolOverviewItem): string => {
  if (item.status === 'error') return 'bg-red-500'
  if (item.status !== 'active') return 'bg-gray-400'
  if (!item.schedulable) return 'bg-amber-400'
  return 'bg-emerald-500'
}

const asRateCellAccount = (item: AccountPoolOverviewItem): Account => {
  return {
    id: item.account_id,
    name: item.name,
    platform: item.platform,
    type: item.type,
    extra: {
      upstream_billing_probe: item.upstream_billing_probe ?? undefined,
      upstream_billing_probe_enabled: item.upstream_billing_probe_enabled
    }
  } as unknown as Account
}

const formatRunwaySummary = (
  item: AccountPoolOverviewItem
): { plan?: string; credits?: number | null } | null => {
  const meta = item.runway_metadata
  if (!meta || typeof meta !== 'object') return null
  const plan =
    typeof meta.plan_name === 'string' && meta.plan_name.trim()
      ? meta.plan_name.trim()
      : typeof meta.plan_tier === 'string' && meta.plan_tier.trim()
        ? meta.plan_tier.trim()
        : undefined
  let credits: number | null = null
  if (typeof meta.credit_balance === 'number' && Number.isFinite(meta.credit_balance)) {
    credits = meta.credit_balance
  }
  if (!plan && credits == null) return null
  return { plan, credits }
}

const toggleBreakdown = async (accountId: number) => {
  if (expandedAccountId.value === accountId) {
    expandedAccountId.value = null
    return
  }
  const currentSeq = ++breakdownSeq
  expandedAccountId.value = accountId
  breakdownLoading.value = true
  breakdownItems.value = []
  try {
    const res = await getUserBreakdown({
      start_date: props.startDate,
      end_date: props.endDate,
      account_id: accountId,
      ...(props.billingMode ? { billing_mode: props.billingMode } : {})
    })
    if (currentSeq !== breakdownSeq) return
    breakdownItems.value = res.users || []
  } catch {
    if (currentSeq !== breakdownSeq) return
    breakdownItems.value = []
  } finally {
    if (currentSeq === breakdownSeq) {
      breakdownLoading.value = false
    }
  }
}

const handleSingleProbe = async (item: AccountPoolOverviewItem) => {
  if (probingIds[item.account_id]) return
  probingIds[item.account_id] = true
  try {
    const res = await probeUpstreamBilling(item.account_id)
    nowTs.value = Date.now()
    emit('snapshot-updated', {
      accountId: item.account_id,
      snapshot: res.snapshot ?? null
    })
    appStore.showSuccess(
      t('admin.dashboard.accountPoolOverview.probeSuccess', { name: item.name })
    )
  } catch (error) {
    console.error('Failed to probe upstream billing rate:', error)
    appStore.showError(
      t('admin.dashboard.accountPoolOverview.probeFailed', { name: item.name })
    )
  } finally {
    probingIds[item.account_id] = false
  }
}

const handleBatchProbe = async () => {
  const ids = eligibleBatchProbeIds.value
  if (ids.length === 0) {
    appStore.showInfo(t('admin.dashboard.accountPoolOverview.batchProbeEmpty'))
    return
  }
  if (batchProbing.value) return
  batchProbing.value = true
  try {
    const results = await probeUpstreamBillingBatch(ids)
    nowTs.value = Date.now()
    for (const r of results || []) {
      emit('snapshot-updated', {
        accountId: r.account_id,
        snapshot: r.snapshot ?? null
      })
    }
    appStore.showSuccess(
      t('admin.dashboard.accountPoolOverview.batchProbeDone', { count: ids.length })
    )
    emit('refresh')
  } catch (error) {
    console.error('Failed to batch probe upstream billing rates:', error)
    appStore.showError(t('admin.dashboard.failedToLoad'))
  } finally {
    batchProbing.value = false
  }
}

const toFiniteNumber = (value: unknown): number => {
  const num = Number(value)
  return Number.isFinite(num) ? num : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatTokens = (value: number | null | undefined): string => {
  const v = toFiniteNumber(value)
  if (v >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(2)}B`
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`
  if (v >= 1_000) return `${(v / 1_000).toFixed(2)}K`
  return v.toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  const v = toFiniteNumber(value)
  if (v >= 1000) return (v / 1000).toFixed(2) + 'K'
  if (v >= 1) return v.toFixed(2)
  if (v >= 0.01) return v.toFixed(3)
  return v.toFixed(4)
}
</script>
