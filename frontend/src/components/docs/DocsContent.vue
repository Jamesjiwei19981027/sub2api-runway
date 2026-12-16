<template>
  <div class="mx-auto max-w-6xl space-y-6 pb-10">
    <!-- 顶部概览 + AI Agent 一键直读栏 -->
    <div class="rounded-2xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800/90 sm:p-6">
      <div class="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
        <div class="min-w-0 space-y-1.5">
          <h1 class="text-xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-2xl">
            {{ t('docs.heroTitle') }}
          </h1>
          <p class="max-w-3xl text-sm leading-relaxed text-gray-600 dark:text-dark-300">
            {{ t('docs.heroSubtitle') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-primary-600 px-3.5 py-2 text-sm font-medium text-white shadow-sm transition-colors hover:bg-primary-700"
            @click="copyFullAgentGuide"
          >
            <Icon name="copy" size="sm" />
            <span>{{ copiedId === 'agent-full' ? t('docs.copied') : t('docs.copyAgentPrompt') }}</span>
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-gray-300 bg-white px-3.5 py-2 text-sm font-medium text-gray-700 transition-colors hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-100 dark:hover:bg-dark-600"
            @click="copyText(llmsTxtUrl, 'llms-url')"
          >
            <span>{{ copiedId === 'llms-url' ? t('docs.copied') : t('docs.copyLlmsUrl') }}</span>
          </button>
          <a
            :href="downloadMarkdownUrl"
            class="inline-flex items-center gap-1.5 rounded-xl border border-gray-300 bg-white px-3.5 py-2 text-sm font-medium text-gray-700 transition-colors hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-100 dark:hover:bg-dark-600"
          >
            <span>{{ t('docs.downloadMarkdown') }}</span>
          </a>
        </div>
      </div>

      <!-- Agent 自读说明 + 地址条 -->
      <div class="mt-4 rounded-xl border border-primary-200/70 bg-primary-50/50 px-3.5 py-2.5 text-xs leading-relaxed text-primary-900 dark:border-primary-900/50 dark:bg-primary-950/30 dark:text-primary-200">
        <span class="font-semibold">{{ t('docs.agentBannerTitle') }}：</span>
        <span>{{ t('docs.agentBannerDesc') }}</span>
      </div>

      <div class="mt-4 grid gap-3 border-t border-gray-100 pt-4 dark:border-dark-700 md:grid-cols-2">
        <div class="rounded-xl bg-gray-50 px-3.5 py-2.5 dark:bg-dark-900/70">
          <div class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('docs.baseUrlLabel') }}</div>
          <div class="mt-1 flex items-center justify-between gap-2">
            <code class="truncate font-mono text-sm font-medium text-gray-900 dark:text-white">{{ baseUrl }}</code>
            <button
              type="button"
              class="shrink-0 rounded-md px-2 py-0.5 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/30"
              @click="copyText(baseUrl, 'base-url')"
            >
              {{ copiedId === 'base-url' ? t('docs.copied') : t('docs.copyCode') }}
            </button>
          </div>
        </div>

        <div class="rounded-xl bg-gray-50 px-3.5 py-2.5 dark:bg-dark-900/70">
          <div class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('docs.llmsTxtLabel') }}</div>
          <div class="mt-1 flex items-center justify-between gap-2">
            <a
              :href="llmsTxtUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="truncate font-mono text-sm font-medium text-primary-600 hover:underline dark:text-primary-400"
            >
              {{ llmsTxtUrl }}
            </a>
            <a
              :href="llmsTxtUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="shrink-0 rounded-md px-2 py-0.5 text-xs font-medium text-gray-600 hover:bg-gray-200/70 dark:text-dark-300 dark:hover:bg-dark-700"
            >
              {{ t('docs.openLlmsTxt') }} ↗
            </a>
          </div>
        </div>
      </div>

      <!-- 内存 API Key 预览（不落盘、不上传） -->
      <div class="mt-3 rounded-xl border border-gray-200/80 bg-gray-50/70 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/50">
        <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">
          {{ t('docs.keyPreviewLabel') }}
        </label>
        <div class="mt-1.5 flex items-center gap-2">
          <input
            v-model="previewApiKey"
            :type="showPreviewKey ? 'text' : 'password'"
            autocomplete="off"
            spellcheck="false"
            :placeholder="t('docs.keyPreviewPlaceholder')"
            class="w-full rounded-lg border border-gray-300 bg-white px-3 py-1.5 font-mono text-sm text-gray-900 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-white"
          />
          <button
            type="button"
            class="shrink-0 rounded-lg border border-gray-300 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-600 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300"
            @click="showPreviewKey = !showPreviewKey"
          >
            <Icon :name="showPreviewKey ? 'eyeOff' : 'eye'" size="sm" />
          </button>
          <button
            v-if="previewApiKey"
            type="button"
            class="shrink-0 rounded-lg border border-gray-300 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-600 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300"
            @click="previewApiKey = ''"
          >
            {{ t('docs.clearKey') }}
          </button>
        </div>
      </div>
    </div>

    <!-- 内容安全边界与违规破限阶梯扣费说明 -->
    <div
      v-if="policySummary.enabled"
      class="rounded-2xl border border-amber-200/90 bg-amber-50/70 p-4 shadow-sm dark:border-amber-800/60 dark:bg-amber-950/25 sm:p-5"
    >
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="flex items-start gap-2.5">
          <div
            class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-amber-100 text-amber-700 dark:bg-amber-900/50 dark:text-amber-300"
          >
            <Icon name="exclamationTriangle" size="sm" />
          </div>
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-amber-950 dark:text-amber-100 sm:text-base">
              {{ t('docs.policy.title') }}
            </h2>
            <p class="mt-0.5 text-xs leading-relaxed text-amber-900/80 dark:text-amber-200/80">
              {{ t('docs.policy.subtitle') }}
            </p>
          </div>
        </div>
        <span
          class="inline-flex w-fit shrink-0 items-center rounded-full bg-rose-100 px-2.5 py-1 text-xs font-semibold text-rose-800 dark:bg-rose-900/40 dark:text-rose-200"
        >
          {{ t('docs.policy.nonRefundableBadge') }}
        </span>
      </div>

      <div class="mt-3.5 grid gap-2.5 text-xs leading-relaxed md:grid-cols-2">
        <div class="rounded-xl border border-amber-200/70 bg-white/80 p-3 dark:border-amber-900/50 dark:bg-dark-900/50">
          <div class="font-semibold text-gray-900 dark:text-white">{{ t('docs.policy.prohibitedTitle') }}</div>
          <p class="mt-1 text-gray-600 dark:text-dark-300">{{ t('docs.policy.prohibitedDesc') }}</p>
        </div>

        <div class="rounded-xl border border-amber-200/70 bg-white/80 p-3 dark:border-amber-900/50 dark:bg-dark-900/50">
          <div class="font-semibold text-gray-900 dark:text-white">{{ t('docs.policy.tieredTitle') }}</div>
          <ul class="mt-1 space-y-1 text-gray-600 dark:text-dark-300">
            <li>
              •
              {{
                t('docs.policy.tier1Item', {
                  threshold: policySummary.warning_threshold,
                  tier1: formatPolicyMultiplier(policySummary.tier1_multiplier),
                })
              }}
            </li>
            <li>
              •
              {{
                t('docs.policy.warningItem', {
                  threshold: policySummary.warning_threshold,
                })
              }}
            </li>
            <li>
              •
              {{
                t('docs.policy.tier2Item', {
                  threshold: policySummary.warning_threshold,
                  nextCount: policySummary.warning_threshold + 1,
                  tier2: formatPolicyMultiplier(policySummary.tier2_multiplier),
                })
              }}
            </li>
          </ul>
        </div>
      </div>

      <div class="mt-2.5 flex flex-col gap-1.5 text-xs text-amber-900/85 dark:text-amber-200/85 sm:flex-row sm:items-center sm:justify-between">
        <span>
          {{
            t('docs.policy.baseCostNote', {
              textBase: policySummary.text_base_penalty_usd.toFixed(2),
              imageBase: policySummary.image_base_penalty_usd.toFixed(2),
            })
          }}
        </span>
        <span class="font-medium text-emerald-800 dark:text-emerald-300">
          {{ t('docs.policy.normalRefundNote') }}
        </span>
      </div>
    </div>

    <!-- 主分类 Tab -->
    <div class="flex flex-wrap gap-2 border-b border-gray-200 pb-3 dark:border-dark-700">
      <button
        v-for="tab in mainTabs"
        :key="tab.id"
        type="button"
        class="rounded-xl px-3.5 py-2 text-sm font-medium transition-colors"
        :class="
          activeTab === tab.id
            ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
            : 'bg-white text-gray-600 ring-1 ring-gray-200 hover:bg-gray-50 dark:bg-dark-800 dark:text-dark-300 dark:ring-dark-700 dark:hover:bg-dark-700'
        "
        @click="activeTab = tab.id"
      >
        {{ tab.label }}
      </button>
    </div>

    <!-- Tab 1: 快速开始 & Agent -->
    <section v-if="activeTab === 'quickstart'" class="space-y-5">
      <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.quickstart.step1Title') }}</h2>
        <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('docs.quickstart.step1Desc') }}</p>
        <div class="mt-3 overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
          <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
            <span>bash · GET /v1/models</span>
            <button
              type="button"
              class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
              @click="copyText(modelsDiscoverySnippet, 'qs-models')"
            >
              {{ copiedId === 'qs-models' ? t('docs.copied') : t('docs.copyCode') }}
            </button>
          </div>
          <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ modelsDiscoverySnippet }}</pre>
        </div>
      </div>

      <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.quickstart.step2Title') }}</h2>
        <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('docs.quickstart.step2Desc') }}</p>
        <div class="mt-3 overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
          <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
            <span>{{ t('docs.quickstart.agentPromptLabel') }}</span>
            <button
              type="button"
              class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
              @click="copyText(agentPromptText, 'qs-prompt')"
            >
              {{ copiedId === 'qs-prompt' ? t('docs.copied') : t('docs.copyCode') }}
            </button>
          </div>
          <pre class="overflow-x-auto whitespace-pre-wrap p-3.5 font-mono text-xs leading-relaxed">{{ agentPromptText }}</pre>
        </div>
      </div>

      <div class="grid gap-4 lg:grid-cols-2">
        <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('docs.quickstart.codexTitle') }}</h3>
          <div class="mt-3 overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>toml</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(codexConfigSnippet, 'qs-codex')"
              >
                {{ copiedId === 'qs-codex' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ codexConfigSnippet }}</pre>
          </div>
        </div>

        <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('docs.quickstart.claudeCodeTitle') }}</h3>
          <div class="mt-3 overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>bash</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(claudeCodeSnippet, 'qs-claude')"
              >
                {{ copiedId === 'qs-claude' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ claudeCodeSnippet }}</pre>
          </div>
          <div class="mt-4 rounded-xl bg-gray-50 p-3 text-xs leading-relaxed text-gray-600 dark:bg-dark-900/70 dark:text-dark-300">
            <div class="font-semibold text-gray-800 dark:text-white">{{ t('docs.quickstart.toolsTitle') }}</div>
            <p class="mt-1">{{ t('docs.quickstart.toolsDesc') }}</p>
          </div>
        </div>
      </div>
    </section>

    <!-- Tab 2: 视频生成（7 大官方原生协议） -->
    <section v-else-if="activeTab === 'video'" class="space-y-5">
      <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.video.introTitle') }}</h2>
        <p class="mt-1 text-sm leading-relaxed text-gray-600 dark:text-dark-300">{{ t('docs.video.introDesc') }}</p>
        <div class="mt-3 grid gap-2 sm:grid-cols-3">
          <div class="rounded-xl bg-gray-50 px-3 py-2 text-xs font-medium text-gray-700 dark:bg-dark-900/70 dark:text-dark-200">
            {{ t('docs.video.workflowStep1') }}
          </div>
          <div class="rounded-xl bg-gray-50 px-3 py-2 text-xs font-medium text-gray-700 dark:bg-dark-900/70 dark:text-dark-200">
            {{ t('docs.video.workflowStep2') }}
          </div>
          <div class="rounded-xl bg-gray-50 px-3 py-2 text-xs font-medium text-gray-700 dark:bg-dark-900/70 dark:text-dark-200">
            {{ t('docs.video.workflowStep3') }}
          </div>
        </div>
      </div>

      <!-- 免费提交前估价 & 实时费率接口 -->
      <div class="space-y-3 rounded-2xl border border-emerald-200/80 bg-emerald-50/40 p-5 dark:border-emerald-900/50 dark:bg-emerald-950/20">
        <div>
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('docs.video.pricingCardTitle') }}</h3>
          <p class="mt-1 text-xs leading-relaxed text-gray-600 dark:text-dark-300">{{ t('docs.video.pricingCardDesc') }}</p>
        </div>
        <div class="grid gap-3 lg:grid-cols-2">
          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>{{ t('docs.video.estimateEndpointLabel') }} · POST /v1/videos/estimate</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(videoEstimateSnippet, 'vid-estimate')"
              >
                {{ copiedId === 'vid-estimate' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ videoEstimateSnippet }}</pre>
          </div>
          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>{{ t('docs.video.pricingListLabel') }} · GET /v1/videos/pricing</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(videoPricingSnippet, 'vid-pricing')"
              >
                {{ copiedId === 'vid-pricing' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ videoPricingSnippet }}</pre>
          </div>
        </div>
      </div>

      <div class="flex flex-wrap gap-2">
        <button
          v-for="proto in videoProtocols"
          :key="proto.id"
          type="button"
          class="rounded-xl px-3 py-1.5 text-xs font-medium transition-colors"
          :class="
            activeVideoProtocol === proto.id
              ? 'bg-primary-600 text-white shadow-sm'
              : 'bg-white text-gray-700 ring-1 ring-gray-200 hover:bg-gray-50 dark:bg-dark-800 dark:text-dark-200 dark:ring-dark-700 dark:hover:bg-dark-700'
          "
          @click="activeVideoProtocol = proto.id as VideoProtocolKey"
        >
          {{ proto.name }}
        </button>
      </div>

      <div
        v-if="currentVideoProtocol"
        class="space-y-4 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90"
      >
        <div>
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ currentVideoProtocol.name }}</h3>
            <span class="rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-dark-300">
              {{ currentVideoProtocol.vendor }}
            </span>
          </div>
          <p class="mt-1.5 text-sm leading-relaxed text-gray-600 dark:text-dark-300">
            {{ isZh ? currentVideoProtocol.summary_zh : currentVideoProtocol.summary_en }}
          </p>
        </div>

        <div class="grid gap-3 md:grid-cols-2">
          <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-900/70">
            <div class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('docs.video.createEndpoint') }}</div>
            <div class="mt-1.5 flex flex-col gap-1">
              <button
                v-for="ep in currentVideoProtocol.create_paths"
                :key="ep"
                type="button"
                class="rounded bg-white px-2 py-1 text-left font-mono text-xs text-gray-800 ring-1 ring-gray-200/80 hover:ring-primary-400 dark:bg-dark-800 dark:text-dark-100 dark:ring-dark-700"
                @click="copyText(ep, 'ep-' + ep)"
              >
                {{ copiedId === 'ep-' + ep ? `${ep} ✓` : ep }}
              </button>
            </div>
          </div>

          <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-900/70">
            <div class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('docs.video.statusEndpoint') }}</div>
            <div class="mt-1.5 flex flex-col gap-1">
              <button
                v-for="ep in currentVideoProtocol.status_paths"
                :key="ep"
                type="button"
                class="rounded bg-white px-2 py-1 text-left font-mono text-xs text-gray-800 ring-1 ring-gray-200/80 hover:ring-primary-400 dark:bg-dark-800 dark:text-dark-100 dark:ring-dark-700"
                @click="copyText(ep, 'ep-' + ep)"
              >
                {{ copiedId === 'ep-' + ep ? `${ep} ✓` : ep }}
              </button>
            </div>
          </div>
        </div>

        <div>
          <div class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('docs.video.supportedModelsLabel') }}</div>
          <div class="mt-1.5 flex flex-wrap gap-1.5">
            <button
              v-for="m in currentVideoProtocol.example_models"
              :key="m"
              type="button"
              class="rounded-md bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-700 hover:bg-primary-50 hover:text-primary-700 dark:bg-dark-700 dark:text-dark-200 dark:hover:bg-primary-900/30 dark:hover:text-primary-300"
              @click="copyText(m, 'model-' + m)"
            >
              {{ copiedId === 'model-' + m ? `${m} ✓` : m }}
            </button>
          </div>
        </div>

        <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-800 px-3.5 py-2">
            <div class="flex items-center gap-1">
              <button
                v-for="l in codeLangs"
                :key="l.id"
                type="button"
                class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
                :class="activeVideoLang === l.id ? 'bg-gray-800 text-white' : 'text-gray-400 hover:text-gray-200'"
                @click="activeVideoLang = l.id"
              >
                {{ l.label }}
              </button>
            </div>
            <button
              type="button"
              class="rounded px-2.5 py-1 text-xs font-medium text-gray-200 hover:bg-gray-800"
              @click="copyText(currentVideoCode, 'video-code')"
            >
              {{ copiedId === 'video-code' ? t('docs.copied') : t('docs.copyCode') }}
            </button>
          </div>
          <pre class="overflow-x-auto p-4 font-mono text-xs leading-relaxed">{{ currentVideoCode }}</pre>
        </div>
      </div>
    </section>

    <!-- Tab 3: 视频模型全量速查表 -->
    <section v-else-if="activeTab === 'models'" class="space-y-4">
      <div class="space-y-4 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <input
            v-model="modelQuery"
            type="text"
            :placeholder="t('docs.models.searchPlaceholder')"
            class="w-full rounded-xl border border-gray-300 bg-white px-3.5 py-2 text-sm text-gray-900 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-900 dark:text-white sm:max-w-md"
          />
          <span class="text-xs text-gray-500 dark:text-dark-400">
            {{ t('docs.models.countSummary', { shown: filteredVideoModels.length, total: videoModels.length }) }}
          </span>
        </div>

        <div class="rounded-xl border border-emerald-200/70 bg-emerald-50/50 px-3.5 py-2 text-xs leading-relaxed text-emerald-900 dark:border-emerald-900/50 dark:bg-emerald-950/20 dark:text-emerald-200">
          {{ t('docs.models.pricingHintBanner') }}
        </div>

        <div class="flex flex-wrap gap-1.5">
          <button
            type="button"
            class="rounded-lg px-2.5 py-1 text-xs font-medium transition-colors"
            :class="
              selectedProvider === 'ALL'
                ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
                : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-dark-300'
            "
            @click="selectedProvider = 'ALL'"
          >
            {{ t('docs.models.allProviders') }}
          </button>
          <button
            v-for="p in availableProviders"
            :key="p"
            type="button"
            class="rounded-lg px-2.5 py-1 text-xs font-medium transition-colors"
            :class="
              selectedProvider === p
                ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
                : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-dark-300'
            "
            @click="selectedProvider = p"
          >
            {{ p }}
          </button>
        </div>

        <div v-if="catalogLoading" class="py-10 text-center text-sm text-gray-500 dark:text-dark-400">
          {{ t('docs.models.loading') }}
        </div>
        <div v-else-if="catalogError" class="space-y-2 py-8 text-center">
          <p class="text-sm text-red-600 dark:text-red-400">{{ t('docs.models.loadFailed') }}</p>
          <button
            type="button"
            class="rounded-lg bg-primary-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-primary-700"
            @click="emit('retry')"
          >
            {{ t('docs.models.retry') }}
          </button>
        </div>
        <div v-else-if="filteredVideoModels.length === 0" class="py-10 text-center text-sm text-gray-500 dark:text-dark-400">
          {{ t('docs.models.noResults') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-left text-xs dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/60">
              <tr>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colModelId') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colProvider') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colAliases') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colResolutions') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colPricing') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colDuration') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colRatios') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colCapabilities') }}</th>
                <th class="px-3 py-2.5 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.models.colAudio') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
              <tr
                v-for="item in filteredVideoModels"
                :key="item.id"
                class="hover:bg-gray-50/70 dark:hover:bg-dark-700/40"
              >
                <td class="whitespace-nowrap px-3 py-2.5">
                  <button
                    type="button"
                    class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs font-medium text-gray-900 hover:bg-primary-50 hover:text-primary-700 dark:bg-dark-700 dark:text-white dark:hover:bg-primary-900/40"
                    @click="copyText(item.id, 'tbl-' + item.id)"
                  >
                    {{ copiedId === 'tbl-' + item.id ? `${item.id} ✓` : item.id }}
                  </button>
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-gray-700 dark:text-dark-200">
                  <span class="font-medium">{{ item.display_name }}</span>
                  <span class="ml-1.5 text-gray-400">· {{ item.provider }}</span>
                </td>
                <td class="max-w-xs px-3 py-2.5 font-mono text-[11px] text-gray-500 dark:text-dark-400">
                  {{ item.aliases?.length ? item.aliases.slice(0, 4).join(', ') + (item.aliases.length > 4 ? ` (+${item.aliases.length - 4})` : '') : '-' }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 font-mono text-gray-700 dark:text-dark-200">
                  {{ item.resolutions.join(' / ') || item.default_resolution }}
                </td>
                <td class="px-3 py-2.5">
                  <div v-if="formatVideoPricingTiers(item).length" class="flex flex-wrap gap-1">
                    <span
                      v-for="tier in formatVideoPricingTiers(item)"
                      :key="tier.res"
                      class="inline-flex items-center gap-1 whitespace-nowrap rounded bg-emerald-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-200"
                    >
                      <span class="text-emerald-600/80 dark:text-emerald-300/80">{{ tier.res }}</span>
                      <span>${{ tier.price }}/s</span>
                    </span>
                  </div>
                  <span v-else class="whitespace-nowrap font-mono text-[11px] text-gray-400 dark:text-dark-500">
                    {{ t('docs.models.priceByKeyHint') }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-gray-700 dark:text-dark-200">
                  {{ formatDuration(item) }}
                </td>
                <td class="px-3 py-2.5 text-gray-600 dark:text-dark-300">
                  {{ item.ratios.join(', ') || item.default_ratio }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-gray-600 dark:text-dark-300">
                  {{ formatCapabilities(item) }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5">
                  <span
                    class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                    :class="
                      item.supports_audio
                        ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                        : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'
                    "
                  >
                    {{ item.supports_audio ? t('docs.models.audioYes') : t('docs.models.audioNo') }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- Tab 4: 音视频多模态理解 -->
    <section v-else-if="activeTab === 'multimodal'" class="space-y-5">
      <div class="space-y-3 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.multimodal.introTitle') }}</h2>
        <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.introDesc') }}</p>
        <div class="rounded-xl border border-emerald-200 bg-emerald-50/70 px-3.5 py-2.5 text-xs font-medium text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-900/20 dark:text-emerald-200">
          {{ t('docs.multimodal.recommendedBadge') }}
        </div>
        <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('docs.multimodal.visionNote') }}</p>

        <div class="overflow-x-auto pt-1">
          <table class="min-w-full divide-y divide-gray-200 text-left text-xs dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/60">
              <tr>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.colFeature') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.colEndpoint') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.colInput') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.colStream') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.multimodal.itemResponsesAudio') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/responses</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.audioInputDesc') }}</td>
                <td class="px-3 py-2 text-emerald-700 dark:text-emerald-400">{{ t('docs.multimodal.streamSupported') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.multimodal.itemChatAudio') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/chat/completions</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.audioInputDesc') }}</td>
                <td class="px-3 py-2 text-emerald-700 dark:text-emerald-400">{{ t('docs.multimodal.streamSupported') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.multimodal.itemResponsesVideo') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/responses</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.videoInputDesc') }}</td>
                <td class="px-3 py-2 text-emerald-700 dark:text-emerald-400">{{ t('docs.multimodal.streamSupported') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.multimodal.itemChatVideo') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/chat/completions</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.multimodal.videoInputDesc') }}</td>
                <td class="px-3 py-2 text-emerald-700 dark:text-emerald-400">{{ t('docs.multimodal.streamSupported') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="space-y-3 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('docs.multimodal.exampleTitle') }}</h3>
          <div class="rounded-xl border border-emerald-200/70 bg-emerald-50/50 px-3.5 py-2 text-xs leading-relaxed text-emerald-900 dark:border-emerald-900/50 dark:bg-emerald-950/20 dark:text-emerald-200">
          {{ t('docs.models.pricingHintBanner') }}
        </div>

        <div class="flex flex-wrap gap-1.5">
            <button
              v-for="item in multimodalExamples"
              :key="item.id"
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition-colors"
              :class="
                activeMultimodal === item.id
                  ? 'bg-primary-600 text-white'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-dark-300'
              "
              @click="activeMultimodal = item.id"
            >
              {{ item.label }}
            </button>
          </div>
        </div>

        <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
          <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2">
            <div class="flex items-center gap-1">
              <button
                type="button"
                class="rounded-md px-2.5 py-1 text-xs font-medium"
                :class="activeMultimodalLang === 'curl' ? 'bg-gray-800 text-white' : 'text-gray-400 hover:text-gray-200'"
                @click="activeMultimodalLang = 'curl'"
              >
                cURL
              </button>
              <button
                type="button"
                class="rounded-md px-2.5 py-1 text-xs font-medium"
                :class="activeMultimodalLang === 'python' ? 'bg-gray-800 text-white' : 'text-gray-400 hover:text-gray-200'"
                @click="activeMultimodalLang = 'python'"
              >
                Python
              </button>
            </div>
            <button
              type="button"
              class="rounded px-2.5 py-1 text-xs font-medium text-gray-200 hover:bg-gray-800"
              @click="copyText(currentMultimodalCode, 'mm-code')"
            >
              {{ copiedId === 'mm-code' ? t('docs.copied') : t('docs.copyCode') }}
            </button>
          </div>
          <pre class="overflow-x-auto p-4 font-mono text-xs leading-relaxed">{{ currentMultimodalCode }}</pre>
        </div>
      </div>
    </section>

    <!-- Tab 5: 文本与图片生成 -->
    <section v-else class="space-y-5">
      <div class="space-y-4 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <div>
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.textImage.textTitle') }}</h2>
          <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('docs.textImage.textDesc') }}</p>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-left text-xs dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/60">
              <tr>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.textImage.colProtocol') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.textImage.colEndpoint') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.textImage.colAuth') }}</th>
                <th class="px-3 py-2 font-semibold text-gray-600 dark:text-dark-300">{{ t('docs.textImage.colNote') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.textImage.protoResponses') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/responses</td>
                <td class="px-3 py-2 font-mono text-gray-600 dark:text-dark-300">Authorization: Bearer</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.textImage.noteResponses') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.textImage.protoChat') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/chat/completions</td>
                <td class="px-3 py-2 font-mono text-gray-600 dark:text-dark-300">Authorization: Bearer</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.textImage.noteChat') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.textImage.protoAnthropic') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1/messages</td>
                <td class="px-3 py-2 font-mono text-gray-600 dark:text-dark-300">x-api-key / Bearer</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.textImage.noteAnthropic') }}</td>
              </tr>
              <tr>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ t('docs.textImage.protoGemini') }}</td>
                <td class="px-3 py-2 font-mono text-gray-700 dark:text-dark-200">POST /v1beta/models/{model}:generateContent</td>
                <td class="px-3 py-2 font-mono text-gray-600 dark:text-dark-300">x-goog-api-key / Bearer</td>
                <td class="px-3 py-2 text-gray-600 dark:text-dark-300">{{ t('docs.textImage.noteGemini') }}</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="grid gap-4 lg:grid-cols-2">
          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>POST /v1/responses</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(textImageSnippets.responses, 'ti-resp')"
              >
                {{ copiedId === 'ti-resp' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ textImageSnippets.responses }}</pre>
          </div>

          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>POST /v1/chat/completions</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(textImageSnippets.chat, 'ti-chat')"
              >
                {{ copiedId === 'ti-chat' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ textImageSnippets.chat }}</pre>
          </div>
        </div>
      </div>

      <div class="space-y-4 rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800/90">
        <div>
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('docs.textImage.imageTitle') }}</h2>
          <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('docs.textImage.imageDesc') }}</p>
        </div>
        <div class="grid gap-4 lg:grid-cols-2">
          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>POST /v1/images/generations</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(textImageSnippets.images, 'ti-img')"
              >
                {{ copiedId === 'ti-img' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ textImageSnippets.images }}</pre>
          </div>

          <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-950 text-gray-100 dark:border-dark-700">
            <div class="flex items-center justify-between border-b border-gray-800 px-3.5 py-2 text-xs text-gray-400">
              <span>Chat Image Bridge (2K / 4K)</span>
              <button
                type="button"
                class="rounded px-2 py-0.5 text-xs text-gray-200 hover:bg-gray-800"
                @click="copyText(textImageSnippets.imageBridge, 'ti-img-bridge')"
              >
                {{ copiedId === 'ti-img-bridge' ? t('docs.copied') : t('docs.copyCode') }}
              </button>
            </div>
            <pre class="overflow-x-auto p-3.5 font-mono text-xs leading-relaxed">{{ textImageSnippets.imageBridge }}</pre>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import {
  getAgentDocsMarkdown,
  type DocsCatalogResponse,
  type DocsPolicySummary,
  type DocsVideoModelItem,
  type DocsVideoProtocolItem,
} from '@/api/docs'
import {
  buildAgentOnboardingPrompt,
  buildClaudeCodeSnippet,
  buildCodexConfigSnippet,
  buildModelsDiscoverySnippet,
  buildMultimodalSnippet,
  buildTextAndImageSnippets,
  buildVideoProtocolSnippet,
  type DocsCodeLang,
  type MultimodalExampleKey,
  type VideoProtocolKey,
} from '@/utils/docsSnippets'

