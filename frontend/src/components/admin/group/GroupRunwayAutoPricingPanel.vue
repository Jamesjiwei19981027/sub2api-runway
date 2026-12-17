<template>
  <div
    class="space-y-3 rounded-xl border border-emerald-200/80 bg-emerald-50/25 p-3.5 dark:border-emerald-900/50 dark:bg-emerald-950/15"
    data-testid="runway-auto-pricing-panel"
  >
    <!-- 顶部标题（一行极简） -->
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <span class="h-2 w-2 rounded-full bg-emerald-500" />
        <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ text.title }}
        </h4>
        <span
          class="rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-900/50 dark:text-emerald-300"
        >
          {{ text.flatRateBadge }}
        </span>
      </div>
      <span v-if="loading" class="text-xs text-gray-400">{{ text.loading }}</span>
    </div>

    <!-- 核心块 ①：我的账号成本（自动核算，只看一眼） -->
    <div class="rounded-lg border border-gray-200/80 bg-white px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/70">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-baseline gap-2">
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ text.costLabel }}
          </span>
          <span
            class="font-mono text-base font-bold text-orange-600 dark:text-orange-400"
            data-testid="runway-auto-cost-per-10k"
          >
            ${{ formatMoney(preview.baseCostPer10k) }}
          </span>
          <span class="text-xs text-gray-400">{{ text.per10kUnit }}</span>
          <span class="text-[11px] text-gray-400 dark:text-gray-500">
            · {{ costSourceText }}
          </span>
        </div>
        <button
          v-if="allPoolAccounts.length > 0"
          type="button"
          class="text-xs font-medium text-emerald-700 hover:underline dark:text-emerald-400"
          data-testid="runway-toggle-pool-accounts"
          @click="showPoolAccounts = !showPoolAccounts"
        >
          {{ showPoolAccounts ? text.hideAccounts : text.showAccounts(allPoolAccounts.length) }}
        </button>
      </div>

      <!-- 参与核算的账号明细（默认折叠） -->
      <div
        v-if="showPoolAccounts && allPoolAccounts.length > 0"
        class="mt-2.5 border-t border-gray-100 pt-2 dark:border-dark-800"
        data-testid="runway-pool-accounts-table"
      >
        <div class="max-h-40 overflow-y-auto">
          <table class="w-full text-left text-[11px]">
            <thead>
              <tr class="border-b border-gray-100 text-gray-400 dark:border-dark-700">
                <th class="py-1 pr-2 font-medium">{{ text.colAccount }}</th>
                <th class="py-1 pr-2 font-medium">{{ text.colCreditsLeft }}</th>
                <th class="py-1 pr-2 font-medium">{{ text.colCostPer10k }}</th>
                <th class="py-1 text-right font-medium">{{ text.colPoolStatus }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100/80 dark:divide-dark-800">
              <tr v-for="acc in allPoolAccounts" :key="acc.account_id">
                <td class="py-1 pr-2 font-medium text-gray-800 dark:text-gray-200">
                  {{ acc.account_name }}
                  <span
                    v-if="acc.cost_anomaly"
                    class="ml-1 rounded bg-amber-100 px-1 py-0.2 text-[10px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                  >
                    {{ acc.cost_anomaly_ratio }}x
                  </span>
                </td>
                <td class="py-1 pr-2 font-mono text-gray-500 dark:text-gray-400">
                  {{ acc.credits_remaining != null ? acc.credits_remaining.toLocaleString() : '-' }}
                </td>
                <td class="py-1 pr-2 font-mono text-gray-700 dark:text-gray-300">
                  ${{ formatMoney(acc.cost_per_100_credits_usd * 100) }}
                  <span class="font-sans text-[10px] text-gray-400">
                    ({{ acc.cost_source === 'account' ? text.sourceAccount : text.sourceGlobal }})
                  </span>
                </td>
                <td class="py-1 text-right">
                  <span
                    v-if="acc.included_in_pool"
                    class="rounded bg-emerald-100 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                  >
                    {{ text.statusIncluded }}
                  </span>
                  <span
                    v-else
                    class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                  >
                    {{ excludeReasonLabel(acc.exclude_reason) }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 脏号异常提醒（仅在检测到异常时出现） -->
      <div
        v-if="anomalyAccounts.length > 0"
        class="mt-2 rounded-md border border-amber-300 bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-800 dark:border-amber-800/70 dark:bg-amber-950/30 dark:text-amber-300"
        data-testid="runway-cost-anomaly-banner"
      >
        <span class="font-medium">{{ text.anomalyTitle }}：</span>
        <span v-for="(acc, i) in anomalyAccounts" :key="acc.account_id">
          <span v-if="i > 0">、</span>{{ acc.account_name }} (${{ formatMoney(acc.cost_per_100_credits_usd * 100) }}/万积分, {{ acc.cost_anomaly_ratio }}x)
        </span>
      </div>
    </div>

    <!-- 核心块 ②：我的定价（二选一：按倍率 / 自填售价，其余 41 模型全自动） -->
    <div class="rounded-lg border border-emerald-200/90 bg-white p-3.5 dark:border-emerald-900/60 dark:bg-dark-900/70">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <span class="text-xs font-semibold text-gray-800 dark:text-gray-100">
            {{ text.pricingLabel }}
          </span>
          <!-- 极简二选一胶囊切换 -->
          <div class="inline-flex rounded-lg border border-gray-200 bg-gray-100/80 p-0.5 dark:border-dark-700 dark:bg-dark-800">
            <button
              type="button"
              data-testid="runway-mode-auto_cost"
              class="rounded-md px-2.5 py-1 text-xs font-medium transition-all"
              :class="
                isMarkupMode
                  ? 'bg-white text-emerald-700 shadow-sm dark:bg-dark-900 dark:text-emerald-300'
                  : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'
              "
              @click="switchToMarkupMode"
            >
              {{ text.tabMarkup }}
            </button>
            <button
              type="button"
              data-testid="runway-mode-fixed_credit"
              class="rounded-md px-2.5 py-1 text-xs font-medium transition-all"
              :class="
                !isMarkupMode
                  ? 'bg-white text-emerald-700 shadow-sm dark:bg-dark-900 dark:text-emerald-300'
                  : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'
              "
              @click="switchToFixedMode"
            >
              {{ text.tabFixed }}
            </button>
          </div>
        </div>

        <!-- 继承全局状态轻提示（不抢视线） -->
        <div class="flex items-center gap-2 text-[11px]">
          <span
            v-if="localRule.mode === 'inherit'"
            class="rounded bg-emerald-50 px-2 py-0.5 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
            data-testid="runway-mode-inherit"
          >
            {{ text.usingGlobalTag }}
          </span>
          <button
            v-else
            type="button"
            class="text-gray-400 hover:text-emerald-600 hover:underline dark:hover:text-emerald-400"
            data-testid="runway-mode-inherit"
            @click="resetToGlobalInherit"
          >
            {{ text.resetToGlobal }}
          </button>
        </div>
      </div>

      <!-- 选「按成本倍率」 -->
      <div v-if="isMarkupMode" class="mt-3 space-y-2">
        <div class="flex flex-wrap items-center gap-2">
          <div class="relative flex items-center">
            <input
              :value="markupDraft"
              type="number"
              min="1"
              max="10"
              step="any"
              data-testid="runway-custom-markup-input"
              class="input h-9 w-28 pr-7 font-mono text-sm font-semibold"
              @input="onMarkupInput($event)"
              @blur="onMarkupBlur"
            />
            <span class="pointer-events-none absolute right-2.5 text-xs text-gray-400">{{ text.timesUnit }}</span>
          </div>
          <!-- 常用倍率一键点选 -->
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="preset in markupPresets"
              :key="preset"
              type="button"
              class="rounded-md border px-2 py-1 font-mono text-xs transition-colors"
              :class="
                Math.abs(displayedMarkup - preset) < 0.001
                  ? 'border-emerald-500 bg-emerald-50 font-semibold text-emerald-700 dark:border-emerald-500 dark:bg-emerald-900/40 dark:text-emerald-300'
                  : 'border-gray-200 bg-gray-50 text-gray-600 hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300'
              "
              @click="applyMarkupValue(preset)"
            >
              {{ preset }}x
            </button>
          </div>
        </div>
        <p class="text-[11px] text-gray-400">{{ text.markupDesc }}</p>
      </div>

      <!-- 选「自己填售价」 -->
      <div v-else class="mt-3 space-y-2">
        <div class="flex flex-wrap items-center gap-2">
          <div class="relative flex items-center">
            <span class="pointer-events-none absolute left-2.5 font-mono text-sm text-gray-400">$</span>
            <input
              :value="fixedPer10kDraft"
              type="number"
              min="0"
              max="100000"
              step="any"
              data-testid="runway-fixed-per-10k-input"
              class="input h-9 w-36 pl-6 font-mono text-sm font-semibold"
              @input="onFixedPer10kInput($event)"
              @blur="onFixedPer10kBlur"
            />
          </div>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ text.per10kUnit }}</span>
        </div>
        <p class="text-[11px] text-gray-400">{{ text.fixedDesc }}</p>
      </div>

      <!-- 实时结算结果一行看懂（卖多少钱、赚多少钱、毛利多少） -->
      <div
        class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs"
        :class="
          preview.isBelowCost
            ? 'bg-red-50 text-red-700 dark:bg-red-950/30 dark:text-red-300'
            : 'bg-gray-50 text-gray-700 dark:bg-dark-800/80 dark:text-gray-200'
        "
        data-testid="runway-auto-summary-bar"
      >
        <div class="flex flex-wrap items-baseline gap-2">
          <span class="text-gray-500 dark:text-gray-400">{{ text.resultSellLabel }}</span>
          <span
            class="font-mono text-sm font-bold"
            :class="preview.isBelowCost ? 'text-red-600 dark:text-red-400' : 'text-emerald-700 dark:text-emerald-300'"
            data-testid="runway-auto-effective-per-10k"
          >
            ${{ formatMoney(preview.effectivePer10k) }}
          </span>
          <span class="text-[11px] text-gray-400">{{ text.per10kUnit }}</span>
          <span
            class="font-mono text-[11px] text-gray-400"
            data-testid="runway-auto-effective-per-100"
          >
            (${{ formatCompact(preview.effectivePer100) }}/100{{ text.creditsUnit }})
          </span>
        </div>

        <div class="font-mono text-xs font-semibold" data-testid="runway-auto-margin">
          <template v-if="preview.effectivePer100 === 0 && preview.baseCostPer100 > 0">
            {{ text.zeroPriceLossText(preview.baseCostPer10k) }}
          </template>
          <template v-else-if="preview.effectivePer100 === 0">
            {{ text.freeTestLabel }}
          </template>
          <template v-else-if="preview.isBelowCost">
            {{ text.belowCostText(preview.profitPer10k, preview.marginPct) }}
          </template>
          <template v-else>
            <span class="text-green-600 dark:text-green-400">
              {{ text.profitText(preview.profitPer10k, preview.marginPct, preview.impliedRatio) }}
            </span>
          </template>
        </div>
      </div>
    </div>

    <!-- 旧版静态 100+ 格子脱坑提示（仅老分组存在 >3 个旧格子时出现，清理后自动消失） -->
    <div
      v-if="runwayOverrideFamilies.length > 3"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-300 bg-amber-50/90 px-3 py-2 text-xs text-amber-900 dark:border-amber-800/70 dark:bg-amber-950/30 dark:text-amber-200"
      data-testid="runway-legacy-grid-banner"
    >
      <div class="min-w-0 flex-1">
        <span class="font-semibold">{{ text.legacyDetectedTitle(runwayOverrideFamilies.length) }}</span>
        <span class="ml-1 text-[11px] opacity-90">{{ text.legacyDetectedDesc }}</span>
      </div>
      <button
        type="button"
        class="btn btn-primary btn-sm shrink-0 text-xs"
        :disabled="clearingLegacy"
        data-testid="runway-clear-legacy-btn"
        @click="handleClearLegacy"
      >
        {{ clearingLegacy ? text.clearing : text.clearLegacyBtn }}
      </button>
    </div>

    <!-- 底部 3 个轻巧折叠条（全部默认收起，主视野零干扰） -->
    <div class="space-y-1.5 border-t border-emerald-200/60 pt-2 text-xs dark:border-emerald-900/40">
      <!-- 折叠 1：预览 41 个模型自动售价 -->
      <div>
        <button
          type="button"
          class="flex w-full items-center justify-between gap-2 rounded px-1.5 py-1 text-left text-gray-600 hover:bg-white/70 dark:text-gray-300 dark:hover:bg-dark-800/50"
          data-testid="runway-toggle-all-preview"
          @click="showPreviewTable = !showPreviewTable"
        >
          <span>
            <span class="mr-1.5 text-gray-400">{{ showPreviewTable ? '▾' : '▸' }}</span>
            <span class="font-medium">{{ text.previewToggleTitle }}</span>
            <span v-if="seedanceHeadline" class="ml-2 font-mono text-[11px] text-gray-400">
              ({{ seedanceHeadline }})
            </span>
          </span>
          <span class="shrink-0 whitespace-nowrap text-[11px] text-primary-600 dark:text-primary-400">
            {{ showPreviewTable ? text.collapse : text.expand }}
          </span>
        </button>

        <div
          v-if="showPreviewTable"
          class="mt-1.5 rounded-lg border border-gray-200/80 bg-white p-2.5 dark:border-dark-700 dark:bg-dark-900/60"
        >
          <input
            v-model="previewSearch"
            type="search"
            :placeholder="text.searchPlaceholder"
            class="input mb-2 h-8 text-xs"
          />
          <div class="max-h-60 overflow-y-auto">
            <table class="w-full text-left text-xs">
              <thead>
                <tr class="border-b border-gray-100 text-[11px] text-gray-400 dark:border-dark-700">
                  <th class="py-1 pr-2 font-medium">{{ text.colModel }}</th>
                  <th class="py-1 pr-2 font-medium">{{ text.colPerSec }}</th>
                  <th class="py-1 text-right font-medium">{{ text.colDefaultEst }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100/80 dark:divide-dark-800">
                <tr v-for="row in filteredPreviewModels" :key="row.id">
                  <td class="py-1.5 pr-2">
                    <div class="flex items-center gap-1.5">
                      <span class="font-medium text-gray-800 dark:text-gray-100">{{ row.label }}</span>
                      <span
                        v-if="row.hasOverride"
                        class="rounded bg-amber-100 px-1 py-0.2 text-[10px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                      >
                        {{ text.overrideTag }}
                      </span>
                    </div>
                    <div class="font-mono text-[10px] text-gray-400">{{ row.id }}</div>
                  </td>
                  <td class="py-1.5 pr-2 font-mono text-[11px] text-gray-600 dark:text-gray-300">
                    <span v-for="(tier, idx) in row.tiers" :key="tier.res" class="whitespace-nowrap">
                      <span v-if="idx > 0" class="mx-1 text-gray-300 dark:text-dark-600">·</span>
                      <span class="text-gray-400">{{ tier.res }}:</span>
                      <span :class="tier.isOverride ? 'font-semibold text-amber-600 dark:text-amber-400' : ''">
                        ${{ formatCompact(tier.perSec) }}/s
                      </span>
                    </span>
                  </td>
                  <td class="py-1.5 text-right font-mono text-[11px] font-semibold text-gray-900 dark:text-gray-100">
                    ${{ formatCompact(row.defaultEst) }}
                    <span class="block font-sans text-[10px] font-normal text-gray-400">
                      {{ row.defaultDuration }}s {{ row.defaultRes }}
                      <span
                        v-if="row.defaultEst > 0"
                        class="ml-1 font-mono"
                        :class="row.isBelowCost ? 'font-semibold text-red-500' : 'text-emerald-600 dark:text-emerald-400'"
                      >
                        {{ row.marginPct >= 0 ? '+' : '' }}{{ row.marginPct.toFixed(0) }}%
                      </span>
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- 折叠 2：给个别爆款单独定特价 -->
      <div>
        <button
          type="button"
          class="flex w-full items-center justify-between gap-2 rounded px-1.5 py-1 text-left text-gray-600 hover:bg-white/70 dark:text-gray-300 dark:hover:bg-dark-800/50"
          data-testid="runway-toggle-overrides"
          @click="showOverridesSection = !showOverridesSection"
        >
          <span class="flex items-center gap-1.5">
            <span class="text-gray-400">{{ showOverridesSection ? '▾' : '▸' }}</span>
            <span class="font-medium">{{ text.overridesTitle }}</span>
            <span
              v-if="runwayOverrideFamilies.length > 0"
              class="rounded-full bg-amber-100 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
            >
              {{ runwayOverrideFamilies.length }}
            </span>
          </span>
          <span class="text-[11px] text-gray-400">{{ text.overridesHint }}</span>
        </button>

        <div
          v-if="showOverridesSection"
          class="mt-1.5 space-y-2.5 rounded-lg border border-dashed border-gray-300 bg-white p-2.5 dark:border-dark-600 dark:bg-dark-900/60"
        >
          <div class="flex flex-wrap items-center gap-2">
            <select
              v-model="selectedAddModelFamily"
              class="input h-8 min-w-[14rem] flex-1 text-xs"
              data-testid="runway-add-override-select"
            >
              <option value="">{{ text.selectModelToOverride }}</option>
              <option
                v-for="model in availableModelsToAdd"
                :key="model.priceFamily"
                :value="model.priceFamily"
              >
                {{ model.label }} ({{ model.id }})
              </option>
            </select>
            <button
              type="button"
              class="btn btn-secondary btn-sm whitespace-nowrap text-xs"
              :disabled="!selectedAddModelFamily"
              data-testid="runway-add-override-btn"
              @click="addOverrideModel"
            >
              + {{ text.addOverrideBtn }}
            </button>
          </div>

          <p v-if="activeOverrideRows.length === 0" class="py-1.5 text-center text-xs text-gray-400">
            {{ text.noOverrides }}
          </p>

          <div v-else class="max-h-60 space-y-2 overflow-y-auto pr-1">
            <div
              v-for="item in activeOverrideRows"
              :key="item.priceFamily"
              class="rounded-md border border-gray-200/90 bg-gray-50/50 p-2 dark:border-dark-700 dark:bg-dark-800/40"
            >
              <div class="mb-1.5 flex items-center justify-between gap-2">
                <div class="text-xs font-medium text-gray-800 dark:text-gray-100">
                  {{ item.label }}
                  <span class="ml-1 font-mono text-[11px] font-normal text-gray-400">{{ item.id }}</span>
                </div>
                <button
                  type="button"
                  class="text-[11px] text-red-500 hover:underline"
                  @click="removeOverrideModel(item.priceFamily)"
                >
                  {{ text.removeOverride }}
                </button>
              </div>
              <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
                <label v-for="res in item.resolutions" :key="res" class="block">
                  <span class="mb-0.5 block text-[11px] text-gray-500 dark:text-gray-400">
                    {{ res }} ($/s)
                  </span>
                  <input
                    :value="getVideoModelPriceInput(videoModelPrices, item.priceFamily, res)"
                    type="number"
                    min="0"
                    step="0.001"
                    class="input h-7 font-mono text-xs"
                    :placeholder="formatCompact((item.creditsPerSecond[res] || 0) * preview.effectivePer100 / 100)"
                    @input="setVideoModelPriceInput(videoModelPrices, item.priceFamily, res, ($event.target as HTMLInputElement).value)"
                  />
                </label>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 折叠 3：高级设置（仅按倍率模式有意义，平时完全隐藏） -->
      <div v-if="isMarkupMode">
        <button
          type="button"
          class="flex w-full items-center justify-between gap-2 rounded px-1.5 py-1 text-left text-gray-500 hover:bg-white/70 dark:text-gray-400 dark:hover:bg-dark-800/50"
          data-testid="runway-toggle-advanced"
          @click="showAdvancedGuardrails = !showAdvancedGuardrails"
        >
          <span>
            <span class="mr-1.5 text-gray-400">{{ showAdvancedGuardrails ? '▾' : '▸' }}</span>
            <span>{{ text.advancedTitle }}</span>
          </span>
          <span class="text-[11px] text-gray-400">{{ text.advancedSummary }}</span>
        </button>

        <div
          v-if="showAdvancedGuardrails"
          class="mt-1.5 grid grid-cols-1 gap-2 rounded-lg border border-gray-200/80 bg-white p-2.5 sm:grid-cols-4 dark:border-dark-700 dark:bg-dark-900/60"
        >
          <label class="block">
            <span class="mb-0.5 block text-[11px] text-gray-500 dark:text-gray-400">{{ text.costAggLabel }}</span>
            <select
              :value="effectiveRule.cost_aggregation || 'max'"
              class="input h-8 text-xs"
              @change="updateAutoCostField('cost_aggregation', ($event.target as HTMLSelectElement).value as 'max' | 'avg')"
            >
              <option value="max">{{ text.aggMax }}</option>
              <option value="avg">{{ text.aggAvg }}</option>
            </select>
          </label>
          <label class="block">
            <span class="mb-0.5 block text-[11px] text-gray-500 dark:text-gray-400">{{ text.roundingStepLabel }}</span>
            <input
              :value="stepDraft"
              type="number"
              min="0"
              max="10"
              step="any"
              class="input h-8 font-mono text-xs"
              @input="onStepInput($event)"
              @blur="onStepBlur"
            />
          </label>
          <label class="block">
            <span class="mb-0.5 block text-[11px] text-gray-500 dark:text-gray-400">{{ text.minGuardrailLabel }}</span>
            <input
              :value="minCapDraft"
              type="number"
              min="0"
              step="any"
              class="input h-8 font-mono text-xs"
              @input="onMinCapInput($event)"
              @blur="onMinCapBlur"
            />
          </label>
          <label class="block">
            <span class="mb-0.5 block text-[11px] text-gray-500 dark:text-gray-400">{{ text.maxGuardrailLabel }}</span>
            <input
              :value="maxCapDraft"
              type="number"
              min="0"
              step="any"
              class="input h-8 font-mono text-xs"
              @input="onMaxCapInput($event)"
              @blur="onMaxCapBlur"
            />
          </label>
          <p
            v-if="guardrailRangeError"
            class="col-span-full text-[11px] font-medium text-red-600 dark:text-red-400"
            data-testid="runway-guardrail-range-error"
          >
            {{ text.guardrailRangeError }}
          </p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RunwayGlobalPricingSummary, RunwayPricingRule } from '@/api/admin/dashboard'
