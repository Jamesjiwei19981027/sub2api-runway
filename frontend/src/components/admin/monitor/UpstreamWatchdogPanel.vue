<template>
  <section class="mx-auto w-full max-w-7xl space-y-5 px-1 py-2 sm:px-2" data-testid="upstream-watchdog-panel">
    <!-- Top Summary & Actions -->
    <div class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700 sm:p-6">
      <div class="flex flex-wrap items-start justify-between gap-4">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-lg font-bold text-gray-900 dark:text-white">
              {{ text.title }}
            </h2>
            <span
              class="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium"
              :class="
                draft.enabled
                  ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
              "
            >
              <span
                class="h-1.5 w-1.5 rounded-full"
                :class="draft.enabled ? 'bg-emerald-500' : 'bg-gray-400'"
              />
              {{ draft.enabled ? text.running : text.paused }}
            </span>
            <span
              v-if="status && status.alerting_count > 0"
              class="inline-flex items-center rounded-full bg-red-50 px-2.5 py-0.5 text-xs font-semibold text-red-700 dark:bg-red-900/30 dark:text-red-300"
            >
              {{ text.alertingBadge(status.alerting_count) }}
            </span>
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ text.subtitle(draft.success_rate_threshold) }}
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            data-testid="watchdog-probe-all-btn"
            class="btn btn-primary btn-sm"
            :disabled="probingAll || loading"
            @click="runProbe(0)"
          >
            {{ probingAll ? text.probing : text.probeAll }}
          </button>
          <button
            type="button"
            data-testid="watchdog-check-now-btn"
            class="btn btn-secondary btn-sm"
            :disabled="checking || loading"
            @click="runCheckNow"
          >
            {{ checking ? text.checking : text.checkNow }}
          </button>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="loading"
            @click="loadStatus"
          >
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
          </button>
        </div>
      </div>

      <!-- SMTP Warning Banner -->
      <div
        v-if="status && !status.smtp_configured"
        class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-amber-200 bg-amber-50/90 px-4 py-2.5 text-xs text-amber-900 dark:border-amber-800/60 dark:bg-amber-950/30 dark:text-amber-200"
      >
        <span>{{ text.smtpMissingWarning }}</span>
        <router-link to="/admin/settings" class="font-semibold underline">
          {{ text.goConfigureSmtp }}
        </router-link>
      </div>

      <!-- KPI Cards -->
      <div class="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="rounded-2xl bg-gray-50 p-3.5 dark:bg-dark-900/60">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ text.kpiThreshold }}</div>
          <div class="mt-1 text-xl font-bold tabular-nums text-gray-900 dark:text-white">
            &lt; {{ draft.success_rate_threshold }}%
          </div>
          <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">{{ text.kpiThresholdHint }}</div>
        </div>
        <div class="rounded-2xl bg-gray-50 p-3.5 dark:bg-dark-900/60">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ text.kpiOnlineAccounts }}</div>
          <div class="mt-1 text-xl font-bold tabular-nums text-emerald-600 dark:text-emerald-400">
            {{ onlineAccountCount }} / {{ testableAccountCount }}
          </div>
          <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
            {{ status?.last_probe_at ? `${text.lastProbe}: ${formatShortTime(status.last_probe_at)}` : text.neverProbed }}
          </div>
        </div>
        <div class="rounded-2xl bg-gray-50 p-3.5 dark:bg-dark-900/60">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ text.kpiAlerting }}</div>
          <div
            class="mt-1 text-xl font-bold tabular-nums"
            :class="(status?.alerting_count || 0) > 0 ? 'text-red-600 dark:text-red-400' : 'text-gray-900 dark:text-white'"
          >
            {{ status?.alerting_count || 0 }}
          </div>
          <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
            {{ status?.last_run_at ? `${text.lastCheck}: ${formatShortTime(status.last_run_at)}` : text.notCheckedYet }}
          </div>
        </div>
        <div class="rounded-2xl bg-gray-50 p-3.5 dark:bg-dark-900/60">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ text.kpiSmtp }}</div>
          <div
            class="mt-1 text-xl font-bold"
            :class="status?.smtp_configured ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'"
          >
            {{ status?.smtp_configured ? text.smtpReady : text.smtpNotSet }}
          </div>
          <div class="mt-0.5 truncate text-[11px] text-gray-500 dark:text-gray-400">
            {{ effectiveRecipientsPreview }}
          </div>
        </div>
      </div>
    </div>

    <!-- Active Upstream Probe Matrix -->
    <div class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700 sm:p-6">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-bold text-gray-900 dark:text-white">{{ text.probeTableTitle }}</h3>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ text.probeTableHint }}</p>
        </div>
        <div class="flex items-center gap-3 text-[11px] text-gray-500 dark:text-gray-400">
          <span class="inline-flex items-center gap-1"><span class="h-2.5 w-2.5 rounded-sm bg-emerald-500" />{{ text.legendOk }}</span>
          <span class="inline-flex items-center gap-1"><span class="h-2.5 w-2.5 rounded-sm bg-amber-400" />{{ text.legendDegraded }}</span>
          <span class="inline-flex items-center gap-1"><span class="h-2.5 w-2.5 rounded-sm bg-red-500" />{{ text.legendError }}</span>
        </div>
      </div>

      <div v-if="loading && !status" class="py-10 text-center text-sm text-gray-400">
        {{ text.loading }}
      </div>
      <div v-else-if="!status?.accounts?.length" class="py-10 text-center text-sm text-gray-400">
        {{ text.noAccounts }}
      </div>
      <div v-else class="overflow-x-auto">
        <table class="min-w-full divide-y divide-gray-100 text-sm dark:divide-dark-700">
          <thead>
            <tr class="text-left text-xs font-medium text-gray-500 dark:text-gray-400">
              <th class="whitespace-nowrap pb-2.5 pr-3">{{ text.colUpstream }}</th>
              <th class="whitespace-nowrap pb-2.5 pr-3">{{ text.colStatus }}</th>
              <th class="whitespace-nowrap pb-2.5 pr-3 text-right">{{ text.colSuccessRate }}</th>
              <th class="whitespace-nowrap pb-2.5 pr-3 text-right">{{ text.colLatency }}</th>
              <th class="whitespace-nowrap pb-2.5 pr-3">{{ text.colHistory }}</th>
              <th class="whitespace-nowrap pb-2.5 pr-3 text-center">{{ text.colEmailNotifications }}</th>
              <th class="whitespace-nowrap pb-2.5 text-right">{{ text.colAction }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr
              v-for="acc in status.accounts"
              :key="acc.account_id"
              class="hover:bg-gray-50/70 dark:hover:bg-dark-700/30"
            >
              <td class="py-3 pr-3">
                <div class="flex items-center gap-2">
                  <span
                    class="h-2.5 w-2.5 shrink-0 rounded-full"
                    :class="probeDotClass(acc.probe_status)"
                  />
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="font-medium text-gray-900 dark:text-white">{{ acc.account_name }}</span>
                      <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium uppercase text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                        {{ acc.platform }}
                      </span>
                      <span
                        v-if="acc.alerting"
                        class="rounded bg-red-100 px-1.5 py-0.5 text-[10px] font-semibold text-red-700 dark:bg-red-900/40 dark:text-red-300"
                      >
                        {{ text.alertingTag }}
                      </span>
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-2 text-[11px] text-gray-500 dark:text-gray-400">
                      <span v-if="acc.groups.length">{{ acc.groups.map((g) => g.name).join(' · ') }}</span>
                      <span v-if="acc.runway_credits_remaining != null" class="text-emerald-600 dark:text-emerald-400">
                        Credits: {{ acc.runway_credits_remaining.toLocaleString() }}
                      </span>
                      <span v-if="acc.last_error" class="max-w-xs truncate text-red-600 dark:text-red-400" :title="acc.last_error">
                        {{ acc.last_error }}
                      </span>
                    </div>
                  </div>
                </div>
              </td>

              <td class="py-3 pr-3 whitespace-nowrap">
                <span
                  class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="probeBadgeClass(acc.probe_status)"
                >
                  {{ probeStatusLabel(acc.probe_status, acc.probe_supported) }}
                </span>
              </td>

              <td class="py-3 pr-3 text-right font-mono text-xs whitespace-nowrap">
                <span
                  v-if="acc.probe_success_rate != null"
                  :class="
                    acc.probe_success_rate < draft.success_rate_threshold
                      ? 'font-bold text-red-600 dark:text-red-400'
                      : 'font-semibold text-emerald-600 dark:text-emerald-400'
                  "
                >
                  {{ acc.probe_success_rate.toFixed(1) }}%
                </span>
                <span v-else class="text-gray-400">—</span>
                <div v-if="acc.probe_total_count > 0" class="text-[10px] text-gray-400">
                  {{ acc.probe_success_count }}/{{ acc.probe_total_count }}
                </div>
              </td>

              <td class="py-3 pr-3 text-right font-mono text-xs text-gray-700 dark:text-gray-300 whitespace-nowrap">
                {{ acc.last_checked_at ? `${acc.last_latency_ms} ms` : '—' }}
              </td>

              <td class="py-3 pr-3">
                <div class="flex items-center gap-0.5" :title="text.historyTooltip">
                  <span
                    v-for="slot in paddedHistory(acc.history)"
                    :key="slot.key"
                    class="h-4 w-2 rounded-[2px]"
                    :class="slot.colorClass"
                    :title="slot.title"
                  />
                </div>
              </td>

              <td class="py-3 pr-3 text-center">
                <div v-if="acc.probe_supported" class="inline-flex flex-col items-center gap-1">
                  <div :class="savingEmailAccountId !== null || savingConfig ? 'pointer-events-none opacity-50' : ''">
                    <Toggle
                      :model-value="acc.email_notifications_enabled"
                      :aria-label="text.accountEmailNotifications"
                      :title="text.accountEmailNotificationsHint"
                      @update:model-value="setAccountEmailNotifications(acc.account_id, $event)"
                    />
                  </div>
                  <span class="text-[10px] text-gray-500 dark:text-gray-400">
                    {{ acc.email_notifications_enabled ? text.emailOn : text.emailOff }}
                  </span>
                </div>
                <span v-else class="text-[11px] text-gray-400">{{ text.trafficOnly }}</span>
              </td>

              <td class="py-3 text-right whitespace-nowrap">
                <button
                  v-if="acc.probe_supported"
                  type="button"
                  class="rounded-lg border border-gray-200 px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-100 disabled:opacity-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
                  :disabled="probingAccountId === acc.account_id || probingAll"
                  @click="runProbe(acc.account_id)"
                >
                  {{ probingAccountId === acc.account_id ? text.probing : text.probeOne }}
                </button>
                <span v-else class="text-[11px] text-gray-400">{{ text.trafficOnly }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Real Traffic Channels Table (mirrors vip.qimux.com/monitor grouping) -->
    <div
      v-if="status?.traffic_channels?.length"
      class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700 sm:p-6"
    >
      <div class="mb-3">
        <h3 class="text-sm font-bold text-gray-900 dark:text-white">{{ text.trafficTableTitle }}</h3>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ text.trafficTableHint }}</p>
      </div>
      <div class="overflow-x-auto">
        <table class="min-w-full divide-y divide-gray-100 text-sm dark:divide-dark-700">
          <thead>
            <tr class="text-left text-xs font-medium text-gray-500 dark:text-gray-400">
              <th class="whitespace-nowrap pb-2 pr-3">{{ text.colChannel }}</th>
              <th class="whitespace-nowrap pb-2 pr-3 text-right">{{ text.colRequests }}</th>
              <th class="whitespace-nowrap pb-2 pr-3 text-right">{{ text.colSuccessRate }}</th>
              <th class="whitespace-nowrap pb-2 pr-3 text-right">TTFT P50</th>
              <th class="whitespace-nowrap pb-2 text-right">{{ text.colStatus }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="ch in status.traffic_channels" :key="ch.target_key">
              <td class="py-2.5 pr-3">
                <span class="font-medium text-gray-900 dark:text-white">{{ ch.group_name }}</span>
                <span class="ml-1.5 rounded bg-gray-100 px-1.5 py-0.5 text-[10px] uppercase text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ ch.platform }}
                </span>
              </td>
              <td class="py-2.5 pr-3 text-right font-mono text-xs text-gray-600 dark:text-gray-300">
                {{ ch.success_requests }}/{{ ch.total_requests }}
              </td>
              <td class="py-2.5 pr-3 text-right font-mono text-xs font-semibold">
                <span :class="ch.alerting ? 'text-red-600 dark:text-red-400' : 'text-emerald-600 dark:text-emerald-400'">
                  {{ ch.success_rate.toFixed(1) }}%
                </span>
              </td>
              <td class="py-2.5 pr-3 text-right font-mono text-xs text-gray-600 dark:text-gray-300">
                {{ ch.ttft_p50_ms != null ? `${ch.ttft_p50_ms} ms` : '—' }}
              </td>
              <td class="py-2.5 text-right">
                <span
                  class="inline-flex rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="
                    ch.alerting
                      ? 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
                      : ch.status === 'warning'
                        ? 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                        : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  "
                >
                  {{ ch.alerting ? text.alertingTag : ch.status === 'warning' ? text.warningTag : text.healthyTag }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Watchdog Config Form -->
    <div class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700 sm:p-6">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 class="text-sm font-bold text-gray-900 dark:text-white">{{ text.configTitle }}</h3>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ text.configHint }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            data-testid="watchdog-test-email-btn"
            class="btn btn-secondary btn-sm"
            :disabled="sendingTestEmail"
            @click="sendTestEmail"
          >
            {{ sendingTestEmail ? text.sendingTestEmail : text.sendTestEmail }}
          </button>
          <button
            type="button"
            data-testid="watchdog-save-config-btn"
            class="btn btn-primary btn-sm"
            :disabled="savingConfig || savingEmailAccountId !== null"
            @click="saveConfig"
          >
            {{ savingConfig ? text.saving : text.saveConfig }}
          </button>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div class="flex items-center justify-between rounded-2xl border border-gray-200/80 px-4 py-3 dark:border-dark-700">
          <div>
            <div class="text-xs font-semibold text-gray-900 dark:text-white">{{ text.fieldEnabled }}</div>
            <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ text.fieldEnabledHint }}</div>
          </div>
          <Toggle v-model="draft.enabled" />
        </div>

        <div class="flex items-center justify-between rounded-2xl border border-gray-200/80 px-4 py-3 dark:border-dark-700">
          <div>
            <div class="text-xs font-semibold text-gray-900 dark:text-white">{{ text.fieldProbeEnabled }}</div>
            <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ text.fieldProbeEnabledHint }}</div>
          </div>
          <Toggle v-model="draft.probe_enabled" />
        </div>

        <div class="flex items-center justify-between rounded-2xl border border-gray-200/80 px-4 py-3 dark:border-dark-700">
          <div>
            <div class="text-xs font-semibold text-gray-900 dark:text-white">{{ text.fieldRecovery }}</div>
            <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ text.fieldRecoveryHint }}</div>
          </div>
          <Toggle v-model="draft.notify_on_recovery" />
        </div>

        <label class="block">
          <span class="input-label text-xs">{{ text.fieldThreshold }}</span>
          <input
            v-model.number="draft.success_rate_threshold"
            data-testid="watchdog-threshold-input"
            type="number"
            min="1"
            max="100"
            step="0.5"
            class="input text-sm"
          />
        </label>

        <label class="block">
          <span class="input-label text-xs">{{ text.fieldMinSamples }}</span>
          <input v-model.number="draft.min_samples" type="number" min="1" max="1000" class="input text-sm" />
        </label>

        <label class="block">
          <span class="input-label text-xs">{{ text.fieldCooldown }}</span>
          <input v-model.number="draft.cooldown_minutes" type="number" min="1" max="1440" class="input text-sm" />
        </label>

        <label class="block">
          <span class="input-label text-xs">{{ text.fieldProbeInterval }}</span>
          <input v-model.number="draft.probe_interval_seconds" type="number" min="60" max="3600" class="input text-sm" />
        </label>

        <label class="block sm:col-span-2">
          <span class="input-label text-xs">{{ text.fieldEmails }}</span>
          <input
            v-model="alertEmailsInput"
            data-testid="watchdog-emails-input"
            type="text"
            class="input text-sm"
            :placeholder="text.fieldEmailsPlaceholder"
          />
          <span class="mt-1 block text-[11px] text-gray-500 dark:text-gray-400">
            {{ text.fieldEmailsHint(status?.admin_emails || []) }}
          </span>
        </label>
      </div>
    </div>

    <!-- Alert / Recovery History -->
    <div class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700 sm:p-6">
      <h3 class="mb-3 text-sm font-bold text-gray-900 dark:text-white">{{ text.eventsTitle }}</h3>
      <div v-if="!status?.events?.length" class="py-6 text-center text-xs text-gray-400">
        {{ text.noEvents }}
      </div>
      <div v-else class="space-y-2">
        <div
          v-for="evt in status.events.slice(0, 15)"
          :key="evt.id"
          class="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-gray-100 bg-gray-50/70 px-4 py-2.5 text-xs dark:border-dark-700 dark:bg-dark-900/40"
        >
          <div class="flex flex-wrap items-center gap-2">
            <span
              class="rounded-full px-2 py-0.5 font-semibold"
              :class="
                evt.event_type === 'alert'
                  ? 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
                  : evt.event_type === 'recovery'
                    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                    : 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
              "
            >
              {{ evt.event_type === 'alert' ? text.evtAlert : evt.event_type === 'recovery' ? text.evtRecovery : text.evtTest }}
            </span>
            <span class="font-medium text-gray-900 dark:text-white">{{ evt.message }}</span>
          </div>
          <div class="flex items-center gap-3 text-[11px] text-gray-500 dark:text-gray-400">
            <span :class="evt.email_sent ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'">
              {{ evt.email_sent ? text.emailSentOk : evt.email_error || text.emailNotSent }}
            </span>
            <span>{{ formatShortTime(evt.created_at) }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import {
  upstreamWatchdogAPI,
  type UpstreamProbePoint,
  type UpstreamWatchdogConfig,
  type UpstreamWatchdogStatusResponse
} from '@/api/admin/upstreamWatchdog'

const { locale } = useI18n()
const appStore = useAppStore()
const isZh = computed(() => String(locale.value || '').toLowerCase().startsWith('zh'))

const loading = ref(false)
const probingAll = ref(false)
const probingAccountId = ref<number | null>(null)
const checking = ref(false)
const savingConfig = ref(false)
const sendingTestEmail = ref(false)
const savingEmailAccountId = ref<number | null>(null)
const status = ref<UpstreamWatchdogStatusResponse | null>(null)

const draft = reactive<UpstreamWatchdogConfig>({
  enabled: true,
  success_rate_threshold: 85,
  window_minutes: 60,
  min_samples: 5,
  check_interval_seconds: 120,
  cooldown_minutes: 30,
  probe_enabled: true,
  probe_interval_seconds: 300,
  notify_on_recovery: true,
  alert_emails: [],
  email_disabled_account_ids: []
})
const alertEmailsInput = ref('')

const testableAccountCount = computed(
  () => (status.value?.accounts || []).filter((a) => a.probe_supported).length
)
const onlineAccountCount = computed(
  () => (status.value?.accounts || []).filter((a) => a.probe_status === 'ok' || a.probe_status === 'degraded').length
)
const effectiveRecipientsPreview = computed(() => {
  const custom = parseEmailsInput()
  if (custom.length > 0) return custom.join(', ')
  const admins = status.value?.admin_emails || []
  return admins.length > 0 ? admins.join(', ') : text.value.noRecipients
})

function parseEmailsInput(): string[] {
  return alertEmailsInput.value
    .split(/[,，;\s]+/)
    .map((v) => v.trim())
    .filter(Boolean)
}

function applyStatus(next: UpstreamWatchdogStatusResponse) {
  status.value = next
  Object.assign(draft, next.config)
  alertEmailsInput.value = (next.config.alert_emails || []).join(', ')
}

async function loadStatus() {
  loading.value = true
  try {
    const res = await upstreamWatchdogAPI.getStatus()
    applyStatus(res)
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.loadFailed))
  } finally {
    loading.value = false
  }
}