const props = defineProps<{
  catalog: DocsCatalogResponse | null
  catalogLoading: boolean
  catalogError: boolean
}>()

const emit = defineEmits<{
  (e: 'retry'): void
}>()

const { t, locale } = useI18n()
const appStore = useAppStore()
const isZh = computed(() => String(locale.value || '').toLowerCase().startsWith('zh'))

const cachedAgentMarkdown = ref('')
const previewApiKey = ref('')
const showPreviewKey = ref(false)
const copiedId = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | null = null

onBeforeUnmount(() => {
  if (copiedTimer) clearTimeout(copiedTimer)
})

const baseUrl = computed(() => {
  if (props.catalog?.base_url) return props.catalog.base_url
  if (typeof window !== 'undefined' && window.location?.origin) return window.location.origin
  return 'https://dumisy.cn'
})
const llmsTxtUrl = computed(() => `${baseUrl.value}/llms.txt`)
const downloadMarkdownUrl = computed(() => `${baseUrl.value}/api/v1/docs/agent.md?download=1`)

const policySummary = computed<DocsPolicySummary>(() => ({
  enabled: props.catalog?.content_policy?.enabled ?? true,
  warning_threshold: props.catalog?.content_policy?.warning_threshold ?? 3,
  tier1_multiplier: props.catalog?.content_policy?.tier1_multiplier ?? 2,
  tier2_multiplier: props.catalog?.content_policy?.tier2_multiplier ?? 4,
  text_base_penalty_usd: props.catalog?.content_policy?.text_base_penalty_usd ?? 0.1,
  image_base_penalty_usd: props.catalog?.content_policy?.image_base_penalty_usd ?? 0.2,
  video_base_penalty_usd: props.catalog?.content_policy?.video_base_penalty_usd ?? 0.5,
  non_refundable: props.catalog?.content_policy?.non_refundable ?? true,
}))

