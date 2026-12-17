<template>
  <div class="border-t pt-4">
    <div class="mb-2 flex items-center justify-between gap-2">
      <label class="flex items-center gap-2 text-sm font-medium text-gray-800 dark:text-gray-200">
        <input
          v-model="form.enabled"
          type="checkbox"
          :disabled="disabledSubscription || loading"
          class="rounded border-gray-300 text-sky-600 focus:ring-sky-500"
        />
        <span>{{ t('admin.groups.dynamicRate.enable') }}</span>
      </label>
      <div class="flex items-center gap-2">
        <button
          v-if="form.enabled && !disabledSubscription"
          type="button"
          class="rounded-md border border-sky-200 bg-sky-50 px-2.5 py-1 text-xs font-medium text-sky-700 transition-colors hover:bg-sky-100 disabled:opacity-50 dark:border-sky-800/60 dark:bg-sky-900/20 dark:text-sky-300"
          :disabled="saving || syncing || loading"
          @click="handleSyncNow"
        >
          {{ t('admin.groups.dynamicRate.syncNow') }}
        </button>
        <button
          v-if="!disabledSubscription"
          type="button"
          class="rounded-md bg-sky-600 px-2.5 py-1 text-xs font-medium text-white transition-colors hover:bg-sky-700 disabled:opacity-50"
          :disabled="saving || syncing || loading"
          @click="handleSave"
        >
          {{ t('admin.groups.dynamicRate.saveAndApply') }}
        </button>
      </div>
    </div>

    <p class="mb-3 text-xs text-gray-500 dark:text-gray-400">
      {{
        disabledSubscription
          ? t('admin.groups.dynamicRate.subscriptionUnsupported')
          : form.enabled
            ? t('admin.groups.dynamicRate.enabledHint')
            : t('admin.groups.dynamicRate.disabledHint')
      }}
    </p>

    <div v-if="loading" class="py-2 text-xs text-gray-400">
      {{ t('common.loading') }}
    </div>

    <div v-else-if="form.enabled && !disabledSubscription" class="space-y-3 rounded-lg border border-sky-100 bg-sky-50/40 p-3 dark:border-sky-900/40 dark:bg-sky-950/20">
      <div
        v-if="peakRateEnabled"
        class="rounded-md border border-amber-200 bg-amber-50 px-2.5 py-2 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-300"
        data-testid="dynamic-rate-peak-warning"
      >
        {{ t('admin.groups.dynamicRate.peakRateOverlapWarning') }}
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label">{{ t('admin.groups.dynamicRate.aggregation') }}</label>
          <select v-model="form.upstream_aggregation" class="input">
            <option value="max">{{ t('admin.groups.dynamicRate.aggMax') }}</option>
            <option value="avg">{{ t('admin.groups.dynamicRate.aggAvg') }}</option>
          </select>
        </div>
        <div>
          <label class="input-label">{{ t('admin.groups.dynamicRate.step') }}</label>
          <input
            v-model.number="form.step"
            type="number"
            step="any"
            min="0.0001"
            max="1"
            class="input"
          />
        </div>
        <div>
          <label class="input-label" :title="t('admin.groups.dynamicRate.markupHint')">
            {{ t('admin.groups.dynamicRate.markupMultiplier') }}
          </label>
          <input
            v-model.number="form.markup_multiplier"
            type="number"
            step="any"
            min="1"
            max="10"
            class="input"
            :title="t('admin.groups.dynamicRate.markupHint')"
          />
        </div>
        <div>
          <label class="input-label" :title="t('admin.groups.dynamicRate.vipMinMarkupHint')">
            {{ t('admin.groups.dynamicRate.vipMinMarkup') }}
          </label>
          <input
            v-model.number="form.vip_min_markup"
            type="number"
            step="any"
            min="0"
            max="10"
            class="input"
            :title="t('admin.groups.dynamicRate.vipMinMarkupHint')"
          />
        </div>
        <div>
          <label class="input-label">{{ t('admin.groups.dynamicRate.minRate') }}</label>
          <input
            v-model.number="form.min_rate"
            type="number"
            step="any"
            min="0.0001"
            max="100"
            class="input"
          />
        </div>
        <div>
          <label class="input-label">{{ t('admin.groups.dynamicRate.maxRate') }}</label>
          <input
            v-model.number="form.max_rate"
            type="number"
            step="any"
            min="0.0001"
            max="100"
            class="input"
          />
        </div>
        <div>
          <label class="input-label">{{ t('admin.groups.dynamicRate.minChangePercent') }}</label>
          <input
            v-model.number="form.min_change_percent"
            type="number"
            step="any"
            min="0"
            max="100"
            class="input"
          />
        </div>
        <div class="grid grid-cols-2 gap-2">
          <div>
            <label class="input-label">{{ t('admin.groups.dynamicRate.cooldownMinutes') }}</label>
            <input
              v-model.number="form.cooldown_minutes"
              type="number"
              step="1"
              min="0"
              max="1440"
              class="input"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.groups.dynamicRate.confirmCycles') }}</label>
            <input
              v-model.number="form.confirm_cycles"
              type="number"
              step="1"
              min="1"
              max="10"
              class="input"
            />
          </div>
        </div>
      </div>

      <label class="flex items-start gap-2 text-xs text-gray-600 dark:text-gray-300">
        <input
          v-model="form.auto_enable_account_probes"
          type="checkbox"
          class="mt-0.5 rounded border-gray-300 text-sky-600 focus:ring-sky-500"
        />
        <span>{{ t('admin.groups.dynamicRate.autoEnableProbes') }}</span>
      </label>

      <!-- Decoupled Display vs Live Dynamic Billing Summary -->
      <div class="grid grid-cols-2 gap-2 rounded-md border border-sky-200/70 bg-white p-2.5 text-xs dark:border-sky-800/50 dark:bg-dark-800/80">
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewDisplayRate') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-gray-800 dark:text-gray-100" data-testid="dynamic-rate-display-value">
            {{ effectiveDisplayRate > 0 ? `${formatMultiplier(effectiveDisplayRate)}x` : '-' }}
          </div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewCurrentBilling') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-sky-600 dark:text-sky-400" data-testid="dynamic-rate-current-billing">
            {{ currentBillingRate > 0 ? `${formatMultiplier(currentBillingRate)}x` : '-' }}
          </div>
        </div>
      </div>

      <!-- Live Formula Preview -->
      <div class="grid grid-cols-2 gap-2 rounded-md bg-white/80 p-2.5 text-xs dark:bg-dark-800/70 sm:grid-cols-4">
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewUpstream') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-gray-900 dark:text-gray-100">
            {{ previewUpstreamRef > 0 ? `${formatMultiplier(previewUpstreamRef)}x` : '-' }}
          </div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewTarget') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-sky-600 dark:text-sky-400" data-testid="dynamic-rate-preview-target">
            {{ computedTargetRate > 0 ? `${formatMultiplier(computedTargetRate)}x` : '-' }}
          </div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewVipFloor') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-emerald-600 dark:text-emerald-400">
            {{ computedVipFloorRate > 0 ? `${formatMultiplier(computedVipFloorRate)}x` : '-' }}
          </div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.groups.dynamicRate.previewAccounts') }}</div>
          <div class="mt-0.5 font-mono text-sm font-semibold text-gray-900 dark:text-gray-100">
            {{ detail?.preview_account_count ?? 0 }}
          </div>
        </div>
      </div>

      <!-- Bound Upstream Accounts Preview -->
      <div v-if="detail && detail.upstream_accounts.length > 0" class="space-y-1">
        <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">
          {{ t('admin.groups.dynamicRate.upstreamAccountsTitle') }}
        </div>
        <div class="max-h-28 space-y-1 overflow-y-auto pr-1 text-xs">
          <div
            v-for="acc in detail.upstream_accounts"
            :key="acc.account_id"
            class="flex items-center justify-between gap-2 rounded bg-white/70 px-2 py-1 dark:bg-dark-800/50"
          >
            <div class="flex min-w-0 items-center gap-1.5">
              <span class="truncate font-medium text-gray-700 dark:text-gray-200">{{ acc.account_name }}</span>
              <span
                v-if="acc.probe_source === 'newapi_usage_delta'"
                class="rounded bg-indigo-100 px-1 py-0.2 text-[10px] text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300"
              >
                NewAPI
              </span>
              <span
                v-if="acc.token_inflation_anomaly?.suspect"
                class="rounded bg-red-100 px-1 py-0.2 text-[10px] font-semibold text-red-700 dark:bg-red-900/40 dark:text-red-300"
                :title="t('admin.accounts.upstreamBilling.tokenInflationWarning', { cached: acc.token_inflation_anomaly.last_anomalous_cached_tokens, count: acc.token_inflation_anomaly.anomaly_count })"
              >
                {{ t('admin.accounts.upstreamBilling.tokenInflationBadge') }}
              </span>
            </div>
            <div class="flex flex-shrink-0 items-center gap-2 font-mono">
              <span v-if="acc.upstream_balance_usd != null" class="text-[11px] text-gray-400">
                ${{ acc.upstream_balance_usd.toFixed(2) }}
              </span>
              <span class="font-semibold text-gray-800 dark:text-gray-100">
                {{ formatMultiplier(acc.effective_rate) }}x
              </span>
            </div>
          </div>
        </div>
      </div>

      <!-- Recent Auto Adjustment Events -->
      <div v-if="recentEvents.length > 0" class="space-y-1">
        <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">
          {{ t('admin.groups.dynamicRate.recentEventsTitle') }}
        </div>
        <div class="max-h-24 space-y-1 overflow-y-auto pr-1 text-[11px] text-gray-600 dark:text-gray-300">
          <div
            v-for="(ev, idx) in recentEvents"
            :key="`${ev.timestamp}-${idx}`"
            class="flex items-center justify-between gap-2 rounded bg-white/60 px-2 py-1 font-mono dark:bg-dark-800/40"
          >
            <span>{{ formatEventTime(ev.timestamp) }}</span>
            <span>{{ formatMultiplier(ev.old_rate) }}x → {{ formatMultiplier(ev.new_rate) }}x (VIP≥{{ formatMultiplier(ev.new_vip_floor) }}x)</span>
            <span class="text-gray-400">{{ ev.trigger }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { formatMultiplier } from '@/utils/formatters'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { GroupDynamicRateConfig, GroupDynamicRateDetail } from '@/types'

const props = defineProps<{
  groupId: number | null
  subscriptionType?: string
  peakRateEnabled?: boolean
  displayRate?: number | null
}>()

const emit = defineEmits<{
  (event: 'synced', detail: GroupDynamicRateDetail): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const saving = ref(false)
const syncing = ref(false)
const detail = ref<GroupDynamicRateDetail | null>(null)
let loadSeq = 0

const form = reactive<GroupDynamicRateConfig>({
  enabled: false,
  upstream_aggregation: 'max',
  markup_multiplier: 1.5,
  vip_min_markup: 1.15,
  min_rate: 0.1,
  max_rate: 0.35,
  step: 0.01,
  min_change_percent: 3,
  cooldown_minutes: 5,
  confirm_cycles: 1,
  auto_enable_account_probes: true
})

const disabledSubscription = computed(() => props.subscriptionType === 'subscription')

const previewUpstreamRef = computed(() => {
  if (!detail.value) return 0
  const accounts = detail.value.upstream_accounts.filter(a => a.status === 'active' && a.effective_rate > 0)
  const schedulable = accounts.filter(a => a.schedulable)
  const selected = schedulable.length > 0 ? schedulable : accounts
  if (selected.length === 0) return detail.value.preview_upstream_ref || 0
  if (form.upstream_aggregation === 'avg') {
    const sum = selected.reduce((acc, item) => acc + item.effective_rate, 0)
    return Math.round((sum / selected.length) * 10000) / 10000
  }
  return Math.round(Math.max(...selected.map(item => item.effective_rate)) * 10000) / 10000
})

const roundUpStep = (value: number, step: number) => {
  if (!Number.isFinite(value) || value <= 0) return 0
  const s = Number.isFinite(step) && step > 0 ? step : 0.01
  const units = Math.max(1, Math.ceil(value / s - 1e-9))
  return Math.round(units * s * 10000) / 10000
}

const effectiveDisplayRate = computed(() => {
  if (props.displayRate !== undefined && props.displayRate !== null) {
    const propVal = Number(props.displayRate)
    if (Number.isFinite(propVal) && propVal >= 0) return Math.round(propVal * 10000) / 10000
  }
  const serverVal = Number(detail.value?.group_rate_multiplier)
  return Number.isFinite(serverVal) && serverVal >= 0 ? Math.round(serverVal * 10000) / 10000 : 0
})

const currentBillingRate = computed(() => {
  const display = effectiveDisplayRate.value
  const stateRate = Number(detail.value?.state?.current_rate)
  if (!form.enabled || !Number.isFinite(stateRate) || stateRate <= 0) {
    return display
  }
  return Math.max(display, Math.round(stateRate * 10000) / 10000)
})

const computedTargetRate = computed(() => {
  const refRate = previewUpstreamRef.value
  if (refRate <= 0) return 0
  const floor = Math.max(form.min_rate || 0.0001, effectiveDisplayRate.value)
  const stepped = roundUpStep(refRate * (form.markup_multiplier || 1), form.step)
  let target = stepped
  if (form.max_rate > 0 && target > form.max_rate) {
    target = form.max_rate
  }
  if (target < floor) {
    target = floor
  }
  return Math.round(target * 10000) / 10000
})

const computedVipFloorRate = computed(() => {
  const refRate = previewUpstreamRef.value
  if (refRate <= 0 || !form.vip_min_markup || form.vip_min_markup <= 0) return 0
  const stepped = roundUpStep(refRate * form.vip_min_markup, form.step)
  const target = computedTargetRate.value
  const capped = target > 0 ? Math.min(target, stepped) : stepped
  return Math.round(capped * 10000) / 10000
})

const recentEvents = computed(() => (detail.value?.state?.recent_events || []).slice(0, 6))

const applyDetailToForm = (d: GroupDynamicRateDetail) => {
  detail.value = d
  Object.assign(form, d.config)
}

const toSafeFloat = (value: unknown, fallback: number): number => {
  const num = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(num) ? num : fallback
}

const toSafeInt = (value: unknown, fallback: number): number => {
  const num = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(num) ? Math.trunc(num) : fallback
}

const loadDetail = async (id: number) => {
  const seq = ++loadSeq
  loading.value = true
  try {
    const d = await adminAPI.groups.getDynamicRate(id)
    if (seq !== loadSeq || props.groupId !== id) return
    applyDetailToForm(d)
  } catch (error) {
    if (seq !== loadSeq || props.groupId !== id) return
    console.error('Failed to load group dynamic rate detail:', error)
    appStore.showError(extractApiErrorMessage(error, t('admin.groups.dynamicRate.loadFailed')))
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

const handleSave = async () => {
  if (!props.groupId) return
  const payload: GroupDynamicRateConfig = {
    enabled: Boolean(form.enabled),
    upstream_aggregation: form.upstream_aggregation === 'avg' ? 'avg' : 'max',
    markup_multiplier: toSafeFloat(form.markup_multiplier, 1.5),
    vip_min_markup: toSafeFloat(form.vip_min_markup, 0),
    min_rate: toSafeFloat(form.min_rate, 0.1),
    max_rate: toSafeFloat(form.max_rate, 0.35),
    step: toSafeFloat(form.step, 0.01),
    min_change_percent: toSafeFloat(form.min_change_percent, 0),
    cooldown_minutes: toSafeInt(form.cooldown_minutes, 0),
    confirm_cycles: toSafeInt(form.confirm_cycles, 1),
    auto_enable_account_probes: Boolean(form.auto_enable_account_probes)
  }
  if (payload.enabled && payload.max_rate < payload.min_rate) {
    appStore.showError(t('admin.groups.dynamicRate.invalidRangeError'))
    return
  }
  saving.value = true
  try {
    const updated = await adminAPI.groups.updateDynamicRate(props.groupId, {
      ...payload,
      apply_now: payload.enabled
    })
    applyDetailToForm(updated)
    appStore.showSuccess(t('admin.groups.dynamicRate.savedSuccess'))
    emit('synced', updated)
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.groups.dynamicRate.saveFailed')))
  } finally {
    saving.value = false
  }
}

const handleSyncNow = async () => {
  if (!props.groupId) return
  syncing.value = true
  try {
    const updated = await adminAPI.groups.syncDynamicRateNow(props.groupId)
    // Refresh server state/preview/events without clobbering any unsaved form edits.
    detail.value = updated
    appStore.showSuccess(t('admin.groups.dynamicRate.syncSuccess'))
    emit('synced', updated)
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.groups.dynamicRate.syncFailed')))
  } finally {
    syncing.value = false
  }
}

const formatEventTime = (value?: string) => {
  if (!value) return '-'
  return new Date(value).toLocaleString(undefined, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit'
  })
}

watch(
  () => props.groupId,
  (id) => {
    detail.value = null
    if (id && id > 0) {
      void loadDetail(id)
    }
  },
  { immediate: true }
)
</script>
