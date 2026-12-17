<template>
  <div class="space-y-4">
    <!-- Auth Card: Password Login + Google/Apple/SSO Session Import -->
    <div
      class="rounded-xl border border-primary-200/80 bg-primary-50/40 p-4 dark:border-primary-800/60 dark:bg-primary-950/20"
    >
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ text.authCardTitle }}
          </h4>
          <p class="mt-0.5 text-xs text-gray-600 dark:text-gray-400">
            {{ text.authCardHint }}
          </p>
        </div>

        <!-- Mode Tabs -->
        <div
          class="inline-flex rounded-lg border border-gray-200 bg-white/80 p-0.5 text-xs dark:border-dark-600 dark:bg-dark-800"
        >
          <button
            type="button"
            data-testid="runway-tab-password"
            class="rounded-md px-2.5 py-1 font-medium transition-colors"
            :class="
              authTab === 'password'
                ? 'bg-primary-600 text-white shadow-sm'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
            "
            @click="authTab = 'password'"
          >
            {{ text.tabPassword }}
          </button>
          <button
            type="button"
            data-testid="runway-tab-sso"
            class="rounded-md px-2.5 py-1 font-medium transition-colors"
            :class="
              authTab === 'sso'
                ? 'bg-primary-600 text-white shadow-sm'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
            "
            @click="authTab = 'sso'"
          >
            {{ text.tabSSO }}
          </button>
        </div>
      </div>

      <!-- Proxy reminder banner so admins do not accidentally log in via direct server IP -->
      <div
        class="mt-2.5 flex flex-wrap items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[11px]"
        :class="
          proxyId && proxyId > 0
            ? 'border border-emerald-200/80 bg-emerald-50/70 text-emerald-800 dark:border-emerald-900/50 dark:bg-emerald-950/30 dark:text-emerald-300'
            : 'border border-amber-200/80 bg-amber-50/70 text-amber-800 dark:border-amber-900/50 dark:bg-amber-950/30 dark:text-amber-300'
        "
        data-testid="runway-proxy-banner"
      >
        <span class="font-medium">
          {{ proxyId && proxyId > 0 ? text.proxyActivePrefix : text.proxyDirectWarning }}
        </span>
        <span v-if="proxyId && proxyId > 0" class="font-mono">
          {{ proxyName || `#${proxyId}` }}
        </span>
      </div>

      <!-- Tab 1: Email / Username + Password -->
      <div v-show="authTab === 'password'" class="mt-3">
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label text-xs" for="runway-login-identifier">
              {{ text.identifierLabel }}
            </label>
            <input
              id="runway-login-identifier"
              v-model="loginIdentifier"
              type="text"
              autocomplete="off"
              :placeholder="text.identifierPlaceholder"
              class="input text-sm"
              :disabled="loggingIn || inspecting"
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
              autocomplete="new-password"
              :placeholder="text.passwordPlaceholder"
              class="input text-sm"
              :disabled="loggingIn || inspecting"
              @keydown.enter.prevent="handleRunwayLogin"
            />
          </div>
        </div>

        <div class="mt-3 flex flex-wrap items-center gap-3">
          <button
            type="button"
            class="btn btn-primary btn-sm"
            data-testid="runway-login-submit"
            :disabled="loggingIn || inspecting || !loginIdentifier.trim() || !loginPassword"
            @click="handleRunwayLogin"
          >
            {{ loggingIn ? text.loggingIn : text.loginButton }}
          </button>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ editing ? text.editReloginNotice : text.passwordSecurityNote }}
          </span>
        </div>
      </div>

      <!-- Tab 2: Google / Apple / SSO Auto-Sync via Userscript (no manual copy/paste) -->
      <div v-show="authTab === 'sso'" class="mt-3 space-y-3" data-testid="runway-sso-panel">
        <!-- Userscript Helper Status Card -->
        <div
          data-testid="runway-helper-status-card"
          class="rounded-lg border p-3 text-xs"
          :class="
            helperDetected && !helperOutdated
              ? 'border-emerald-200 bg-emerald-50/75 text-emerald-900 dark:border-emerald-800/60 dark:bg-emerald-950/30 dark:text-emerald-200'
              : helperOutdated
                ? 'border-amber-300 bg-amber-50/85 text-amber-900 dark:border-amber-700/70 dark:bg-amber-950/30 dark:text-amber-200'
                : 'border-primary-200/80 bg-white/85 text-gray-700 dark:border-dark-600 dark:bg-dark-900/60 dark:text-gray-200'
          "
        >
          <div v-if="helperDetected && !helperOutdated" class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2 font-medium">
              <span class="inline-flex h-4 w-4 items-center justify-center rounded-full bg-emerald-600 text-[10px] text-white">
                ✓
              </span>
              <span>{{ text.helperReadyTitle(helperVersion) }}</span>
              <span
                v-if="helperHasCachedToken"
                class="rounded bg-emerald-100 px-1.5 py-0.5 font-mono text-[11px] text-emerald-800 dark:bg-emerald-900/50 dark:text-emerald-200"
              >
                {{ helperCachedEmail ? text.cachedSessionBadge(helperCachedEmail) : text.cachedSessionReady }}
              </span>
            </div>
            <div class="flex items-center gap-2.5">
              <button
                type="button"
                data-testid="runway-copy-userscript"
                class="text-[11px] font-medium text-emerald-700 hover:underline dark:text-emerald-300"
                @click="copyUserscriptSource"
              >
                {{ copiedUserscript ? text.copiedUserscript : text.copyUserscriptShort }}
              </button>
              <a
                :href="userscriptInstallUrl"
                target="_blank"
                rel="noopener"
                data-testid="runway-install-userscript"
                class="text-[11px] font-medium text-emerald-700 hover:underline dark:text-emerald-300"
              >
                {{ text.reinstallUserscript }}
              </a>
            </div>
          </div>

          <div v-else-if="helperOutdated" class="space-y-2">
            <div class="font-semibold">
              {{ text.helperOutdatedTitle(helperVersion) }}
            </div>
            <p class="text-[11px] opacity-90">
              {{ text.helperOutdatedHint }}
            </p>
            <div class="flex flex-wrap items-center gap-2">
              <a
                :href="userscriptInstallUrl"
                target="_blank"
                rel="noopener"
                data-testid="runway-install-userscript"
                class="inline-flex items-center gap-1 rounded-md bg-amber-600 px-3 py-1 text-xs font-semibold text-white hover:bg-amber-700"
              >
                {{ text.upgradeUserscriptButton }} ↗
              </a>
              <button
                type="button"
                data-testid="runway-copy-userscript"
                class="rounded-md border border-amber-400 bg-white px-2.5 py-1 text-[11px] font-medium text-amber-900 hover:bg-amber-100 dark:border-amber-700 dark:bg-dark-800 dark:text-amber-200"
                @click="copyUserscriptSource"
              >
                {{ copiedUserscript ? text.copiedUserscript : text.copyUserscriptButton }}
              </button>
            </div>
            <p v-if="helperRecheckNotice" class="text-[11px]">
              {{ helperRecheckNotice }}
            </p>
          </div>

          <div v-else class="space-y-2">
            <div class="font-medium text-gray-900 dark:text-white">
              {{ text.helperInstallTitle }}
            </div>
            <p class="text-[11px] text-gray-600 dark:text-gray-400">
              {{ text.helperInstallHint }}
            </p>
            <div class="flex flex-wrap items-center gap-2 pt-0.5">
              <a
                :href="userscriptInstallUrl"
                target="_blank"
                rel="noopener"
                data-testid="runway-install-userscript"
                class="inline-flex items-center gap-1 rounded-md border border-emerald-500 bg-emerald-600 px-3 py-1 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-emerald-700"
              >
                {{ text.installUserscriptButton }} ↗
              </a>
              <button
                type="button"
                data-testid="runway-copy-userscript"
                class="rounded-md border border-emerald-300 bg-emerald-50 px-2.5 py-1 text-[11px] font-medium text-emerald-800 hover:bg-emerald-100 dark:border-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-200 dark:hover:bg-emerald-900/50"
                @click="copyUserscriptSource"
              >
                {{ copiedUserscript ? text.copiedUserscript : text.copyUserscriptButton }}
              </button>
              <button
                type="button"
                data-testid="runway-helper-recheck"
                class="rounded-md border border-gray-300 bg-white px-2.5 py-1 text-[11px] font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-500 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
                @click="recheckUserscriptHelper"
              >
                {{ text.recheckHelperButton }}
              </button>
              <a
                href="https://www.tampermonkey.net/"
                target="_blank"
                rel="noopener noreferrer"
                class="text-[11px] text-primary-600 hover:underline dark:text-primary-400"
              >
                {{ text.getTampermonkeyLink }} ↗
              </a>
            </div>
            <p class="text-[11px] text-gray-500 dark:text-gray-400">
              {{ text.edgeMv3Tip }}
            </p>
            <p v-if="helperRecheckNotice" class="text-[11px] text-amber-700 dark:text-amber-300">
              {{ helperRecheckNotice }}
            </p>
          </div>
        </div>

        <!-- Primary One-Click Official Login Action -->
        <div class="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            data-testid="runway-open-official-login"
            class="btn btn-primary btn-sm"
            :disabled="inspecting || loggingIn"
            @click="openOfficialRunwayLogin"
          >
            {{ inspecting ? text.inspecting : text.openRunwayLoginAuto }} ↗
          </button>
          <button
            v-if="helperDetected && !helperOutdated"
            type="button"
            data-testid="runway-pull-cached-token"
            class="btn btn-secondary btn-sm"
            :disabled="inspecting || loggingIn"
            @click="pullCachedRunwayToken"
          >
            {{ text.pullCachedSessionButton }}
          </button>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ text.ssoAutoFlowHint }}
          </span>
        </div>

        <!-- Live Waiting Indicator while user signs in on Runway official page -->
        <div
          v-if="awaitingOfficialLogin && !inspecting"
          data-testid="runway-awaiting-sync-banner"
          class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-blue-200 bg-blue-50/80 px-3 py-2 text-xs text-blue-800 dark:border-blue-800/60 dark:bg-blue-950/30 dark:text-blue-200"
        >
          <div class="flex items-center gap-2">
            <span class="inline-block h-2 w-2 animate-pulse rounded-full bg-blue-500"></span>
            <span>{{ helperDetected ? text.awaitingAutoSyncWithHelper : text.awaitingAutoSyncNoHelper }}</span>
          </div>
          <button
            type="button"
            class="text-[11px] font-medium text-blue-700 hover:underline dark:text-blue-300"
            @click="cancelOfficialRunwayLogin"
          >
            {{ text.cancelWaiting }}
          </button>
        </div>

        <!-- Collapsed Manual / Bookmarklet Fallback (hidden by default so UI stays clean) -->
        <div class="border-t border-gray-200/70 pt-2 dark:border-dark-700/70">
          <button
            type="button"
            data-testid="runway-sso-manual-toggle"
            class="inline-flex items-center gap-1 text-[11px] font-medium text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200"
            @click="showManualFallback = !showManualFallback"
          >
            <span>{{ showManualFallback ? text.hideManualFallback : text.showManualFallback }}</span>
            <span>{{ showManualFallback ? '▴' : '▾' }}</span>
          </button>

          <div
            v-if="showManualFallback"
            data-testid="runway-sso-manual-panel"
            class="mt-2.5 space-y-2.5 rounded-lg border border-gray-200/80 bg-white/75 p-3 text-xs dark:border-dark-600 dark:bg-dark-900/50"
          >
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-gray-700 dark:text-gray-200">{{ text.ssoStep2 }}</span>
              <a
                :href="bookmarkletHref"
                draggable="true"
                data-testid="runway-sso-bookmarklet"
                class="inline-flex cursor-grab items-center gap-1 rounded-md border border-emerald-400 bg-emerald-50 px-2.5 py-0.5 text-xs font-semibold text-emerald-800 shadow-sm hover:bg-emerald-100 active:cursor-grabbing dark:border-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-200"
                :title="text.bookmarkletTitle"
                @click.prevent="handleBookmarkletClick"
              >
                ★ {{ text.bookmarkletLabel }}
              </a>
              <button
                type="button"
                class="text-[11px] text-primary-600 hover:underline dark:text-primary-400"
                data-testid="runway-sso-fallback-toggle"
                @click="showConsoleHelper = !showConsoleHelper"
              >
                {{ showConsoleHelper ? text.hideFallbackHelper : text.showFallbackHelper }}
              </button>
            </div>

            <div
              v-if="showConsoleHelper"
              class="space-y-1.5 rounded-md border border-gray-200 bg-gray-50 p-2.5 text-[11px] text-gray-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300"
            >
              <p>{{ text.fallbackCurlHint }}</p>
              <div class="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  data-testid="runway-copy-console-script"
                  class="rounded border border-gray-300 bg-white px-2 py-0.5 text-[11px] font-medium text-gray-700 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
                  @click="copyConsoleSnippet"
                >
                  {{ copiedScript ? text.copied : text.copyConsoleScript }}
                </button>
                <span class="text-gray-500 dark:text-gray-400">{{ text.consoleScriptHint }}</span>
              </div>
            </div>

            <p v-if="bookmarkletNotice" class="text-[11px] text-amber-700 dark:text-amber-300">
              {{ bookmarkletNotice }}
            </p>

            <div>
              <label class="input-label text-xs" for="runway-sso-input">
                {{ text.ssoStep3Label }}
              </label>
              <textarea
                id="runway-sso-input"
                v-model="ssoRawInput"
                data-testid="runway-sso-input"
                rows="3"
                autocomplete="off"
                spellcheck="false"
                :placeholder="text.ssoInputPlaceholder"
                class="input font-mono text-xs"
                :disabled="inspecting || loggingIn"
              ></textarea>
            </div>

            <div class="flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                class="btn btn-primary btn-sm"
                data-testid="runway-sso-inspect"
                :disabled="inspecting || loggingIn || !ssoRawInput.trim()"
                @click="handleInspectRawInput(ssoRawInput)"
              >
                {{ inspecting ? text.inspecting : text.ssoInspectButton }}
              </button>
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                data-testid="runway-sso-paste-inspect"
                :disabled="inspecting || loggingIn"
                @click="handlePasteAndInspect"
              >
                {{ text.pasteAndInspectButton }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <p
        v-if="loginError"
        data-testid="runway-login-error"
        class="mt-2.5 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300"
      >
        {{ loginError }}
      </p>
    </div>

    <!-- Persistent Workspace, Plan & Credits Panel (always visible so info is never mysteriously missing) -->
    <div
      data-testid="runway-workspace-panel"
      class="rounded-xl border border-gray-200 bg-white/80 p-4 dark:border-dark-700 dark:bg-dark-800/50"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ text.workspacePanelTitle }}
          </h4>
          <span
            v-if="displayEmailOrUser"
            class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300"
          >
            {{ displayEmailOrUser }}
          </span>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="editing && accountId"
            type="button"
            data-testid="runway-account-refresh"
            class="rounded-md border border-primary-300 bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 hover:bg-primary-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-primary-700 dark:bg-primary-950/50 dark:text-primary-300 dark:hover:bg-primary-900/50"
            :disabled="refreshingAccount || inspecting || loggingIn"
            @click="handleRefreshStoredAccount"
          >
            {{ refreshingAccount ? text.refreshing : text.refreshStoredAccount }}
          </button>
          <button
            v-if="token.trim()"
            type="button"
            data-testid="runway-token-inspect"
            class="rounded-md border border-gray-300 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
            :disabled="inspecting || loggingIn || refreshingAccount"
            @click="handleInspectRawInput(token)"
          >
            {{ inspecting ? text.inspecting : text.inspectCurrentToken }}
          </button>
        </div>
      </div>

      <!-- Success status banner after live login/inspect -->
      <div
        v-if="loginResult"
        data-testid="runway-login-success"
        class="mt-2.5 space-y-1.5 rounded-lg border border-emerald-200 bg-emerald-50/80 p-2.5 text-xs text-emerald-900 dark:border-emerald-900/60 dark:bg-emerald-950/30 dark:text-emerald-200"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 font-medium">
          <span>{{ lastActionSuccessText }}</span>
          <span v-if="expiresAtLabel" class="font-mono text-[11px] opacity-90">
            {{ text.expiresAtPrefix }}: {{ expiresAtLabel }}
          </span>
        </div>
        <div v-if="selectedWorkspace" class="text-[11px] opacity-90">
          {{ formatWorkspaceOption(selectedWorkspace) }}
        </div>
      </div>

      <!-- Summary Cards: Active Workspace, Plan, Credits, Token Expiry -->
      <div
        v-if="hasDisplayableMetadata"
        data-testid="runway-metadata-summary"
        class="mt-3 grid grid-cols-1 gap-2.5 sm:grid-cols-3"
      >
        <div class="rounded-lg border border-gray-200/80 bg-gray-50/80 p-2.5 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ text.summaryWorkspace }}</div>
          <div class="mt-0.5 truncate text-xs font-semibold text-gray-900 dark:text-white" :title="activeSummary.workspaceLabel">
            {{ activeSummary.workspaceLabel || '-' }}
          </div>
          <div v-if="activeSummary.teamId" class="mt-0.5 truncate font-mono text-[11px] text-gray-500 dark:text-gray-400">
            ID: {{ activeSummary.teamId }}
          </div>
        </div>

        <div class="rounded-lg border border-gray-200/80 bg-gray-50/80 p-2.5 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ text.summaryPlan }}</div>
          <div class="mt-0.5 truncate text-xs font-semibold text-gray-900 dark:text-white">
            {{ activeSummary.plan || text.planUnknown }}
          </div>
          <div v-if="activeSummary.planExpirationLabel" class="mt-0.5 truncate text-[11px] text-gray-500 dark:text-gray-400">
            {{ text.planExpiresPrefix }}: {{ activeSummary.planExpirationLabel }}
          </div>
        </div>

        <div class="rounded-lg border border-gray-200/80 bg-gray-50/80 p-2.5 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
            <span>{{ text.summaryCredits }}</span>
            <span
              v-if="expiresAtLabel"
              class="font-mono text-[10px]"
              :class="tokenExpiryToneClass"
            >
              {{ tokenExpired ? text.tokenExpiredBadge : expiresAtShortLabel }}
            </span>
          </div>
          <div class="mt-0.5 text-xs font-semibold text-gray-900 dark:text-white">
            {{ activeSummary.creditsLabel }}
          </div>
          <div
            v-if="activeSummary.creditsPercent !== null"
            class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700"
          >
            <div
              class="h-full rounded-full transition-all"
              :class="activeSummary.creditsPercent <= 15 ? 'bg-amber-500' : 'bg-emerald-500'"
              :style="{ width: `${activeSummary.creditsPercent}%` }"
            ></div>
          </div>
        </div>
      </div>

      <!-- Empty state when no workspace/plan/credits loaded yet -->
      <p
        v-else
        data-testid="runway-metadata-empty"
        class="mt-2.5 rounded-lg border border-dashed border-gray-200 bg-gray-50/60 px-3 py-2.5 text-xs text-gray-500 dark:border-dark-600 dark:bg-dark-900/30 dark:text-gray-400"
      >
        {{ editing ? text.emptyMetadataEditing : text.emptyMetadataCreating }}
      </p>

      <!-- Unsettled tasks lock warning (edit mode) -->
      <p
        v-if="editing && unsettledTaskCount > 0"
        data-testid="runway-unsettled-warning"
        class="mt-2.5 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-900/60 dark:bg-amber-950/30 dark:text-amber-200"
      >
        {{ text.unsettledTasksLock(unsettledTaskCount) }}
      </p>

      <!-- Workspace changed warning in edit mode -->
      <p
        v-if="editing && isWorkspaceChangedFromOriginal"
        data-testid="runway-workspace-changed-warning"
        class="mt-2.5 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-900/60 dark:bg-amber-950/30 dark:text-amber-200"
      >
        {{ text.workspaceChangedWarning }}
      </p>

      <!-- Upstream warnings (never silently hide partial failures) -->
      <div
        v-if="inspectWarnings.length > 0"
        data-testid="runway-inspect-warnings"
        class="mt-2.5 space-y-1 rounded-lg border border-amber-200 bg-amber-50/80 px-3 py-2 text-xs text-amber-800 dark:border-amber-900/60 dark:bg-amber-950/30 dark:text-amber-200"
      >
        <p v-for="(warn, idx) in inspectWarnings" :key="idx">⚠ {{ warn }}</p>
      </div>

      <!-- Duplicate workspace conflict alert -->
      <p
        v-if="selectedWorkspaceConflict"
        data-testid="runway-workspace-conflict"
        class="mt-2.5 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300"
      >
        {{ text.workspaceBoundConflict(selectedWorkspaceConflict) }}
      </p>

      <!-- Multi-workspace visual picker (also keeps native <select> accessible if >1 teams) -->
      <div v-if="discoveredTeams.length > 0" class="mt-3 space-y-2" data-testid="runway-workspace-list">
        <div class="flex items-center justify-between text-xs font-medium text-gray-700 dark:text-gray-200">
          <span>{{ text.availableWorkspaces }} ({{ discoveredTeams.length }})</span>
          <span v-if="discoveredTeams.length > 1" class="text-[11px] font-normal text-gray-500 dark:text-gray-400">
            {{ text.multiWorkspaceHint }}
          </span>
        </div>

        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <button
            v-for="ws in discoveredTeams"
            :key="ws.id"
            type="button"
            :data-testid="`runway-workspace-option-${ws.id}`"
            :disabled="isWorkspaceBoundByOther(ws) || (editing && unsettledTaskCount > 0 && ws.id !== originalTeamId)"
            class="flex flex-col rounded-lg border p-2.5 text-left text-xs transition-colors disabled:cursor-not-allowed disabled:opacity-60"
            :class="
              activeTeamId === ws.id
                ? 'border-primary-500 bg-primary-50/70 ring-1 ring-primary-500/40 dark:border-primary-500 dark:bg-primary-950/40'
                : isWorkspaceBoundByOther(ws)
                  ? 'border-red-200 bg-red-50/40 dark:border-red-900/50 dark:bg-red-950/20'
                  : 'border-gray-200 bg-white hover:border-primary-300 dark:border-dark-600 dark:bg-dark-900/40 dark:hover:border-primary-700'
            "
            @click="onWorkspaceSelect(ws.id)"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="truncate font-semibold text-gray-900 dark:text-white">
                {{ ws.team_name || ws.username || ws.email || ws.id }}
              </span>
              <span
                v-if="isWorkspaceBoundByOther(ws)"
                class="shrink-0 rounded bg-red-100 px-1.5 py-0.5 text-[10px] font-medium text-red-700 dark:bg-red-900/50 dark:text-red-300"
              >
                {{ text.boundBadge(ws) }}
              </span>
              <span
                v-else-if="activeTeamId === ws.id"
                class="shrink-0 rounded bg-primary-100 px-1.5 py-0.5 text-[10px] font-medium text-primary-700 dark:bg-primary-900/60 dark:text-primary-300"
              >
                {{ text.selectedBadge }}
              </span>
            </div>
            <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-gray-600 dark:text-gray-300">
              <span class="font-mono text-gray-500 dark:text-gray-400">{{ ws.id }}</span>
              <span v-if="ws.current_plan" class="rounded bg-gray-100 px-1.5 py-0.2 dark:bg-dark-700">
                {{ ws.current_plan }}
              </span>
              <span v-if="typeof ws.credits_remaining === 'number'" class="font-medium text-emerald-700 dark:text-emerald-300">
                {{
                  typeof ws.credits_permitted === 'number'
                    ? `${ws.credits_remaining}/${ws.credits_permitted} credits`
                    : `${ws.credits_remaining} credits`
                }}
              </span>
            </div>
          </button>
        </div>
      </div>
    </div>

    <!-- Credentials (auto-filled by login/SSO above, or manually editable) -->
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

    <!-- Own-Account Acquisition Cost Basis (Optional) -->
    <div
      class="rounded-xl border border-emerald-200/80 bg-emerald-50/40 p-3.5 dark:border-emerald-900/50 dark:bg-emerald-950/15"
      data-testid="runway-cost-basis-section"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h4 class="text-xs font-semibold text-gray-900 dark:text-white">
            {{ isZh ? '自有号进货成本核算（可选）' : 'Own-Account Acquisition Cost (Optional)' }}
          </h4>
          <p class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
            {{
              isZh
                ? '作为视频模型一手上游，可为本账号单独设置买号成本与总积分；留空则按全局默认单积分成本计算视频自有成本与实际营收。'
                : 'Set per-account purchase cost and total credits for accurate video net revenue; leave blank to use the global default.'
            }}
          </p>
        </div>
        <button
          v-if="costAccountUsdInput !== '' || costTotalCreditsInput !== ''"
          type="button"
          class="text-[11px] font-medium text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200"
          data-testid="runway-cost-basis-clear"
          @click="clearCostBasis"
        >
          {{ isZh ? '清空（用全局默认）' : 'Use global default' }}
        </button>
      </div>

      <div class="mt-2.5 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label text-xs" for="runway-cost-account-usd">
            {{ isZh ? '买号成本 ($)' : 'Account Cost ($)' }}
          </label>
          <input
            id="runway-cost-account-usd"
            v-model="costAccountUsdInput"
            type="number"
            min="0"
            step="any"
            placeholder="100"
            class="input font-mono text-sm"
            data-testid="runway-cost-account-usd"
            @input="emitCostBasisFromInputs"
          />
        </div>
        <div>
          <label class="input-label text-xs" for="runway-cost-total-credits">
            {{ isZh ? '账号总积分' : 'Total Account Credits' }}
          </label>
          <input
            id="runway-cost-total-credits"
            v-model="costTotalCreditsInput"
            type="number"
            min="1"
            step="1"
            placeholder="10000"
            class="input font-mono text-sm"
            data-testid="runway-cost-total-credits"
            @input="emitCostBasisFromInputs"
          />
        </div>
      </div>

      <p
        v-if="computedCostPerCredit != null"
        class="mt-2 text-[11px] font-medium text-emerald-700 dark:text-emerald-300"
        data-testid="runway-cost-basis-preview"
      >
        {{
          isZh
            ? `折合单积分自有成本：$${computedCostPerCredit.toFixed(4)} / 积分（每 100 积分 $${(computedCostPerCredit * 100).toFixed(2)} · Seedance 2.5 720p 自有成本 ≈ $${(computedCostPerCredit * 30).toFixed(3)}/s）`
            : `Effective cost: $${computedCostPerCredit.toFixed(4)} / credit ($${(computedCostPerCredit * 100).toFixed(2)}/100 credits · Seedance 2.5 720p ≈ $${(computedCostPerCredit * 30).toFixed(3)}/s)`
        }}
      </p>
      <p
        v-if="costAnomalyWarning"
        class="mt-1.5 rounded border border-amber-300 bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-800 dark:border-amber-800/70 dark:bg-amber-950/30 dark:text-amber-300"
        data-testid="runway-cost-anomaly-warning"
      >
        {{ costAnomalyWarning }}
      </p>
      <p v-else class="mt-2 text-[11px] text-gray-500 dark:text-gray-400">
        {{
          isZh
            ? '当前未填写单账号成本，视频结算时自动使用管理控制台设置的全局默认单积分成本。'
            : 'No per-account cost set; video settlements will automatically use the global default per-credit cost.'
        }}
      </p>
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
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  inspectRunwayAccount,
  inspectRunwayToken,
  loginRunwayAccount,
  type RunwayLoginResponse,
  type RunwayMetadata,
  type RunwayWorkspaceInfo
} from '@/api/admin/runway'
import { getRunwayCostConfig } from '@/api/admin/dashboard'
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
  workspace?: RunwayWorkspaceInfo | null
  metadata?: RunwayMetadata | null
  hasBoundConflict?: boolean
}