function formatPolicyMultiplier(v: number): string {
  return Number.isInteger(v) ? `${v}x` : `${Number(v.toFixed(2))}x`
}

function markCopied(id: string) {
  copiedId.value = id
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => {
    if (copiedId.value === id) copiedId.value = ''
  }, 1800)
}

async function copyText(text: string, id: string) {
  try {
    await navigator.clipboard.writeText(text)
    markCopied(id)
  } catch {
    appStore.showError(t('docs.copyFailed'))
  }
}

async function copyFullAgentGuide() {
  try {
    let md = cachedAgentMarkdown.value
    if (!md) {
      md = await getAgentDocsMarkdown()
      cachedAgentMarkdown.value = md
    }
    const header = buildAgentOnboardingPrompt(baseUrl.value, previewApiKey.value, isZh.value, {
      enabled: policySummary.value.enabled,
      warningThreshold: policySummary.value.warning_threshold,
      tier1Multiplier: policySummary.value.tier1_multiplier,
      tier2Multiplier: policySummary.value.tier2_multiplier,
    })
    await navigator.clipboard.writeText(`${header}\n\n---\n\n${md}`)
    markCopied('agent-full')
  } catch {
    await copyText(agentPromptText.value, 'agent-full')
  }
}

type MainTabId = 'quickstart' | 'video' | 'models' | 'multimodal' | 'textImage'
const activeTab = ref<MainTabId>('video')
const mainTabs = computed(() => [
  { id: 'quickstart' as const, label: t('docs.tabs.quickstart') },
  { id: 'video' as const, label: t('docs.tabs.video') },
  { id: 'models' as const, label: t('docs.tabs.models') },
  { id: 'multimodal' as const, label: t('docs.tabs.multimodal') },
  { id: 'textImage' as const, label: t('docs.tabs.textImage') },
])