async function runProbe(accountId: number) {
  if (accountId > 0) {
    probingAccountId.value = accountId
  } else {
    probingAll.value = true
  }
  try {
    const res = await upstreamWatchdogAPI.triggerProbe(accountId)
    applyStatus(res)
    appStore.showSuccess(text.value.probeDone)
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.probeFailed))
  } finally {
    probingAll.value = false
    probingAccountId.value = null
  }
}

async function runCheckNow() {
  checking.value = true
  try {
    const res = await upstreamWatchdogAPI.triggerCheck()
    applyStatus(res)
    appStore.showSuccess(text.value.checkDone)
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.checkFailed))
  } finally {
    checking.value = false
  }
}

async function saveConfig() {
  savingConfig.value = true
  try {
    const updated = await upstreamWatchdogAPI.updateConfig({
      ...draft,
      alert_emails: parseEmailsInput()
    })
    Object.assign(draft, updated)
    alertEmailsInput.value = (updated.alert_emails || []).join(', ')
    appStore.showSuccess(text.value.configSaved)
    await loadStatus()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.configSaveFailed))
  } finally {
    savingConfig.value = false
  }
}

async function setAccountEmailNotifications(accountId: number, enabled: boolean) {
  if (savingEmailAccountId.value !== null) return
  savingEmailAccountId.value = accountId
  try {
    const updated = await upstreamWatchdogAPI.setAccountEmailNotifications(accountId, enabled)
    draft.email_disabled_account_ids = updated.email_disabled_account_ids || []
    const account = status.value?.accounts.find((item) => item.account_id === accountId)
    if (account) account.email_notifications_enabled = enabled
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.emailSettingFailed))
  } finally {
    savingEmailAccountId.value = null
  }
}

