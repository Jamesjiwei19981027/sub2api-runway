<template>
  <div class="space-y-5">
    <!-- Live Status Summary -->
    <section class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
      <div class="rounded-2xl border border-gray-200/80 bg-white p-4 shadow-xs dark:border-dark-700 dark:bg-dark-800">
        <div class="text-xs text-gray-500 dark:text-gray-400">同步状态</div>
        <div class="mt-1.5 flex items-center gap-2">
          <span
            class="inline-flex h-2.5 w-2.5 rounded-full"
            :class="statusDotClass"
          />
          <span class="text-base font-bold text-gray-900 dark:text-white">{{ statusText }}</span>
        </div>
        <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
          {{ status?.sync_schedule_summary || '每小时 :10 / :40 自动同步' }}
        </div>
      </div>

      <div class="rounded-2xl border border-gray-200/80 bg-white p-4 shadow-xs dark:border-dark-700 dark:bg-dark-800">
        <div class="text-xs text-gray-500 dark:text-gray-400">最近成功同步</div>
        <div class="mt-1.5 text-sm font-bold tabular-nums text-gray-900 dark:text-white">
          {{ status?.last_success_at ? formatMonthDayHourMinUTC8(status.last_success_at) : '尚未同步' }}
        </div>
        <div class="mt-1 text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
          下次同步：{{ status?.next_sync_at ? formatMonthDayHourMinUTC8(status.next_sync_at) : '未启用' }}
        </div>
      </div>

      <div class="rounded-2xl border border-gray-200/80 bg-white p-4 shadow-xs dark:border-dark-700 dark:bg-dark-800">
        <div class="text-xs text-gray-500 dark:text-gray-400">已缓存渠道与作品</div>
        <div class="mt-1.5 text-base font-bold tabular-nums text-gray-900 dark:text-white">
          {{ status?.group_count ?? 0 }} 分组 · {{ status?.artwork_count ?? 0 }} 张鹈鹕作品
        </div>
        <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
          所有用户读取本地缓存，零穿透上游
        </div>
      </div>

      <div class="rounded-2xl border border-gray-200/80 bg-white p-4 shadow-xs dark:border-dark-700 dark:bg-dark-800">
        <div class="text-xs text-gray-500 dark:text-gray-400">已缓存上游账号池</div>
        <div class="mt-1.5 text-base font-bold tabular-nums text-gray-900 dark:text-white">
          Claude {{ status?.claude_pool_count ?? 0 }} · 其他 {{ otherPoolTotal }}
        </div>
        <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
          用户端「渠道状态」页面直接展示
        </div>
      </div>
    </section>

    <!-- Error Alert -->
    <div
      v-if="status?.last_error"
      class="rounded-2xl border border-rose-200 bg-rose-50/80 px-4 py-3 text-xs text-rose-800 dark:border-rose-900/50 dark:bg-rose-950/30 dark:text-rose-200"
    >
      <div class="font-semibold">最近一次同步失败（已保留上次缓存不中断用户查看）：</div>
      <div class="mt-1 break-all font-mono text-[11px]">{{ status.last_error }}</div>
    </div>

    <!-- Main Configuration Form -->
    <section class="rounded-3xl border border-gray-200/80 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800 sm:p-6">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 pb-4 dark:border-dark-700">
        <div>
          <h2 class="text-base font-bold text-gray-900 dark:text-white">上游渠道状态同步配置</h2>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            自动复用上游中转站的 V4 渠道监控接口（含 48 小时状态、整点鹈鹕作品与账号池），按整点偏移时间定时同步并缓存到本地。
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="syncing || saving"
            @click="handleSyncNow"
          >
            {{ syncing ? '同步中...' : '立即同步一次' }}
          </button>
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="saving || syncing"
            @click="handleSave"
          >
            {{ saving ? '保存中...' : '保存配置' }}
          </button>
        </div>
      </div>

      <div class="mt-5 grid grid-cols-1 gap-5 lg:grid-cols-2">
        <!-- Enable & URL -->
        <div class="space-y-4">
          <div class="flex items-center justify-between rounded-xl border border-gray-100 bg-gray-50/70 px-4 py-3 dark:border-dark-700 dark:bg-dark-900/40">
            <div>
              <div class="text-sm font-semibold text-gray-900 dark:text-white">启用上游渠道状态同步</div>
              <div class="text-xs text-gray-500 dark:text-gray-400">开启后前台「渠道状态」页面直接展示缓存的上游 V4 看板</div>
            </div>
            <Toggle v-model="form.enabled" />
          </div>

          <div>
            <label class="mb-1.5 block text-xs font-semibold text-gray-700 dark:text-gray-300">
              上游站点地址（Base URL）
            </label>
            <input
              v-model="form.upstream_base_url"
              type="url"
              placeholder="https://mmcapi.cn"
              class="input w-full text-sm"
            />
            <p class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
              无需加 <code>/monitor</code> 或 <code>/api/v1</code>，例如 <code>https://mmcapi.cn</code>
            </p>
          </div>

          <div>
            <label class="mb-1.5 flex items-center justify-between text-xs font-semibold text-gray-700 dark:text-gray-300">
              <span>上游 Bearer Token（JWT）</span>
              <span v-if="configView?.has_bearer_token" class="font-normal text-emerald-600 dark:text-emerald-400">
                已保存（{{ configView.bearer_token_preview }}）
              </span>
            </label>
            <input
              v-model="form.bearer_token"
              type="password"
              autocomplete="off"
              :placeholder="configView?.has_bearer_token ? '留空表示保持当前 Token 不变' : '粘贴上游浏览器的 Authorization Bearer Token'"
              class="input w-full text-sm font-mono"
            />
            <p class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
              在已登录上游的浏览器 F12 → Network 任意 <code>/api/v1/</code> 请求的 <code>Authorization</code> 头中复制即可（支持带或不带 <code>Bearer </code> 前缀）。
            </p>
          </div>

          <div class="grid grid-cols-1 gap-3 rounded-xl border border-gray-100 bg-gray-50/50 p-3.5 dark:border-dark-700 dark:bg-dark-900/30 sm:grid-cols-2">
            <div class="sm:col-span-2 text-xs font-semibold text-gray-700 dark:text-gray-300">
              可选：上游登录账号密码（Token 过期 401 时自动重登刷新）
            </div>
            <div>
              <label class="mb-1 block text-[11px] text-gray-500 dark:text-gray-400">上游登录邮箱</label>
              <input
                v-model="form.upstream_email"
                type="email"
                autocomplete="off"
                placeholder="可选"
                class="input w-full text-xs"
              />
            </div>
            <div>
              <label class="mb-1 flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
                <span>上游登录密码</span>
                <span v-if="configView?.has_password" class="text-emerald-600 dark:text-emerald-400">已保存</span>
              </label>
              <input
                v-model="form.upstream_password"
                type="password"
                autocomplete="new-password"
                :placeholder="configView?.has_password ? '留空保持不变' : '可选'"
                class="input w-full text-xs"
              />
            </div>
          </div>
        </div>

        <!-- Schedule & Display Controls -->
        <div class="space-y-4">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-xs font-semibold text-gray-700 dark:text-gray-300">
                同步周期
              </label>
              <select v-model.number="form.sync_interval_minutes" class="input w-full text-sm">
                <option :value="15">每 15 分钟</option>
                <option :value="30">每 30 分钟（推荐）</option>
                <option :value="60">每 60 分钟（每小时一次）</option>
              </select>
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-semibold text-gray-700 dark:text-gray-300">
                整点后偏移分钟数
              </label>
              <input
                v-model.number="form.sync_offset_minutes"
                type="number"
                min="0"
                max="59"
                class="input w-full text-sm"
              />
            </div>
          </div>
          <div class="rounded-xl bg-emerald-50/70 px-3.5 py-2.5 text-xs text-emerald-800 dark:bg-emerald-900/20 dark:text-emerald-300">
            同步时间预览：<strong>{{ schedulePreview }}</strong>（上游鹈鹕测试为每小时整点 <code>:00</code> 触发、约 1~2 分钟出结果）
          </div>

          <div class="flex items-center justify-between rounded-xl border border-gray-100 bg-gray-50/70 px-4 py-3 dark:border-dark-700 dark:bg-dark-900/40">
            <div>
              <div class="text-sm font-semibold text-gray-900 dark:text-white">展示上游账号池明细</div>
              <div class="text-xs text-gray-500 dark:text-gray-400">同步并展示 Claude 账号池与 GPT 分组账号池表格</div>
            </div>
            <Toggle v-model="form.show_account_pool" />
          </div>

          <div class="flex items-center justify-between rounded-xl border border-gray-100 bg-gray-50/70 px-4 py-3 dark:border-dark-700 dark:bg-dark-900/40">
            <div>
              <div class="text-sm font-semibold text-gray-900 dark:text-white">自动隐藏上游倍率与广告文案</div>
              <div class="text-xs text-gray-500 dark:text-gray-400">自动屏蔽含“倍率 / 散户 / 毛毛虫”字样的上游分组描述，替换为中性名称</div>
            </div>
            <Toggle v-model="form.hide_upstream_pricing_text" />
          </div>
        </div>
      </div>

      <!-- Per-group display override table -->
      <div v-if="detectedGroups.length > 0" class="mt-6 border-t border-gray-100 pt-5 dark:border-dark-700">
        <div class="mb-3 flex items-center justify-between">
          <div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-white">分组展示名称与描述自定义</h3>
            <p class="text-xs text-gray-500 dark:text-gray-400">留空则使用默认规则；可按需改名、修改副标题或隐藏某个分组</p>
          </div>
        </div>
        <div class="overflow-x-auto rounded-xl border border-gray-200/80 dark:border-dark-700">
          <table class="min-w-full divide-y divide-gray-100 text-left text-xs dark:divide-dark-700">
            <thead class="bg-gray-50 text-[11px] text-gray-500 dark:bg-dark-900/50 dark:text-gray-400">
              <tr>
                <th class="px-3 py-2.5">上游分组</th>
                <th class="px-3 py-2.5">自定义显示名</th>
                <th class="px-3 py-2.5">自定义副标题描述</th>
                <th class="px-3 py-2.5 text-center">隐藏</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="g in detectedGroups" :key="g.monitor_name">
                <td class="px-3 py-2.5">
                  <div class="font-semibold text-gray-900 dark:text-white">{{ g.monitor_name }}</div>
                  <div class="text-[11px] text-gray-400">{{ g.platform }} · {{ g.artwork_count }} 作品 · {{ g.account_count }} 账号</div>
                </td>
                <td class="px-3 py-2.5">
                  <input
                    v-model="overrideDrafts[g.monitor_name].display_name"
                    type="text"
                    :placeholder="g.monitor_name"
                    class="input w-full text-xs"
                  />
                </td>
                <td class="px-3 py-2.5">
                  <input
                    v-model="overrideDrafts[g.monitor_name].description"
                    type="text"
                    placeholder="留空自动脱敏"
                    class="input w-full text-xs"
                  />
                </td>
                <td class="px-3 py-2.5 text-center">
                  <input
                    v-model="overrideDrafts[g.monitor_name].hidden"
                    type="checkbox"
                    class="h-4 w-4 rounded border-gray-300 text-emerald-600 focus:ring-emerald-500"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  upstreamMonitorSyncAPI,
  type UpstreamMonitorGroupOverride,
  type UpstreamMonitorSyncConfigView,
  type UpstreamMonitorSyncStatus,
} from '@/api/admin/upstreamMonitorSync'
import { formatMonthDayHourMinUTC8 } from '@/components/user/monitor-v4/monitorV4Utils'