const fallbackProtocols: DocsVideoProtocolItem[] = [
  {
    id: 'dashscope',
    name: 'HappyWan / Wan (阿里云百炼 DashScope)',
    vendor: 'Alibaba',
    create_paths: ['POST /api/v1/services/aigc/video-generation/video-synthesis', 'POST /api/v1/videos/tasks'],
    status_paths: ['GET /api/v1/tasks/{task_id}', 'GET /api/v1/videos/tasks/{task_id}'],
    example_models: ['happywan', 'happywan_prime', 'wan_3_0', 'wan_2_6', 'happyhorse_1_0'],
    summary_zh: '完整兼容阿里云百炼 DashScope / HappyWan 嵌套报文，返回 output.task_id / output.task_status / output.video_url。',
    summary_en: 'Native Alibaba DashScope / HappyWan payload format returning output.task_id / output.task_status / output.video_url.',
  },
  {
    id: 'ark',
    name: 'Seedance (火山引擎方舟 Ark)',
    vendor: 'ByteDance',
    create_paths: ['POST /api/v3/contents/generations/tasks'],
    status_paths: ['GET /api/v3/contents/generations/tasks/{task_id}'],
    example_models: ['seedance-2-5', 'seedance-2-5-flash', 'seedance-2', 'doubao-seedance-2-5'],
    summary_zh: '完整兼容火山方舟 Ark content[] 数组及 --rs / --rt / --dur 后缀参数。',
    summary_en: 'Native Volcengine Ark content[] format and CLI suffix flags (--rs / --rt / --dur).',
  },
  {
    id: 'kling',
    name: 'Kling AI (快手可灵官方)',
    vendor: 'Kling AI',
    create_paths: ['POST /v1/videos/text2video', 'POST /v1/videos/image2video', 'POST /v1/videos/multi-image2video', 'POST /v1/videos/omni-video'],
    status_paths: ['GET /v1/videos/image2video/{task_id}'],
    example_models: ['kling_4', 'kling_4_flash', 'kling_3_0_pro', 'kling-v4', 'kling-v3'],
    summary_zh: '完整兼容可灵 model_name、纯 Base64 图片与 <<<image_1>>> 引用。',
    summary_en: 'Native Kling model_name, raw Base64 images, and <<<image_1>>> references.',
  },
  {
    id: 'minimax',
    name: 'MiniMax Hailuo (海螺官方)',
    vendor: 'MiniMax',
    create_paths: ['POST /v1/video_generation'],
    status_paths: ['GET /v1/query/video_generation?task_id={task_id}'],
    example_models: ['minimax_hailuo_3_0', 'MiniMax-Hailuo-3.0', 'minimax_h3_max'],
    summary_zh: '完整兼容海螺 video_generation / query/video_generation / files/retrieve。',
    summary_en: 'Native MiniMax Hailuo video_generation, query, and files/retrieve endpoints.',
  },
  {
    id: 'veo',
    name: 'Google Veo (LRO 官方)',
    vendor: 'Google',
    create_paths: ['POST /v1beta/models/{model}:predictLongRunning'],
    status_paths: ['GET /v1beta/operations/{task_id}'],
    example_models: ['veo3_1', 'veo-3.1-generate-preview', 'gemini_omni_1_2_flash'],
    summary_zh: '完整兼容 Google Veo LRO instances + parameters 请求与 operations 轮询。',
    summary_en: 'Native Google Veo LRO instances + parameters request and operations polling.',
  },
  {
    id: 'ltx',
    name: 'Lightricks LTX (官方)',
    vendor: 'Lightricks',
    create_paths: ['POST /v1/text-to-video', 'POST /v1/image-to-video'],
    status_paths: ['GET /v1/tasks/{task_id}'],
    example_models: ['ltx_2_5_pro', 'ltx_2_5_fast', 'ltx-video-2.5-pro'],
    summary_zh: '完整兼容 LTX 像素分辨率（如 1920x1080）与 fps/generate_audio 参数。',
    summary_en: 'Native LTX pixel resolution (e.g. 1920x1080) with fps and generate_audio.',
  },
  {
    id: 'openai_runway',
    name: 'Runway & OpenAI / xAI 统一接口',
    vendor: 'Runway / OpenAI / xAI',
    create_paths: ['POST /v1/videos', 'POST /v1/text_to_video', 'POST /v1/image_to_video'],
    status_paths: ['GET /v1/videos/{task_id}', 'GET /v1/videos/{task_id}/content'],
    example_models: ['gen4.5', 'seedance-2-5', 'happywan', 'xai_video_generation_1_5', 'flux_3_video'],
    summary_zh: '统一接口覆盖全部 41 个视频模型，支持直接下载二进制 MP4。',
    summary_en: 'Unified endpoint across all 41 video models with direct binary MP4 download.',
  },
]