export interface RunwayCostBasisInput {
  account_cost_usd: number
  total_credits: number
  cost_per_credit_usd?: number
}

const props = withDefaults(
  defineProps<{
    token: string
    teamId: string
    models?: string[]
    editing?: boolean
    proxyId?: number | null
    proxyName?: string
    accountId?: number | null
    initialMetadata?: RunwayMetadata | null
    initialExpiresAt?: number | null
    costBasis?: RunwayCostBasisInput | null
  }>(),
  {
    models: () => [...ALL_RUNWAY_MODEL_IDS],
    proxyId: null,
    proxyName: '',
    accountId: null,
    initialMetadata: null,
    initialExpiresAt: null,
    costBasis: null
  }
)
const emit = defineEmits<{
  'update:token': [value: string]
  'update:teamId': [value: string]
  'update:models': [value: string[]]
  'update:costBasis': [value: RunwayCostBasisInput | null]
  'login-success': [payload: RunwayLoginSuccessPayload]
  'metadata-change': [payload: { metadata: RunwayMetadata | null; expiresAt?: number | null; hasBoundConflict?: boolean }]
}>()

const authTab = ref<'password' | 'sso'>('password')
const loginIdentifier = ref('')
const loginPassword = ref('')
const ssoRawInput = ref('')
const loggingIn = ref(false)
const inspecting = ref(false)
const refreshingAccount = ref(false)
const loginError = ref('')
const loginResult = ref<RunwayLoginResponse | null>(null)
const lastSuccessSource = ref<'login' | 'inspect' | 'refresh'>('login')
const unsettledTaskCount = ref(0)
const showManualFallback = ref(false)
const showConsoleHelper = ref(false)
const copiedScript = ref(false)
const copiedUserscript = ref(false)
const bookmarkletNotice = ref('')
const awaitingOfficialLogin = ref(false)
const loginSessionNonce = ref('')
const helperVersion = ref('')
const helperHasCachedToken = ref(false)
const helperCachedEmail = ref('')
const helperRecheckNotice = ref('')
const lastHandledCaptureId = ref('')
const originalTeamId = ref(props.teamId)
const localSelectedTeamId = ref(props.teamId)

