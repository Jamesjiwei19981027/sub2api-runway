<template>
  <div class="space-y-4">
    <!-- Auto-login card: sign in with Runway email/username + password to obtain JWT & Workspace -->
    <div
      class="rounded-xl border border-primary-200/80 bg-primary-50/40 p-4 dark:border-primary-800/60 dark:bg-primary-950/20"
    >
      <div class="flex items-start justify-between gap-2">
        <div>
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ text.loginTitle }}
          </h4>
          <p class="mt-0.5 text-xs text-gray-600 dark:text-gray-400">
            {{ text.loginHint }}
          </p>
        </div>
      </div>

      <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label text-xs" for="runway-login-identifier">
            {{ text.identifierLabel }}
          </label>
          <input
            id="runway-login-identifier"
            v-model="loginIdentifier"
            type="text"
            autocomplete="username"
            :placeholder="text.identifierPlaceholder"
            class="input text-sm"
            :disabled="loggingIn"
            @keydown.enter.prevent="handleRunwayLogin"
          />
        </div>
        <div>
          <label class="input-label text-xs" for="runway-login-password">
            {{ text.passwordLabel }}
          </label>
          <input
            id="runway-login-password"
            v-model="loginPassword"
            type="password"
            autocomplete="current-password"
            :placeholder="text.passwordPlaceholder"
            class="input text-sm"
            :disabled="loggingIn"
            @keydown.enter.prevent="handleRunwayLogin"
          />
        </div>
      </div>

      <div class="mt-3 flex flex-wrap items-center gap-3">
        <button
          type="button"
          class="btn btn-primary btn-sm"
          data-testid="runway-login-submit"
          :disabled="loggingIn || !loginIdentifier.trim() || !loginPassword"
          @click="handleRunwayLogin"
        >
          {{ loggingIn ? text.loggingIn : text.loginButton }}
        </button>
        <span class="text-xs text-gray-500 dark:text-gray-400">
          {{ text.passwordSecurityNote }}
        </span>
      </div>

      <p
        v-if="loginError"
        data-testid="runway-login-error"
        class="mt-2.5 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300"
      >
        {{ loginError }}
      </p>

      <div
        v-if="loginResult"
        data-testid="runway-login-success"
        class="mt-3 space-y-2 rounded-lg border border-emerald-200 bg-emerald-50/80 p-3 text-xs text-emerald-900 dark:border-emerald-900/60 dark:bg-emerald-950/30 dark:text-emerald-200"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 font-medium">
          <span>{{ text.loginSuccess }}</span>
          <span v-if="expiresAtLabel" class="font-mono text-[11px] opacity-85">
            {{ text.expiresAtPrefix }}: {{ expiresAtLabel }}
          </span>
        </div>

        <div v-if="loginResult.teams.length > 1" class="pt-1">
          <label class="mb-1 block text-xs font-medium" for="runway-workspace-select">
            {{ text.selectWorkspace }}
          </label>
          <select
            id="runway-workspace-select"
            data-testid="runway-workspace-select"
            class="input text-xs"
            :value="teamId"
            @change="onWorkspaceSelect(($event.target as HTMLSelectElement).value)"
          >
            <option v-for="ws in loginResult.teams" :key="ws.id" :value="ws.id">
              {{ formatWorkspaceOption(ws) }}
            </option>
          </select>
        </div>

        <div v-else-if="selectedWorkspace" class="text-[11px] opacity-90">
          {{ formatWorkspaceOption(selectedWorkspace) }}
        </div>
      </div>
    </div>

    <!-- Credentials (auto-filled by login above, or manually editable for SSO accounts) -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
      <div>
        <label class="input-label" for="runway-team-id">Runway Workspace ID</label>
        <input
          id="runway-team-id"
          :value="teamId"
          @input="emit('update:teamId', ($event.target as HTMLInputElement).value)"
          type="text"
          required
          autocomplete="off"
          class="input"
        />
      </div>
      <div>
        <label class="input-label" for="runway-access-token">Runway Access Token</label>
        <input
          id="runway-access-token"
          :value="token"
          @input="emit('update:token', ($event.target as HTMLInputElement).value)"
          type="password"
          :required="!editing"
          autocomplete="new-password"
          class="input"
        />
        <p class="input-hint">{{ editing ? text.keepToken : text.token }}</p>
      </div>
    </div>

    <fieldset class="rounded-lg border border-gray-200 p-3 dark:border-dark-700">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <legend class="input-label mb-0">
          {{ text.models }} ({{ selectedCount }}/{{ totalCount }})
        </legend>
        <div class="flex flex-wrap items-center gap-1.5 text-xs">
          <button
            type="button"
            class="rounded border border-gray-200 px-2 py-0.5 text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
            data-testid="runway-select-all"
            @click="selectAll"
          >
            {{ text.selectAll }}
          </button>
          <button
            type="button"
            class="rounded border border-gray-200 px-2 py-0.5 text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
            data-testid="runway-select-t2v"
            @click="selectT2VOnly"
          >
            {{ text.selectT2V }}
          </button>
          <button
            type="button"
            class="rounded border border-gray-200 px-2 py-0.5 text-gray-500 hover:bg-gray-100 dark:border-dark-600 dark:text-gray-400 dark:hover:bg-dark-700"
            data-testid="runway-clear-all"
            @click="clearAll"
          >
            {{ text.clearAll }}
          </button>
        </div>
      </div>

      <input
        v-model="searchQuery"
        type="search"
        :placeholder="text.searchPlaceholder"
        class="input mt-2 text-xs"
        data-testid="runway-model-search"
      />

      <div class="mt-3 max-h-72 space-y-3 overflow-y-auto pr-1">
        <div
          v-for="group in groupedModels"
          :key="group.provider"
          class="rounded-md border border-gray-100 bg-gray-50/70 p-2 dark:border-dark-700 dark:bg-dark-800/40"
        >
          <div class="mb-1.5 flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
              {{ group.provider }} ({{ group.selectedCount }}/{{ group.models.length }})
            </span>
            <button
              type="button"
              class="text-xs text-primary-600 hover:underline dark:text-primary-400"
              @click="toggleProvider(group.models)"
            >
              {{ group.allSelected ? text.unselectGroup : text.selectGroup }}
            </button>
          </div>
          <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
            <label
              v-for="model in group.models"
              :key="model.id"
              class="flex cursor-pointer items-start gap-2 rounded px-1.5 py-1 text-xs hover:bg-white dark:hover:bg-dark-700/60"
            >
              <input
                type="checkbox"
                class="mt-0.5"
                :data-testid="`runway-model-checkbox-${model.id}`"
                :checked="selectedSet.has(model.id)"
                :required="models.length === 0"
                @change="updateModel(model.id, ($event.target as HTMLInputElement).checked)"
              />
              <span class="min-w-0 flex-1">
                <span class="flex flex-wrap items-center gap-1 font-medium text-gray-800 dark:text-gray-100">
                  <span>{{ model.label }}</span>
                  <span
                    v-if="!model.modes.includes('t2v')"
                    class="rounded bg-amber-100 px-1 py-0.2 text-[10px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                  >
                    I2V
                  </span>
                </span>
                <span class="block truncate font-mono text-[11px] text-gray-500 dark:text-gray-400">
                  {{ model.id }} · {{ model.resolutions.join('/') }} · {{ model.durationHint }}
                </span>
              </span>
            </label>
          </div>
        </div>
        <p v-if="groupedModels.length === 0" class="py-4 text-center text-xs text-gray-400">
          {{ text.noMatch }}
        </p>
      </div>
    </fieldset>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  loginRunwayAccount,
  type RunwayLoginResponse,
  type RunwayWorkspaceInfo
} from '@/api/admin/runway'
import {
  ALL_RUNWAY_MODEL_IDS,
  RUNWAY_PROVIDERS,
  RUNWAY_T2V_MODEL_IDS,
  RUNWAY_VIDEO_MODELS,
  type RunwayModelOption
} from '@/constants/runwayModels'

