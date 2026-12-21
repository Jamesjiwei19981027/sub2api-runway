<template>
  <BaseDialog
    :show="show"
    title="校准历史账单上游成本（仅影响管理员毛利统计）"
    width="wide"
    @close="handleClose"
  >
    <div class="space-y-4">
      <div class="rounded-xl border border-blue-200 bg-blue-50/70 px-3.5 py-2.5 text-xs text-blue-900 dark:border-blue-800/60 dark:bg-blue-950/30 dark:text-blue-200">
        <p class="font-medium">本操作按账号当前倍率 / Runway 单积分进货成本重估历史成本，不代表上游实账，且会跳过已导入的实账记录。如需按真实扣款校准，请使用「上游账单对账」。<strong>不修改用户实付金额与钱包余额</strong>。</p>
      </div>

      <!-- 范围与选项 -->
      <div class="grid gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label text-xs">开始日期</label>
          <input
            v-model="formStartDate"
            type="date"
            class="input mt-1 w-full text-sm"
            :disabled="previewLoading || applying"
          />
        </div>
        <div>
          <label class="input-label text-xs">结束日期</label>
          <input
            v-model="formEndDate"
            type="date"
            class="input mt-1 w-full text-sm"
            :disabled="previewLoading || applying"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="preset in quickPresets"
            :key="preset.days"
            type="button"
            class="rounded-md bg-gray-100 px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
            :disabled="previewLoading || applying"
            @click="applyQuickPreset(preset.days)"
          >
            {{ preset.label }}
          </button>
        </div>

        <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-gray-700 dark:text-gray-300">
          <input
            v-model="syncRunwayCostBasis"
            type="checkbox"
            class="h-3.5 w-3.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-800"
            :disabled="previewLoading || applying"
          />
          <span>同时校准 Runway 自有号历史视频成本</span>
        </label>
      </div>

      <div v-if="accountIds && accountIds.length > 0" class="text-xs text-amber-700 dark:text-amber-300">
        当前限定账号范围：#{{ accountIds.join(', #') }}
      </div>

      <!-- 预览触发按钮 -->
      <div class="flex items-center gap-2">
        <button
          type="button"
          data-testid="recalc-preview-btn"
          class="btn btn-secondary text-xs"
          :disabled="previewLoading || applying || !formStartDate || !formEndDate"
          @click="runPreview"
        >
          {{ previewLoading ? '正在核算对比...' : '先预览校准前后对比' }}
        </button>
        <span v-if="previewResult" class="text-xs text-gray-500 dark:text-gray-400">
          统计范围：{{ previewResult.start_date }} ~ {{ previewResult.end_date }}
        </span>
      </div>

      <!-- 预览结果区 -->
      <div v-if="previewResult" class="space-y-3" data-testid="recalc-preview-result">
        <div v-if="previewResult.affected_rows === 0" class="rounded-xl border border-emerald-200 bg-emerald-50 p-4 text-center text-xs text-emerald-800 dark:border-emerald-800/50 dark:bg-emerald-950/30 dark:text-emerald-200">
          该时间范围内所有账单的上游成本已与当前账号倍率一致，无需重算！
        </div>

        <template v-else>
          <div class="grid gap-2.5 sm:grid-cols-4">
            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">待校准记录数</div>
              <div class="mt-1 text-lg font-bold tabular-nums text-gray-900 dark:text-white">
                {{ previewResult.affected_rows.toLocaleString() }}
              </div>
              <div class="text-[11px] text-gray-400">涉及 {{ previewResult.accounts.length }} 个账号</div>
            </div>

            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">用户实付（不变）</div>
              <div class="mt-1 text-lg font-bold tabular-nums text-emerald-600 dark:text-emerald-400">
                ${{ previewResult.total_actual_cost.toFixed(4) }}
              </div>
              <div class="text-[11px] text-gray-400">不改动用户账单</div>
            </div>

            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">上游成本（校准前 → 后）</div>
              <div class="mt-1 text-sm font-bold tabular-nums text-orange-500">
                <span class="line-through opacity-60">${{ previewResult.before_account_cost.toFixed(4) }}</span>
                <span class="mx-1 text-gray-400">→</span>
                <span>${{ previewResult.after_account_cost.toFixed(4) }}</span>
              </div>
              <div class="text-[11px] text-gray-400">
                差额 {{ (previewResult.after_account_cost - previewResult.before_account_cost) >= 0 ? '+' : '-' }}${{ Math.abs(previewResult.after_account_cost - previewResult.before_account_cost).toFixed(4) }}
              </div>
            </div>

            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">实际营收（校准前 → 后）</div>
              <div class="mt-1 text-sm font-bold tabular-nums">
                <span class="opacity-60" :class="netRevenueTextClass(previewResult.total_actual_cost, previewResult.before_account_cost)">
                  {{ formatSignedNetRevenue(previewResult.total_actual_cost, previewResult.before_account_cost, 4) }}
                </span>
                <span class="mx-1 text-gray-400">→</span>
                <span :class="netRevenueTextClass(previewResult.total_actual_cost, previewResult.after_account_cost)">
                  {{ formatSignedNetRevenue(previewResult.total_actual_cost, previewResult.after_account_cost, 4) }}
                </span>
              </div>
              <div class="text-[11px] text-gray-400">
                毛利率：{{ formatProfitMargin(previewResult.total_actual_cost, previewResult.before_account_cost) }}
                → {{ formatProfitMargin(previewResult.total_actual_cost, previewResult.after_account_cost) }}
              </div>
            </div>
          </div>

          <!-- 按账号明细对比表 -->
          <div class="max-h-60 overflow-auto rounded-xl border border-gray-200 dark:border-dark-700">
            <table class="min-w-full divide-y divide-gray-100 text-xs dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-800">
                <tr class="text-left text-gray-500 dark:text-gray-400">
                  <th class="whitespace-nowrap px-3 py-2 font-medium">上游账号</th>
                  <th class="whitespace-nowrap px-3 py-2 text-right font-medium">目标口径</th>
                  <th class="whitespace-nowrap px-3 py-2 text-right font-medium">笔数</th>
                  <th class="whitespace-nowrap px-3 py-2 text-right font-medium">用户实付</th>
                  <th class="whitespace-nowrap px-3 py-2 text-right font-medium">上游成本 (旧 → 新)</th>
                  <th class="whitespace-nowrap px-3 py-2 text-right font-medium">实际营收 (旧 → 新)</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-900/40">
                <tr v-for="row in previewResult.accounts" :key="row.account_id">
                  <td class="whitespace-nowrap px-3 py-2 font-medium text-gray-900 dark:text-white">
                    {{ row.account_name }}
                    <span class="ml-1 rounded bg-gray-100 px-1 py-0.5 text-[10px] text-gray-500 dark:bg-dark-700 dark:text-gray-300">
                      {{ row.platform }}
                    </span>
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right font-mono text-gray-700 dark:text-gray-300">
                    {{
                      row.platform === 'runway'
                        ? `$${(row.runway_cost_per_credit ?? 0).toFixed(4)}/分`
                        : `${formatMultiplier(row.current_rate_multiplier)}x`
                    }}
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right font-mono text-gray-600 dark:text-gray-300">
                    {{ row.affected_rows.toLocaleString() }}
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right font-mono text-emerald-600 dark:text-emerald-400">
                    ${{ row.total_actual_cost.toFixed(4) }}
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right font-mono text-orange-500">
                    <span class="opacity-60">${{ row.before_account_cost.toFixed(4) }}</span>
                    → ${{ row.after_account_cost.toFixed(4) }}
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right font-mono">
                    <span class="opacity-60" :class="netRevenueTextClass(row.total_actual_cost, row.before_account_cost)">
                      {{ formatSignedNetRevenue(row.total_actual_cost, row.before_account_cost, 4) }}
                    </span>
                    <span class="mx-1 text-gray-400">→</span>
                    <span :class="netRevenueTextClass(row.total_actual_cost, row.after_account_cost)">
                      {{ formatSignedNetRevenue(row.total_actual_cost, row.after_account_cost, 4) }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </div>

    <template #footer>
      <div class="flex items-center justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="applying" @click="handleClose">
          取消
        </button>
        <button
          type="button"
          data-testid="recalc-apply-btn"
          class="btn btn-primary"
          :disabled="applying || previewLoading || !previewResult || previewResult.affected_rows === 0"
          @click="applyRecalculate"
        >
          {{ applying ? '正在校准并重算聚合...' : '确认应用校准并刷新仪表盘' }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import {
  recalculateAccountCost,
  type RecalculateAccountCostResponse
} from '@/api/admin/usage'
import { formatMultiplier } from '@/utils/formatters'
import {
  formatProfitMargin,
  formatSignedNetRevenue,
  netRevenueTextClass
} from '@/utils/revenueFormat'

const props = withDefaults(
  defineProps<{
    show: boolean
    startDate?: string
    endDate?: string
    accountIds?: number[]
  }>(),
  {
    startDate: '',
    endDate: '',
    accountIds: () => []
  }
)

const emit = defineEmits<{
  close: []
  recalculated: [result: RecalculateAccountCostResponse]
}>()

const appStore = useAppStore()

const formStartDate = ref('')
const formEndDate = ref('')
const syncRunwayCostBasis = ref(true)
const previewLoading = ref(false)
const applying = ref(false)
const previewResult = ref<RecalculateAccountCostResponse | null>(null)

const quickPresets = [
  { label: '近 7 天', days: 7 },
  { label: '近 30 天', days: 30 },
  { label: '近 90 天', days: 90 }
]

function formatLocalDate(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function applyQuickPreset(days: number) {
  const end = new Date()
  const start = new Date(end.getTime() - (days - 1) * 86_400_000)
  formStartDate.value = formatLocalDate(start)
  formEndDate.value = formatLocalDate(end)
  previewResult.value = null
}

function resolveTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai'
  } catch {
    return 'Asia/Shanghai'
  }
}

watch(
  () => props.show,
  (visible) => {
    if (!visible) return
    if (props.startDate && props.endDate) {
      formStartDate.value = props.startDate
      formEndDate.value = props.endDate
    } else {
      applyQuickPreset(30)
    }
    previewResult.value = null
    void runPreview()
  }
)

async function runPreview() {
  if (!formStartDate.value || !formEndDate.value || previewLoading.value) return
  previewLoading.value = true
  try {
    previewResult.value = await recalculateAccountCost({
      start_date: formStartDate.value,
      end_date: formEndDate.value,
      timezone: resolveTimezone(),
      account_ids: props.accountIds?.length ? props.accountIds : undefined,
      sync_runway_cost_basis: syncRunwayCostBasis.value,
      dry_run: true
    })
  } catch (err: any) {
    appStore.showError(err?.response?.data?.message || err?.message || '预览上游成本校准失败')
  } finally {
    previewLoading.value = false
  }
}

async function applyRecalculate() {
  if (!previewResult.value || previewResult.value.affected_rows === 0 || applying.value) return
  applying.value = true
  try {
    const res = await recalculateAccountCost({
      start_date: formStartDate.value,
      end_date: formEndDate.value,
      timezone: resolveTimezone(),
      account_ids: props.accountIds?.length ? props.accountIds : undefined,
      sync_runway_cost_basis: syncRunwayCostBasis.value,
      dry_run: false
    })
    appStore.showSuccess(
      `已校准 ${res.affected_rows.toLocaleString()} 条历史账单，上游成本 $${res.before_account_cost.toFixed(4)} → $${res.after_account_cost.toFixed(4)}`
    )
    emit('recalculated', res)
    emit('close')
  } catch (err: any) {
    appStore.showError(err?.response?.data?.message || err?.message || '执行上游成本校准失败')
  } finally {
    applying.value = false
  }
}

function handleClose() {
  if (applying.value) return
  emit('close')
}
</script>