const MIN_RECOMMENDED_HELPER_MAJOR = 2
const helperDetected = computed(() => Boolean(helperVersion.value))
const helperOutdated = computed(() => {
  if (!helperVersion.value) return false
  const major = Number.parseInt(helperVersion.value.split('.')[0] || '0', 10)
  return Number.isFinite(major) && major < MIN_RECOMMENDED_HELPER_MAJOR
})
const userscriptInstallUrl = '/api/v1/runway/helper.user.js'

// Browser snippet that scans localStorage & sessionStorage for a valid Runway JWT.
// If opened from Sub2API via the official login button, it posts the token straight back
// to window.opener (zero copy/paste); otherwise it copies to clipboard cleanly.
const { locale } = useI18n()
const isZh = computed(() => String(locale.value || '').toLowerCase().startsWith('zh'))

const costAccountUsdInput = ref<string>(
  props.costBasis ? String(props.costBasis.account_cost_usd) : ''
)
const costTotalCreditsInput = ref<string>(
  props.costBasis ? String(props.costBasis.total_credits) : ''
)

watch(
  () => props.costBasis,
  (next) => {
    if (!next) {
      costAccountUsdInput.value = ''
      costTotalCreditsInput.value = ''
      return
    }
    costAccountUsdInput.value = String(next.account_cost_usd)
    costTotalCreditsInput.value = String(next.total_credits)
  }
)

