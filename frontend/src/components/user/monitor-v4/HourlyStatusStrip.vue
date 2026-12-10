<template>
  <section class="v4-strip rounded-2xl border border-gray-200/80 bg-white/95 p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800/95 sm:p-5">
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2 text-xs">
      <span class="font-medium text-gray-600 dark:text-gray-300">
        {{ hasArtworks ? '逐小时服务状态 · 点击定位对应作品' : '逐小时记录' }}
      </span>
      <span v-if="selectedSlot" class="tabular-nums text-gray-500 dark:text-gray-400">
        已选 <strong class="font-semibold text-gray-800 dark:text-gray-100">{{ selectedSlot.dayMonthHour }}</strong>
      </span>
    </div>

    <div class="relative" @mouseleave="hoveredIndex = null">
      <!-- 48-hour bar strip -->
      <div class="grid grid-cols-[repeat(48,minmax(0,1fr))] gap-[3px] sm:gap-1" role="listbox" aria-label="48小时服务状态">
        <div
          v-for="slot in slots"
          :key="slot.startMs"
          class="flex flex-col items-center"
        >
          <button
            type="button"
            role="option"
            :aria-selected="slot.index === selectedIndex"
            :aria-label="`${slot.dayMonthHour} ${hourlyStateLabel(slot.state)}`"
            class="v4-bar h-6 w-full rounded-[4px] transition-all duration-150 focus:outline-none sm:h-7"
            :class="[
              barToneClass(slot.tone),
              slot.index === selectedIndex ? 'ring-2 ring-gray-900 ring-offset-1 dark:ring-white dark:ring-offset-dark-800 scale-y-105' : 'hover:opacity-85',
              slot.partial ? 'opacity-80' : '',
            ]"
            @mouseenter="hoveredIndex = slot.index"
            @focus="hoveredIndex = slot.index"
            @click="handleSelect(slot.index)"
          />
          <span
            class="mt-1.5 select-none text-[10px] leading-none tabular-nums text-gray-400 dark:text-gray-500"
            :class="slot.index % 2 === 0 ? 'visible' : 'invisible'"
          >
            {{ slot.hourLabel }}
          </span>
        </div>
      </div>

      <!-- Floating Hover / Active Popover -->
      <div
        v-if="popoverSlot"
        class="pointer-events-none absolute -top-2 z-30 w-64 -translate-y-full rounded-xl border border-gray-200 bg-white/98 p-3 text-xs shadow-lg backdrop-blur-sm dark:border-dark-600 dark:bg-dark-900/98"
        :style="popoverPositionStyle"
      >
        <div class="flex items-center justify-between gap-2 border-b border-gray-100 pb-1.5 dark:border-dark-700">
          <span class="font-semibold tabular-nums text-gray-900 dark:text-white">{{ popoverSlot.dayMonthHour }}</span>
          <span class="inline-flex items-center gap-1 font-medium" :class="stateTextClass(popoverSlot.state)">
            <span class="h-1.5 w-1.5 rounded-full" :class="dotToneClass(popoverSlot.state)" />
            {{ hourlyStateLabel(popoverSlot.state) }}
            <template v-if="popoverSlot.artwork && artworkStatusLabel(popoverSlot.artwork.status)">
              · {{ artworkStatusLabel(popoverSlot.artwork.status) }}
            </template>
          </span>
        </div>
        <div class="mt-2 space-y-1 text-gray-600 dark:text-gray-300">
          <div class="flex items-center justify-between">
            <span class="text-gray-500 dark:text-gray-400">本小时请求成功率</span>
            <span class="font-medium tabular-nums text-gray-900 dark:text-white">{{ formatPercent(popoverSlot.successRate) }}</span>
          </div>
          <div class="flex items-center justify-between">
            <span class="text-gray-500 dark:text-gray-400">首字延迟 P50</span>
            <span class="font-medium tabular-nums text-gray-900 dark:text-white">
              {{ popoverSlot.ttftP50Ms ? `≈ ${formatTTFTP50(popoverSlot.ttftP50Ms)}` : '—' }}
            </span>
          </div>
          <div class="flex items-center justify-between">
            <span class="text-gray-500 dark:text-gray-400">缓存命中率</span>
            <span class="font-medium tabular-nums text-gray-900 dark:text-white">{{ formatPercent(popoverSlot.cacheRate) }}</span>
          </div>
        </div>
        <p
          v-if="popoverSlot.partial"
          class="mt-2 rounded-md bg-amber-50 px-2 py-1 text-[11px] text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
        >
          本小时尚未结束或数据未完整覆盖
        </p>
      </div>
    </div>

    <!-- Bottom timeline footer -->
    <div class="mt-2 flex items-center justify-between text-[11px] tabular-nums text-gray-400 dark:text-gray-500">
      <span>{{ slots[0]?.dayMonthHour || '—' }}</span>
      <span class="font-sans">北京时间 UTC+8</span>
      <span>{{ slots[slots.length - 1]?.dayMonthHour || '—' }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  artworkStatusLabel,
  formatPercent,
  formatTTFTP50,
  hourlyStateLabel,
  type HourlyColorTone,
  type HourlyHealthState,
  type HourlySlot,
} from './monitorV4Utils'

const props = defineProps<{
  slots: HourlySlot[]
  selectedIndex: number
  hasArtworks: boolean
}>()

const emit = defineEmits<{
  (e: 'select', index: number): void
}>()

const hoveredIndex = ref<number | null>(null)

const selectedSlot = computed(() => props.slots[props.selectedIndex] ?? props.slots[props.slots.length - 1] ?? null)
const popoverSlot = computed(() => (hoveredIndex.value !== null ? props.slots[hoveredIndex.value] ?? null : null))

const popoverPositionStyle = computed(() => {
  if (hoveredIndex.value === null || props.slots.length === 0) return {}
  const ratio = (hoveredIndex.value + 0.5) / props.slots.length
  const pct = Math.min(84, Math.max(16, ratio * 100))
  return {
    left: `${pct}%`,
    transform: 'translate(-50%, -100%)',
  }
})

function handleSelect(index: number) {
  emit('select', index)
}

function barToneClass(tone: HourlyColorTone): string {
  switch (tone) {
    case 'green-deep':
      return 'bg-[#166534] dark:bg-[#248357]'
    case 'green-medium':
      return 'bg-[#22a06b] dark:bg-[#42b883]'
    case 'green-light':
      return 'bg-[#86d8a8] dark:bg-[#a1e4bc]'
    case 'warning':
      return 'bg-[#95620d] dark:bg-[#eac075]'
    case 'critical':
      return 'bg-[#bd3448] dark:bg-[#f58e98]'
    default:
      return 'bg-[#cbd5e1] dark:bg-[#334155]'
  }
}

function dotToneClass(state: HourlyHealthState): string {
  switch (state) {
    case 'healthy':
      return 'bg-emerald-500'
    case 'warning':
      return 'bg-amber-500'
    case 'critical':
      return 'bg-rose-500'
    default:
      return 'bg-gray-400'
  }
}

function stateTextClass(state: HourlyHealthState): string {
  switch (state) {
    case 'healthy':
      return 'text-emerald-700 dark:text-emerald-400'
    case 'warning':
      return 'text-amber-700 dark:text-amber-300'
    case 'critical':
      return 'text-rose-700 dark:text-rose-400'
    default:
      return 'text-gray-500 dark:text-gray-400'
  }
}
</script>
