<template>
  <div class="card p-4" data-testid="billing-split-overview-card">
    <!-- Header + Modality Switcher -->
    <div class="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div class="min-w-0">
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('admin.dashboard.billingSplit.sectionTitle') }}
        </h3>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.dashboard.billingSplit.sectionHint') }}
        </p>
      </div>

      <div
        class="inline-flex flex-wrap rounded-lg border border-gray-200 bg-gray-50 p-1 dark:border-dark-700 dark:bg-dark-800"
        role="tablist"
      >
        <button
          v-for="tab in tabs"
          :key="tab.value || 'all'"
          type="button"
          role="tab"
          :aria-selected="modelValue === tab.value"
          :data-testid="`billing-mode-tab-${tab.value || 'all'}`"
          class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
          :class="
            modelValue === tab.value
              ? 'bg-blue-600 text-white shadow-sm'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
          "
          @click="emit('update:modelValue', tab.value)"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div v-if="loading && !split" class="flex h-32 items-center justify-center">
      <LoadingSpinner />
    </div>

    <!-- 3 Independent Modality Ledger Cards -->
    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-3">
      <!-- 1. Text / Token Models -->
      <div
        role="button"
        tabindex="0"
        data-testid="billing-split-card-token"
        class="flex flex-col justify-between rounded-xl border p-4 transition-all"
        :class="cardBorderClass('token')"
        @click="selectMode('token')"
        @keydown.enter.prevent="selectMode('token')"
      >
        <div>
          <div class="flex items-start justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <span class="h-2.5 w-2.5 rounded-full bg-blue-500" />
                <span class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ t('admin.dashboard.billingSplit.tokenTitle') }}
                </span>
              </div>
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.dashboard.billingSplit.tokenBadge') }} ·
                {{ formatNumber(tokenStat.requests) }} {{ t('admin.dashboard.requests') }} ·
                {{ formatTokens(tokenStat.total_tokens) }} Token
              </p>
            </div>
            <span
              v-if="modelValue === 'token'"
              class="shrink-0 rounded-full bg-blue-100 px-2 py-0.5 text-[10px] font-semibold text-blue-700 dark:bg-blue-900/40 dark:text-blue-300"
            >
              {{ t('admin.dashboard.billingSplit.activeBadge') }}
            </span>
          </div>

          <div class="mt-3 grid grid-cols-3 gap-2 rounded-lg bg-gray-50 p-2.5 dark:bg-dark-800/70">
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.actualTooltip')">
                {{ t('admin.dashboard.actual') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-green-600 dark:text-green-400">
                ${{ formatCost(tokenStat.actual_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.accountCostTooltip')">
                {{ t('admin.dashboard.accountCost') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-orange-500 dark:text-orange-400">
                ${{ formatCost(tokenStat.account_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.netRevenueTooltip')">
                {{ t('admin.dashboard.netRevenue') }}
              </p>
              <p
                class="mt-0.5 font-mono text-sm font-semibold"
                :class="netRevenueTextClass(tokenStat.actual_cost, tokenStat.account_cost)"
              >
                {{ formatSignedNetRevenue(tokenStat.actual_cost, tokenStat.account_cost) }}
              </p>
            </div>
          </div>
        </div>

        <div class="mt-3 flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
          <span>
            {{
              t('admin.dashboard.netRevenueMargin', {
                amount: formatSignedNetRevenue(tokenStat.actual_cost, tokenStat.account_cost),
                margin: formatProfitMargin(tokenStat.actual_cost, tokenStat.account_cost)
              })
            }}
          </span>
          <button
            type="button"
            class="font-medium text-blue-600 hover:underline dark:text-blue-400"
            @click.stop="emit('view-usage', 'token')"
          >
            {{ t('admin.dashboard.billingSplit.viewDetails') }} →
          </button>
        </div>
      </div>

      <!-- 2. Image Generation Models -->
      <div
        role="button"
        tabindex="0"
        data-testid="billing-split-card-image"
        class="flex flex-col justify-between rounded-xl border p-4 transition-all"
        :class="cardBorderClass('image')"
        @click="selectMode('image')"
        @keydown.enter.prevent="selectMode('image')"
      >
        <div>
          <div class="flex items-start justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <span class="h-2.5 w-2.5 rounded-full bg-purple-500" />
                <span class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ t('admin.dashboard.billingSplit.imageTitle') }}
                </span>
              </div>
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.dashboard.billingSplit.imageBadge') }} ·
                {{ formatNumber(imageStat.requests) }} {{ t('admin.dashboard.requests') }} ·
                {{ t('admin.dashboard.billingSplit.imagesCount', { count: formatNumber(imageStat.image_count) }) }}
              </p>
            </div>
            <span
              v-if="modelValue === 'image'"
              class="shrink-0 rounded-full bg-purple-100 px-2 py-0.5 text-[10px] font-semibold text-purple-700 dark:bg-purple-900/40 dark:text-purple-300"
            >
              {{ t('admin.dashboard.billingSplit.activeBadge') }}
            </span>
          </div>

          <div class="mt-3 grid grid-cols-3 gap-2 rounded-lg bg-gray-50 p-2.5 dark:bg-dark-800/70">
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.actualTooltip')">
                {{ t('admin.dashboard.actual') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-green-600 dark:text-green-400">
                ${{ formatCost(imageStat.actual_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.accountCostTooltip')">
                {{ t('admin.dashboard.accountCost') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-orange-500 dark:text-orange-400">
                ${{ formatCost(imageStat.account_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.netRevenueTooltip')">
                {{ t('admin.dashboard.netRevenue') }}
              </p>
              <p
                class="mt-0.5 font-mono text-sm font-semibold"
                :class="netRevenueTextClass(imageStat.actual_cost, imageStat.account_cost)"
              >
                {{ formatSignedNetRevenue(imageStat.actual_cost, imageStat.account_cost) }}
              </p>
            </div>
          </div>
        </div>

        <div class="mt-3 flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
          <span>
            {{
              t('admin.dashboard.netRevenueMargin', {
                amount: formatSignedNetRevenue(imageStat.actual_cost, imageStat.account_cost),
                margin: formatProfitMargin(imageStat.actual_cost, imageStat.account_cost)
              })
            }}
          </span>
          <button
            type="button"
            class="font-medium text-purple-600 hover:underline dark:text-purple-400"
            @click.stop="emit('view-usage', 'image')"
          >
            {{ t('admin.dashboard.billingSplit.viewDetails') }} →
          </button>
        </div>
      </div>

      <!-- 3. Video Generation Models (Own Upstream) -->
      <div
        role="button"
        tabindex="0"
        data-testid="billing-split-card-video"
        class="flex flex-col justify-between rounded-xl border p-4 transition-all"
        :class="cardBorderClass('video')"
        @click="selectMode('video')"
        @keydown.enter.prevent="selectMode('video')"
      >
        <div>
          <div class="flex items-start justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <span class="h-2.5 w-2.5 rounded-full bg-emerald-500" />
                <span class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ t('admin.dashboard.billingSplit.videoTitle') }}
                </span>
              </div>
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{
                  t('admin.dashboard.billingSplit.videosCount', {
                    count: formatNumber(videoStat.video_count || videoStat.requests),
                    seconds: formatNumber(videoStat.video_duration_seconds)
                  })
                }}
                ·
                {{
                  t('admin.dashboard.billingSplit.creditsConsumed', {
                    credits: formatNumber(videoStat.output_tokens || videoStat.total_tokens)
                  })
                }}
              </p>
            </div>
            <span
              v-if="modelValue === 'video'"
              class="shrink-0 rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
            >
              {{ t('admin.dashboard.billingSplit.activeBadge') }}
            </span>
          </div>

          <div class="mt-3 grid grid-cols-3 gap-2 rounded-lg bg-emerald-50/60 p-2.5 dark:bg-emerald-950/20">
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.actualTooltip')">
                {{ t('admin.dashboard.actual') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-green-600 dark:text-green-400">
                ${{ formatCost(videoStat.actual_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.billingSplit.costConfigHint')">
                {{ t('admin.dashboard.billingSplit.ownCostLabel') }}
              </p>
              <p class="mt-0.5 font-mono text-sm font-semibold text-orange-500 dark:text-orange-400">
                ${{ formatCost(videoStat.account_cost) }}
              </p>
            </div>
            <div>
              <p class="text-[10px] text-gray-500 dark:text-gray-400" :title="t('admin.dashboard.netRevenueTooltip')">
                {{ t('admin.dashboard.netRevenue') }}
              </p>
              <p
                class="mt-0.5 font-mono text-sm font-semibold"
                :class="netRevenueTextClass(videoStat.actual_cost, videoStat.account_cost)"
              >
                {{ formatSignedNetRevenue(videoStat.actual_cost, videoStat.account_cost) }}
              </p>
            </div>
          </div>

          <!-- Inline Global Default Runway Cost Config Editor -->
          <div
            v-if="editingCostConfig"
            class="mt-2.5 rounded-lg border border-emerald-200 bg-white p-2.5 text-xs dark:border-emerald-800/60 dark:bg-dark-900"
            @click.stop
          >
            <div class="grid grid-cols-2 gap-2">
              <div>
                <label class="block text-[10px] text-gray-500 dark:text-gray-400">
                  {{ t('admin.dashboard.billingSplit.accountCostLabel') }}
                </label>
                <input
                  v-model.number="draftAccountCost"
                  type="number"
                  min="0"
                  step="any"
                  class="input mt-0.5 h-7 px-2 text-xs font-mono"
                  data-testid="runway-default-cost-input"
                />
              </div>
              <div>
                <label class="block text-[10px] text-gray-500 dark:text-gray-400">
                  {{ t('admin.dashboard.billingSplit.totalCreditsLabel') }}
                </label>
                <input
                  v-model.number="draftTotalCredits"
                  type="number"
                  min="1"
                  step="1"
                  class="input mt-0.5 h-7 px-2 text-xs font-mono"
                  data-testid="runway-default-credits-input"
                />
              </div>
            </div>
            <p class="mt-1.5 text-[10px] text-gray-500 dark:text-gray-400">
              {{ t('admin.dashboard.billingSplit.costConfigHint') }}
            </p>
            <div class="mt-2 flex items-center justify-end gap-2">
              <button
                type="button"
                class="rounded px-2 py-1 text-[11px] text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-800"
                @click="editingCostConfig = false"
              >
                {{ t('common.cancel') }}
              </button>
              <button
                type="button"
                class="rounded bg-emerald-600 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-emerald-700 disabled:opacity-50"
                :disabled="savingCostConfig"
                data-testid="runway-default-cost-save"
                @click="handleSaveCostConfig"
              >
                {{
                  savingCostConfig
                    ? t('admin.dashboard.billingSplit.saving')
                    : t('admin.dashboard.billingSplit.saveCostConfig')
                }}
              </button>
            </div>
          </div>
        </div>

        <div class="mt-3 flex flex-wrap items-center justify-between gap-2 text-[11px] text-gray-500 dark:text-gray-400">
          <span v-if="runwayCostConfig" class="truncate" :title="t('admin.dashboard.billingSplit.costConfigHint')">
            {{
              t('admin.dashboard.billingSplit.defaultCostSummary', {
                cost: runwayCostConfig.default_account_cost_usd,
                credits: runwayCostConfig.default_total_credits.toLocaleString(),
                rate: runwayCostConfig.default_cost_per_credit_usd.toFixed(4)
              })
            }}
          </span>
          <div class="ml-auto flex items-center gap-2.5">
            <button
              type="button"
              class="font-medium text-emerald-700 hover:underline dark:text-emerald-400"
              data-testid="runway-default-cost-toggle"
              @click.stop="openCostEditor"
            >
              {{ t('admin.dashboard.billingSplit.configureDefaultCost') }}
            </button>
            <button
              type="button"
              class="font-medium text-emerald-600 hover:underline dark:text-emerald-400"
              @click.stop="emit('view-usage', 'video')"
            >
              {{ t('admin.dashboard.billingSplit.viewDetails') }} →
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import {
  updateRunwayCostConfig,
  type BillingSplitCategoryStat,
  type BillingSplitResponse,
  type RunwayGlobalCostConfig
} from '@/api/admin/dashboard'
import { formatProfitMargin, formatSignedNetRevenue, netRevenueTextClass } from '@/utils/revenueFormat'

export type DashboardBillingMode = '' | 'token' | 'image' | 'video'

const { t } = useI18n()
const appStore = useAppStore()

const props = withDefaults(
  defineProps<{
    modelValue: DashboardBillingMode
    split: BillingSplitResponse | null
    runwayCostConfig: RunwayGlobalCostConfig | null
    loading?: boolean
  }>(),
  {
    loading: false
  }
)

const emit = defineEmits<{
  'update:modelValue': [mode: DashboardBillingMode]
  'view-usage': [mode: 'token' | 'image' | 'video']
  'cost-config-updated': [cfg: RunwayGlobalCostConfig]
}>()

const tabs = computed<Array<{ value: DashboardBillingMode; label: string }>>(() => [
  { value: '', label: t('admin.dashboard.billingSplit.tabAll') },
  { value: 'token', label: t('admin.dashboard.billingSplit.tabToken') },
  { value: 'image', label: t('admin.dashboard.billingSplit.tabImage') },
  { value: 'video', label: t('admin.dashboard.billingSplit.tabVideo') }
])

const emptyStat = (category: 'token' | 'image' | 'video'): BillingSplitCategoryStat => ({
  category,
  requests: 0,
  input_tokens: 0,
  output_tokens: 0,
  cache_tokens: 0,
  total_tokens: 0,
  image_count: 0,
  video_count: 0,
  video_duration_seconds: 0,
  cost: 0,
  actual_cost: 0,
  account_cost: 0,
  net_revenue: 0
})

const tokenStat = computed(() => props.split?.token ?? emptyStat('token'))
const imageStat = computed(() => props.split?.image ?? emptyStat('image'))
const videoStat = computed(() => props.split?.video ?? emptyStat('video'))

const selectMode = (mode: 'token' | 'image' | 'video') => {
  emit('update:modelValue', props.modelValue === mode ? '' : mode)
}

const cardBorderClass = (mode: 'token' | 'image' | 'video'): string => {
  if (props.modelValue === mode) {
    if (mode === 'video') {
      return 'cursor-pointer border-emerald-500 bg-emerald-50/20 ring-1 ring-emerald-500/40 dark:border-emerald-500 dark:bg-emerald-950/10'
    }
    if (mode === 'image') {
      return 'cursor-pointer border-purple-500 bg-purple-50/20 ring-1 ring-purple-500/40 dark:border-purple-500 dark:bg-purple-950/10'
    }
    return 'cursor-pointer border-blue-500 bg-blue-50/20 ring-1 ring-blue-500/40 dark:border-blue-500 dark:bg-blue-950/10'
  }
  return 'cursor-pointer border-gray-200 hover:border-gray-300 dark:border-dark-700 dark:hover:border-dark-500'
}

const editingCostConfig = ref(false)
const savingCostConfig = ref(false)
const draftAccountCost = ref(100)
const draftTotalCredits = ref(10000)

const openCostEditor = () => {
  draftAccountCost.value = props.runwayCostConfig?.default_account_cost_usd ?? 100
  draftTotalCredits.value = props.runwayCostConfig?.default_total_credits ?? 10000
  editingCostConfig.value = !editingCostConfig.value
}

const handleSaveCostConfig = async () => {
  if (savingCostConfig.value) return
  if (!Number.isFinite(draftAccountCost.value) || draftAccountCost.value < 0) return
  if (!Number.isFinite(draftTotalCredits.value) || draftTotalCredits.value <= 0) return
  savingCostConfig.value = true
  try {
    const saved = await updateRunwayCostConfig({
      default_account_cost_usd: Number(draftAccountCost.value),
      default_total_credits: Math.round(Number(draftTotalCredits.value))
    })
    emit('cost-config-updated', saved)
    editingCostConfig.value = false
    appStore.showSuccess(t('admin.dashboard.billingSplit.costConfigSaved'))
  } catch (error) {
    console.error('Failed to save Runway default cost config:', error)
    appStore.showError(t('admin.dashboard.billingSplit.costConfigSaveFailed'))
  } finally {
    savingCostConfig.value = false
  }
}

const formatNumber = (v: number | null | undefined): string => {
  const n = Number(v)
  return Number.isFinite(n) ? n.toLocaleString() : '0'
}

const formatTokens = (v: number | null | undefined): string => {
  const n = Number(v)
  if (!Number.isFinite(n)) return '0'
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(2)}K`
  return n.toLocaleString()
}

const formatCost = (v: number | null | undefined): string => {
  const n = Number(v)
  if (!Number.isFinite(n)) return '0.00'
  if (n >= 1000) return `${(n / 1000).toFixed(2)}K`
  if (n >= 1) return n.toFixed(2)
  if (n >= 0.01) return n.toFixed(3)
  return n.toFixed(4)
}
</script>
