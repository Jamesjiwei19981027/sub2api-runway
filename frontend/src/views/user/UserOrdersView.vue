<template>
  <AppLayout>
    <div class="space-y-4">
      <!-- 顶部导航条：链动充值订单为主 + 历史站内订单兼容 Tab -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              data-testid="tab-liandong-orders"
              :class="[
                'rounded-lg px-3.5 py-2 text-sm font-medium transition-colors',
                activeTab === 'liandong'
                  ? 'bg-primary-600 text-white shadow-sm'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-800 dark:text-dark-300 dark:hover:bg-dark-700'
              ]"
              @click="switchTab('liandong')"
            >
              链动充值订单
              <span
                v-if="liandongOrdersTotal > 0"
                :class="[
                  'ml-1.5 rounded-full px-1.5 py-0.5 text-xs tabular-nums',
                  activeTab === 'liandong'
                    ? 'bg-white/20 text-white'
                    : 'bg-gray-200 text-gray-700 dark:bg-dark-700 dark:text-dark-200'
                ]"
              >
                {{ liandongOrdersTotal }}
              </span>
            </button>
            <button
              v-if="showPaymentTab"
              type="button"
              data-testid="tab-payment-orders"
              :class="[
                'rounded-lg px-3.5 py-2 text-sm font-medium transition-colors',
                activeTab === 'payment'
                  ? 'bg-primary-600 text-white shadow-sm'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-800 dark:text-dark-300 dark:hover:bg-dark-700'
              ]"
              @click="switchTab('payment')"
            >
              历史站内订单
              <span
                v-if="pagination.total > 0"
                :class="[
                  'ml-1.5 rounded-full px-1.5 py-0.5 text-xs tabular-nums',
                  activeTab === 'payment'
                    ? 'bg-white/20 text-white'
                    : 'bg-gray-200 text-gray-700 dark:bg-dark-700 dark:text-dark-200'
                ]"
              >
                {{ pagination.total }}
              </span>
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              @click="handleManualRefresh"
              :disabled="activeTab === 'liandong' ? liandongLoading : loading"
              class="btn btn-secondary"
              :title="t('common.refresh')"
            >
              <Icon
                name="refresh"
                size="md"
                :class="(activeTab === 'liandong' ? liandongLoading : loading) ? 'animate-spin' : ''"
              />
            </button>
            <a
              :href="liandongShopUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="btn btn-secondary gap-1.5"
            >
              <span>链动小铺查单</span>
              <Icon name="externalLink" size="sm" />
            </a>
            <button type="button" class="btn btn-secondary" @click="router.push('/redeem')">
              去兑换卡密
            </button>
            <button type="button" class="btn btn-primary" @click="router.push('/recharge/liandong')">
              去充值（链动）
            </button>
          </div>
        </div>
      </div>

      <!-- Tab 1: 链动小铺充值卡密订单（支持与链动小铺订单号一一对应） -->
      <template v-if="activeTab === 'liandong'">
        <!-- 汇总统计与筛选 -->
        <div class="grid gap-3 sm:grid-cols-3">
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-dark-400">当前页卡密充值笔数</div>
            <div class="mt-1 text-2xl font-bold tabular-nums text-gray-900 dark:text-white">
              {{ liandongOrders.length }}
              <span class="text-xs font-normal text-gray-400">/ 共 {{ liandongPagination.total }} 条记录</span>
            </div>
          </div>
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-dark-400">当前页余额入账合计</div>
            <div class="mt-1 text-2xl font-bold tabular-nums text-emerald-600 dark:text-emerald-400">
              ${{ currentPageBalanceSum.toFixed(2) }}
              <span class="text-xs font-normal text-gray-400">（约 ¥{{ currentPageBalanceSum.toFixed(2) }}）</span>
            </div>
          </div>
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-dark-400">已关联链动订单号</div>
            <div class="mt-1 text-2xl font-bold tabular-nums text-primary-600 dark:text-primary-400">
              {{ boundLiandongCount }}
              <span class="text-xs font-normal text-gray-400">/ {{ liandongOrders.length }}</span>
            </div>
          </div>
        </div>

        <!-- 链动订单筛选栏 -->
        <div class="card p-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex flex-wrap items-center gap-2">
              <button
                v-for="opt in liandongBindFilters"
                :key="opt.value"
                type="button"
                :class="[
                  'rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
                  liandongBindFilter === opt.value
                    ? 'bg-primary-50 text-primary-700 ring-1 ring-primary-200 dark:bg-primary-900/30 dark:text-primary-300 dark:ring-primary-800'
                    : 'bg-gray-50 text-gray-600 hover:bg-gray-100 dark:bg-dark-800 dark:text-dark-300 dark:hover:bg-dark-700'
                ]"
                @click="liandongBindFilter = opt.value"
              >
                {{ opt.label }}
              </button>
            </div>
            <div class="w-full sm:w-72">
              <input
                v-model="liandongSearch"
                type="text"
                placeholder="搜索链动订单号或充值卡密..."
                class="input w-full text-sm"
              />
            </div>
          </div>
          <p class="mt-2.5 text-xs text-gray-500 dark:text-dark-400">
            在链动小铺购买卡密并到本站「兑换」页面充入后，记录会自动出现在此列表；点击「关联单号」可绑定链动小铺订单号，方便双方对账查单。
          </p>
        </div>

        <!-- 链动充值订单表 -->
        <div class="card overflow-hidden">
          <div v-if="liandongLoading" class="flex items-center justify-center py-12">
            <div class="h-6 w-6 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
          </div>

          <div v-else-if="filteredLiandongOrders.length === 0" class="px-6 py-12 text-center">
            <p class="text-sm font-medium text-gray-700 dark:text-dark-200">暂无匹配的链动充值卡密订单</p>
            <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">
              前往「充值通道（链动）」购买卡密，并在「兑换」页充入余额后即可在此查看和核对订单。
            </p>
            <div class="mt-4 flex flex-wrap justify-center gap-2">
              <button type="button" class="btn btn-primary btn-sm" @click="router.push('/recharge/liandong')">
                前往链动小铺充值
              </button>
              <button type="button" class="btn btn-secondary btn-sm" @click="router.push('/redeem')">
                去兑换卡密
              </button>
            </div>
          </div>

          <div v-else class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-800/70">
                <tr>
                  <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400">链动小铺订单号</th>
                  <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400">充值卡密</th>
                  <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400">入账金额 / 权益</th>
                  <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400">状态</th>
                  <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400">入账时间</th>
                  <th class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400">操作</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-900/40">
                <tr
                  v-for="item in filteredLiandongOrders"
                  :key="item.id"
                  class="hover:bg-gray-50/70 dark:hover:bg-dark-800/40"
                >
                  <td class="whitespace-nowrap px-4 py-3 text-sm">
                    <div v-if="item.liandong_order_no" class="flex items-center gap-1.5">
                      <span class="rounded bg-emerald-50 px-2 py-0.5 font-mono text-xs font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
                        {{ item.liandong_order_no }}
                      </span>
                      <button
                        type="button"
                        class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                        title="复制链动订单号"
                        @click="copyText(item.liandong_order_no, '已复制链动订单号')"
                      >
                        <Icon name="copy" size="xs" />
                      </button>
                    </div>
                    <span v-else class="text-xs text-gray-400 dark:text-dark-500">未关联订单号</span>
                  </td>

                  <td class="whitespace-nowrap px-4 py-3 text-sm">
                    <div class="flex items-center gap-1.5">
                      <span class="font-mono text-xs text-gray-700 dark:text-dark-200">
                        {{ maskCode(item.code) }}
                      </span>
                      <button
                        type="button"
                        class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                        title="复制完整卡密"
                        @click="copyText(item.code, '已复制卡密')"
                      >
                        <Icon name="copy" size="xs" />
                      </button>
                    </div>
                  </td>

                  <td class="whitespace-nowrap px-4 py-3 text-sm">
                    <template v-if="item.type === 'balance'">
                      <span class="font-semibold tabular-nums text-emerald-600 dark:text-emerald-400">
                        +${{ item.value.toFixed(2) }}
                      </span>
                      <span class="ml-1.5 text-xs text-gray-400">（¥{{ item.value.toFixed(2) }}）</span>
                    </template>
                    <template v-else-if="item.type === 'concurrency'">
                      <span class="font-semibold tabular-nums text-blue-600 dark:text-blue-400">
                        +{{ item.value }} 并发
                      </span>
                    </template>
                    <template v-else>
                      <span class="font-medium text-gray-700 dark:text-dark-200">{{ item.type }} ({{ item.value }})</span>
                    </template>
                  </td>

                  <td class="whitespace-nowrap px-4 py-3 text-sm">
                    <span class="inline-flex items-center rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
                      已完成 · 已入账
                    </span>
                  </td>

                  <td class="whitespace-nowrap px-4 py-3 text-xs tabular-nums text-gray-500 dark:text-dark-400">
                    {{ formatDateTime(item.used_at || item.created_at) }}
                  </td>

                  <td class="whitespace-nowrap px-4 py-3 text-right text-sm">
                    <button
                      type="button"
                      data-testid="bind-liandong-order-btn"
                      class="inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                      @click="openBindDialog(item)"
                    >
                      {{ item.liandong_order_no ? '修改单号' : '关联单号' }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <Pagination
          v-if="liandongPagination.total > 0"
          :page="liandongPagination.page"
          :total="liandongPagination.total"
          :page-size="liandongPagination.page_size"
          @update:page="handleLiandongPageChange"
          @update:pageSize="handleLiandongPageSizeChange"
        />
      </template>

      <!-- Tab 2: 历史站内支付订单（兼容保留，支持筛选、取消与退款） -->
      <template v-else>
        <div class="card p-4">
          <div class="flex flex-wrap items-center gap-3">
            <Select v-model="currentFilter" :options="statusFilters" class="w-36" @change="handlePageChange(1)" />
            <span class="text-xs text-gray-500 dark:text-dark-400">
              仅展示历史通过站内在线支付创建的订单记录。
            </span>
          </div>
        </div>

        <OrderTable :orders="orders" :loading="loading">
          <template #actions="{ row }">
            <div class="flex items-center gap-2">
              <button
                v-if="row.status === 'PENDING'"
                @click="handleCancel(row.id)"
                class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-yellow-600 hover:bg-yellow-50 dark:text-yellow-400 dark:hover:bg-yellow-900/20"
              >
                <Icon name="x" size="sm" />
                <span>{{ t('payment.orders.cancel') }}</span>
              </button>
              <button
                v-if="canRequestRefund(row)"
                @click="openRefundDialog(row)"
                class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20"
              >
                <Icon name="dollar" size="sm" />
                <span>{{ t('payment.orders.requestRefund') }}</span>
              </button>
            </div>
          </template>
        </OrderTable>

        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </div>

    <!-- 关联/修改链动小铺订单号弹窗 -->
    <BaseDialog
      :show="!!bindTarget"
      title="关联链动小铺订单号"
      width="narrow"
      @close="closeBindDialog"
    >
      <div v-if="bindTarget" class="space-y-4">
        <div class="rounded-xl bg-gray-50 p-3.5 text-xs dark:bg-dark-800">
          <div class="flex justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">对应卡密</span>
            <span class="font-mono text-gray-900 dark:text-white">{{ maskCode(bindTarget.code) }}</span>
          </div>
          <div class="mt-1.5 flex justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">入账金额</span>
            <span class="font-semibold text-emerald-600 dark:text-emerald-400">
              ${{ bindTarget.value.toFixed(2) }}
            </span>
          </div>
        </div>

        <div>
          <label for="bind-order-no-input" class="input-label">链动小铺订单号</label>
          <input
            id="bind-order-no-input"
            v-model="bindOrderNoInput"
            type="text"
            maxlength="64"
            class="input mt-1 w-full font-mono text-sm"
            placeholder="请输入 4-64 位链动小铺订单号（留空保存可解除关联）"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">
            可在链动小铺订单详情页复制订单编号粘贴到此处，仅支持字母、数字、短横线或下划线。
          </p>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="closeBindDialog">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            data-testid="confirm-bind-liandong-btn"
            class="btn btn-primary"
            :disabled="bindSaving"
            @click="confirmBindOrderNo"
          >
            {{ bindSaving ? t('common.processing') : '保存关联' }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Cancel Confirm Dialog -->
    <BaseDialog :show="!!cancelTargetId" :title="t('payment.orders.cancel')" width="narrow" @close="cancelTargetId = null">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('payment.confirmCancel') }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="cancelTargetId = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" :disabled="actionLoading" @click="confirmCancel">{{ actionLoading ? t('common.processing') : t('payment.orders.cancel') }}</button>
        </div>
      </template>
    </BaseDialog>

    <!-- Refund Dialog -->
    <BaseDialog :show="!!refundTarget" :title="t('payment.orders.requestRefund')" @close="refundTarget = null">
      <div v-if="refundTarget" class="space-y-4">
        <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <div class="flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">#{{ refundTarget.id }}</span>
          </div>
          <div class="mt-2 flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</span>
            <span class="text-gray-900 dark:text-white">${{ refundTarget.amount.toFixed(2) }}</span>
          </div>
        </div>
        <div>
          <label class="input-label">{{ t('payment.refundReason') }}</label>
          <textarea v-model="refundReason" rows="3" class="input mt-1 w-full" :placeholder="t('payment.refundReasonPlaceholder')" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="refundTarget = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="actionLoading || !refundReason.trim()" @click="confirmRefund">{{ actionLoading ? t('common.processing') : t('payment.orders.requestRefund') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import { redeemAPI, type RedeemHistoryItem } from '@/api/redeem'
import { useClipboard } from '@/composables/useClipboard'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { PaymentOrder } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderTable from '@/components/payment/OrderTable.vue'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const liandongShopUrl = 'https://wzyp.cn/shop/7MUKF4YN'
const activeTab = ref<'liandong' | 'payment'>('liandong')
const paymentFeatureAvailable = ref(false)

// 链动小铺卡密订单状态
const liandongLoading = ref(false)
const liandongRawItems = ref<RedeemHistoryItem[]>([])
const liandongPagination = reactive({ page: 1, page_size: 20, total: 0 })
const liandongBindFilter = ref<'all' | 'bound' | 'unbound'>('all')
const liandongSearch = ref('')
const bindTarget = ref<RedeemHistoryItem | null>(null)
const bindOrderNoInput = ref('')
const bindSaving = ref(false)

const liandongBindFilters = [
  { value: 'all' as const, label: '全部卡密订单' },
  { value: 'bound' as const, label: '已关联链动单号' },
  { value: 'unbound' as const, label: '待关联链动单号' },
]

// 排除管理员后台人工调账，只展示用户充值兑换卡密记录
const liandongOrders = computed(() =>
  liandongRawItems.value.filter(
    (item) => item.type !== 'admin_balance' && item.type !== 'admin_concurrency'
  )
)

const liandongOrdersTotal = computed(() => liandongPagination.total)

const currentPageBalanceSum = computed(() =>
  liandongOrders.value.reduce((sum, item) => (item.type === 'balance' && item.value > 0 ? sum + item.value : sum), 0)
)

const boundLiandongCount = computed(() =>
  liandongOrders.value.filter((item) => Boolean(item.liandong_order_no?.trim())).length
)

const filteredLiandongOrders = computed(() => {
  const kw = liandongSearch.value.trim().toLowerCase()
  return liandongOrders.value.filter((item) => {
    const hasOrderNo = Boolean(item.liandong_order_no?.trim())
    if (liandongBindFilter.value === 'bound' && !hasOrderNo) return false
    if (liandongBindFilter.value === 'unbound' && hasOrderNo) return false
    if (!kw) return true
    return (
      (item.liandong_order_no || '').toLowerCase().includes(kw) ||
      item.code.toLowerCase().includes(kw)
    )
  })
})

// 历史站内支付订单状态
const loading = ref(false)
const actionLoading = ref(false)
const orders = ref<PaymentOrder[]>([])
const refundEligibleProviders = ref<Set<string>>(new Set())
const currentFilter = ref('')
const cancelTargetId = ref<number | null>(null)
const refundTarget = ref<PaymentOrder | null>(null)
const refundReason = ref('')
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const showPaymentTab = computed(() => paymentFeatureAvailable.value || pagination.total > 0 || orders.value.length > 0)

const statusFilters = computed(() => [
  { value: '', label: t('common.all') },
  { value: 'PENDING', label: t('payment.status.pending') },
  { value: 'COMPLETED', label: t('payment.status.completed') },
  { value: 'FAILED', label: t('payment.status.failed') },
  { value: 'REFUNDED', label: t('payment.status.refunded') },
])

function maskCode(code: string): string {
  if (!code) return '-'
  if (code.length <= 12) return code
  return `${code.slice(0, 8)}...${code.slice(-4)}`
}

async function copyText(text: string, successMsg: string) {
  await copyToClipboard(text, successMsg)
}

function switchTab(tab: 'liandong' | 'payment') {
  activeTab.value = tab
  if (tab === 'payment' && orders.value.length === 0 && !loading.value) {
    void fetchOrders(false)
  }
}

async function fetchLiandongOrders() {
  liandongLoading.value = true
  try {
    const res = await redeemAPI.getHistory(liandongPagination.page, liandongPagination.page_size)
    liandongRawItems.value = res.items || []
    liandongPagination.total = res.total || 0
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'redeem', t('common.error')))
  } finally {
    liandongLoading.value = false
  }
}