const videoProtocols = computed<DocsVideoProtocolItem[]>(() =>
  props.catalog?.video_protocols?.length ? props.catalog.video_protocols : fallbackProtocols
)
const activeVideoProtocol = ref<VideoProtocolKey>('dashscope')
const activeVideoLang = ref<DocsCodeLang>('curl')
const codeLangs = computed(() => [
  { id: 'curl' as const, label: t('docs.video.langCurl') },
  { id: 'python' as const, label: t('docs.video.langPython') },
  { id: 'node' as const, label: t('docs.video.langNode') },
])

const currentVideoProtocol = computed(
  () => videoProtocols.value.find((p) => p.id === activeVideoProtocol.value) || videoProtocols.value[0]
)
const currentVideoCode = computed(() =>
  buildVideoProtocolSnippet(activeVideoProtocol.value, activeVideoLang.value, baseUrl.value, previewApiKey.value)
)

const videoModels = computed<DocsVideoModelItem[]>(() => props.catalog?.video_models || [])
const modelQuery = ref('')
const selectedProvider = ref('ALL')
const availableProviders = computed(() => {
  const set = new Set<string>()
  for (const m of videoModels.value) {
    if (m.provider) set.add(m.provider)
  }
  return Array.from(set)
})

const filteredVideoModels = computed(() => {
  const q = modelQuery.value.trim().toLowerCase()
  return videoModels.value.filter((m) => {
    if (selectedProvider.value !== 'ALL' && m.provider !== selectedProvider.value) {
      return false
    }
    if (!q) return true
    if (m.id.toLowerCase().includes(q)) return true
    if (m.display_name.toLowerCase().includes(q)) return true
    if (m.provider.toLowerCase().includes(q)) return true
    if (m.aliases?.some((a) => a.toLowerCase().includes(q))) return true
    return false
  })
})