import type { RunwayGroupPricingDetail } from '@/api/admin/groups'
import { RUNWAY_MODEL_BY_PRICE_FAMILY, RUNWAY_VIDEO_MODELS } from '@/constants/runwayModels'
import {
  getVideoModelPriceInput,
  setVideoModelPriceInput,
  type VideoModelPricesForm
} from '@/views/admin/groupsVideoModelPricing'

const props = withDefaults(
  defineProps<{
    mode: 'create' | 'edit'
    groupId?: number | null
    rule: RunwayPricingRule
    videoModelPrices: VideoModelPricesForm
    globalSummary?: RunwayGlobalPricingSummary | null
    groupDetail?: RunwayGroupPricingDetail | null
    loading?: boolean
    clearingLegacy?: boolean
  }>(),
  {
    groupId: null,
    globalSummary: null,
    groupDetail: null,
    loading: false,
    clearingLegacy: false
  }
)

const emit = defineEmits<{
  'update:rule': [value: RunwayPricingRule]
  'clear-legacy-overrides': []
  'global-updated': [summary: RunwayGlobalPricingSummary]
}>()

const { locale } = useI18n()
const isZh = computed(() => locale.value.startsWith('zh'))

const showPoolAccounts = ref(false)
const showPreviewTable = ref(false)
const showOverridesSection = ref(false)
const showAdvancedGuardrails = ref(false)
const previewSearch = ref('')
const selectedAddModelFamily = ref('')
const extraAddedOverrideFamilies = ref<string[]>([])

