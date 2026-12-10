<template>
  <section class="space-y-3">
    <div class="flex items-center justify-between gap-2">
      <h3 class="text-xs font-medium text-gray-600 dark:text-gray-300">
        鹈鹕逐小时记录 · 最新在右，向左查看更早记录
      </h3>
      <div class="flex items-center gap-1.5">
        <button
          type="button"
          class="flex h-7 w-7 items-center justify-center rounded-lg border border-gray-200 bg-white text-sm text-gray-600 shadow-xs transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700"
          aria-label="查看更早记录"
          @click="scrollGallery(-1)"
        >
          ‹
        </button>
        <button
          type="button"
          class="flex h-7 w-7 items-center justify-center rounded-lg border border-gray-200 bg-white text-sm text-gray-600 shadow-xs transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700"
          aria-label="查看较新记录"
          @click="scrollGallery(1)"
        >
          ›
        </button>
      </div>
    </div>

    <div
      ref="galleryRef"
      class="v4-gallery flex gap-3.5 overflow-x-auto pb-3 [scroll-snap-type:x_proximity]"
    >
      <article
        v-for="slot in slots"
        :key="slot.startMs"
        :data-card="slot.index"
        class="w-[255px] shrink-0 cursor-pointer snap-start overflow-hidden rounded-2xl border bg-white/95 shadow-xs transition-all duration-150 hover:shadow-md dark:bg-dark-800/95"
        :class="
          slot.index === selectedIndex
            ? 'border-emerald-500 ring-1 ring-emerald-500/40 dark:border-emerald-400'
            : 'border-gray-200/80 dark:border-dark-700'
        "
        @click="openDetail(slot.index)"
      >
        <!-- Artwork preview -->
        <div class="flex h-[165px] w-full items-center justify-center overflow-hidden bg-gradient-to-b from-sky-50/70 to-emerald-50/40 dark:from-dark-900 dark:to-dark-800">
          <img
            v-if="slot.artwork && svgToSafeDataUri(slot.artwork.svg_content)"
            :src="svgToSafeDataUri(slot.artwork.svg_content)"
            :alt="`${slot.dayMonthHour} 鹈鹕作品`"
            loading="lazy"
            class="h-full w-full object-contain"
          />
          <span v-else class="text-lg tracking-widest text-gray-300 dark:text-gray-600">
            {{ slot.partial ? '···' : '—' }}
          </span>
        </div>

        <!-- Card metadata -->
        <div class="space-y-1.5 px-3.5 py-3 text-xs">
          <div class="font-medium tabular-nums text-gray-800 dark:text-gray-100">
            {{
              slot.artwork?.started_at
                ? formatMonthDayTimeSecondsUTC8(slot.artwork.started_at)
                : slot.artwork?.scheduled_at
                  ? formatMonthDayTimeSecondsUTC8(slot.artwork.scheduled_at)
                  : slot.dayMonthHour
            }}
          </div>
          <div class="flex items-center justify-between gap-2 text-gray-500 dark:text-gray-400">
            <span class="truncate font-mono text-[11px]">{{ slot.artwork?.model || primaryModel || '—' }}</span>
            <span class="shrink-0 tabular-nums">{{ formatDurationSeconds(slot.artwork?.duration_ms) }}</span>
          </div>
          <div class="flex items-center justify-between gap-2 border-t border-gray-100 pt-2 dark:border-dark-700">
            <span class="inline-flex items-center gap-1.5 font-medium" :class="stateTextClass(slot.state)">
              <span class="h-1.5 w-1.5 rounded-full" :class="dotToneClass(slot.state)" />
              {{ hourlyStateLabel(slot.state) }}
            </span>
            <span class="tabular-nums text-gray-500 dark:text-gray-400">
              首字延迟 P50 {{ slot.ttftP50Ms ? `≈ ${formatTTFTP50(slot.ttftP50Ms)}` : '—' }}
            </span>
          </div>
          <div
            v-if="slot.partial"
            class="pt-0.5 text-[11px] text-amber-600 dark:text-amber-400"
          >
            本小时尚未结束或数据未完整覆盖
          </div>
        </div>
      </article>
    </div>

    <!-- Detail Lightbox Modal -->
    <Teleport to="body">
      <div
        v-if="detailSlot"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        @click.self="closeDetail"
      >
        <div class="flex max-h-[88vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-800">
          <header class="flex items-center justify-between gap-3 border-b border-gray-100 px-5 py-3.5 dark:border-dark-700">
            <div class="min-w-0">
              <h4 class="truncate text-sm font-bold text-gray-900 dark:text-white">
                {{ groupTitle }} · {{ detailSlot.dayMonthHour }}
              </h4>
            </div>
            <button
              type="button"
              class="flex h-7 w-7 items-center justify-center rounded-lg text-lg text-gray-500 hover:bg-gray-100 hover:text-gray-800 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
              aria-label="关闭"
              @click="closeDetail"
            >
              ×
            </button>
          </header>

          <div class="grid flex-1 gap-4 overflow-y-auto p-5 md:grid-cols-[1fr_240px]">
            <!-- Left: Enlarged SVG + full metrics -->
            <div class="flex flex-col gap-4">
              <div class="flex min-h-[260px] max-h-[340px] items-center justify-center overflow-hidden rounded-xl border border-gray-100 bg-gradient-to-b from-sky-50/70 to-emerald-50/40 p-3 dark:border-dark-700 dark:from-dark-900 dark:to-dark-800">
                <img
                  v-if="detailSlot.artwork && svgToSafeDataUri(detailSlot.artwork.svg_content)"
                  :src="svgToSafeDataUri(detailSlot.artwork.svg_content)"
                  :alt="`${detailSlot.dayMonthHour} 鹈鹕作品大图`"
                  class="max-h-[300px] w-auto max-w-full object-contain"
                />
                <span v-else class="text-sm text-gray-400 dark:text-gray-500">该小时暂无作品记录</span>
              </div>

              <div class="grid grid-cols-2 gap-2.5 rounded-xl bg-gray-50 p-3.5 text-xs dark:bg-dark-900/60 sm:grid-cols-4">
                <div>
                  <div class="text-gray-400 dark:text-gray-500">服务状态</div>
                  <div class="mt-1 font-semibold" :class="stateTextClass(detailSlot.state)">
                    ● {{ hourlyStateLabel(detailSlot.state) }}
                  </div>
                </div>
                <div>
                  <div class="text-gray-400 dark:text-gray-500">首字延迟 P50</div>
                  <div class="mt-1 font-semibold tabular-nums text-gray-900 dark:text-white">
                    {{ detailSlot.ttftP50Ms ? `≈ ${formatTTFTP50(detailSlot.ttftP50Ms)}` : '—' }}
                  </div>
                </div>
                <div>
                  <div class="text-gray-400 dark:text-gray-500">缓存命中率</div>
                  <div class="mt-1 font-semibold tabular-nums text-gray-900 dark:text-white">
                    {{ formatPercent(detailSlot.cacheRate) }}
                  </div>
                </div>
                <div>
                  <div class="text-gray-400 dark:text-gray-500">本小时成功率</div>
                  <div class="mt-1 font-semibold tabular-nums text-gray-900 dark:text-white">
                    {{ formatPercent(detailSlot.successRate) }}
                  </div>
                </div>
              </div>

              <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
                <span>模型：<strong class="font-mono text-gray-800 dark:text-gray-200">{{ detailSlot.artwork?.model || primaryModel || '—' }}</strong></span>
                <span>生成耗时：<strong class="tabular-nums text-gray-800 dark:text-gray-200">{{ formatDurationSeconds(detailSlot.artwork?.duration_ms) }}</strong></span>
                <span v-if="detailSlot.partial" class="text-amber-600 dark:text-amber-400">本小时尚未结束或数据未完整覆盖</span>
              </div>
            </div>

            <!-- Right: 48h quick switch list -->
            <div class="flex max-h-[420px] flex-col overflow-hidden rounded-xl border border-gray-200/80 dark:border-dark-700">
              <div class="border-b border-gray-100 bg-gray-50 px-3 py-2 text-xs font-semibold text-gray-700 dark:border-dark-700 dark:bg-dark-900/70 dark:text-gray-200">
                48 小时记录切换
              </div>
              <div class="flex-1 divide-y divide-gray-100 overflow-y-auto dark:divide-dark-700">
                <button
                  v-for="slot in reversedSlots"
                  :key="slot.startMs"
                  type="button"
                  class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs transition hover:bg-gray-50 dark:hover:bg-dark-700/60"
                  :class="slot.index === detailIndex ? 'bg-emerald-50 font-semibold text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-300' : 'text-gray-700 dark:text-gray-300'"
                  @click="selectInModal(slot.index)"
                >
                  <span class="inline-flex items-center gap-1.5 tabular-nums">
                    <span class="h-1.5 w-1.5 rounded-full" :class="dotToneClass(slot.state)" />
                    {{ slot.dayMonthHour }}
                  </span>
                  <span class="tabular-nums text-[11px] text-gray-400 dark:text-gray-500">
                    {{ formatDurationSeconds(slot.artwork?.duration_ms) }}
                  </span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Teleport>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  formatDurationSeconds,
  formatMonthDayTimeSecondsUTC8,
  formatPercent,
  formatTTFTP50,
  hourlyStateLabel,
  svgToSafeDataUri,
  type HourlyHealthState,
  type HourlySlot,
} from './monitorV4Utils'