export interface RunwayLoginSuccessPayload {
  suggestedName: string
  expiresAt?: number
  teamId: string
  email?: string
  username?: string
}

const props = withDefaults(
  defineProps<{
    token: string
    teamId: string
    models?: string[]
    editing?: boolean
    proxyId?: number | null
  }>(),
  {
    models: () => [...ALL_RUNWAY_MODEL_IDS],
    proxyId: null
  }
)
const emit = defineEmits<{
  'update:token': [value: string]
  'update:teamId': [value: string]
  'update:models': [value: string[]]
  'login-success': [payload: RunwayLoginSuccessPayload]
}>()

const loginIdentifier = ref('')
const loginPassword = ref('')
const loggingIn = ref(false)
const loginError = ref('')
const loginResult = ref<RunwayLoginResponse | null>(null)

const selectedWorkspace = computed(() => {
  if (!loginResult.value?.teams?.length) return null
  return (
    loginResult.value.teams.find((t) => t.id === props.teamId) ||
    loginResult.value.teams[0]
  )
})

const expiresAtLabel = computed(() => {
  const exp = loginResult.value?.expires_at
  if (!exp) return ''
  try {
    return new Date(exp * 1000).toLocaleString()
  } catch {
    return ''
  }
})

function formatWorkspaceOption(ws: RunwayWorkspaceInfo): string {
  const name = ws.team_name || ws.username || ws.email || ws.id
  const parts = [`${name} (${ws.id})`]
  if (ws.current_plan) {
    parts.push(ws.current_plan)
  }
  if (typeof ws.credits_remaining === 'number') {
    const suffix =
      typeof ws.credits_permitted === 'number'
        ? `${ws.credits_remaining}/${ws.credits_permitted} credits`
        : `${ws.credits_remaining} credits`
    parts.push(suffix)
  }
  return parts.join(' · ')
}