const appStore = useAppStore()

const loading = ref(false)
const saving = ref(false)
const syncing = ref(false)
const configView = ref<UpstreamMonitorSyncConfigView | null>(null)
const status = ref<UpstreamMonitorSyncStatus | null>(null)

const form = reactive({
  enabled: false,
  upstream_base_url: 'https://mmcapi.cn',
  bearer_token: '',
  upstream_email: '',
  upstream_password: '',
  sync_interval_minutes: 30,
  sync_offset_minutes: 10,
  timezone: 'Asia/Shanghai',
  show_account_pool: true,
  hide_upstream_pricing_text: true,
})

const overrideDrafts = reactive<Record<string, UpstreamMonitorGroupOverride>>({})

const detectedGroups = computed(() => status.value?.detected_groups || [])

const otherPoolTotal = computed(() => {
  const counts = status.value?.group_pool_counts || {}
  return Object.values(counts).reduce((sum, n) => sum + (Number(n) || 0), 0)
})

const statusDotClass = computed(() => {
  if (syncing.value || status.value?.syncing) return 'bg-blue-500 animate-pulse'
  if (!status.value?.enabled) return 'bg-gray-400'
  if (status.value?.last_error) return 'bg-amber-500'
  if (status.value?.last_success_at) return 'bg-emerald-500'
  return 'bg-gray-400'
})

