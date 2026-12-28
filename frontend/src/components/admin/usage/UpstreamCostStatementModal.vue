<template>
  <BaseDialog :show="show" title="上游账单对账（只校准成本）" width="wide" @close="close">
    <div class="space-y-4">
      <p class="rounded-lg bg-blue-50 p-3 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-200">
        选择账单对应的上游账号，导入最终实付 USD 账单。金额直接作为成本，不会再次乘账号倍率。仅唯一匹配的记录可应用，不会改变用户扣费或余额。
      </p>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="text-sm">上游账号
          <select v-model.number="accountID" class="input mt-1 w-full" :disabled="busy || reading">
            <option :value="0">请选择账单对应账号</option>
            <option v-for="account in accounts" :key="account.id" :value="account.id">#{{ account.id }} {{ account.name }}</option>
          </select>
        </label>
        <label class="text-sm">账单无时区时使用
          <select v-model="timezone" class="input mt-1 w-full" :disabled="busy || reading">
            <option value="Asia/Shanghai">北京时间 UTC+8</option>
            <option value="UTC">UTC</option>
          </select>
        </label>
      </div>
      <label class="block text-sm">上游 CSV / XLSX 文件（最多 32 MiB / 50000 行 / 31 天）
        <input type="file" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" class="mt-1 block w-full text-sm" :disabled="busy || reading" @change="readFile" />
      </label>
      <label class="block text-sm">XLSX 工作表名称（可留空自动识别）
        <input v-model.trim="worksheet" type="text" class="input mt-1 w-full" maxlength="31" :disabled="busy || reading" placeholder="多个账单工作表时，请填写要导入的名称" />
      </label>
      <p class="text-xs text-gray-500">账单列名需放在工作表第一个非空行。只读取一张工作表；若有多个符合格式的账单页，系统会要求你填写要导入的工作表名称，避免串账。</p>
      <p class="text-xs text-gray-500">
        必需列：Time、Model、Billed Cost，以及 Request ID 或 Input Tokens / Output Tokens / Cache Read Tokens / Cache Creation Tokens。按同账号、同模型、Token 数和前后 2 秒匹配；不会猜测最近一笔。
      </p>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="confirmedUSD" type="checkbox" :disabled="busy || reading" />我确认 Billed Cost 是上游已扣款的美元金额
      </label>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <button class="btn btn-secondary" :disabled="busy || reading || !accountID || (!csv && !xlsx) || !confirmedUSD" @click="run(false)">{{ busy || reading ? '正在处理…' : '预览逐笔对账' }}</button>
      <div v-if="result" class="space-y-3">
        <p class="text-sm font-medium">{{ result.applied ? (result.already_imported ? '本账单已导入，无重复修改' : '已应用成本校准') : '预览结果' }}</p>
        <p v-if="result.matched + result.unmatched + result.conflicts + result.settled > previewDisplayLimit" class="text-xs text-gray-500">逐笔列表仅展示前 {{ previewDisplayLimit.toLocaleString() }} 条；汇总和应用仍按全部匹配记录计算。</p>
        <div class="grid gap-2 text-sm sm:grid-cols-2">
          <span>待校准 {{ result.matched }} 笔；已实账 {{ result.settled }} 笔</span>
          <span>未匹配 {{ result.unmatched }} 笔；歧义 / 冲突 {{ result.conflicts }} 笔</span>
          <span>待校准成本：${{ result.before }} → ${{ result.after }}</span>
          <span>对应客户实付：${{ result.paid }}；毛利：${{ result.profit }}</span>
        </div>
        <p v-if="result.warning" role="alert" class="text-sm text-amber-700">{{ result.warning }}</p>
        <p v-if="result.unmatched || result.conflicts" class="text-xs text-amber-700">未匹配、重复或冲突的记录不会写入；请核实账号、时区、Token 口径后重新导入。</p>
        <div class="max-h-72 overflow-auto rounded border border-gray-200 text-xs dark:border-dark-700">
          <table class="w-full text-left">
            <thead><tr><th class="p-2">账单行</th><th>本地账单</th><th>模型</th><th>状态</th><th>估算 / 实付</th></tr></thead>
            <tbody><tr v-for="item in previewItems" :key="item.line" class="border-t border-gray-100 dark:border-dark-700">
              <td class="p-2">{{ item.line }}</td><td>{{ item.usage_id || '—' }}</td><td>{{ item.model }}</td><td>{{ statusLabel(item.status) }}</td><td>${{ item.before }} / ${{ item.after }}</td>
            </tr></tbody>
          </table>
        </div>
        <button v-if="!result.applied && result.matched > 0" class="btn btn-primary" :disabled="busy || reading" @click="run(true)">应用这 {{ result.matched }} 笔成本校准</button>
        <button v-if="result.applied && result.warning" class="btn btn-secondary" :disabled="busy || reading" @click="run(true)">重试刷新聚合报表</button>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { list } from '@/api/admin/accounts'