function onWorkspaceSelect(nextTeamId: string) {
  emit('update:teamId', nextTeamId)
}

async function handleRunwayLogin() {
  const identifier = loginIdentifier.value.trim()
  const password = loginPassword.value
  if (!identifier || !password || loggingIn.value) return
  loggingIn.value = true
  loginError.value = ''
  try {
    const res = await loginRunwayAccount({
      identifier,
      password,
      proxy_id: props.proxyId
    })
    loginResult.value = res
    emit('update:token', res.access_token)
    const primaryTeam = res.teams?.[0]
    const resolvedTeamId = primaryTeam?.id || res.user_id || ''
    if (resolvedTeamId) {
      emit('update:teamId', resolvedTeamId)
    }
    const label =
      primaryTeam?.team_name ||
      res.username ||
      res.email ||
      identifier
    emit('login-success', {
      suggestedName: `Runway - ${label}`,
      expiresAt: res.expires_at,
      teamId: resolvedTeamId,
      email: res.email,
      username: res.username
    })
    // Clear password immediately from component memory after successful exchange.
    loginPassword.value = ''
  } catch (err: unknown) {
    const e = err as { message?: string; response?: { data?: { message?: string } } }
    loginError.value =
      e?.response?.data?.message || e?.message || text.value.loginFailedFallback
  } finally {
    loggingIn.value = false
  }
}

const searchQuery = ref('')
const selectedSet = computed(() => new Set(props.models))
const totalCount = RUNWAY_VIDEO_MODELS.length
const selectedCount = computed(() =>
  ALL_RUNWAY_MODEL_IDS.filter((id) => selectedSet.value.has(id)).length
)

const groupedModels = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return RUNWAY_PROVIDERS.map((provider) => {
    const models = RUNWAY_VIDEO_MODELS.filter((m) => {
      if (m.provider !== provider) return false
      if (!q) return true
      return (
        m.id.toLowerCase().includes(q) ||
        m.label.toLowerCase().includes(q) ||
        m.provider.toLowerCase().includes(q)
      )
    })
    const groupSelected = models.filter((m) => selectedSet.value.has(m.id)).length
    return {
      provider,
      models,
      selectedCount: groupSelected,
      allSelected: models.length > 0 && groupSelected === models.length
    }
  }).filter((group) => group.models.length > 0)
})

