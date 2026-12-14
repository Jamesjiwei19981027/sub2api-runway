<template>
  <!-- 已登录默认嵌入完整后台侧边栏；未登录或带 ?standalone=1 时显示简洁公开顶栏 -->
  <AppLayout v-if="useAppShell">
    <DocsContent
      :catalog="catalog"
      :catalog-loading="catalogLoading"
      :catalog-error="catalogError"
      @retry="loadCatalog"
    />
  </AppLayout>

  <div v-else class="min-h-screen bg-gray-50 dark:bg-dark-950">
    <header class="glass sticky top-0 z-30 border-b border-gray-200/50 dark:border-dark-700/50">
      <div class="mx-auto flex max-w-6xl items-center justify-between gap-3 px-4 py-3 sm:px-6">
        <router-link to="/home" class="flex min-w-0 items-center gap-2.5">
          <span class="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white shadow-sm ring-1 ring-gray-200 dark:bg-dark-800 dark:ring-dark-700">
            <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
          </span>
          <span class="truncate text-base font-semibold text-gray-950 dark:text-white">{{ siteName }}</span>
          <span class="hidden rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-800 dark:text-dark-300 sm:inline">
            {{ t('docs.pageTitle') }}
          </span>
        </router-link>

        <div class="flex items-center gap-2">
          <router-link
            to="/model-plaza"
            class="hidden items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 hover:bg-gray-100 hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-800 dark:hover:text-white sm:inline-flex"
          >
            {{ t('docs.modelPlaza') }}
          </router-link>
          <LocaleSwitcher />
          <button
            type="button"
            class="rounded-lg p-2 text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            @click="toggleTheme"
          >
            <Icon :name="isDark ? 'sun' : 'moon'" size="sm" />
          </button>
          <router-link
            :to="isAuthenticated ? backTarget : { path: '/login', query: { redirect: '/docs' } }"
            class="inline-flex items-center rounded-xl bg-primary-600 px-3.5 py-1.5 text-sm font-semibold text-white shadow-sm hover:bg-primary-700"
          >
            {{ isAuthenticated ? t('docs.backToDashboard') : t('docs.login') }}
          </router-link>
        </div>
      </div>
    </header>

    <main class="px-4 py-6 sm:px-6 lg:py-8">
      <DocsContent
        :catalog="catalog"
        :catalog-loading="catalogLoading"
        :catalog-error="catalogError"
        @retry="loadCatalog"
      />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import DocsContent from '@/components/docs/DocsContent.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore, useAuthStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'
import { getDocsCatalog, type DocsCatalogResponse } from '@/api/docs'

const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const isAuthenticated = computed(() => authStore.isAuthenticated)
const useAppShell = computed(() => isAuthenticated.value && route.query.standalone !== '1')
const backTarget = computed(() => (authStore.isAdmin ? '/admin/dashboard' : '/dashboard'))

const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() =>
  sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', {
    allowRelative: true,
    allowDataUrl: true,
  })
)

const isDark = ref(typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))
function toggleTheme() {
  isDark.value = !isDark.value
  document.documentElement.classList.toggle('dark', isDark.value)
  localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
}

const catalog = ref<DocsCatalogResponse | null>(null)
const catalogLoading = ref(true)
const catalogError = ref(false)

async function loadCatalog() {
  catalogLoading.value = true
  catalogError.value = false
  try {
    catalog.value = await getDocsCatalog()
  } catch {
    catalogError.value = true
  } finally {
    catalogLoading.value = false
  }
}

onMounted(() => {
  void appStore.fetchPublicSettings()
  void loadCatalog()
})
</script>
