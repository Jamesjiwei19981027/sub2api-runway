<template>
  <div class="card" data-test="policy-penalty-panel">
    <!-- 顶部标题栏 -->
    <div
      class="flex flex-col gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700 lg:flex-row lg:items-center lg:justify-between"
    >
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <Icon name="shield" size="sm" class="text-amber-600 dark:text-amber-400" />
          <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
            {{ t('admin.riskControl.penalty.title') }}
          </h2>
          <span
            class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
            :class="
              form.enabled
                ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
            "
          >
            {{ form.enabled ? t('admin.riskControl.overview.enabled') : t('admin.riskControl.overview.disabled') }}
          </span>
        </div>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.riskControl.penalty.subtitle') }}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1.5 text-xs sm:text-sm"
          :disabled="publishingAnnouncement"
          @click="handlePublishAnnouncement"
        >
          <Icon name="bell" size="sm" :class="publishingAnnouncement ? 'animate-spin' : ''" />
          <span>
            {{
              publishingAnnouncement
                ? t('admin.riskControl.penalty.publishingAnnouncement')
                : t('admin.riskControl.penalty.publishAnnouncement')
            }}
          </span>
        </button>
        <button
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1.5 text-xs sm:text-sm"
          :disabled="refreshing"
          @click="refreshActiveTab"
        >
          <Icon name="refresh" size="sm" :class="refreshing ? 'animate-spin' : ''" />
          <span>{{ t('admin.riskControl.refresh') }}</span>
        </button>
      </div>
    </div>

    <!-- 子 Tab 切换栏 -->
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-6 py-3 dark:border-dark-700">
      <div class="flex flex-wrap gap-2">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors sm:text-sm"
          :class="
            activeTab === tab.id
              ? 'bg-primary-600 text-white shadow-sm'
              : 'bg-gray-100 text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600'
          "
          @click="switchTab(tab.id)"
        >
          {{ tab.label }}
        </button>
      </div>

      <p class="text-xs text-amber-700 dark:text-amber-300">
        {{
          t('admin.riskControl.penalty.ruleSummary', {
            threshold: form.warning_threshold,
            tier1: formatMultiplier(form.tier1_multiplier),
            nextCount: form.warning_threshold + 1,
            tier2: formatMultiplier(form.tier2_multiplier),
          })
        }}
      </p>
    </div>

    <!-- Tab 1: 阶梯规则配置 -->
    <div v-if="activeTab === 'config'" class="space-y-5 p-6">
      <div v-if="configLoading" class="flex items-center justify-center py-8">
        <div class="h-6 w-6 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <template v-else>
        <!-- 三个核心开关 -->
        <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
          <div class="flex items-center justify-between gap-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.riskControl.penalty.enabled') }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.enabledHint') }}
              </p>
            </div>
            <Toggle v-model="form.enabled" />
          </div>

          <div class="flex items-center justify-between gap-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.riskControl.penalty.builtinGuard') }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.builtinGuardHint') }}
              </p>
            </div>
            <Toggle v-model="form.builtin_guard_enabled" />
          </div>

          <div class="flex items-center justify-between gap-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.riskControl.penalty.sendWarningEmail') }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.sendWarningEmailHint') }}
              </p>
            </div>
            <Toggle v-model="form.send_warning_email" />
          </div>
        </div>

        <!-- 内置守卫适用范围与对话降敏配置 -->
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div class="rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
            <label class="input-label">{{ t('admin.riskControl.penalty.builtinGuardScope') }}</label>
            <select v-model="form.builtin_guard_scope" class="input mt-1">
              <option value="video_only">{{ t('admin.riskControl.penalty.scopeVideoOnly') }}</option>
              <option value="media_only">{{ t('admin.riskControl.penalty.scopeMediaOnly') }}</option>
              <option value="all">{{ t('admin.riskControl.penalty.scopeAll') }}</option>
            </select>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.builtinGuardScopeHint') }}
            </p>
          </div>

          <div class="flex items-center justify-between gap-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.riskControl.penalty.penalizeTextUpstream') }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.penalizeTextUpstreamHint') }}
              </p>
            </div>
            <Toggle v-model="form.penalize_text_upstream" />
          </div>
        </div>

        <!-- 倍率与基数参数 -->
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.warningThreshold') }}</label>
            <input
              v-model.number="form.warning_threshold"
              type="number"
              min="1"
              max="100"
              step="1"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.warningThresholdHint') }}
            </p>
          </div>

          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.tier1Multiplier') }}</label>
            <input
              v-model.number="form.tier1_multiplier"
              type="number"
              min="1"
              max="20"
              step="0.5"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.tier1MultiplierHint', { threshold: form.warning_threshold }) }}
            </p>
          </div>

          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.tier2Multiplier') }}</label>
            <input
              v-model.number="form.tier2_multiplier"
              type="number"
              min="1"
              max="50"
              step="0.5"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.tier2MultiplierHint', { threshold: form.warning_threshold }) }}
            </p>
          </div>

          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.textBasePenalty') }}</label>
            <input
              v-model.number="form.text_base_penalty_usd"
              type="number"
              min="0"
              max="100"
              step="0.01"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.textBasePenaltyHint') }}
            </p>
          </div>

          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.imageBasePenalty') }}</label>
            <input
              v-model.number="form.image_base_penalty_usd"
              type="number"
              min="0"
              max="100"
              step="0.01"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.imageBasePenaltyHint') }}
            </p>
          </div>

          <div>
            <label class="input-label">{{ t('admin.riskControl.penalty.videoBasePenalty') }}</label>
            <input
              v-model.number="form.video_base_penalty_usd"
              type="number"
              min="0"
              max="100"
              step="0.05"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.riskControl.penalty.videoBasePenaltyHint') }}
            </p>
          </div>
        </div>

        <!-- 自定义扩展拦截词 -->
        <div>
          <label class="input-label">{{ t('admin.riskControl.penalty.customTerms') }}</label>
          <textarea
            v-model="customTermsText"
            rows="3"
            class="input font-mono text-sm"
            :placeholder="t('admin.riskControl.penalty.customTermsPlaceholder')"
          ></textarea>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.riskControl.penalty.customTermsHint') }}
          </p>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-4 dark:border-dark-700">
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.riskControl.penalty.transientRefundNote') }}
          </p>
          <button
            type="button"
            class="btn btn-primary inline-flex items-center gap-2"
            :disabled="savingConfig"
            @click="saveConfig"
          >
            <Icon v-if="savingConfig" name="refresh" size="sm" class="animate-spin" />
            <Icon v-else name="check" size="sm" />
            <span>{{ savingConfig ? t('common.saving') : t('admin.riskControl.penalty.saveConfig') }}</span>
          </button>
        </div>
      </template>
    </div>

    <!-- Tab 2: 违规用户汇总 -->
    <div v-else-if="activeTab === 'users'" class="space-y-4 p-6">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="relative w-full sm:max-w-sm">
          <input
            v-model="usersSearch"
            type="text"
            class="input pl-9"
            :placeholder="t('admin.riskControl.penalty.searchUsersPlaceholder')"
            @keyup.enter="loadUsers(1)"
          />
          <Icon
            name="search"
            size="sm"
            class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
          />
        </div>
        <button type="button" class="btn btn-secondary text-sm" @click="loadUsers(1)">
          {{ t('admin.riskControl.penalty.searchBtn') }}
        </button>
      </div>

      <div class="overflow-x-auto rounded-xl border border-gray-200/80 dark:border-dark-700">
        <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
          <thead class="bg-gray-50 dark:bg-dark-900/60">
            <tr>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colUser') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colViolations') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colMultiplier') }}
              </th>
              <th class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colTotalPenalty') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colWarningEmail') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colLastViolation') }}
              </th>
              <th class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colActions') }}
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-800">
            <tr v-if="usersLoading">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500 dark:text-gray-400">
                {{ t('common.loading') }}
              </td>
            </tr>
            <tr v-else-if="users.length === 0">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.emptyUsers') }}
              </td>
            </tr>
            <tr v-for="row in users" :key="row.user_id" class="hover:bg-gray-50/70 dark:hover:bg-dark-700/40">
              <td class="px-4 py-3">
                <div class="font-medium text-gray-900 dark:text-white">{{ row.user_email || `#${row.user_id}` }}</div>
                <div class="text-xs text-gray-500 dark:text-gray-400">
                  UID {{ row.user_id }}<span v-if="row.username"> · {{ row.username }}</span>
                </div>
              </td>
              <td class="px-4 py-3">
                <span
                  class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-semibold"
                  :class="violationBadgeClass(row.violation_count)"
                >
                  {{ t('admin.riskControl.violationCount', { count: row.violation_count }) }}
                </span>
              </td>
              <td class="px-4 py-3 text-xs">
                <div class="font-semibold text-gray-900 dark:text-white">
                  {{ formatMultiplier(row.current_multiplier) }}
                </div>
                <div class="text-gray-500 dark:text-gray-400">
                  {{ t('admin.riskControl.penalty.nextMultiplier', { mult: formatMultiplier(row.next_multiplier) }) }}
                </div>
              </td>
              <td class="px-4 py-3 text-right font-mono font-semibold text-rose-600 dark:text-rose-400">
                ${{ formatUSD(row.total_penalty_usd) }}
              </td>
              <td class="px-4 py-3 text-xs">
                <span
                  v-if="row.warning_email_sent_at"
                  class="inline-flex items-center gap-1 rounded-md bg-amber-50 px-2 py-0.5 font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                >
                  <Icon name="mail" size="xs" />
                  {{ formatDateTime(row.warning_email_sent_at) }}
                </span>
                <span v-else class="text-gray-400">{{ t('admin.riskControl.emailNotSent') }}</span>
              </td>
              <td class="max-w-xs px-4 py-3 text-xs">
                <div class="text-gray-700 dark:text-gray-200">
                  {{ row.last_violation_at ? formatDateTime(row.last_violation_at) : '-' }}
                </div>
                <div v-if="row.last_model || row.last_source" class="truncate text-gray-500 dark:text-gray-400">
                  {{ sourceLabel(row.last_source) }}<span v-if="row.last_model"> · {{ row.last_model }}</span>
                </div>
                <div v-if="row.last_reason" class="truncate text-gray-400" :title="row.last_reason">
                  {{ row.last_reason }}
                </div>
              </td>
              <td class="px-4 py-3 text-right">
                <div class="flex justify-end gap-2">
                  <button
                    type="button"
                    class="rounded-md border border-gray-200 px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
                    @click="viewUserEvents(row.user_id)"
                  >
                    {{ t('admin.riskControl.penalty.viewEvents') }}
                  </button>
                  <button
                    type="button"
                    class="rounded-md border border-amber-200 bg-amber-50 px-2.5 py-1 text-xs font-medium text-amber-800 hover:bg-amber-100 disabled:opacity-50 dark:border-amber-800/70 dark:bg-amber-900/30 dark:text-amber-200"
                    :disabled="resettingUserId === row.user_id"
                    @click="handleResetUser(row)"
                  >
                    {{ t('admin.riskControl.penalty.resetCount') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <Pagination
        v-if="usersTotal > usersPageSize"
        :page="usersPage"
        :page-size="usersPageSize"
        :total="usersTotal"
        @update:page="loadUsers"
      />
    </div>

    <!-- Tab 3: 扣罚明细流水 -->
    <div v-else class="space-y-4 p-6">
      <div v-if="eventsFilterUserId" class="flex items-center gap-2">
        <span
          class="inline-flex items-center gap-1.5 rounded-full bg-primary-50 px-3 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
        >
          <span>UID {{ eventsFilterUserId }}</span>
          <button type="button" class="hover:underline" @click="clearEventUserFilter">
            ×
          </button>
        </span>
      </div>

      <div class="overflow-x-auto rounded-xl border border-gray-200/80 dark:border-dark-700">
        <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
          <thead class="bg-gray-50 dark:bg-dark-900/60">
            <tr>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.table.time') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.table.user') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colSource') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colModel') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colStrike') }}
              </th>
              <th class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colChargeFormula') }}
              </th>
              <th class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.colReason') }}
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-800">
            <tr v-if="eventsLoading">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500 dark:text-gray-400">
                {{ t('common.loading') }}
              </td>
            </tr>
            <tr v-else-if="events.length === 0">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500 dark:text-gray-400">
                {{ t('admin.riskControl.penalty.emptyEvents') }}
              </td>
            </tr>
            <tr v-for="ev in events" :key="ev.id" class="hover:bg-gray-50/70 dark:hover:bg-dark-700/40">
              <td class="whitespace-nowrap px-4 py-3 text-xs text-gray-600 dark:text-gray-300">
                {{ formatDateTime(ev.created_at) }}
              </td>
              <td class="px-4 py-3 text-xs">
                <div class="font-medium text-gray-900 dark:text-white">{{ ev.user_email || `#${ev.user_id}` }}</div>
                <div class="text-gray-400">UID {{ ev.user_id }}</div>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-xs">
                <span class="inline-flex rounded-md bg-gray-100 px-2 py-0.5 font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
                  {{ sourceLabel(ev.source) }}
                </span>
              </td>
              <td class="px-4 py-3 text-xs">
                <div class="font-mono text-gray-900 dark:text-white">{{ ev.model || '-' }}</div>
                <div class="text-gray-400">{{ ev.request_type }} · {{ ev.protocol || '-' }}</div>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-xs">
                <span
                  class="inline-flex items-center rounded-full px-2 py-0.5 font-semibold"
                  :class="violationBadgeClass(ev.violation_number)"
                >
                  #{{ ev.violation_number }}
                </span>
                <span
                  v-if="ev.email_sent"
                  class="ml-1 inline-flex items-center rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                >
                  {{ t('admin.riskControl.emailSent') }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-xs">
                <div class="font-semibold text-rose-600 dark:text-rose-400">
                  ${{ formatUSD(ev.charged_cost_usd) }}
                </div>
                <div class="text-gray-400">
                  ${{ formatUSD(ev.base_cost_usd) }} × {{ formatMultiplier(ev.multiplier) }}
                </div>
              </td>
              <td class="max-w-xs truncate px-4 py-3 text-xs text-gray-600 dark:text-gray-300" :title="ev.reason">
                {{ ev.reason || '-' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <Pagination
        v-if="eventsTotal > eventsPageSize"
        :page="eventsPage"
        :page-size="eventsPageSize"
        :total="eventsTotal"
        @update:page="loadEvents"
      />
    </div>

    <ConfirmDialog
      :show="pendingResetUser !== null"
      :title="t('admin.riskControl.penalty.resetTitle')"
      :message="
        pendingResetUser
          ? t('admin.riskControl.penalty.resetConfirm', {
              user: pendingResetUser.user_email || `UID ${pendingResetUser.user_id}`,
              count: pendingResetUser.violation_count,
            })
          : ''
      "
      :confirm-text="t('admin.riskControl.penalty.resetCount')"
      :danger="true"
      @confirm="confirmResetUser"
      @cancel="pendingResetUser = null"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { policyPenaltyAPI } from '@/api/admin/policyPenalty'
import type {
  PolicyPenaltyConfig,
  PolicyPenaltyEvent,
  PolicyPenaltyUserState,
} from '@/api/admin/policyPenalty'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime as formatDateTimeValue } from '@/utils/format'

type PanelTab = 'config' | 'users' | 'events'

const { t } = useI18n()
const appStore = useAppStore()

const activeTab = ref<PanelTab>('config')
const configLoading = ref(false)
const savingConfig = ref(false)
const publishingAnnouncement = ref(false)

const form = reactive<PolicyPenaltyConfig>({
  enabled: true,
  builtin_guard_enabled: true,
  builtin_guard_scope: 'video_only',
  penalize_text_upstream: false,
  warning_threshold: 3,
  tier1_multiplier: 2,
  tier2_multiplier: 4,
  text_base_penalty_usd: 0.1,
  image_base_penalty_usd: 0.2,
  video_base_penalty_usd: 0.5,
  send_warning_email: true,
  custom_blocked_terms: [],
})
const customTermsText = ref('')

const users = ref<PolicyPenaltyUserState[]>([])
const usersLoading = ref(false)
const usersPage = ref(1)
const usersPageSize = 15
const usersTotal = ref(0)
const usersSearch = ref('')
const resettingUserId = ref<number | null>(null)
const pendingResetUser = ref<PolicyPenaltyUserState | null>(null)

const events = ref<PolicyPenaltyEvent[]>([])
const eventsLoading = ref(false)
const eventsPage = ref(1)
const eventsPageSize = 15
const eventsTotal = ref(0)
const eventsFilterUserId = ref<number | null>(null)

const tabs = computed(() => [
  { id: 'config' as const, label: t('admin.riskControl.penalty.tabConfig') },
  { id: 'users' as const, label: t('admin.riskControl.penalty.tabUsers') },
  { id: 'events' as const, label: t('admin.riskControl.penalty.tabEvents') },
])

const refreshing = computed(() => configLoading.value || usersLoading.value || eventsLoading.value)

function formatDateTime(v?: string | null): string {
  if (!v) return '-'
  return formatDateTimeValue(v)
}

function formatUSD(v: number): string {
  const num = Number(v || 0)
  if (!Number.isFinite(num)) return '0.00'
  return num >= 1 ? num.toFixed(2) : num.toFixed(4).replace(/0+$/, '').replace(/\.$/, '.00')
}

function formatMultiplier(v: number): string {
  const num = Number(v || 1)
  if (!Number.isFinite(num)) return '1x'
  return Number.isInteger(num) ? `${num}x` : `${Number(num.toFixed(2))}x`
}

function violationBadgeClass(count: number): string {
  if (count > form.warning_threshold) {
    return 'bg-rose-100 text-rose-800 dark:bg-rose-900/40 dark:text-rose-300'
  }
  if (count >= form.warning_threshold) {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
  }
  return 'bg-orange-50 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300'
}

function sourceLabel(src: string): string {
  switch (src) {
    case 'builtin_guard':
      return t('admin.riskControl.penalty.sourceBuiltinGuard')
    case 'pre_audit':
      return t('admin.riskControl.penalty.sourcePreAudit')
    case 'upstream_runway':
      return t('admin.riskControl.penalty.sourceUpstreamRunway')
    case 'upstream_model':
      return t('admin.riskControl.penalty.sourceUpstreamModel')
    default:
      return src || '-'
  }
}

async function loadConfig() {
  configLoading.value = true
  try {
    const cfg = await policyPenaltyAPI.getConfig()
    Object.assign(form, cfg)
    customTermsText.value = (cfg.custom_blocked_terms || []).join('\n')
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.loadFailed'))
  } finally {
    configLoading.value = false
  }
}

async function saveConfig() {
  const warningThreshold = Math.round(Number(form.warning_threshold) || 0)
  const tier1 = Number(form.tier1_multiplier)
  const tier2 = Number(form.tier2_multiplier)
  if (!Number.isFinite(tier1) || !Number.isFinite(tier2) || tier1 < 1 || tier2 < tier1) {
    appStore.showError(t('admin.riskControl.penalty.tier2MustExceedTier1'))
    return
  }
  const terms = customTermsText.value
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (terms.length > 500) {
    appStore.showError(t('admin.riskControl.penalty.customTermsTooMany'))
    return
  }
  savingConfig.value = true
  try {
    const updated = await policyPenaltyAPI.updateConfig({
      enabled: form.enabled,
      builtin_guard_enabled: form.builtin_guard_enabled,
      builtin_guard_scope: form.builtin_guard_scope || 'video_only',
      penalize_text_upstream: Boolean(form.penalize_text_upstream),
      warning_threshold: Math.min(100, Math.max(1, warningThreshold || 3)),
      tier1_multiplier: Math.min(20, Math.max(1, tier1)),
      tier2_multiplier: Math.min(50, Math.max(tier1, tier2)),
      text_base_penalty_usd: Math.max(0, Number(form.text_base_penalty_usd) || 0),
      image_base_penalty_usd: Math.max(0, Number(form.image_base_penalty_usd) || 0),
      video_base_penalty_usd: Math.max(0, Number(form.video_base_penalty_usd) || 0),
      send_warning_email: form.send_warning_email,
      custom_blocked_terms: terms,
    })
    Object.assign(form, updated)
    customTermsText.value = (updated.custom_blocked_terms || []).join('\n')
    appStore.showSuccess(t('admin.riskControl.penalty.saved'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.saveFailed'))
  } finally {
    savingConfig.value = false
  }
}

async function loadUsers(page = 1) {
  usersLoading.value = true
  usersPage.value = page
  try {
    const res = await policyPenaltyAPI.listUsers({
      page,
      page_size: usersPageSize,
      search: usersSearch.value.trim() || undefined,
    })
    users.value = res.items || []
    usersTotal.value = res.total || 0
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.loadFailed'))
  } finally {
    usersLoading.value = false
  }
}

async function loadEvents(page = 1) {
  eventsLoading.value = true
  eventsPage.value = page
  try {
    const res = await policyPenaltyAPI.listEvents({
      page,
      page_size: eventsPageSize,
      user_id: eventsFilterUserId.value || undefined,
    })
    events.value = res.items || []
    eventsTotal.value = res.total || 0
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.loadFailed'))
  } finally {
    eventsLoading.value = false
  }
}

function switchTab(tab: PanelTab) {
  activeTab.value = tab
  if (tab === 'users') {
    void loadUsers(usersPage.value)
  } else if (tab === 'events') {
    void loadEvents(eventsPage.value)
  }
}

function refreshActiveTab() {
  if (activeTab.value === 'config') {
    void loadConfig()
  } else if (activeTab.value === 'users') {
    void loadUsers(usersPage.value)
  } else {
    void loadEvents(eventsPage.value)
  }
}

function viewUserEvents(userId: number) {
  eventsFilterUserId.value = userId
  activeTab.value = 'events'
  void loadEvents(1)
}

function clearEventUserFilter() {
  eventsFilterUserId.value = null
  void loadEvents(1)
}

function handleResetUser(row: PolicyPenaltyUserState) {
  pendingResetUser.value = row
}

async function confirmResetUser() {
  const row = pendingResetUser.value
  if (!row) return
  pendingResetUser.value = null
  resettingUserId.value = row.user_id
  try {
    await policyPenaltyAPI.resetUser(row.user_id)
    appStore.showSuccess(t('admin.riskControl.penalty.resetSuccess'))
    await loadUsers(usersPage.value)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.resetFailed'))
  } finally {
    resettingUserId.value = null
  }
}

async function handlePublishAnnouncement() {
  publishingAnnouncement.value = true
  try {
    await policyPenaltyAPI.publishAnnouncement()
    appStore.showSuccess(t('admin.riskControl.penalty.announcementPublished'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err) || t('admin.riskControl.penalty.announcementFailed'))
  } finally {
    publishingAnnouncement.value = false
  }
}

onMounted(() => {
  void loadConfig()
})
</script>