const markupPresets = [1.2, 1.3, 1.5, 2.0]

const localRule = computed<RunwayPricingRule>(() => props.rule || { mode: 'inherit' })

const globalEffectiveRule = computed<RunwayPricingRule>(() => {
  return (
    props.groupDetail?.global_rule ||
    props.globalSummary?.global_rule || {
      mode: 'auto_cost',
      markup_multiplier: 1.3,
      cost_aggregation: 'max',
      rounding_step_usd_100: 0.05
    }
  )
})

const effectiveRule = computed<RunwayPricingRule>(() => {
  if (localRule.value.mode === 'inherit') return globalEffectiveRule.value
  return localRule.value
})

const isMarkupMode = computed(() => effectiveRule.value.mode !== 'fixed_credit')

const displayedMarkup = computed(() => {
  const raw = effectiveRule.value.markup_multiplier
  return typeof raw === 'number' && Number.isFinite(raw) && raw >= 1 ? raw : 1.3
})

const displayedFixedPer10k = computed(() => {
  const per100 =
    localRule.value.mode === 'fixed_credit'
      ? Number(localRule.value.fixed_usd_per_100_credits ?? 0)
      : preview.value.effectivePer100
  return Math.round(per100 * 100 * 100) / 100
})

const text = computed(() =>
  isZh.value
    ? {
        title: 'Runway 视频定价',
        flatRateBadge: '全员一口价 · 自动换算 41 模型',
        loading: '核算中...',
        costLabel: '我的账号成本',
        creditsUnit: '积分',
        per10kUnit: '折合 / 10,000 积分',
        showAccounts: (n: number) => `查看 ${n} 个账号明细`,
        hideAccounts: '收起明细',
        colAccount: '账号',
        colCreditsLeft: '剩余积分',
        colCostPer10k: '折合成本/万积分',
        colPoolStatus: '状态',
        sourceAccount: '单号',
        sourceGlobal: '全局',
        statusIncluded: '计入池',
        anomalyTitle: '成本偏离提醒',
        pricingLabel: '我的定价',
        tabMarkup: '按成本倍率',
        tabFixed: '自己填售价',
        usingGlobalTag: '跟随全局默认',
        resetToGlobal: '恢复跟随全局',
        timesUnit: '倍',
        markupDesc: '推荐：账号无论多少积分都自动按单积分成本折算；换号后按「成本 × 倍率」自动重算全部 41 个模型。',
        fixedDesc: '锁死折合每 10,000 积分的对外单价，账号无论多少积分均按单积分比例自动换算全部 41 个模型。',
        resultSellLabel: '对外售价',
        freeTestLabel: '$0（成本为 $0）',
        zeroPriceLossText: (costPer10k: number) =>
          `售价 $0（不扣费）！将全额倒贴成本 $${formatMoney(costPer10k)}/万积分 (-100%)`,
        belowCostText: (loss: number, margin: number) =>
          `低于成本！预计亏 $${formatMoney(Math.abs(loss))}/万积分 (${margin.toFixed(1)}%)`,
        profitText: (profit: number, margin: number, ratio: number) =>
          `净赚 $${formatMoney(profit)}/万积分 (+${margin.toFixed(1)}% · 约 ${ratio.toFixed(2)}x)`,
        guardrailRangeError: '最低售价不能高于最高售价，请调整后再保存。',
        legacyDetectedTitle: (n: number) => `检测到 ${n} 个旧版静态单价格子`,
        legacyDetectedDesc: '旧格子会盖住自动定价，点右侧一键清理即可切换全自动。',
        clearLegacyBtn: '一键清空旧格子，切为全自动',
        clearing: '清理中...',
        previewToggleTitle: '预览全部 41 个模型自动售价',
        expand: '展开',
        collapse: '收起',
        searchPlaceholder: '搜索模型（如 seedance / kling / veo / happywan）...',
        colModel: '模型',
        colPerSec: '各分辨率一口价',
        colDefaultEst: '默认时长总价',
        overrideTag: '特价',
        overridesTitle: '给个别爆款单独定特价（选填）',
        overridesHint: '其余模型继续全自动',
        selectModelToOverride: '选择要单独定特价的模型...',
        addOverrideBtn: '添加特价',
        noOverrides: '暂无特价，全部 41 个模型均按上方定价自动填写。',
        removeOverride: '移除',
        advancedTitle: '高级设置',
        advancedSummary: '多号口径 / 取整步长 / 售价上下限',
        costAggLabel: '多账号成本口径',
        aggMax: '取最高成本（防亏，默认）',
        aggAvg: '取均价',
        roundingStepLabel: '取整步长 ($/百积分)',
        minGuardrailLabel: '最低售价 ($/万积分, 0不限)',
        maxGuardrailLabel: '最高售价 ($/万积分, 0不限)'
      }
    : {
        title: 'Runway Video Pricing',
        flatRateBadge: 'Flat Rate · Auto-fills 41 Models',
        loading: 'Calculating...',
        costLabel: 'Account Cost',
        creditsUnit: 'credits',
        per10kUnit: 'eq. / 10,000 credits',
        showAccounts: (n: number) => `Inspect ${n} accounts`,
        hideAccounts: 'Hide details',
        colAccount: 'Account',
        colCreditsLeft: 'Remaining',
        colCostPer10k: 'Eq. Cost / 10k cr',
        colPoolStatus: 'Status',
        sourceAccount: 'acct',
        sourceGlobal: 'global',
        statusIncluded: 'Active',
        anomalyTitle: 'Cost anomaly warning',
        pricingLabel: 'My Pricing',
        tabMarkup: 'By Markup',
        tabFixed: 'Set Price',
        usingGlobalTag: 'Global default',
        resetToGlobal: 'Use global default',
        timesUnit: 'x',
        markupDesc: 'Recommended: normalized per credit regardless of account size, auto-filling all 41 models.',
        fixedDesc: 'Locks your selling rate per 10,000 credits and auto-fills all 41 models proportionally.',
        resultSellLabel: 'Selling Price',
        freeTestLabel: '$0 (zero cost)',
        zeroPriceLossText: (costPer10k: number) =>
          `Selling at $0 (no charge)! Full cost loss $${formatMoney(costPer10k)}/10k (-100%)`,
        belowCostText: (loss: number, margin: number) =>
          `Below cost! Loss $${formatMoney(Math.abs(loss))}/10k (${margin.toFixed(1)}%)`,
        profitText: (profit: number, margin: number, ratio: number) =>
          `Profit +$${formatMoney(profit)}/10k (+${margin.toFixed(1)}% · ${ratio.toFixed(2)}x)`,
        guardrailRangeError: 'Min price floor cannot exceed max price cap.',
        legacyDetectedTitle: (n: number) => `${n} legacy static model overrides detected`,
        legacyDetectedDesc: 'Legacy cells override automatic pricing. Clear them in one click.',
        clearLegacyBtn: 'Clear legacy grid & use auto',
        clearing: 'Clearing...',
        previewToggleTitle: 'Preview auto-filled prices for all 41 models',
        expand: 'Expand',
        collapse: 'Collapse',
        searchPlaceholder: 'Filter models (seedance / kling / veo / happywan)...',
        colModel: 'Model',
        colPerSec: 'Flat per-second prices',
        colDefaultEst: 'Default clip est.',
        overrideTag: 'Promo',
        overridesTitle: 'Custom promo price for specific models (optional)',
        overridesHint: 'Others stay automatic',
        selectModelToOverride: 'Choose a model...',
        addOverrideBtn: 'Add promo',
        noOverrides: 'No overrides. All 41 models are auto-filled from your pricing above.',
        removeOverride: 'Remove',
        advancedTitle: 'Advanced settings',
        advancedSummary: 'Aggregation / rounding / min & max caps',
        costAggLabel: 'Pool cost aggregation',
        aggMax: 'Max cost (safest)',
        aggAvg: 'Average cost',
        roundingStepLabel: 'Round step ($/100 cr)',
        minGuardrailLabel: 'Min floor ($/10k, 0=off)',
        maxGuardrailLabel: 'Max cap ($/10k, 0=off)'
      }
)