const computedCostPerCredit = computed<number | null>(() => {
  if (costAccountUsdInput.value === '' || costTotalCreditsInput.value === '') return null
  const cost = Number(costAccountUsdInput.value)
  const credits = Number(costTotalCreditsInput.value)
  if (!Number.isFinite(cost) || cost < 0 || !Number.isFinite(credits) || credits <= 0) return null
  return cost / credits
})

const globalDefaultCostPerCredit = ref(0.01)

// 防手抖护栏：对照真实全局默认单积分进货成本（未拉到时回退 $0.01/积分），偏离 >3x 或 <0.2x 时醒目预警。
const costAnomalyWarning = computed<string>(() => {
  const perCredit = computedCostPerCredit.value
  if (perCredit == null || perCredit <= 0) return ''
  const baseline = globalDefaultCostPerCredit.value > 0 ? globalDefaultCostPerCredit.value : 0.01
  const ratio = perCredit / baseline
  if (ratio > 3.0) {
    return isZh.value
      ? `注意：当前单积分成本（$${(perCredit * 100).toFixed(2)}/百积分）高于全局默认基准（$${(baseline * 100).toFixed(2)}/百积分）约 ${ratio.toFixed(1)} 倍，请确认是否多输了 0，以免拉高自动核算售价。`
      : `Warning: unit cost ($${(perCredit * 100).toFixed(2)}/100 credits) is ${ratio.toFixed(1)}x above the global baseline ($${(baseline * 100).toFixed(2)}). Please verify no extra zero was entered.`
  }
  if (ratio < 0.2) {
    return isZh.value
      ? `注意：当前单积分成本（$${(perCredit * 100).toFixed(2)}/百积分）低于全局默认基准（$${(baseline * 100).toFixed(2)}/百积分）5 倍以上，请核对买号成本与总积分是否填写正确。`
      : `Warning: unit cost ($${(perCredit * 100).toFixed(2)}/100 credits) is unusually low (<0.2x of global baseline $${(baseline * 100).toFixed(2)}). Please verify the entered cost and credits.`
  }
  return ''
})

const emitCostBasisFromInputs = () => {
  if (costAccountUsdInput.value === '' && costTotalCreditsInput.value === '') {
    emit('update:costBasis', null)
    return
  }
  const cost = Number(costAccountUsdInput.value)
  const credits = Number(costTotalCreditsInput.value)
  if (
    costAccountUsdInput.value !== '' &&
    costTotalCreditsInput.value !== '' &&
    Number.isFinite(cost) &&
    cost >= 0 &&
    Number.isFinite(credits) &&
    credits > 0
  ) {
    emit('update:costBasis', {
      account_cost_usd: cost,
      total_credits: Math.round(credits),
      cost_per_credit_usd: Number((cost / Math.round(credits)).toFixed(6))
    })
  }
}

const clearCostBasis = () => {
  costAccountUsdInput.value = ''
  costTotalCreditsInput.value = ''
  emit('update:costBasis', null)
}
const extractRunwayTokenSnippet = computed(() => {
  const isZh = locale.value.startsWith('zh')
  const targetOrigin =
    typeof window !== 'undefined' && window.location?.origin ? window.location.origin : '*'
  const msgNotFound = isZh
    ? '未在当前页面存储中找到有效的 Runway 登录 Token。请确认已在 app.runwayml.com 登录，或按 F12 -> Network 复制任意 api.runwayml.com 请求的 Copy as cURL 粘贴回后台。'
    : 'No valid Runway session token found on this page. Ensure you are signed in on app.runwayml.com, or copy any api.runwayml.com request as cURL from DevTools Network.'
  const msgSentBack = isZh
    ? '已将 Runway Token 自动回传至 Sub2API 后台，请切回后台确认保存！'
    : 'Runway token sent back to Sub2API! Switch back to finish saving.'
  const msgCopied = isZh
    ? '已复制 Runway Token，请切回后台点击「一键粘贴并识别」！'
    : 'Runway token copied! Switch back to Sub2API and click Paste & Detect.'
  const msgPrompt = isZh ? '请按 Ctrl+C 复制 Runway Token：' : 'Press Ctrl+C to copy Runway Token:'
  return `(function(){var r=/eyJ[A-Za-z0-9_-]{10,}\\.[A-Za-z0-9_-]{10,}\\.[A-Za-z0-9_-]{10,}/g,best='',bs=-99;function scan(s){if(!s||typeof s!=='string')return;var m=s.match(r);if(!m)return;m.forEach(function(t){try{var p=JSON.parse(atob(t.split('.')[1].replace(/-/g,'+').replace(/_/g,'/')));var sc=1+(p.id?4:0)+(p.exp?2:0)+(p.email?2:0);if(p.exp&&p.exp*1000<Date.now())sc-=12;if(sc>bs){bs=sc;best=t;}}catch(e){}});}function walk(st){try{for(var i=0;i<st.length;i++){var k=st.key(i);scan(st.getItem(k));}}catch(e){}}walk(localStorage);walk(sessionStorage);if(!best){alert(${JSON.stringify(msgNotFound)});return;}try{if(window.opener&&!window.opener.closed){window.opener.postMessage({type:'sub2api_runway_token',token:best},${JSON.stringify(targetOrigin)});alert(${JSON.stringify(msgSentBack)});return;}}catch(e){}if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(best).then(function(){alert(${JSON.stringify(msgCopied)});},function(){prompt(${JSON.stringify(msgPrompt)},best);});}else{prompt(${JSON.stringify(msgPrompt)},best);}})();`
})
const bookmarkletHref = computed(() => `javascript:${encodeURIComponent(extractRunwayTokenSnippet.value)}`)

function pingUserscriptHelper() {
  if (typeof window === 'undefined') return
  const injected = (window as unknown as { __SUB2API_RUNWAY_HELPER__?: { version?: string } })
    .__SUB2API_RUNWAY_HELPER__
  if (injected?.version) {
    helperVersion.value = String(injected.version)
    helperRecheckNotice.value = ''
  }
  try {
    window.postMessage({ type: 'sub2api_runway_helper_ping' }, window.location.origin)
  } catch {
    // ignore postMessage errors in restricted test contexts
  }
}

