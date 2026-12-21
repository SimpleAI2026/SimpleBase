// 文件说明：useGlobalRunsFeed.ts — 全局运行监控（pages/AgentRuns.vue）的数据编排。
//
// 用法 / 调用架构：
//   运行流需要「筛选 + 防抖搜索 + 服务端分页 + 自动刷新」四件事，
//   这里把它们收敛成一个 feed 状态对象：页面只绑定筛选控件与列表。
//   搜索输入与生效查询分开（防抖），翻页与刷新都走同一条 load 路径。
//
// 主要符号：useGlobalRunsFeed
import { computed, onScopeDispose, ref, watch } from 'vue'
import { api } from '@/services/api'
import { useLoadState } from './useLoadState'
import { toRunView, type RunView } from '@/components/agent/agent-view'

/** 搜索防抖间隔。 */
export const RUNS_SEARCH_DEBOUNCE_MS = 300
/** 自动刷新间隔。 */
export const RUNS_POLL_MS = 5000

export interface UseGlobalRunsFeedOptions {
  projectId: () => string
  /** 每页条数。 */
  pageSize?: number
}

/**
 * useGlobalRunsFeed：运行流数据层。
 *
 * - 状态 / 来源 / 关键词过滤全部走服务端（GET /agent-runs），不本地过滤；
 * - 关键词输入 300ms 防抖后才生效，避免每敲一个字打一次接口；
 * - 自动刷新可关；关闭后仍可手动刷新。
 */
export function useGlobalRunsFeed(opts: UseGlobalRunsFeedOptions) {
  const pageSize = opts.pageSize ?? 20
  const status = ref('')
  const source = ref('')
  const searchInput = ref('')
  const query = ref('')
  const page = ref(1)
  const total = ref(0)
  const runs = ref<RunView[]>([])
  const autoRefresh = ref(true)
  const state = useLoadState({ fallback: 'pages.agentRuns.loadFailed' })

  const pageCount = computed(() => Math.max(1, Math.ceil(total.value / pageSize)))

  type RunsResponse = Awaited<ReturnType<typeof api.agents.runs>>

  /** 当前生效的查询条件快照：静默刷新据此判断结果是否已过期。 */
  function querySignature(): string {
    return [opts.projectId(), status.value, source.value, query.value, page.value].join('|')
  }

  function requestRuns(projectId: string): Promise<RunsResponse> {
    return api.agents.runs(projectId, {
      status: status.value || undefined,
      source: source.value || undefined,
      q: query.value || undefined,
      limit: pageSize,
      offset: (page.value - 1) * pageSize
    })
  }

  /** 把响应写入列表；返回是否有可展示的记录（空结果必须走空态，而不是只剩表头）。 */
  function applyRuns(data: RunsResponse): boolean {
    runs.value = (data.runs ?? []).map(toRunView)
    total.value = data.total ?? runs.value.length
    if (page.value > pageCount.value) page.value = pageCount.value
    return runs.value.length > 0
  }

  /**
   * 拉取运行流。`silent` 只给定时器 tick 用：当前已显示空态时不经 `state.run`
   * （它会置 pending，把空态换成不可见占位，每个轮询周期闪一次）；取回非空才切到列表，
   * 仍为空 / 失败都不动状态。有前台加载在途、或查询条件已变化时丢弃结果。
   */
  async function load(options: { silent?: boolean } = {}): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    const showingEmpty = state.settled.value && !state.hasData.value && !state.error.value
    if (options.silent && showingEmpty) {
      if (state.pending.value) return
      const stamp = querySignature()
      try {
        const data = await requestRuns(projectId)
        if (stamp !== querySignature() || state.pending.value) return
        if (applyRuns(data)) state.settle(true)
      } catch {
        // 静默：失败等下一个周期，不弹 toast、不进入错误态。
      }
      return
    }
    await state.run(async () => applyRuns(await requestRuns(projectId)))
  }

  /** 重新从第一页拉取（筛选变化时用）。 */
  async function reload(): Promise<void> {
    page.value = 1
    await load()
  }

  let debounceTimer: ReturnType<typeof setTimeout> | null = null
  watch(searchInput, (value) => {
    if (debounceTimer) clearTimeout(debounceTimer)
    debounceTimer = setTimeout(() => {
      query.value = value.trim()
      void reload()
    }, RUNS_SEARCH_DEBOUNCE_MS)
  })

  watch(status, () => {
    void reload()
  })
  watch(source, () => {
    void reload()
  })

  let timer: ReturnType<typeof setInterval> | null = null
  function startPolling(): void {
    stopPolling()
    timer = setInterval(() => {
      if (!autoRefresh.value) return
      if (typeof document !== 'undefined' && document.hidden) return
      void load({ silent: true })
    }, RUNS_POLL_MS)
  }
  function stopPolling(): void {
    if (timer) clearInterval(timer)
    timer = null
  }

  watch(autoRefresh, (enabled) => {
    if (enabled) startPolling()
    else stopPolling()
  })

  onScopeDispose(() => {
    if (debounceTimer) clearTimeout(debounceTimer)
    stopPolling()
  })

  return {
    status,
    source,
    searchInput,
    query,
    page,
    pageSize,
    pageCount,
    total,
    runs,
    autoRefresh,
    state,
    load,
    reload,
    startPolling,
    stopPolling
  }
}