function formatDuration(m: DocsVideoModelItem): string {
  if (m.allowed_durations?.length) return m.allowed_durations.join(' / ')
  if (m.min_duration === m.max_duration) return String(m.min_duration)
  return `${m.min_duration}-${m.max_duration} (${m.default_duration})`
}

function formatCapabilities(m: DocsVideoModelItem): string {
  const parts: string[] = []
  if (m.supports_text_to_video) parts.push('T2V')
  if (m.supports_image_to_video) parts.push('I2V')
  if (m.supports_end_frame) parts.push(isZh.value ? '首尾帧' : 'EndFrame')
  if (m.max_image_references > 0) parts.push(isZh.value ? `多图≤${m.max_image_references}` : `Refs≤${m.max_image_references}`)
  return parts.join(' · ')
}

function formatVideoPricingTiers(m: DocsVideoModelItem): { res: string; price: string }[] {
  const prices = m.pricing_usd_per_second
  if (!prices) return []
  const order = m.resolutions?.length ? m.resolutions : Object.keys(prices)
  const out: { res: string; price: string }[] = []
  for (const res of order) {
    const val = prices[res]
    if (typeof val === 'number' && Number.isFinite(val) && val >= 0) {
      const formatted = val.toFixed(6).replace(/0+$/, '').replace(/\.$/, '.00')
      const [intPart, decPart = ''] = formatted.split('.')
      const padded = decPart.length < 2 ? `${intPart}.${decPart.padEnd(2, '0')}` : formatted
      out.push({ res, price: padded })
    }
  }
  return out
}