async function sendTestEmail() {
  sendingTestEmail.value = true
  try {
    const custom = parseEmailsInput()
    await upstreamWatchdogAPI.sendTestEmail(custom[0] || '')
    appStore.showSuccess(text.value.testEmailSent)
    await loadStatus()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, text.value.testEmailFailed))
    await loadStatus()
  } finally {
    sendingTestEmail.value = false
  }
}

function probeDotClass(st: string) {
  if (st === 'ok') return 'bg-emerald-500'
  if (st === 'degraded') return 'bg-amber-400'
  if (st === 'error') return 'bg-red-500'
  return 'bg-gray-300 dark:bg-dark-600'
}

function probeBadgeClass(st: string) {
  if (st === 'ok') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (st === 'degraded') return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  if (st === 'error') return 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
}

function probeStatusLabel(st: string, supported: boolean) {
  if (!supported) return text.value.statusTrafficOnly
  if (st === 'ok') return text.value.statusOk
  if (st === 'degraded') return text.value.statusDegraded
  if (st === 'error') return text.value.statusError
  return text.value.statusUntested
}

function paddedHistory(history: UpstreamProbePoint[]) {
  const slots = 20
  const padCount = Math.max(0, slots - history.length)
  const out: Array<{ key: string; colorClass: string; title: string }> = []
  for (let i = 0; i < padCount; i++) {
    out.push({
      key: `pad-${i}`,
      colorClass: 'bg-gray-200/80 dark:bg-dark-700',
      title: text.value.statusUntested
    })
  }
  history.slice(-slots).forEach((pt, idx) => {
    const colorClass = pt.ok
      ? pt.degraded
        ? 'bg-amber-400'
        : 'bg-emerald-500'
      : 'bg-red-500'
    const timeLabel = formatShortTime(pt.checked_at)
    const detail = pt.ok
      ? `${timeLabel} · ${pt.latency_ms} ms${pt.degraded ? ' (429)' : ''}`
      : `${timeLabel} · ${pt.error || `HTTP ${pt.status_code || 0}`} (${pt.latency_ms} ms)`
    out.push({ key: `pt-${idx}-${pt.checked_at}`, colorClass, title: detail })
  })
  return out
}

