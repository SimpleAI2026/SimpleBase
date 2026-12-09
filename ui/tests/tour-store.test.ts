import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TOUR_STORAGE_KEY, useTourStore } from '@/stores/tour'

describe('tour store', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  it('未看过时自动启动，看过当前版本后不再启动', () => {
    const store = useTourStore()
    expect(store.shouldAutoStart(1)).toBe(true)
    store.markSeen('completed', 1)
    expect(store.shouldAutoStart(1)).toBe(false)
    expect(JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? '{}').console.mode).toBe('completed')
  })

  it('版本提升后对已看过旧版本的用户重新启动', () => {
    const store = useTourStore()
    store.markSeen('skipped', 1)
    expect(store.shouldAutoStart(1)).toBe(false)
    expect(store.shouldAutoStart(2)).toBe(true)
  })

  it('刷新后从 localStorage 恢复已读状态', () => {
    useTourStore().markSeen('skipped', 3)
    setActivePinia(createPinia())
    const reloaded = useTourStore()
    expect(reloaded.console?.mode).toBe('skipped')
    expect(reloaded.shouldAutoStart(3)).toBe(false)
  })

  it('reset 清除记录后可再次启动', () => {
    const store = useTourStore()
    store.markSeen('completed', 1)
    store.reset()
    expect(store.shouldAutoStart(1)).toBe(true)
    expect(JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? '{}').console).toBeNull()
  })

  it('页面引导按 id 独立记录，与全局互不影响', () => {
    const store = useTourStore()
    store.markSeen('completed', 1, 'databases')
    expect(store.hasSeen('databases', 1)).toBe(true)
    expect(store.hasSeen('databases', 2)).toBe(false)
    expect(store.hasSeen('gofunctions', 1)).toBe(false)
    expect(store.shouldAutoStart(1)).toBe(true)
    // 重放全局引导不覆盖页面记录
    store.markSeen('completed', 1)
    expect(store.hasSeen('databases', 1)).toBe(true)
    store.resetPage('databases')
    expect(store.hasSeen('databases', 1)).toBe(false)
    expect(store.shouldAutoStart(1)).toBe(false)
    store.resetAll()
    expect(store.pages).toEqual({})
    expect(store.console).toBeNull()
  })

  it('autoPage 关闭保留已读，重开清空全部页面记录但保留全局记录', () => {
    const store = useTourStore()
    store.markSeen('completed', 1, 's3')
    store.markSeen('skipped', 1, 'databases')
    store.markSeen('completed', 2)
    store.setAutoPage(true)
    expect(store.hasSeen('s3', 1)).toBe(true)

    store.setAutoPage(false)
    setActivePinia(createPinia())
    const reloaded = useTourStore()
    expect(reloaded.autoPage).toBe(false)
    expect(reloaded.hasSeen('s3', 1)).toBe(true)

    reloaded.setAutoPage(true)
    expect(reloaded.pages).toEqual({})
    expect(reloaded.console?.version).toBe(2)
    const persisted = JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? '{}')
    expect(persisted.pages).toEqual({})
    expect(persisted.autoPage).toBe(true)
    expect(persisted.console.version).toBe(2)
  })

  it('只有 console 的旧结构读取时补 pages 与 autoPage 默认值', () => {
    localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ console: { version: 1, seenAt: 1, mode: 'skipped' } }))
    setActivePinia(createPinia())
    const store = useTourStore()
    expect(store.pages).toEqual({})
    expect(store.autoPage).toBe(true)
    expect(store.shouldAutoStart(1)).toBe(false)
  })

  it('损坏的 JSON 与字段类型错误按未看过处理', () => {
    localStorage.setItem(TOUR_STORAGE_KEY, '{bad')
    setActivePinia(createPinia())
    expect(useTourStore().shouldAutoStart(1)).toBe(true)

    localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ console: { version: 'x', seenAt: 1, mode: 'completed' } }))
    setActivePinia(createPinia())
    expect(useTourStore().shouldAutoStart(1)).toBe(true)

    localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ console: null }))
    setActivePinia(createPinia())
    expect(useTourStore().shouldAutoStart(1)).toBe(true)
  })

  it('localStorage 不可用时降级为内存态，同一会话不重复启动', () => {
    const getItem = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied')
    })
    const setItem = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied')
    })
    const removeItem = vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('denied')
    })
    setActivePinia(createPinia())
    const store = useTourStore()
    expect(store.shouldAutoStart(1)).toBe(true)
    store.markSeen('completed', 1)
    expect(store.shouldAutoStart(1)).toBe(false)
    expect(() => store.reset()).not.toThrow()
    expect(store.shouldAutoStart(1)).toBe(true)
    getItem.mockRestore()
    setItem.mockRestore()
    removeItem.mockRestore()
  })
})