function roundUpByStep(val: number, step: number): number {
  if (val <= 0) return 0
  if (!Number.isFinite(step) || step <= 0) return Math.round(val * 10000) / 10000
  return Math.round(Math.ceil(val / step - 1e-9) * step * 10000) / 10000
}

const preview = computed(() => {
  const globalCostPer100 =
    props.groupDetail?.snapshot.global_cost_config.default_cost_per_credit_usd != null
      ? props.groupDetail.snapshot.global_cost_config.default_cost_per_credit_usd * 100
      : (props.globalSummary?.base_cost_per_100_credits_usd ?? 1.0)

  let baseCostPer100 = globalCostPer100
  const accounts = props.groupDetail?.snapshot.accounts
  if (accounts && accounts.length > 0) {
    const active = accounts.filter((a) => a.included_in_pool)
    if (active.length > 0) {
      if (effectiveRule.value.cost_aggregation === 'avg') {
        baseCostPer100 = active.reduce((acc, item) => acc + item.cost_per_100_credits_usd, 0) / active.length
      } else {
        baseCostPer100 = Math.max(...active.map((a) => a.cost_per_100_credits_usd))
      }
    }
  } else if (props.groupDetail?.snapshot.base_cost_per_100_credits_usd != null) {
    baseCostPer100 = props.groupDetail.snapshot.base_cost_per_100_credits_usd
  }

  let effectivePer100 = 0
  const r = effectiveRule.value
  if (r.mode === 'fixed_credit') {
    effectivePer100 = Math.max(0, Number(r.fixed_usd_per_100_credits ?? 0))
  } else {
    const markup = Math.max(1, Number(r.markup_multiplier ?? 1.3))
    const step = Math.max(0, Number(r.rounding_step_usd_100 ?? 0.05))
    effectivePer100 = roundUpByStep(baseCostPer100 * markup, step)
    const minCap = Number(r.min_usd_per_100_credits ?? 0)
    const maxCap = Number(r.max_usd_per_100_credits ?? 0)
    if (minCap > 0 && effectivePer100 < minCap) effectivePer100 = minCap
    if (maxCap > 0 && effectivePer100 > maxCap) effectivePer100 = maxCap
  }
  const baseCostPer10k = Math.round(baseCostPer100 * 100 * 100) / 100
  const effectivePer10k = Math.round(effectivePer100 * 100 * 100) / 100
  const profitPer10k = Math.round((effectivePer10k - baseCostPer10k) * 100) / 100
  const isBelowCost = effectivePer100 < baseCostPer100 - 1e-9
  const marginPct =
    effectivePer100 <= 0
      ? baseCostPer100 <= 0
        ? 0
        : -100
      : Math.round(((effectivePer100 - baseCostPer100) / effectivePer100) * 1000) / 10
  const impliedRatio = baseCostPer100 > 0 ? effectivePer100 / baseCostPer100 : 1

  return {
    baseCostPer100,
    baseCostPer10k,
    effectivePer100,
    effectivePer10k,
    profitPer10k,
    marginPct,
    impliedRatio,
    isBelowCost
  }
})