function handleLiandongPageChange(page: number) {
  liandongPagination.page = page
  void fetchLiandongOrders()
}

function handleLiandongPageSizeChange(size: number) {
  liandongPagination.page_size = size
  liandongPagination.page = 1
  void fetchLiandongOrders()
}

function openBindDialog(item: RedeemHistoryItem) {
  bindTarget.value = item
  bindOrderNoInput.value = item.liandong_order_no || ''
}

function closeBindDialog() {
  bindTarget.value = null
  bindOrderNoInput.value = ''
}

async function confirmBindOrderNo() {
  if (!bindTarget.value) return
  bindSaving.value = true
  try {
    const updated = await redeemAPI.bindLiandongOrderNo(bindTarget.value.id, bindOrderNoInput.value)
    const idx = liandongRawItems.value.findIndex((i) => i.id === updated.id)
    if (idx >= 0) {
      liandongRawItems.value[idx] = updated
    }
    appStore.showSuccess(updated.liandong_order_no ? '已关联链动小铺订单号' : '已解除链动订单号关联')
    closeBindDialog()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'redeem', '保存链动订单号失败，请检查格式（4-64位字母/数字/-/_）'))
  } finally {
    bindSaving.value = false
  }
}

async function fetchOrders(silent = false) {
  loading.value = true
  try {
    const res = await paymentAPI.getMyOrders({
      page: pagination.page,
      page_size: pagination.page_size,
      status: currentFilter.value || undefined,
    })
    orders.value = res.data.items || []
    pagination.total = res.data.total || 0
    paymentFeatureAvailable.value = true
  } catch (err: unknown) {
    if (!silent) {
      appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
    }
  } finally {
    loading.value = false
  }
}