const props = defineProps<{
  slots: HourlySlot[]
  selectedIndex: number
  primaryModel?: string
  groupTitle: string
}>()

const emit = defineEmits<{
  (e: 'select', index: number): void
}>()

const galleryRef = ref<HTMLElement | null>(null)
const detailIndex = ref<number | null>(null)

const detailSlot = computed(() => (detailIndex.value !== null ? props.slots[detailIndex.value] ?? null : null))
const reversedSlots = computed(() => [...props.slots].reverse())

function scrollToCard(index: number, smooth = true) {
  const container = galleryRef.value
  if (!container) return
  const card = container.querySelector<HTMLElement>(`[data-card="${index}"]`)
  if (!card) return
  const targetLeft = card.offsetLeft - container.clientWidth / 2 + card.clientWidth / 2
  container.scrollTo({
    left: Math.max(0, targetLeft),
    behavior: smooth ? 'smooth' : 'auto',
  })
}

function scrollToEnd() {
  const container = galleryRef.value
  if (!container) return
  container.scrollLeft = container.scrollWidth
}

function scrollGallery(dir: -1 | 1) {
  const container = galleryRef.value
  if (!container) return
  container.scrollBy({
    left: dir * Math.round(container.clientWidth * 0.85),
    behavior: 'smooth',
  })
}

function openDetail(index: number) {
  emit('select', index)
  detailIndex.value = index
}

function selectInModal(index: number) {
  detailIndex.value = index
  emit('select', index)
}

function closeDetail() {
  detailIndex.value = null
}

function onKeyDown(e: KeyboardEvent) {
  if (detailIndex.value === null) return
  if (e.key === 'Escape') {
    closeDetail()
  } else if (e.key === 'ArrowLeft' && detailIndex.value > 0) {
    selectInModal(detailIndex.value - 1)
  } else if (e.key === 'ArrowRight' && detailIndex.value < props.slots.length - 1) {
    selectInModal(detailIndex.value + 1)
  }
}

watch(
  () => props.selectedIndex,
  (idx) => {
    nextTick(() => scrollToCard(idx, true))
  },
)

watch(
  () => props.groupTitle,
  () => {
    detailIndex.value = null
    nextTick(() => scrollToEnd())
  },
)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  nextTick(() => scrollToEnd())
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyDown)
})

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