const costSourceText = computed(() => {
  const snap = props.groupDetail?.snapshot
  if (snap && snap.active_account_count > 0) {
    return isZh.value
      ? `来自本组 ${snap.active_account_count}/${snap.total_runway_account_count} 个活跃账号`
      : `From ${snap.active_account_count}/${snap.total_runway_account_count} active accounts`
  }
  return isZh.value ? '暂无活跃号，按全局默认成本' : 'Fallback to global default cost'
})

const allPoolAccounts = computed(() => props.groupDetail?.snapshot.accounts || [])

const anomalyAccounts = computed(() =>
  allPoolAccounts.value.filter((a) => a.included_in_pool && a.cost_anomaly)
)

function excludeReasonLabel(reason?: string): string {
  if (reason === 'credits_exhausted') return isZh.value ? '积分耗尽' : 'Exhausted'
  if (reason === 'inactive') return isZh.value ? '已停用' : 'Inactive'
  if (reason === 'unschedulable') return isZh.value ? '不可调度' : 'Paused'
  return isZh.value ? '已排除' : 'Excluded'
}

const allRunwayModels = RUNWAY_VIDEO_MODELS

const runwayOverrideFamilies = computed(() => {
  const keys: string[] = []
  for (const [family, tiers] of Object.entries(props.videoModelPrices || {})) {
    const norm = family.trim().toLowerCase()
    if (!RUNWAY_MODEL_BY_PRICE_FAMILY.has(norm)) continue
    if (!tiers || typeof tiers !== 'object') continue
    const hasAny = Object.values(tiers).some(
      (v) => v !== null && v !== undefined && v !== '' && Number.isFinite(Number(v))
    )
    if (hasAny) keys.push(norm)
  }
  return keys
})