const statusText = computed(() => {
  if (syncing.value || status.value?.syncing) return '正在同步...'
  if (!status.value?.enabled) return '未启用'
  if (!status.value?.has_credentials) return '待填写凭证'
  if (status.value?.last_error) return '同步异常'
  if (status.value?.last_success_at) return '运行正常'
  return '等待首次同步'
})

const schedulePreview = computed(() => {
  const interval = [15, 30, 60].includes(form.sync_interval_minutes) ? form.sync_interval_minutes : 30
  const offset = Math.min(59, Math.max(0, Number(form.sync_offset_minutes) || 0))
  const slots: string[] = []
  for (let m = offset % interval; m < 60; m += interval) {
    slots.push(`:${m < 10 ? `0${m}` : m}`)
  }
  return `每小时 ${slots.join(' / ')} 自动同步（与上游整点测试相差 ${offset} 分钟）`
})

function ensureOverrideDrafts() {
  const existing = configView.value?.group_overrides || {}
  for (const [k, v] of Object.entries(existing)) {
    if (!overrideDrafts[k]) {
      overrideDrafts[k] = {
        display_name: v.display_name || '',
        description: v.description || '',
        hidden: Boolean(v.hidden),
      }
    }
  }
  for (const g of detectedGroups.value) {
    if (!overrideDrafts[g.monitor_name]) {
      const prev = existing[g.monitor_name]
      overrideDrafts[g.monitor_name] = {
        display_name: prev?.display_name || '',
        description: prev?.description || '',
        hidden: Boolean(prev?.hidden),
      }
    }
  }
}