function emitNormalized(ids: Iterable<string>) {
  const next = new Set(ids)
  emit(
    'update:models',
    ALL_RUNWAY_MODEL_IDS.filter((id) => next.has(id))
  )
}

function updateModel(id: string, checked: boolean) {
  const next = new Set(props.models)
  if (checked) {
    next.add(id)
  } else {
    next.delete(id)
  }
  emitNormalized(next)
}

function selectAll() {
  emit('update:models', [...ALL_RUNWAY_MODEL_IDS])
}

function selectT2VOnly() {
  emit('update:models', [...RUNWAY_T2V_MODEL_IDS])
}

function clearAll() {
  emit('update:models', [])
}

function toggleProvider(models: readonly RunwayModelOption[]) {
  const next = new Set(props.models)
  const allChecked = models.every((m) => next.has(m.id))
  for (const m of models) {
    if (allChecked) {
      next.delete(m.id)
    } else {
      next.add(m.id)
    }
  }
  emitNormalized(next)
}

const { locale } = useI18n()
const text = computed(() =>
  locale.value.startsWith('zh')
    ? {
        loginTitle: '账号登录自动获取 Token（推荐）',
        loginHint:
          '直接输入 Runway 邮箱/用户名和密码，自动获取 Access Token、工作区 ID 及积分余额；若为 Google/Apple SSO 账号，可在下方手动粘贴 Token。',
        identifierLabel: 'Runway 邮箱或用户名',
        identifierPlaceholder: 'name@example.com',
        passwordLabel: 'Runway 密码',
        passwordPlaceholder: '输入密码',
        loginButton: '登录获取 Token',
        loggingIn: '正在登录 Runway...',
        passwordSecurityNote: '密码仅用于本次向 Runway 鉴权，绝不落盘或记录日志',
        loginSuccess: '登录成功，已自动填充 Workspace ID 与 Access Token',
        expiresAtPrefix: 'Token 有效期至',
        selectWorkspace: '选择工作区',
        loginFailedFallback: 'Runway 登录失败，请检查账号密码或代理配置',
        token: '已通过上方登录自动填充；也可手动粘贴 Runway 网站会话 Access Token。',
        keepToken: '留空保留已保存的 Token；可通过上方重新登录或填写新值更新凭据。',
        models: '可用视频模型',
        selectAll: '全选',
        selectT2V: '仅文生视频',
        clearAll: '清空',
        selectGroup: '全选本组',
        unselectGroup: '取消本组',
        searchPlaceholder: '搜索模型名、ID 或厂商（如 kling / veo / gen4 / wan）...',
        noMatch: '未找到匹配的 Runway 模型'
      }
    : {
        loginTitle: 'Sign in with Runway account (Recommended)',
        loginHint:
          'Enter your Runway email/username and password to fetch Access Token, Workspace ID and credits automatically. SSO-only accounts can still paste the token below.',
        identifierLabel: 'Runway Email or Username',
        identifierPlaceholder: 'name@example.com',
        passwordLabel: 'Runway Password',
        passwordPlaceholder: 'Enter password',
        loginButton: 'Sign in & Fetch Token',
        loggingIn: 'Signing in to Runway...',
        passwordSecurityNote: 'Password is used once to authenticate and is never stored or logged.',
        loginSuccess: 'Signed in successfully. Workspace ID and Access Token have been filled.',
        expiresAtPrefix: 'Token expires',
        selectWorkspace: 'Select Workspace',
        loginFailedFallback: 'Runway login failed. Check credentials or proxy settings.',
        token: 'Auto-filled after signing in above, or paste a Runway session Access Token manually.',
        keepToken: 'Leave blank to keep the saved token, or sign in above / enter a replacement.',
        models: 'Available video models',
        selectAll: 'Select all',
        selectT2V: 'T2V only',
        clearAll: 'Clear',
        selectGroup: 'Select group',
        unselectGroup: 'Unselect group',
        searchPlaceholder: 'Search model name, ID, or provider (e.g. kling / veo / gen4)...',
        noMatch: 'No matching Runway models'
      }
)
</script>