const activeOverrideRows = computed(() => {
  const merged = new Set([...runwayOverrideFamilies.value, ...extraAddedOverrideFamilies.value])
  return allRunwayModels.filter((m) => merged.has(m.priceFamily))
})

const availableModelsToAdd = computed(() => {
  const existing = new Set(activeOverrideRows.value.map((m) => m.priceFamily))
  return allRunwayModels.filter((m) => !existing.has(m.priceFamily))
})

const filteredPreviewModels = computed(() => {
  const q = previewSearch.value.trim().toLowerCase()
  const models = q
    ? allRunwayModels.filter(
        (m) =>
          m.id.toLowerCase().includes(q) ||
          m.label.toLowerCase().includes(q) ||
          m.provider.toLowerCase().includes(q)
      )
    : allRunwayModels

  return models.map((m) => {
    const tiers = m.resolutions.map((res) => {
      const rawOverride = getVideoModelPriceInput(props.videoModelPrices, m.priceFamily, res)
      const hasOverrideVal = rawOverride !== '' && Number.isFinite(Number(rawOverride)) && Number(rawOverride) >= 0
      const perSec = hasOverrideVal
        ? Number(rawOverride)
        : Math.round((((m.creditsPerSecond[res] || 0) * preview.value.effectivePer100) / 100) * 1000000) / 1000000
      return { res, perSec, isOverride: hasOverrideVal }
    })
    const hasOverride = tiers.some((t) => t.isOverride)
    const serverModel = props.groupDetail?.models?.find((item) => item.model === m.id)
    const defaultRes =
      serverModel?.default_resolution ||
      m.defaultResolution ||
      (m.resolutions.includes('720p') ? '720p' : m.resolutions[0])
    const defaultDur = serverModel?.default_duration || resolveDefaultDurationFromHint(m.durationHint)
    const defaultTier = tiers.find((t) => t.res === defaultRes) || tiers[0]
    let defaultEst = 0
    const creditsForDefault = defaultTier ? Math.round((m.creditsPerSecond[defaultTier.res] || 0) * defaultDur) : 0
    if (defaultTier) {
      if (defaultTier.isOverride) {
        defaultEst = Math.round(defaultTier.perSec * defaultDur * 1000000) / 1000000
      } else {
        defaultEst = Math.round(((creditsForDefault * preview.value.effectivePer100) / 100) * 1000000) / 1000000
      }
    }
    const ownCost = (creditsForDefault * preview.value.baseCostPer100) / 100
    const isBelowCost = defaultEst > 0 && defaultEst < ownCost - 1e-9
    const marginPct = defaultEst > 0 ? Math.round(((defaultEst - ownCost) / defaultEst) * 1000) / 10 : 0
    return {
      id: m.id,
      label: m.label,
      tiers,
      hasOverride,
      defaultRes: defaultTier?.res || defaultRes,
      defaultDuration: defaultDur,
      defaultEst,
      isBelowCost,
      marginPct
    }
  })
})