function recheckUserscriptHelper() {
  helperRecheckNotice.value = ''
  pingUserscriptHelper()
  setTimeout(() => {
    if (!helperVersion.value) {
      helperRecheckNotice.value = text.value.helperNotDetectedRefreshTip
    }
  }, 250)
}

async function copyUserscriptSource() {
  helperRecheckNotice.value = ''
  try {
    const resp = await fetch(userscriptInstallUrl, { cache: 'no-store' })
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status}`)
    }
    const source = await resp.text()
    await navigator.clipboard.writeText(source)
    copiedUserscript.value = true
    helperRecheckNotice.value = text.value.copiedUserscriptNextStep
    setTimeout(() => {
      copiedUserscript.value = false
    }, 3000)
  } catch {
    helperRecheckNotice.value = text.value.copyUserscriptFailed
  }
}

function openOfficialRunwayLogin() {
  const nonce = `rwy_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
  loginSessionNonce.value = nonce
  lastHandledCaptureId.value = ''
  awaitingOfficialLogin.value = true
  loginError.value = ''
  if (typeof window !== 'undefined') {
    const origin = window.location?.origin || ''
    try {
      window.postMessage(
        { type: 'sub2api_runway_helper_start', nonce },
        origin || '*'
      )
    } catch {
      // ignore
    }
    const loginUrl = origin
      ? `https://app.runwayml.com/login#sub2api_nonce=${encodeURIComponent(nonce)}&sub2api_origin=${encodeURIComponent(origin)}`
      : 'https://app.runwayml.com/login'
    window.open(loginUrl, 'sub2api_runway_official_login')
  }
}

function cancelOfficialRunwayLogin() {
  awaitingOfficialLogin.value = false
  loginSessionNonce.value = ''
  if (typeof window !== 'undefined') {
    try {
      window.postMessage({ type: 'sub2api_runway_helper_cancel' }, window.location.origin)
    } catch {
      // ignore
    }
  }
}