function handleManualRefresh() {
  if (activeTab.value === 'liandong') {
    void fetchLiandongOrders()
  } else {
    void fetchOrders(false)
  }
}

function handlePageChange(page: number) { pagination.page = page; void fetchOrders(false) }
function handlePageSizeChange(size: number) { pagination.page_size = size; pagination.page = 1; void fetchOrders(false) }

function handleCancel(orderId: number) { cancelTargetId.value = orderId }

async function confirmCancel() {
  if (!cancelTargetId.value) return
  actionLoading.value = true
  try {
    await paymentAPI.cancelOrder(cancelTargetId.value)
    appStore.showSuccess(t('common.success'))
    cancelTargetId.value = null
    await fetchOrders(false)
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function openRefundDialog(order: PaymentOrder) { refundTarget.value = order; refundReason.value = '' }

async function confirmRefund() {
  if (!refundTarget.value || !refundReason.value.trim()) return
  actionLoading.value = true
  try {
    await paymentAPI.requestRefund(refundTarget.value.id, { reason: refundReason.value.trim() })
    appStore.showSuccess(t('common.success'))
    refundTarget.value = null
    refundReason.value = ''
    await fetchOrders(false)
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function canRequestRefund(order: PaymentOrder): boolean {
  if (order.status !== 'COMPLETED') return false
  if (!order.provider_instance_id) return false
  return refundEligibleProviders.value.has(order.provider_instance_id)
}

async function loadRefundEligibility() {
  try {
    const res = await paymentAPI.getRefundEligibleProviders()
    refundEligibleProviders.value = new Set(res.data.provider_instance_ids || [])
  } catch { /* ignore — default to hiding refund button */ }
}

onMounted(() => {
  void fetchLiandongOrders()
  void fetchOrders(true)
  void loadRefundEligibility()
})
</script>