const seedanceHeadline = computed(() => {
  const s = filteredPreviewModels.value.find((m) => m.id === 'seedance-2-5')
  if (!s) return ''
  return isZh.value
    ? `例：Seedance 2.5 5s 720p ≈ $${formatCompact(s.defaultEst)}`
    : `e.g. Seedance 2.5 5s 720p ≈ $${formatCompact(s.defaultEst)}`
})

function resolveDefaultDurationFromHint(hint: string): number {
  const discrete = hint.match(/^(\d+(?:\/\d+)+)s$/i)
  if (discrete) {
    const vals = discrete[1].split('/').map(Number).filter((n) => Number.isFinite(n) && n > 0)
    if (vals.includes(5)) return 5
    if (vals.includes(6)) return 6
    if (vals.length > 0) return vals[0]
  }
  const range = hint.match(/^(\d+)-(\d+)s$/i)
  if (range) {
    const min = Number(range[1])
    const max = Number(range[2])
    if (5 >= min && 5 <= max) return 5
    if (min > 0) return min
  }
  return 5
}

function formatMoney(v: number): string {
  if (!Number.isFinite(v)) return '0'
  const rounded = Math.round(v * 100) / 100
  if (Number.isInteger(rounded)) return String(rounded)
  return rounded.toFixed(2).replace(/0$/, '')
}

function formatCompact(v: number): string {
  if (!Number.isFinite(v)) return '0.00'
  const rounded = Math.round(v * 10000) / 10000
  const str = rounded.toFixed(4).replace(/0+$/, '')
  const parts = str.split('.')
  if (!parts[1] || parts[1].length < 2) {
    return rounded.toFixed(2)
  }
  return str
}

const markupDraft = ref<string>(String(displayedMarkup.value))
const fixedPer10kDraft = ref<string>(formatMoney(displayedFixedPer10k.value))
const stepDraft = ref<string>(String(effectiveRule.value.rounding_step_usd_100 ?? 0.05))
const minCapDraft = ref<string>(formatMoney((effectiveRule.value.min_usd_per_100_credits ?? 0) * 100))
const maxCapDraft = ref<string>(formatMoney((effectiveRule.value.max_usd_per_100_credits ?? 0) * 100))

function syncDraftIfDifferent(draft: { value: string }, numericValue: number, formatted: string) {
  const trimmed = draft.value.trim()
  if (trimmed === '') return
  const parsed = Number(trimmed)
  if (!Number.isFinite(parsed) || Math.abs(parsed - numericValue) > 1e-6) {
    draft.value = formatted
  }
}

watch(displayedMarkup, (val) => {
  syncDraftIfDifferent(markupDraft, val, String(val))
})

watch(displayedFixedPer10k, (val) => {
  syncDraftIfDifferent(fixedPer10kDraft, val, formatMoney(val))
})

watch(
  () => effectiveRule.value.rounding_step_usd_100 ?? 0.05,
  (val) => {
    syncDraftIfDifferent(stepDraft, val, String(val))
  }
)

watch(
  () => Math.round((effectiveRule.value.min_usd_per_100_credits ?? 0) * 100 * 100) / 100,
  (val) => {
    syncDraftIfDifferent(minCapDraft, val, formatMoney(val))
  }
)

watch(
  () => Math.round((effectiveRule.value.max_usd_per_100_credits ?? 0) * 100 * 100) / 100,
  (val) => {
    syncDraftIfDifferent(maxCapDraft, val, formatMoney(val))
  }
)

watch(
  () => [props.groupId, props.groupDetail?.snapshot.group_id, localRule.value.mode] as const,
  () => {
    markupDraft.value = String(displayedMarkup.value)
    fixedPer10kDraft.value = formatMoney(displayedFixedPer10k.value)
    stepDraft.value = String(effectiveRule.value.rounding_step_usd_100 ?? 0.05)
    minCapDraft.value = formatMoney((effectiveRule.value.min_usd_per_100_credits ?? 0) * 100)
    maxCapDraft.value = formatMoney((effectiveRule.value.max_usd_per_100_credits ?? 0) * 100)
  }
)

const guardrailRangeError = computed(() => {
  const minCap = Number(effectiveRule.value.min_usd_per_100_credits ?? 0)
  const maxCap = Number(effectiveRule.value.max_usd_per_100_credits ?? 0)
  return minCap > 0 && maxCap > 0 && minCap > maxCap
})

function buildAutoCostBase(): RunwayPricingRule {
  return {
    mode: 'auto_cost',
    markup_multiplier: displayedMarkup.value,
    cost_aggregation: effectiveRule.value.cost_aggregation || 'max',
    rounding_step_usd_100: effectiveRule.value.rounding_step_usd_100 ?? 0.05,
    min_usd_per_100_credits: effectiveRule.value.min_usd_per_100_credits ?? 0,
    max_usd_per_100_credits: effectiveRule.value.max_usd_per_100_credits ?? 0
  }
}

function switchToMarkupMode() {
  if (isMarkupMode.value) return
  markupDraft.value = String(displayedMarkup.value)
  emit('update:rule', buildAutoCostBase())
}