import { reconcileUpstreamStatement, type UpstreamCostStatementResult } from '@/api/admin/usage'

const props = defineProps<{ show: boolean; initialAccountId?: number }>()
const emit = defineEmits<{ close: []; applied: [] }>()
const accounts = ref<Array<{ id: number; name: string }>>([])
const accountID = ref(0)
const timezone = ref('Asia/Shanghai')
const csv = ref('')
const xlsx = ref('')
const worksheet = ref('')
const confirmedUSD = ref(false)
const busy = ref(false)
const reading = ref(false)
const error = ref('')
const result = ref<UpstreamCostStatementResult | null>(null)
const maxStatementFileBytes = 32 * 1024 * 1024
const previewDisplayLimit = 500
const previewItems = computed(() => result.value?.items.slice(0, previewDisplayLimit) ?? [])

watch(() => props.show, async (show) => {
  if (!show) return
  accountID.value = props.initialAccountId || 0
  error.value = ''
  try {
    const items: Array<{ id: number; name: string }> = []
    for (let page = 1; page <= 100; page++) {
      const response = await list(page, 100, { lite: 'true' })
      items.push(...response.items.map(({ id, name }) => ({ id, name })))
      if (items.length >= response.total || response.items.length === 0) break
    }
    accounts.value = items
  } catch { error.value = '上游账号列表加载失败，请关闭后重试' }
})
watch([accountID, timezone, csv, xlsx, worksheet, confirmedUSD], () => { result.value = null })

async function readFile(event: Event) {
  if (busy.value || reading.value) return
  const file = (event.target as HTMLInputElement).files?.[0]
  csv.value = ''; xlsx.value = ''; error.value = ''; result.value = null
  if (!file) return
  confirmedUSD.value = false
  if (file.size > maxStatementFileBytes) { error.value = '文件超过 32 MiB'; return }
  reading.value = true
  try {
    if (/\.xlsx$/i.test(file.name)) xlsx.value = arrayBufferToBase64(await file.arrayBuffer())
    else if (/\.csv$/i.test(file.name) || file.type === 'text/csv') csv.value = await file.text()
    else error.value = '请选择 CSV 或 XLSX 文件'
  } catch (e) {
    error.value = e instanceof Error ? e.message : '无法读取账单文件'
  } finally {
    reading.value = false
  }
}
function arrayBufferToBase64(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer)
  let binary = ''
  const chunkSize = 0x8000
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + chunkSize))
  }
  return btoa(binary)
}
async function run(apply: boolean) {
  if (busy.value || reading.value || !accountID.value || (!csv.value && !xlsx.value) || !confirmedUSD.value) return
  busy.value = true; error.value = ''
  try {
    result.value = await reconcileUpstreamStatement({ account_id: accountID.value, csv: csv.value || undefined, xlsx: xlsx.value || undefined, worksheet: xlsx.value ? worksheet.value || undefined : undefined, timezone: timezone.value, currency: 'USD', apply, preview_token: result.value?.preview_token })
    if (result.value.applied) emit('applied')
  } catch (e) {
    error.value = typeof e === 'object' && e !== null && 'message' in e ? String(e.message) : '对账失败，请重新预览'
  }
  finally { busy.value = false }
}
function close() { if (!busy.value && !reading.value) emit('close') }
function statusLabel(status: string) {
  return ({ matched: '可校准', unmatched: '未匹配', ambiguous: '多个候选', duplicate: '重复记录', conflict: '实账冲突', settled: '已实账' } as Record<string, string>)[status] || status
}
</script>
