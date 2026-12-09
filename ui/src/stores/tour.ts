import { defineStore } from 'pinia'

/**
 * 使用引导的已读状态（独立于 sb_settings_v1：生命周期与读写频率不同）。
 * 每条引导（全局 `console` 与各页面）一条记录，`version` 随步骤改版递增，
 * 低于当前版本的记录视为未看过，改版后会重新触发一次。
 *
 * 存储结构（sb_tour_v1）：
 *   { console: {version,seenAt,mode}, pages: { <pageId>: {...} }, autoPage: true }
 * `console` 保留在顶层是为了兼容只有全局引导时的旧结构；读取时自动补默认值。
 */
export const TOUR_STORAGE_KEY = 'sb_tour_v1'

export type TourSeenMode = 'completed' | 'skipped'

export interface TourRecord {
  version: number
  seenAt: number
  mode: TourSeenMode
}

interface TourState {
  console: TourRecord | null
  pages: Record<string, TourRecord>
  /** 页面引导自动播放开关（手动入口不受影响）。 */
  autoPage: boolean
}

function isRecord(v: unknown): v is TourRecord {
  if (!v || typeof v !== 'object') return false
  const r = v as Partial<TourRecord>
  return typeof r.version === 'number' && typeof r.seenAt === 'number' && (r.mode === 'completed' || r.mode === 'skipped')
}

function load(): TourState {
  const empty: TourState = { console: null, pages: {}, autoPage: true }
  try {
    const raw = localStorage.getItem(TOUR_STORAGE_KEY)
    if (!raw) return empty
    const parsed = JSON.parse(raw) as Partial<Record<keyof TourState, unknown>>
    const pages: Record<string, TourRecord> = {}
    if (parsed.pages && typeof parsed.pages === 'object') {
      for (const [k, v] of Object.entries(parsed.pages as Record<string, unknown>)) {
        if (isRecord(v)) pages[k] = v
      }
    }
    return {
      console: isRecord(parsed.console) ? parsed.console : null,
      pages,
      autoPage: typeof parsed.autoPage === 'boolean' ? parsed.autoPage : true
    }
  } catch {
    return empty
  }
}

export const useTourStore = defineStore('tour', {
  state: (): TourState => load(),
  actions: {
    persist() {
      try {
        localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ console: this.console, pages: this.pages, autoPage: this.autoPage }))
      } catch {
        // localStorage 不可用（隐私模式等）：只保留内存态
      }
    },
    /** 当前版本未看过才自动启动；读写失败时内存态兜底，同一会话不会重复弹。 */
    shouldAutoStart(version: number): boolean {
      return !this.hasSeen('console', version)
    },
    hasSeen(id: string, version: number): boolean {
      const r = id === 'console' ? this.console : this.pages[id]
      return Boolean(r && r.version >= version)
    },
    /** 写入已读。重放不覆盖已有记录（避免把 completed 改成 skipped）。 */
    markSeen(mode: TourSeenMode, version: number, id = 'console') {
      const rec: TourRecord = { version, seenAt: Date.now(), mode }
      if (id === 'console') this.console = rec
      else this.pages[id] = rec
      this.persist()
    },
    setAutoPage(on: boolean) {
      if (on && !this.autoPage) this.pages = {}
      this.autoPage = on
      this.persist()
    },
    /** 只清全局引导；页面引导见 resetPage / resetAll。 */
    reset() {
      this.console = null
      this.persist()
    },
    resetPage(id: string) {
      delete this.pages[id]
      this.persist()
    },
    resetAll() {
      this.console = null
      this.pages = {}
      this.persist()
    }
  }
})