function switchToFixedMode() {
  if (!isMarkupMode.value) return
  const nextPer100 = Math.round(preview.value.effectivePer100 * 10000) / 10000
  fixedPer10kDraft.value = formatMoney(nextPer100 * 100)
  emit('update:rule', {
    mode: 'fixed_credit',
    fixed_usd_per_100_credits: nextPer100
  })
}

function resetToGlobalInherit() {
  emit('update:rule', { mode: 'inherit' })
  const gm =
    typeof globalEffectiveRule.value.markup_multiplier === 'number' &&
    globalEffectiveRule.value.markup_multiplier >= 1
      ? globalEffectiveRule.value.markup_multiplier
      : 1.3
  markupDraft.value = String(gm)
  stepDraft.value = String(globalEffectiveRule.value.rounding_step_usd_100 ?? 0.05)
  minCapDraft.value = formatMoney((globalEffectiveRule.value.min_usd_per_100_credits ?? 0) * 100)
  maxCapDraft.value = formatMoney((globalEffectiveRule.value.max_usd_per_100_credits ?? 0) * 100)
}

function applyMarkupValue(val: number) {
  const safe = Math.min(10, Math.max(1, val))
  const rounded = Math.round(safe * 10000) / 10000
  markupDraft.value = String(rounded)
  emit('update:rule', {
    ...buildAutoCostBase(),
    markup_multiplier: rounded
  })
}

function onMarkupInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  markupDraft.value = raw
  const trimmed = raw.trim()
  if (trimmed === '') return
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 1 || n > 10) return
  emit('update:rule', {
    ...buildAutoCostBase(),
    markup_multiplier: Math.round(n * 10000) / 10000
  })
}

function onMarkupBlur() {
  const trimmed = markupDraft.value.trim()
  if (trimmed === '') {
    markupDraft.value = String(displayedMarkup.value)
    return
  }
  const n = Number(trimmed)
  if (!Number.isFinite(n)) {
    markupDraft.value = String(displayedMarkup.value)
    return
  }
  applyMarkupValue(n)
}

function applyFixedPer10k(valPer10k: number) {
  const safe = Math.max(0, Math.min(100000, valPer10k))
  const per100 = Math.round((safe / 100) * 10000) / 10000
  emit('update:rule', {
    mode: 'fixed_credit',
    fixed_usd_per_100_credits: per100
  })
}

function onFixedPer10kInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  fixedPer10kDraft.value = raw
  const trimmed = raw.trim()
  if (trimmed === '') return
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 0 || n > 100000) return
  applyFixedPer10k(n)
}

function onFixedPer10kBlur() {
  const trimmed = fixedPer10kDraft.value.trim()
  if (trimmed === '') {
    fixedPer10kDraft.value = formatMoney(displayedFixedPer10k.value)
    return
  }
  const n = Number(trimmed)
  if (!Number.isFinite(n)) {
    fixedPer10kDraft.value = formatMoney(displayedFixedPer10k.value)
    return
  }
  const safe = Math.max(0, Math.min(100000, n))
  fixedPer10kDraft.value = formatMoney(safe)
  applyFixedPer10k(safe)
}

function updateAutoCostField<K extends keyof RunwayPricingRule>(key: K, value: RunwayPricingRule[K]) {
  emit('update:rule', {
    ...buildAutoCostBase(),
    [key]: value
  })
}

function onStepInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  stepDraft.value = raw
  const trimmed = raw.trim()
  if (trimmed === '') return
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 0 || n > 10) return
  updateAutoCostField('rounding_step_usd_100', Math.round(n * 10000) / 10000)
}

function onStepBlur() {
  const trimmed = stepDraft.value.trim()
  if (trimmed === '') {
    stepDraft.value = String(effectiveRule.value.rounding_step_usd_100 ?? 0.05)
    return
  }
  const n = Number(trimmed)
  const safe = Number.isFinite(n) ? Math.max(0, Math.min(10, n)) : (effectiveRule.value.rounding_step_usd_100 ?? 0.05)
  const rounded = Math.round(safe * 10000) / 10000
  stepDraft.value = String(rounded)
  updateAutoCostField('rounding_step_usd_100', rounded)
}

function onMinCapInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  minCapDraft.value = raw
  const trimmed = raw.trim()
  if (trimmed === '') return
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 0 || n > 100000) return
  updateAutoCostField('min_usd_per_100_credits', Math.round((n / 100) * 10000) / 10000)
}

function onMinCapBlur() {
  const trimmed = minCapDraft.value.trim()
  if (trimmed === '') {
    minCapDraft.value = formatMoney((effectiveRule.value.min_usd_per_100_credits ?? 0) * 100)
    return
  }
  const n = Number(trimmed)
  const safe = Number.isFinite(n) ? Math.max(0, Math.min(100000, n)) : 0
  minCapDraft.value = formatMoney(safe)
  updateAutoCostField('min_usd_per_100_credits', Math.round((safe / 100) * 10000) / 10000)
}

function onMaxCapInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  maxCapDraft.value = raw
  const trimmed = raw.trim()
  if (trimmed === '') return
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 0 || n > 100000) return
  updateAutoCostField('max_usd_per_100_credits', Math.round((n / 100) * 10000) / 10000)
}

function onMaxCapBlur() {
  const trimmed = maxCapDraft.value.trim()
  if (trimmed === '') {
    maxCapDraft.value = formatMoney((effectiveRule.value.max_usd_per_100_credits ?? 0) * 100)
    return
  }
  const n = Number(trimmed)
  const safe = Number.isFinite(n) ? Math.max(0, Math.min(100000, n)) : 0
  maxCapDraft.value = formatMoney(safe)
  updateAutoCostField('max_usd_per_100_credits', Math.round((safe / 100) * 10000) / 10000)
}

function addOverrideModel() {
  if (!selectedAddModelFamily.value) return
  if (!extraAddedOverrideFamilies.value.includes(selectedAddModelFamily.value)) {
    extraAddedOverrideFamilies.value.push(selectedAddModelFamily.value)
  }
  selectedAddModelFamily.value = ''
}

function removeOverrideModel(family: string) {
  extraAddedOverrideFamilies.value = extraAddedOverrideFamilies.value.filter((f) => f !== family)
  const target = props.videoModelPrices[family]
  if (target) {
    for (const res of Object.keys(target)) {
      target[res] = null
    }
    delete props.videoModelPrices[family]
  }
}

function handleClearLegacy() {
  extraAddedOverrideFamilies.value = []
  for (const family of [...runwayOverrideFamilies.value]) {
    delete props.videoModelPrices[family]
  }
  emit('clear-legacy-overrides')
}
</script>
