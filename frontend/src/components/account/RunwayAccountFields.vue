<template>
  <div class="space-y-4">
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
  ALL_RUNWAY_MODEL_IDS,
  RUNWAY_PROVIDERS,
  RUNWAY_T2V_MODEL_IDS,
  RUNWAY_VIDEO_MODELS,
  type RunwayModelOption
} from '@/constants/runwayModels'

const props = withDefaults(
  defineProps<{ token: string; teamId: string; models?: string[]; editing?: boolean }>(),
  {
    models: () => [...ALL_RUNWAY_MODEL_IDS]
  }
)
const emit = defineEmits<{
  'update:token': [value: string]
  'update:teamId': [value: string]
  'update:models': [value: string[]]
}>()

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
        token: '填写 Runway 网站会话的 Access Token。到期后在这里更新。',
        keepToken: '留空保留已保存的 Token；填写新值可更新凭据。',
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
        token: 'Enter the Runway website session access token. Update it here when it expires.',
        keepToken: 'Leave blank to keep the saved token, or enter a replacement.',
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
