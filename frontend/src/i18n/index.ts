import { createI18n } from 'vue-i18n'

type LocaleCode = 'en' | 'zh'

type LocaleMessages = Record<string, any>

const LOCALE_KEY = 'sub2api_locale'
const DEFAULT_LOCALE: LocaleCode = 'en'

// Core user-facing locale bundles (keeps ~374 KB of admin-only copy out of initial user load).
const coreLocaleLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en/core'),
  zh: () => import('./locales/zh/core')
}

// Admin-only locale bundles loaded on demand when entering /admin/* or when an admin signs in.
const adminLocaleLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en/adminBundle'),
  zh: () => import('./locales/zh/adminBundle')
}

function isLocaleCode(value: string): value is LocaleCode {
  return value === 'en' || value === 'zh'
}

function getDefaultLocale(): LocaleCode {
  const saved = localStorage.getItem(LOCALE_KEY)
  if (saved && isLocaleCode(saved)) {
    return saved
  }

  const browserLang = navigator.language.toLowerCase()
  if (browserLang.startsWith('zh')) {
    return 'zh'
  }

  return DEFAULT_LOCALE
}

export const i18n = createI18n({
  legacy: false,
  locale: getDefaultLocale(),
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  // 禁用 HTML 消息警告 - 引导步骤使用富文本内容（driver.js 支持 HTML）
  // 这些内容是内部定义的，不存在 XSS 风险
  warnHtmlMessage: false
})

const loadedCoreLocales = new Set<LocaleCode>()
const loadedAdminLocales = new Set<LocaleCode>()
const inFlightCoreLoads = new Map<LocaleCode, Promise<void>>()
const inFlightAdminLoads = new Map<LocaleCode, Promise<void>>()
let adminBundleNeeded = false

export async function loadLocaleMessages(locale: LocaleCode): Promise<void> {
  if (loadedCoreLocales.has(locale)) {
    return
  }

  const existing = inFlightCoreLoads.get(locale)
  if (existing) {
    return existing
  }

  const pending = (async () => {
    const loader = coreLocaleLoaders[locale]
    const module = await loader()
    i18n.global.mergeLocaleMessage(locale, module.default)
    loadedCoreLocales.add(locale)
  })()

  inFlightCoreLoads.set(locale, pending)
  try {
    await pending
  } finally {
    if (inFlightCoreLoads.get(locale) === pending) {
      inFlightCoreLoads.delete(locale)
    }
  }
}

export async function loadAdminLocaleMessages(locale?: LocaleCode): Promise<void> {
  adminBundleNeeded = true
  const target = locale ?? getLocale()
  if (loadedAdminLocales.has(target)) {
    return
  }

  const existing = inFlightAdminLoads.get(target)
  if (existing) {
    return existing
  }

  const pending = (async () => {
    await loadLocaleMessages(target)
    const loader = adminLocaleLoaders[target]
    const module = await loader()
    i18n.global.mergeLocaleMessage(target, module.default)
    loadedAdminLocales.add(target)
  })()

  inFlightAdminLoads.set(target, pending)
  try {
    await pending
  } finally {
    if (inFlightAdminLoads.get(target) === pending) {
      inFlightAdminLoads.delete(target)
    }
  }
}

export async function initI18n(): Promise<void> {
  const current = getLocale()
  await loadLocaleMessages(current)
  document.documentElement.setAttribute('lang', current)
}

export async function setLocale(locale: string): Promise<void> {
  if (!isLocaleCode(locale)) {
    return
  }

  await loadLocaleMessages(locale)
  if (adminBundleNeeded) {
    await loadAdminLocaleMessages(locale)
  }
  i18n.global.locale.value = locale
  localStorage.setItem(LOCALE_KEY, locale)
  document.documentElement.setAttribute('lang', locale)

  // 同步更新浏览器页签标题，使其跟随语言切换
  const { resolveRouteDocumentTitle } = await import('@/router/title')
  const { default: router } = await import('@/router')
  const { useAppStore } = await import('@/stores/app')
  const { useAuthStore } = await import('@/stores/auth')
  const { useAdminSettingsStore } = await import('@/stores/adminSettings')
  const route = router.currentRoute.value
  const appStore = useAppStore()
  const authStore = useAuthStore()
  const adminSettingsStore = useAdminSettingsStore()
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(route, appStore.siteName, customMenuItems)
}

export function getLocale(): LocaleCode {
  const current = i18n.global.locale.value
  return isLocaleCode(current) ? current : DEFAULT_LOCALE
}

export const availableLocales = [
  { code: 'en', name: 'English', flag: '🇺🇸' },
  { code: 'zh', name: '中文', flag: '🇨🇳' }
] as const

export default i18n