const effectiveKeyPlaceholder = computed(() => previewApiKey.value.trim() || 'YOUR_API_KEY')
const videoEstimateSnippet = computed(() =>
  `curl -sS -X POST "${baseUrl.value}/v1/videos/estimate" \\\n  -H "Authorization: Bearer ${effectiveKeyPlaceholder.value}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"seedance-2-5","resolution":"480p","duration":8,"ratio":"16:9"}'`
)
const videoPricingSnippet = computed(() =>
  `curl -sS "${baseUrl.value}/v1/videos/pricing" \\\n  -H "Authorization: Bearer ${effectiveKeyPlaceholder.value}"`
)

const activeMultimodal = ref<MultimodalExampleKey>('responses_audio')
const activeMultimodalLang = ref<'curl' | 'python'>('curl')
const multimodalExamples = computed(() => [
  { id: 'responses_audio' as const, label: t('docs.multimodal.itemResponsesAudio') },
  { id: 'chat_audio' as const, label: t('docs.multimodal.itemChatAudio') },
  { id: 'responses_video' as const, label: t('docs.multimodal.itemResponsesVideo') },
  { id: 'chat_video' as const, label: t('docs.multimodal.itemChatVideo') },
])
const currentMultimodalCode = computed(() =>
  buildMultimodalSnippet(activeMultimodal.value, activeMultimodalLang.value, baseUrl.value, previewApiKey.value)
)

const modelsDiscoverySnippet = computed(() => buildModelsDiscoverySnippet(baseUrl.value, previewApiKey.value))
const agentPromptText = computed(() =>
  buildAgentOnboardingPrompt(baseUrl.value, previewApiKey.value, isZh.value, {
    enabled: policySummary.value.enabled,
    warningThreshold: policySummary.value.warning_threshold,
    tier1Multiplier: policySummary.value.tier1_multiplier,
    tier2Multiplier: policySummary.value.tier2_multiplier,
  })
)
const codexConfigSnippet = computed(() => buildCodexConfigSnippet(baseUrl.value))
const claudeCodeSnippet = computed(() => buildClaudeCodeSnippet(baseUrl.value, previewApiKey.value))
const textImageSnippets = computed(() => buildTextAndImageSnippets(baseUrl.value, previewApiKey.value))
</script>