function pullCachedRunwayToken() {
  if (inspecting.value || loggingIn.value || typeof window === 'undefined') return
  const nonce = `rwy_pull_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
  loginSessionNonce.value = nonce
  awaitingOfficialLogin.value = true
  loginError.value = ''
  try {
    window.postMessage(
      { type: 'sub2api_runway_helper_pull', nonce },
      window.location.origin
    )
  } catch {
    // ignore
  }
}

function handleWindowMessage(event: MessageEvent) {
  const payload = event.data as {
    type?: unknown
    token?: unknown
    version?: unknown
    nonce?: unknown
    source?: unknown
    captureId?: unknown
    hasCachedToken?: unknown
    cachedEmail?: unknown
  } | null
  if (!payload || typeof payload !== 'object') return

  const currentOrigin = typeof window !== 'undefined' ? window.location.origin : ''
  const isSameWindow =
    typeof window !== 'undefined' &&
    event.origin === currentOrigin &&
    (event.source === window || event.source === null)

  if (
    isSameWindow &&
    (payload.type === 'sub2api_runway_helper_ready' ||
      payload.type === 'sub2api_runway_helper_armed')
  ) {
    helperVersion.value = typeof payload.version === 'string' && payload.version ? payload.version : '1.0.0'
    helperHasCachedToken.value = Boolean(payload.hasCachedToken)
    helperCachedEmail.value = typeof payload.cachedEmail === 'string' ? payload.cachedEmail : ''
    helperRecheckNotice.value = ''
    return
  }

  if (isSameWindow && payload.type === 'sub2api_runway_helper_pull_empty') {
    awaitingOfficialLogin.value = false
    loginError.value = text.value.pullCachedEmptyNotice
    return
  }

  if (!awaitingOfficialLogin.value) return
  if (payload.type !== 'sub2api_runway_token') return

  const fromRunwayOfficial = event.origin === 'https://app.runwayml.com'
  const fromLocalUserscript = isSameWindow && payload.source === 'userscript'
  if (!fromRunwayOfficial && !fromLocalUserscript) return

  if (typeof payload.token !== 'string' || !payload.token.trim()) return

  const incomingNonce = typeof payload.nonce === 'string' ? payload.nonce : ''
  if (fromLocalUserscript && loginSessionNonce.value && incomingNonce && incomingNonce !== loginSessionNonce.value) {
    return
  }

  const captureId = typeof payload.captureId === 'string' ? payload.captureId : ''
  if (captureId && captureId === lastHandledCaptureId.value) return
  if (captureId) {
    lastHandledCaptureId.value = captureId
  }

  awaitingOfficialLogin.value = false
  authTab.value = 'sso'
  ssoRawInput.value = payload.token.trim()
  void handleInspectRawInput(payload.token.trim())
}

function handleWindowFocus() {
  pingUserscriptHelper()
  if (awaitingOfficialLogin.value && helperDetected.value && !helperOutdated.value && !inspecting.value) {
    try {
      window.postMessage(
        { type: 'sub2api_runway_helper_pull', nonce: loginSessionNonce.value || '' },
        window.location.origin
      )
    } catch {
      // ignore
    }
  }
}

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('message', handleWindowMessage)
    window.addEventListener('focus', handleWindowFocus)
    pingUserscriptHelper()
  }
  if (typeof getRunwayCostConfig === 'function') {
    void getRunwayCostConfig()
      .then((cfg) => {
        if (cfg && Number.isFinite(cfg.default_cost_per_credit_usd) && cfg.default_cost_per_credit_usd > 0) {
          globalDefaultCostPerCredit.value = cfg.default_cost_per_credit_usd
        }
      })
      .catch(() => {
        // Keep $0.01/credit fallback silently
      })
  }
})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('message', handleWindowMessage)
    window.removeEventListener('focus', handleWindowFocus)
  }
})

function resetTransientState() {
  loginIdentifier.value = ''
  loginPassword.value = ''
  ssoRawInput.value = ''
  loginError.value = ''
  loginResult.value = null
  unsettledTaskCount.value = 0
  bookmarkletNotice.value = ''
  helperRecheckNotice.value = ''
  awaitingOfficialLogin.value = false
  loginSessionNonce.value = ''
  lastHandledCaptureId.value = ''
  originalTeamId.value = props.teamId
  localSelectedTeamId.value = props.teamId
}

watch(
  () => [props.accountId, props.editing],
  () => {
    resetTransientState()
  }
)

watch(
  () => props.teamId,
  (val) => {
    localSelectedTeamId.value = val
    if (props.editing && !originalTeamId.value && val) {
      originalTeamId.value = val
    }
  }
)

const activeTeamId = computed(() => props.teamId.trim() || localSelectedTeamId.value.trim())

const discoveredTeams = computed<RunwayWorkspaceInfo[]>(() => loginResult.value?.teams || [])

const inspectWarnings = computed<string[]>(() => loginResult.value?.warnings || [])

const selectedWorkspace = computed<RunwayWorkspaceInfo | null>(() => {
  if (!discoveredTeams.value.length) return null
  if (activeTeamId.value) {
    return discoveredTeams.value.find((t) => t.id === activeTeamId.value) || null
  }
  return discoveredTeams.value[0]
})

function isWorkspaceBoundByOther(ws: RunwayWorkspaceInfo): boolean {
  if (!ws.bound_account_id) return false
  if (props.editing && props.accountId && ws.bound_account_id === props.accountId) {
    return false
  }
  return true
}

const selectedWorkspaceConflict = computed<RunwayWorkspaceInfo | null>(() => {
  const ws = selectedWorkspace.value
  if (!ws) return null
  return isWorkspaceBoundByOther(ws) ? ws : null
})

// Keep parent modal's bound-conflict flag in sync even when Workspace ID is edited manually.
watch(selectedWorkspaceConflict, (conflict) => {
  if (!loginResult.value) return
  const metadata = selectedWorkspace.value
    ? buildMetadataForWorkspace(selectedWorkspace.value, loginResult.value)
    : null
  emit('metadata-change', {
    metadata,
    expiresAt: loginResult.value.expires_at ?? props.initialExpiresAt ?? null,
    hasBoundConflict: Boolean(conflict)
  })
})

const isWorkspaceChangedFromOriginal = computed(() => {
  if (!props.editing || !originalTeamId.value) return false
  return props.teamId.trim() !== '' && props.teamId.trim() !== originalTeamId.value.trim()
})

const effectiveExpiresAt = computed<number | null>(() => {
  if (loginResult.value?.expires_at && loginResult.value.expires_at > 0) {
    return loginResult.value.expires_at
  }
  if (props.initialExpiresAt && props.initialExpiresAt > 0) {
    return props.initialExpiresAt
  }
  return null
})

const tokenExpired = computed(() => {
  const exp = effectiveExpiresAt.value
  if (!exp) return false
  return exp * 1000 <= Date.now()
})

const tokenExpiringSoon = computed(() => {
  const exp = effectiveExpiresAt.value
  if (!exp || tokenExpired.value) return false
  return exp * 1000 - Date.now() <= 24 * 60 * 60 * 1000
})

const tokenExpiryToneClass = computed(() => {
  if (tokenExpired.value) return 'text-red-600 dark:text-red-400 font-semibold'
  if (tokenExpiringSoon.value) return 'text-amber-600 dark:text-amber-400 font-medium'
  return 'text-gray-500 dark:text-gray-400'
})

const expiresAtLabel = computed(() => {
  const exp = effectiveExpiresAt.value
  if (!exp) return ''
  try {
    return new Date(exp * 1000).toLocaleString()
  } catch {
    return ''
  }
})

const expiresAtShortLabel = computed(() => {
  const exp = effectiveExpiresAt.value
  if (!exp) return ''
  try {
    return new Date(exp * 1000).toLocaleDateString()
  } catch {
    return ''
  }
})

function formatPlanExpiration(raw?: string): string {
  if (!raw) return ''
  try {
    const d = new Date(raw)
    if (Number.isNaN(d.getTime())) return raw
    return d.toLocaleDateString()
  } catch {
    return raw
  }
}

const displayEmailOrUser = computed(() => {
  return (
    loginResult.value?.email ||
    loginResult.value?.username ||
    props.initialMetadata?.email ||
    props.initialMetadata?.username ||
    ''
  )
})

const activeSummary = computed(() => {
  const ws = selectedWorkspace.value
  const init = props.initialMetadata
  const teamId = ws?.id || props.teamId || init?.team_id || ''
  const workspaceLabel = ws
    ? ws.team_name || ws.username || ws.email || ws.id
    : init?.team_name || init?.username || init?.email || teamId
  const plan = ws?.current_plan || init?.current_plan || ''
  const planExpirationLabel = formatPlanExpiration(ws?.plan_expiration || init?.plan_expiration)
  const remaining =
    typeof ws?.credits_remaining === 'number'
      ? ws.credits_remaining
      : typeof init?.credits_remaining === 'number'
        ? init.credits_remaining
        : null
  const permitted =
    typeof ws?.credits_permitted === 'number'
      ? ws.credits_permitted
      : typeof init?.credits_permitted === 'number'
        ? init.credits_permitted
        : null

  let creditsLabel = text.value.creditsUnknown
  let creditsPercent: number | null = null
  if (remaining !== null) {
    creditsLabel =
      permitted !== null && permitted > 0
        ? `${remaining.toLocaleString()} / ${permitted.toLocaleString()} credits`
        : `${remaining.toLocaleString()} credits`
    if (permitted !== null && permitted > 0) {
      creditsPercent = Math.max(0, Math.min(100, Math.round((remaining / permitted) * 100)))
    }
  }

  return {
    teamId,
    workspaceLabel,
    plan,
    planExpirationLabel,
    creditsLabel,
    creditsPercent
  }
})

const hasDisplayableMetadata = computed(() => {
  if (selectedWorkspace.value) return true
  const m = props.initialMetadata
  if (!m) return false
  return Boolean(
    m.team_name ||
      m.current_plan ||
      typeof m.credits_remaining === 'number' ||
      m.email ||
      m.username
  )
})

const lastActionSuccessText = computed(() => {
  if (lastSuccessSource.value === 'refresh') return text.value.refreshSuccess
  if (lastSuccessSource.value === 'inspect') return text.value.inspectSuccess
  return text.value.loginSuccess
})

function buildMetadataForWorkspace(
  ws: RunwayWorkspaceInfo | null,
  res: RunwayLoginResponse | null
): RunwayMetadata | null {
  if (!ws && !res) return null
  const meta: RunwayMetadata = {
    updated_at: Math.floor(Date.now() / 1000)
  }
  if (res?.user_id) meta.user_id = res.user_id
  if (res?.email) meta.email = res.email
  if (res?.username) meta.username = res.username
  if (ws) {
    meta.team_id = ws.id
    if (ws.team_name) meta.team_name = ws.team_name
    if (ws.current_plan) meta.current_plan = ws.current_plan
    if (ws.plan_expiration) meta.plan_expiration = ws.plan_expiration
    if (typeof ws.credits_remaining === 'number') meta.credits_remaining = ws.credits_remaining
    if (typeof ws.credits_permitted === 'number') meta.credits_permitted = ws.credits_permitted
  }
  return meta
}

function pickPreferredWorkspace(teams: RunwayWorkspaceInfo[]): RunwayWorkspaceInfo | null {
  if (!teams.length) return null
  // When editing an existing account, strictly preserve its current Workspace ID if present.
  if (props.editing && props.teamId.trim()) {
    const current = teams.find((t) => t.id === props.teamId.trim())
    if (current) return current
  }
  // When creating, prefer unbound workspaces with the highest remaining credits / paid plan.
  const unbound = teams.filter((t) => !isWorkspaceBoundByOther(t))
  const pool = unbound.length > 0 ? unbound : teams
  const scored = pool.map((ws, idx) => {
    const credits = typeof ws.credits_remaining === 'number' ? ws.credits_remaining : -1
    const isPaid = ws.current_plan && ws.current_plan.toLowerCase() !== 'free' ? 1 : 0
    return { ws, idx, credits, isPaid }
  })
  scored.sort((a, b) => {
    if (b.credits !== a.credits) return b.credits - a.credits
    if (b.isPaid !== a.isPaid) return b.isPaid - a.isPaid
    return a.idx - b.idx
  })
  return scored[0]?.ws || teams[0]
}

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

function applyDiscoveredSession(
  res: RunwayLoginResponse,
  source: 'login' | 'inspect' | 'refresh',
  fallbackLabel = ''
) {
  loginResult.value = res
  lastSuccessSource.value = source
  if (source !== 'refresh' && res.access_token) {
    emit('update:token', res.access_token)
  }

  const chosen = pickPreferredWorkspace(res.teams || [])
  const resolvedTeamId = chosen?.id || (props.editing ? props.teamId : res.user_id || '')
  if (resolvedTeamId) {
    localSelectedTeamId.value = resolvedTeamId
  }
  if (resolvedTeamId && (source !== 'refresh' || !props.teamId.trim())) {
    emit('update:teamId', resolvedTeamId)
  }

  const label = chosen?.team_name || res.username || res.email || fallbackLabel || resolvedTeamId
  const metadata = buildMetadataForWorkspace(chosen, res)
  const hasBoundConflict = chosen ? isWorkspaceBoundByOther(chosen) : false

  emit('metadata-change', {
    metadata,
    expiresAt: res.expires_at ?? null,
    hasBoundConflict
  })
  emit('login-success', {
    suggestedName: label ? `Runway - ${label}` : 'Runway',
    expiresAt: res.expires_at,
    teamId: resolvedTeamId,
    email: res.email,
    username: res.username,
    workspace: chosen,
    metadata,
    hasBoundConflict
  })
}

function onWorkspaceSelect(nextTeamId: string) {
  const ws = discoveredTeams.value.find((t) => t.id === nextTeamId) || null
  if (ws && isWorkspaceBoundByOther(ws)) {
    return
  }
  localSelectedTeamId.value = nextTeamId
  emit('update:teamId', nextTeamId)
  const metadata = buildMetadataForWorkspace(ws, loginResult.value)
  const hasBoundConflict = ws ? isWorkspaceBoundByOther(ws) : false
  emit('metadata-change', {
    metadata,
    expiresAt: loginResult.value?.expires_at ?? props.initialExpiresAt ?? null,
    hasBoundConflict
  })
  if (ws) {
    const label = ws.team_name || ws.username || ws.email || ws.id
    emit('login-success', {
      suggestedName: `Runway - ${label}`,
      expiresAt: loginResult.value?.expires_at,
      teamId: ws.id,
      email: loginResult.value?.email,
      username: loginResult.value?.username,
      workspace: ws,
      metadata,
      hasBoundConflict
    })
  }
}

async function handleRunwayLogin() {
  const identifier = loginIdentifier.value.trim()
  const password = loginPassword.value
  if (!identifier || !password || loggingIn.value) return
  loggingIn.value = true
  loginError.value = ''
  try {
    const payload: {
      identifier: string
      password: string
      proxy_id: number | null
      exclude_account_id?: number
    } = {
      identifier,
      password,
      proxy_id: props.proxyId
    }
    if (props.editing && props.accountId && props.accountId > 0) {
      payload.exclude_account_id = props.accountId
    }
    const res = await loginRunwayAccount(payload)
    applyDiscoveredSession(res, 'login', identifier)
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

async function handleInspectRawInput(raw: string) {
  const trimmed = raw.trim()
  if (!trimmed || inspecting.value) return
  inspecting.value = true
  loginError.value = ''
  try {
    const res = await inspectRunwayToken({
      raw_input: trimmed,
      proxy_id: props.proxyId,
      exclude_account_id: props.editing && props.accountId ? props.accountId : null
    })
    applyDiscoveredSession(res, 'inspect')
    ssoRawInput.value = ''
  } catch (err: unknown) {
    const e = err as { message?: string; response?: { data?: { message?: string } } }
    loginError.value =
      e?.response?.data?.message || e?.message || text.value.inspectFailedFallback
  } finally {
    inspecting.value = false
  }
}

async function handleRefreshStoredAccount() {
  if (!props.editing || !props.accountId || refreshingAccount.value) return
  refreshingAccount.value = true
  loginError.value = ''
  try {
    const res = await inspectRunwayAccount(props.accountId, props.proxyId)
    unsettledTaskCount.value = res.unsettled_task_count || 0
    applyDiscoveredSession(
      {
        access_token: '',
        expires_at: res.expires_at,
        user_id: res.user_id,
        email: res.email,
        username: res.username,
        teams: res.teams || [],
        warnings: res.warnings
      },
      'refresh'
    )
  } catch (err: unknown) {
    const e = err as { message?: string; response?: { data?: { message?: string } } }
    loginError.value =
      e?.response?.data?.message || e?.message || text.value.refreshFailedFallback
  } finally {
    refreshingAccount.value = false
  }
}

function handleBookmarkletClick() {
  bookmarkletNotice.value = text.value.bookmarkletDragTip
}

async function copyConsoleSnippet() {
  try {
    await navigator.clipboard.writeText(extractRunwayTokenSnippet.value)
    copiedScript.value = true
    setTimeout(() => {
      copiedScript.value = false
    }, 2000)
  } catch {
    bookmarkletNotice.value = text.value.copyFallbackTip
  }
}

async function handlePasteAndInspect() {
  if (inspecting.value || loggingIn.value) return
  loginError.value = ''
  try {
    if (!navigator.clipboard?.readText) {
      loginError.value = text.value.clipboardReadDenied
      return
    }
    const clip = (await navigator.clipboard.readText()).trim()
    if (!clip) {
      loginError.value = text.value.clipboardEmpty
      return
    }
    ssoRawInput.value = clip
    await handleInspectRawInput(clip)
  } catch {
    loginError.value = text.value.clipboardReadDenied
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

const text = computed(() =>
  locale.value.startsWith('zh')
    ? {
        authCardTitle: '自动获取 Runway Token 与工作区信息（推荐）',
        authCardHint:
          '支持邮箱密码登录，或跳转 Runway 官方页（Google / Apple / 邮箱）登录并同步长效会话 Access Token（AT）与工作区/套餐/Credits。',
        tabPassword: '邮箱 / 密码登录',
        tabSSO: '官方页登录（Google / Apple / 邮箱）',
        proxyActivePrefix: '当前登录/探测代理：',
        proxyDirectWarning: '当前未选择代理，登录/探测将通过服务器直连 Runway（如需走代理，请先在下方选择代理）',
        identifierLabel: 'Runway 邮箱或用户名',
        identifierPlaceholder: 'name@example.com',
        passwordLabel: 'Runway 密码',
        passwordPlaceholder: '输入密码',
        loginButton: '登录获取 Token',
        loggingIn: '正在登录 Runway...',
        passwordSecurityNote: '密码仅用于本次向 Runway 鉴权，绝不落盘或记录日志',
        editReloginNotice: '不操作则保留原 Token；重新登录会签发新 Token，需点击保存后生效',
        ssoStep1: '点击跳转 Runway 官方登录页（支持 Google / Apple / 邮箱）：',
        openRunwayLogin: '去 Runway 官方页登录',
        openRunwayLoginAuto: '去 Runway 官方页登录并自动导入',
        pullCachedSessionButton: '直接同步已登录 Runway 会话',
        pullCachedEmptyNotice: '油猴暂未捕获到 Runway 会话：请先打开 app.runwayml.com 并登录进入工作台（或刷新一次 Runway 工作台页面），再点此同步。',
        helperReadyTitle: (ver: string) => `已检测到自动同步油猴脚本 (v${ver}) — 登录后自动回传，无需复制粘贴`,
        cachedSessionBadge: (email: string) => `已捕获：${email}`,
        cachedSessionReady: '已捕获有效会话',
        helperOutdatedTitle: (ver: string) => `检测到旧版同步脚本 (v${ver})，请升级至 v2.0.0`,
        helperOutdatedHint: 'v2.0.0 改用页面主世界注入（@inject-into page）并支持 Runway 新版 OIDC 登录与短 Token 过滤，修复了旧版抓不到 AT 的问题。',
        upgradeUserscriptButton: '一键升级至 v2.0.0 (.user.js)',
        copyUserscriptShort: '复制脚本',
        reinstallUserscript: '更新 / 重装脚本',
        helperInstallTitle: '首次使用：一键安装自动同步脚本（油猴 / 篡改猴，装一次终身免粘贴）',
        helperInstallHint:
          '安装后，只要在 Runway 官方页完成 Google / Apple / 邮箱登录，脚本会自动抓取最新会话 Token 并无感回填到这里，并自动拉取工作区和积分。',
        installUserscriptButton: '一键安装自动同步脚本 (.user.js)',
        copyUserscriptButton: '复制脚本（暴力猴 + 粘贴安装）',
        copiedUserscript: '已复制脚本源码',
        copiedUserscriptNextStep: '已复制脚本源码！点浏览器右上角暴力猴/油猴图标的「+」新建脚本 → 全选粘贴 → Ctrl+S 保存，然后刷新本页即可生效。',
        copyUserscriptFailed: '复制失败，请点击左侧“一键安装”链接打开脚本页面后全选复制。',
        edgeMv3Tip: 'Edge / Chrome 暴力猴 MV3 提示：若点击左键直接显示代码未弹窗，可点「复制脚本」→ 暴力猴点「+」粘贴保存；并确保在 edge://extensions 暴力猴详情中已开启「允许用户脚本」或「开发人员模式」。',
        recheckHelperButton: '我已安装，重新检测',
        getTampermonkeyLink: '还没装篡改猴插件？去安装',
        helperNotDetectedRefreshTip: '暂未检测到脚本：若刚完成安装，请按 F5 刷新本页面即可生效（或直接点下方去官方页登录，新开页面会立即生效）。',
        ssoAutoFlowHint: '支持 Google / Apple / 邮箱任意方式；登录进工作台后 1~2 秒自动同步回来',
        awaitingAutoSyncWithHelper: '正在等待你在 Runway 官方页完成登录，登录成功后会自动回填 Token、工作区与积分…',
        awaitingAutoSyncNoHelper: '已打开 Runway 登录页；若已安装同步脚本将自动回传，也可展开下方备用方式。',
        cancelWaiting: '取消等待',
        showManualFallback: '无法安装油猴脚本？展开备用方式（书签同步 / 手动粘贴）',
        hideManualFallback: '收起备用方式',
        ssoStep2: '备用书签（拖到书签栏，在 Runway 已登录页点击即可回传）：',
        bookmarkletLabel: '同步 Runway Token',
        bookmarkletTitle: '请按住并拖动到浏览器书签栏；在已登录的 app.runwayml.com 页面点击即可自动回传或复制 Token',
        bookmarkletDragTip: '提示：请将「★ 同步 Runway Token」直接拖动到浏览器书签栏，在已登录的 Runway 页面点击即可自动回传（不要在此处点击）。',
        showFallbackHelper: '没有书签栏 / 未提取到？',
        hideFallbackHelper: '收起备用方式',
        fallbackCurlHint:
          '备用方式：在 Runway 页面按 F12 → Network → 右键任意 api.runwayml.com 请求 → Copy as cURL，直接粘贴到下方输入框即可自动识别。',
        copyConsoleScript: '一键复制 F12 控制台脚本',
        copied: '已复制脚本',
        copyFallbackTip: '剪贴板写入失败，请直接使用 F12 Copy as cURL 粘贴。',
        consoleScriptHint: '在 Runway 页面按 F12 切到 Console 粘贴运行即可自动回传/复制 Token',
        ssoStep3Label: '3. 若未自动回传，粘贴复制的 Token、Bearer 头或 F12 Copy as cURL：',
        ssoInputPlaceholder: "支持直接粘贴 eyJ... JWT、Authorization: Bearer ... 或整段 curl 'https://api.runwayml.com/...' 命令",
        ssoInspectButton: '识别并获取工作区与积分',
        pasteAndInspectButton: '一键粘贴并识别',
        clipboardEmpty: '剪贴板为空，请先在 Runway 页面点击书签或复制 Token / cURL',
        clipboardReadDenied: '浏览器未授予读取剪贴板权限，请在上方输入框按 Ctrl+V 手动粘贴',
        inspecting: '正在识别并拉取信息...',
        ssoSecurityNote: 'Runway 网页端仅签发长效 AT（约 30 天，无独立 RT）；后端通过所选代理自动拉取工作区与积分，不记录原文',
        workspacePanelTitle: '工作区、账号套餐与 Credits',
        refreshStoredAccount: '刷新实时工作区与积分',
        refreshing: '正在刷新...',
        inspectCurrentToken: '检测当前 Token',
        loginSuccess: '登录成功，已自动填充 Workspace ID 与 Access Token',
        inspectSuccess: '识别成功，已自动填充 Workspace ID、Access Token 与工作区信息',
        refreshSuccess: '已刷新最新工作区、套餐与 Credits 信息',
        expiresAtPrefix: 'Token 有效期至',
        tokenExpiredBadge: 'Token 已过期',
        summaryWorkspace: '当前选中工作区',
        summaryPlan: '账号套餐',
        summaryCredits: '剩余 Credits',
        planUnknown: '未获取到套餐',
        planExpiresPrefix: '到期',
        creditsUnknown: '暂无积分数据',
        emptyMetadataCreating:
          '尚未获取工作区信息：请在上方完成账号密码登录或 Google/Apple SSO 识别（也可在下方粘贴 Token 后点「检测当前 Token」）。',
        emptyMetadataEditing:
          '当前账号尚无缓存的套餐与积分快照，可点击右上角「刷新实时工作区与积分」立即拉取。',
        availableWorkspaces: '可用工作区',
        multiWorkspaceHint: '已优先选中未绑定且积分最多的工作区，可点击切换',
        selectedBadge: '当前选中',
        boundBadge: (ws: RunwayWorkspaceInfo) =>
          `已绑定：${ws.bound_account_name || '#' + ws.bound_account_id}`,
        workspaceBoundConflict: (ws: RunwayWorkspaceInfo) =>
          `工作区 ${ws.id} 已被账号「${ws.bound_account_name || '#' + ws.bound_account_id}」绑定，后端会拒绝重复创建；请切换其他工作区。`,
        unsettledTasksLock: (count: number) =>
          `该账号当前有 ${count} 个未结算视频任务：结算完成前不允许更换 Workspace ID 或切换为其他 Runway 账号（仍可同账号续期 Token）。`,
        workspaceChangedWarning:
          '注意：你修改了已有账号的 Workspace ID。若该账号存在未结算视频任务，保存将被拦截；确认无在途任务后再保存。',
        loginFailedFallback: 'Runway 登录失败，请检查账号密码或代理配置',
        inspectFailedFallback: 'Runway 会话识别失败，请检查粘贴内容、Token 有效期或代理配置',
        refreshFailedFallback: '刷新 Runway 工作区与积分失败，可能 Token 已过期或代理异常',
        token: '已通过上方登录/SSO 自动填充；也可手动粘贴 Runway 网站会话 Access Token。',
        keepToken: '留空保留已保存的 Token；可通过上方重新登录/SSO 导入或填写新值更新凭据。',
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
        authCardTitle: 'Auto-fetch Runway Token & Workspaces (Recommended)',
        authCardHint:
          'Sign in with email/password or import a Google / Apple / SSO session to auto-fill Access Token, Workspace ID, workspaces, plan and credits.',
        tabPassword: 'Email / Password',
        tabSSO: 'Google / Apple / SSO',
        proxyActivePrefix: 'Login / inspect proxy: ',
        proxyDirectWarning: 'No proxy selected; requests will connect directly from the server (select a proxy below first if needed).',
        identifierLabel: 'Runway Email or Username',
        identifierPlaceholder: 'name@example.com',
        passwordLabel: 'Runway Password',
        passwordPlaceholder: 'Enter password',
        loginButton: 'Sign in & Fetch Token',
        loggingIn: 'Signing in to Runway...',
        passwordSecurityNote: 'Password is used once to authenticate and is never stored or logged.',
        editReloginNotice: 'Leave untouched to keep existing token; signing in again issues a new token applied on Save.',
        ssoStep1: 'Open Runway official login (Google / Apple / Email):',
        openRunwayLogin: 'Open Runway Login',
        openRunwayLoginAuto: 'Sign in on Runway & Auto-Sync',
        pullCachedSessionButton: 'Sync Signed-in Runway Session',
        pullCachedEmptyNotice: 'No cached Runway session found yet: open app.runwayml.com and sign in (or refresh the Runway dashboard), then try syncing again.',
        helperReadyTitle: (ver: string) => `Auto-sync userscript active (v${ver}) — token syncs automatically after login`,
        cachedSessionBadge: (email: string) => `Captured: ${email}`,
        cachedSessionReady: 'Session ready',
        helperOutdatedTitle: (ver: string) => `Outdated userscript detected (v${ver}) — upgrade to v2.0.0`,
        helperOutdatedHint: 'v2.0.0 uses MAIN-world injection (@inject-into page), supports Runway OIDC token exchange, and filters short_jwt to fix capture failures.',
        upgradeUserscriptButton: 'Upgrade to v2.0.0 (.user.js)',
        copyUserscriptShort: 'Copy script',
        reinstallUserscript: 'Reinstall script',
        helperInstallTitle: 'First time: install the auto-sync userscript once (Tampermonkey / Violentmonkey)',
        helperInstallHint:
          'After installing once, sign in on Runway via Google / Apple / Email and the script automatically captures your session token and fills workspaces & credits here with zero copy/paste.',
        installUserscriptButton: 'Install Auto-Sync Script (.user.js)',
        copyUserscriptButton: 'Copy Script (Paste in Violentmonkey +)',
        copiedUserscript: 'Script Copied',
        copiedUserscriptNextStep: 'Script copied! Click "+" in Violentmonkey/Tampermonkey → Select All & Paste → Ctrl+S to save, then refresh this page.',
        copyUserscriptFailed: 'Copy failed. Open the install link on the left and copy the script text manually.',
        edgeMv3Tip: 'Edge / Chrome Violentmonkey MV3 tip: if the link opens as text, click "Copy Script" → Violentmonkey "+" → Paste & Save, and enable "Allow user scripts" (or Developer Mode) in edge://extensions.',
        recheckHelperButton: 'Recheck',
        getTampermonkeyLink: 'Install Tampermonkey',
        helperNotDetectedRefreshTip: 'Not detected yet: if you just installed it, refresh this page (or click Sign in on Runway directly so the script runs in the new tab).',
        ssoAutoFlowHint: 'Works with Google, Apple, or Email login; syncs back automatically within seconds.',
        awaitingAutoSyncWithHelper: 'Waiting for Runway login to finish — Token, Workspace and Credits will auto-fill once signed in...',
        awaitingAutoSyncNoHelper: 'Runway login tab opened. If the userscript is installed it will sync automatically, or expand fallback options below.',
        cancelWaiting: 'Cancel',
        showManualFallback: 'Cannot install userscript? Expand fallback (bookmarklet / manual paste)',
        hideManualFallback: 'Hide fallback options',
        ssoStep2: 'Bookmarklet fallback (drag to bookmarks bar and click on signed-in Runway tab):',
        bookmarkletLabel: 'Sync Runway Token',
        bookmarkletTitle: 'Drag to your bookmarks bar and click it while signed into app.runwayml.com',
        bookmarkletDragTip: 'Drag "★ Sync Runway Token" onto your bookmarks bar, then click it on the signed-in Runway tab.',
        showFallbackHelper: 'No bookmarks bar / need fallback?',
        hideFallbackHelper: 'Hide fallback',
        fallbackCurlHint:
          'Fallback: on Runway press F12 → Network → right-click any api.runwayml.com request → Copy as cURL, then paste below.',
        copyConsoleScript: 'Copy F12 Console Script',
        copied: 'Copied',
        copyFallbackTip: 'Clipboard unavailable; please use F12 Copy as cURL.',
        consoleScriptHint: 'Paste & run in Runway DevTools Console to send/copy the token automatically',
        ssoStep3Label: '3. If not auto-received, paste the Token, Authorization header, or F12 Copy as cURL:',
        ssoInputPlaceholder: "Paste eyJ... JWT, Authorization: Bearer ..., or full curl 'https://api.runwayml.com/...' snippet",
        ssoInspectButton: 'Detect & Auto-fill',
        pasteAndInspectButton: 'Paste & Detect',
        clipboardEmpty: 'Clipboard is empty; copy the Runway token or cURL first.',
        clipboardReadDenied: 'Clipboard read blocked by browser; paste manually into the box above.',
        inspecting: 'Inspecting session...',
        ssoSecurityNote: 'Runway web issues a long-lived Access Token (AT, ~30d; no separate RT); backend inspects safely via selected proxy.',
        workspacePanelTitle: 'Workspace, Plan & Credits',
        refreshStoredAccount: 'Refresh Live Workspaces & Credits',
        refreshing: 'Refreshing...',
        inspectCurrentToken: 'Inspect Current Token',
        loginSuccess: 'Signed in successfully. Workspace ID and Access Token have been filled.',
        inspectSuccess: 'Session verified. Workspace ID, Access Token and workspace details have been filled.',
        refreshSuccess: 'Refreshed live workspace, plan and credits.',
        expiresAtPrefix: 'Token expires',
        tokenExpiredBadge: 'Token Expired',
        summaryWorkspace: 'Selected Workspace',
        summaryPlan: 'Plan',
        summaryCredits: 'Remaining Credits',
        planUnknown: 'Unknown plan',
        planExpiresPrefix: 'Expires',
        creditsUnknown: 'No credits snapshot yet',
        emptyMetadataCreating:
          'No workspace info loaded yet: sign in above, import via Google/Apple SSO, or paste a token below and click "Inspect Current Token".',
        emptyMetadataEditing:
          'No cached plan/credits snapshot yet. Click "Refresh Live Workspaces & Credits" above to fetch live data.',
        availableWorkspaces: 'Available Workspaces',
        multiWorkspaceHint: 'Auto-selected the best unbound workspace; click any card to switch',
        selectedBadge: 'Selected',
        boundBadge: (ws: RunwayWorkspaceInfo) =>
          `Bound: ${ws.bound_account_name || '#' + ws.bound_account_id}`,
        workspaceBoundConflict: (ws: RunwayWorkspaceInfo) =>
          `Workspace ${ws.id} is already bound to account "${ws.bound_account_name || '#' + ws.bound_account_id}". Please select another workspace.`,
        unsettledTasksLock: (count: number) =>
          `${count} unsettled video task(s) exist on this account: changing Workspace ID or switching Runway user is blocked until settled (renewing the same account token is still allowed).`,
        workspaceChangedWarning:
          'Warning: Workspace ID changed. Saving will be blocked if unsettled tasks exist on this account.',
        loginFailedFallback: 'Runway login failed. Check credentials or proxy settings.',
        inspectFailedFallback: 'Runway session inspection failed. Check pasted text, token expiry, or proxy.',
        refreshFailedFallback: 'Failed to refresh Runway workspaces/credits. Token may be expired or proxy unreachable.',
        token: 'Auto-filled after signing in or SSO import above, or paste a Runway session Access Token manually.',
        keepToken: 'Leave blank to keep the saved token, or sign in / SSO import / enter a replacement.',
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
