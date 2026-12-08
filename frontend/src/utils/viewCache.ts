/**
 * Lightweight user-scoped stale-while-revalidate (SWR) view cache.
 * Keeps frequently visited views responsive across route transitions and
 * browser background/foreground cycles while still refreshing data silently.
 */

const STORAGE_PREFIX = 'sub2api_vcache:'
const DEFAULT_TTL_MS = 5 * 60 * 1000 // 5 minutes
const MAX_MEMORY_ENTRIES = 60

interface CacheEnvelope<T> {
  userId: string
  updatedAt: number
  data: T
}

const memoryCache = new Map<string, CacheEnvelope<unknown>>()

function getCurrentCacheUserId(): string {
  try {
    const raw = localStorage.getItem('auth_user')
    if (!raw) return 'anon'
    const parsed = JSON.parse(raw) as { id?: unknown }
    const id = parsed?.id
    if (typeof id === 'number' || typeof id === 'string') {
      return String(id)
    }
  } catch {
    // ignore storage errors
  }
  return 'anon'
}

function buildStorageKey(key: string): string {
  return `${STORAGE_PREFIX}${key}`
}

export function readViewCache<T>(key: string, ttlMs = DEFAULT_TTL_MS): T | null {
  const userId = getCurrentCacheUserId()
  if (userId === 'anon') return null
  const now = Date.now()

  const mem = memoryCache.get(key)
  if (mem) {
    if (mem.userId === userId && now - mem.updatedAt <= ttlMs) {
      return mem.data as T
    }
    memoryCache.delete(key)
  }

  try {
    const raw = sessionStorage.getItem(buildStorageKey(key))
    if (!raw) return null
    const parsed = JSON.parse(raw) as CacheEnvelope<T>
    if (
      !parsed ||
      parsed.userId !== userId ||
      typeof parsed.updatedAt !== 'number' ||
      now - parsed.updatedAt > ttlMs
    ) {
      sessionStorage.removeItem(buildStorageKey(key))
      return null
    }
    memoryCache.set(key, parsed as CacheEnvelope<unknown>)
    return parsed.data
  } catch {
    return null
  }
}

export function writeViewCache<T>(key: string, data: T): void {
  const userId = getCurrentCacheUserId()
  if (userId === 'anon') return

  const envelope: CacheEnvelope<T> = {
    userId,
    updatedAt: Date.now(),
    data
  }

  if (memoryCache.size >= MAX_MEMORY_ENTRIES) {
    const oldestKey = memoryCache.keys().next().value
    if (oldestKey !== undefined) {
      memoryCache.delete(oldestKey)
    }
  }
  memoryCache.set(key, envelope as CacheEnvelope<unknown>)

  try {
    sessionStorage.setItem(buildStorageKey(key), JSON.stringify(envelope))
  } catch {
    // Ignore quota errors in private browsing or full sessionStorage
  }
}

export function removeViewCache(key: string): void {
  memoryCache.delete(key)
  try {
    sessionStorage.removeItem(buildStorageKey(key))
  } catch {
    // ignore
  }
}

export function clearViewCache(): void {
  memoryCache.clear()
  try {
    const toRemove: string[] = []
    for (let i = 0; i < sessionStorage.length; i++) {
      const k = sessionStorage.key(i)
      if (k && k.startsWith(STORAGE_PREFIX)) {
        toRemove.push(k)
      }
    }
    for (const k of toRemove) {
      sessionStorage.removeItem(k)
    }
  } catch {
    // ignore
  }
}