async function loadData() {
  loading.value = true
  try {
    const [cfg, st] = await Promise.all([
      upstreamMonitorSyncAPI.getConfig(),
      upstreamMonitorSyncAPI.getStatus(),
    ])
    configView.value = cfg
    status.value = st
    form.enabled = cfg.enabled
    form.upstream_base_url = cfg.upstream_base_url || 'https://mmcapi.cn'
    form.bearer_token = ''
    form.upstream_email = cfg.upstream_email || ''
    form.upstream_password = ''
    form.sync_interval_minutes = cfg.sync_interval_minutes || 30
    form.sync_offset_minutes = typeof cfg.sync_offset_minutes === 'number' ? cfg.sync_offset_minutes : 10
    form.timezone = cfg.timezone || 'Asia/Shanghai'
    form.show_account_pool = cfg.show_account_pool
    form.hide_upstream_pricing_text = cfg.hide_upstream_pricing_text
    ensureOverrideDrafts()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || '加载上游同步配置失败')
  } finally {
    loading.value = false
  }
}

async function persistConfig(showToast: boolean): Promise<boolean> {
  saving.value = true
  try {
    const overrides: Record<string, UpstreamMonitorGroupOverride> = {}
    for (const [k, v] of Object.entries(overrideDrafts)) {
      const dn = (v.display_name || '').trim()
      const desc = (v.description || '').trim()
      const hid = Boolean(v.hidden)
      if (dn || desc || hid) {
        overrides[k] = { display_name: dn, description: desc, hidden: hid }
      }
    }
    const updated = await upstreamMonitorSyncAPI.updateConfig({
      enabled: form.enabled,
      upstream_base_url: form.upstream_base_url,
      bearer_token: form.bearer_token.trim() || undefined,
      upstream_email: form.upstream_email.trim(),
      upstream_password: form.upstream_password.trim() || undefined,
      sync_interval_minutes: form.sync_interval_minutes,
      sync_offset_minutes: form.sync_offset_minutes,
      timezone: form.timezone,
      show_account_pool: form.show_account_pool,
      hide_upstream_pricing_text: form.hide_upstream_pricing_text,
      group_overrides: overrides,
    })
    configView.value = updated
    form.bearer_token = ''
    form.upstream_password = ''
    status.value = await upstreamMonitorSyncAPI.getStatus()
    ensureOverrideDrafts()
    if (showToast) {
      appStore.showSuccess('上游渠道同步配置已保存')
    }
    return true
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || '保存上游同步配置失败')
    return false
  } finally {
    saving.value = false
  }
}

async function handleSave() {
  await persistConfig(true)
}

async function handleSyncNow() {
  syncing.value = true
  try {
    const ok = await persistConfig(false)
    if (!ok) return
    const st = await upstreamMonitorSyncAPI.triggerSync()
    status.value = st
    ensureOverrideDrafts()
    appStore.showSuccess(`同步成功：共 ${st.group_count} 个分组、${st.artwork_count} 张鹈鹕作品`)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || '立即同步失败')
    try {
      status.value = await upstreamMonitorSyncAPI.getStatus()
    } catch {
      // ignore
    }
  } finally {
    syncing.value = false
  }
}

onMounted(() => {
  void loadData()
})
</script>