function formatShortTime(iso: string) {
  try {
    const d = new Date(iso)
    const mm = String(d.getMonth() + 1).padStart(2, '0')
    const dd = String(d.getDate()).padStart(2, '0')
    const hh = String(d.getHours()).padStart(2, '0')
    const mi = String(d.getMinutes()).padStart(2, '0')
    const ss = String(d.getSeconds()).padStart(2, '0')
    return `${mm}-${dd} ${hh}:${mi}:${ss}`
  } catch {
    return iso
  }
}

const text = computed(() =>
  isZh.value
    ? {
        title: '上游渠道实时探测与邮件看门狗',
        subtitle: (threshold: number) =>
          `主动探测上游与 Runway 账号，并结合真实流量监测；低于 ${threshold}% 时告警。账号单点探测邮件可逐账号关闭，分组流量告警独立发送。`,
        running: '看门狗运行中',
        paused: '看门狗已暂停',
        alertingBadge: (n: number) => `${n} 个上游告警中`,
        probeAll: '立即全量探测',
        probing: '探测中...',
        checkNow: '立即执行巡检',
        checking: '巡检中...',
        smtpMissingWarning: '尚未配置 SMTP 邮件服务器，成功率低于阈值时将只记录事件无法发送邮件。',
        goConfigureSmtp: '前往「系统设置 → 邮件配置」→',
        kpiThreshold: '成功率告警阈值',
        kpiThresholdHint: '低于此值自动发告警邮件',
        kpiOnlineAccounts: '实时探测在线上游',
        lastProbe: '上次探测',
        neverProbed: '尚未探测',
        kpiAlerting: '当前告警上游数',
        lastCheck: '上次巡检',
        notCheckedYet: '尚未巡检',
        kpiSmtp: '邮件通道状态',
        smtpReady: 'SMTP 已就绪',
        smtpNotSet: '未配置 SMTP',
        noRecipients: '未设置收件邮箱',
        probeTableTitle: '上游渠道主动探测状态（最近 20 次色块轨迹）',
        probeTableHint: '按账号绑定代理轻量探测连通性与鉴权活性（Runway 自动读取剩余 Credits，零生图/视频消耗）。',
        legendOk: '正常',
        legendDegraded: '限流 (429)',
        legendError: '异常',
        loading: '正在加载上游状态...',
        noAccounts: '暂无上游账号',
        colUpstream: '上游账号 / 平台',
        colStatus: '当前状态',
        colSuccessRate: '成功率',
        colLatency: '最新延迟',
        colHistory: '近期探测轨迹',
        colEmailNotifications: '账号邮件',
        colAction: '操作',
        accountEmailNotifications: '发送此账号探测邮件',
        accountEmailNotificationsHint: '只控制此账号单点探测告警和恢复邮件；按平台/分组汇总的流量告警仍按全局规则发送。',
        emailOn: '发送',
        emailOff: '不发送',
        emailSettingFailed: '更新账号邮件通知设置失败',
        alertingTag: '告警中',
        warningTag: '需关注',
        healthyTag: '健康',
        probeOne: '单点探测',
        trafficOnly: '流量监控',
        historyTooltip: '每格代表一次探测，越靠右越新',
        statusOk: '在线正常',
        statusDegraded: '限流降级',
        statusError: '探测异常',
        statusUntested: '未探测',
        statusTrafficOnly: '按真实流量',
        trafficTableTitle: '真实请求渠道成功率（平台 / 分组）',
        trafficTableHint: '基于真实网关流量按平台 / 分组聚合；达到最小样本且低于阈值会独立发送邮件，不受上方账号开关影响。',
        colChannel: '渠道分组 / 平台',
        colRequests: '成功 / 总请求',
        configTitle: '上游看门狗告警规则配置',
        configHint: '默认成功率低于 85% 发邮件告警，支持冷却防轰炸与恢复通知。',
        sendTestEmail: '发送测试告警邮件',
        sendingTestEmail: '发送中...',
        saveConfig: '保存看门狗配置',
        saving: '保存中...',
        fieldEnabled: '开启上游看门狗',
        fieldEnabledHint: '低于成功率阈值自动发邮件；单点探测可在上方逐账号关闭',
        fieldProbeEnabled: '开启定时主动探活',
        fieldProbeEnabledHint: '无流量时也定时检测上游连通性',
        fieldRecovery: '恢复后发通知邮件',
        fieldRecoveryHint: '成功率恢复至阈值以上时邮件通知',
        fieldThreshold: '成功率告警阈值（%，默认 85）',
        fieldMinSamples: '最小样本数（防单次偶发误报）',
        fieldCooldown: '同一上游告警冷却（分钟）',
        fieldProbeInterval: '定时主动探测间隔（秒）',
        fieldEmails: '告警收件邮箱（多个用逗号分隔，留空自动发给所有活跃管理员）',
        fieldEmailsPlaceholder: '例如：admin@example.com, ops@example.com',
        fieldEmailsHint: (admins: string[]) =>
          admins.length > 0 ? `留空时默认发送给管理员邮箱：${admins.join(', ')}` : '请填写至少一个收件邮箱',
        eventsTitle: '最近看门狗告警与通知记录',
        noEvents: '暂无告警记录，所有上游状态正常。',
        evtAlert: '告警',
        evtRecovery: '已恢复',
        evtTest: '测试',
        emailSentOk: '邮件已发送',
        emailNotSent: '未发送',
        loadFailed: '加载上游看门狗状态失败',
        probeDone: '上游探测完成',
        probeFailed: '上游探测失败',
        checkDone: '看门狗巡检完成',
        checkFailed: '巡检失败',
        configSaved: '看门狗配置已保存',
        configSaveFailed: '保存看门狗配置失败',
        testEmailSent: '测试告警邮件已发送，请检查收件箱',
        testEmailFailed: '发送测试邮件失败'
      }
    : {
        title: 'Upstream Channel Probes & Email Watchdog',
        subtitle: (threshold: number) =>
          `Probes upstream and Runway accounts and watches live traffic. Alerts below ${threshold}%; per-account probe email can be switched off, while aggregated group traffic alerts stay independent.`,
        running: 'Watchdog Active',
        paused: 'Watchdog Paused',
        alertingBadge: (n: number) => `${n} Alerting`,
        probeAll: 'Probe All Now',
        probing: 'Probing...',
        checkNow: 'Run Check Now',
        checking: 'Checking...',
        smtpMissingWarning: 'SMTP is not configured yet. Alerts will be recorded locally until SMTP is set up.',
        goConfigureSmtp: 'Configure SMTP in Settings →',
        kpiThreshold: 'Alert Threshold',
        kpiThresholdHint: 'Emails alert below this rate',
        kpiOnlineAccounts: 'Online Probed Upstreams',
        lastProbe: 'Last probe',
        neverProbed: 'Not probed yet',
        kpiAlerting: 'Alerting Targets',
        lastCheck: 'Last check',
        notCheckedYet: 'Not checked yet',
        kpiSmtp: 'Email Channel',
        smtpReady: 'SMTP Ready',
        smtpNotSet: 'SMTP Missing',
        noRecipients: 'No recipients configured',
        probeTableTitle: 'Active Upstream Probes (Last 20 Ticks)',
        probeTableHint: 'Lightweight read-only reachability probes via each account proxy (Runway checks credits with zero generation cost).',
        legendOk: 'Healthy',
        legendDegraded: 'Rate limited',
        legendError: 'Error',
        loading: 'Loading upstream probe status...',
        noAccounts: 'No upstream accounts found',
        colUpstream: 'Upstream Account / Platform',
        colStatus: 'Status',
        colSuccessRate: 'Success Rate',
        colLatency: 'Latency',
        colHistory: 'Recent Probe Timeline',
        colEmailNotifications: 'Account Email',
        colAction: 'Action',
        accountEmailNotifications: 'Send this account probe emails',
        accountEmailNotificationsHint: 'Controls this account’s probe alerts and recovery emails only. Aggregated platform/group traffic alerts keep using the global rule.',
        emailOn: 'On',
        emailOff: 'Off',
        emailSettingFailed: 'Failed to update account email notifications',
        alertingTag: 'Alerting',
        warningTag: 'Warning',
        healthyTag: 'Healthy',
        probeOne: 'Probe',
        trafficOnly: 'Traffic only',
        historyTooltip: 'Each block represents one probe tick (newest on the right)',
        statusOk: 'Online',
        statusDegraded: 'Degraded',
        statusError: 'Error',
        statusUntested: 'Untested',
        statusTrafficOnly: 'Traffic-based',
        trafficTableTitle: 'Real-Traffic Channel Success Rates (Platform / Group)',
        trafficTableHint: 'Aggregated by platform / group from live traffic. Breaches send independent emails and are not affected by the account switches above.',
        colChannel: 'Channel Group / Platform',
        colRequests: 'Success / Total',
        configTitle: 'Upstream Watchdog Alert Rules',
        configHint: 'Alerts by email when success rate drops below 85% by default, with cooldown and recovery notices.',
        sendTestEmail: 'Send Test Email',
        sendingTestEmail: 'Sending...',
        saveConfig: 'Save Watchdog Config',
        saving: 'Saving...',
        fieldEnabled: 'Enable Watchdog',
        fieldEnabledHint: 'Send alerts below threshold; per-account probe email can be switched off above',
        fieldProbeEnabled: 'Enable Scheduled Probes',
        fieldProbeEnabledHint: 'Probe upstream reachability periodically',
        fieldRecovery: 'Send Recovery Email',
        fieldRecoveryHint: 'Notify when success rate recovers',
        fieldThreshold: 'Success Rate Alert Threshold (%, default 85)',
        fieldMinSamples: 'Minimum Samples (anti-flap)',
        fieldCooldown: 'Alert Cooldown per Target (minutes)',
        fieldProbeInterval: 'Probe Interval (seconds)',
        fieldEmails: 'Alert Recipient Emails (comma-separated; blank defaults to all active admins)',
        fieldEmailsPlaceholder: 'e.g. ops@example.com, admin@example.com',
        fieldEmailsHint: (admins: string[]) =>
          admins.length > 0 ? `Blank defaults to active admin emails: ${admins.join(', ')}` : 'Enter at least one recipient email',
        eventsTitle: 'Recent Watchdog Alert & Recovery Log',
        noEvents: 'No watchdog alert events yet.',
        evtAlert: 'Alert',
        evtRecovery: 'Recovered',
        evtTest: 'Test',
        emailSentOk: 'Email sent',
        emailNotSent: 'Not sent',
        loadFailed: 'Failed to load upstream watchdog status',
        probeDone: 'Upstream probe completed',
        probeFailed: 'Upstream probe failed',
        checkDone: 'Watchdog check completed',
        checkFailed: 'Watchdog check failed',
        configSaved: 'Watchdog configuration saved',
        configSaveFailed: 'Failed to save watchdog configuration',
        testEmailSent: 'Test alert email sent',
        testEmailFailed: 'Failed to send test alert email'
      }
)

onMounted(() => {
  void loadStatus()
})
</script>
