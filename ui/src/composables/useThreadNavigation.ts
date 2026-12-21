import type { ComputedRef, Ref } from 'vue'
import { toast } from 'vue-sonner'
import { api } from '@/services/api'
import { t } from '@/locales'
import type { AgentTag, AgentThread, ChatMsg } from '@/services/types'
import { toChatMessages } from '@/utils/chat-messages'
import type { useAgentConversation } from '@/composables/useAgentConversation'
import type { useAgentCollaboration } from '@/composables/useAgentCollaboration'
import type { useAgentWorkspace } from '@/composables/useAgentWorkspace'
import { createThreadResumer } from '@/composables/agent-thread-resume'
import { createThreadActions } from '@/composables/agent-thread-actions'

/** 当前群首屏 / 续页的单页条数（侧栏预取其他群沿用 workspace 默认值）。 */
export const SECTION_PAGE_SIZE = 50

/** 首屏选中：优先地址栏 `?thread=` 命中的会话，否则分区首条。 */
function pickSectionThread(query: unknown, threads: AgentThread[]): string {
  const queryId = typeof query === 'string' ? query : ''
  if (queryId && threads.some((th) => th.id === queryId)) return queryId
  return threads[0]?.id || ''
}

/** useLoadState 的 `run` / `settle`：页面把会话加载态传进来，这里只负责驱动。 */
export interface ThreadLoadRunner {
  run: (task: () => Promise<boolean>, opts?: { replace?: boolean }) => Promise<unknown>
  settle: (hasData: boolean) => void
}

export interface UseThreadNavigationOptions {
  projectId: () => string
  tags: Ref<AgentTag[]>
  section: Ref<string>
  threadId: Ref<string>
  chatMessages: Ref<ChatMsg[]>
  sectionThreads: ComputedRef<AgentThread[]>
  sectionCursor: ComputedRef<string>
  sending: ComputedRef<boolean>
  ws: ReturnType<typeof useAgentWorkspace>
  conv: ReturnType<typeof useAgentConversation>
  collab?: ReturnType<typeof useAgentCollaboration>
  isCollaborative?: () => boolean
  load: ThreadLoadRunner
  /** 当前 URL 里的 `?thread=`：首次进入 / 刷新时恢复选中。 */
  queryThread: () => unknown
  replaceQuery: (patch: Record<string, string | undefined>) => void
  moduleOf: (agentId: string) => string | undefined
  /** 停止当前运行（删除会话前先停）。 */
  stop: () => void | Promise<void>
}

/**
 * 会话导航：切分区 / 选会话 / 新建 / 删除 / 重命名 / 加载消息并续接后台 run。
 *
 * 竞态都在这里收口：项目或分区在请求期间切换时，旧响应既不写列表也不写消息。
 */
export function useThreadNavigation(opts: UseThreadNavigationOptions) {
  const { ws, conv } = opts

  /** 切换会话 / 助手：断开并清理前台状态，后端 run 继续，回到该会话时自动续接。 */
  function detachRun() {
    conv.clear()
    opts.collab?.clear()
  }

  /** 任务 run_id → 归属（群轮次结束后刷新消息时保留「来自 Plan」引用）。 */
  function taskOfRun(): ((runId: string) => { taskId: string; turnId: string } | undefined) | undefined {
    const tasks = opts.collab?.tasks.value ?? []
    if (!tasks.length) return undefined
    const byRun = new Map(tasks.filter((task) => task.runId).map((task) => [task.runId as string, { taskId: task.id, turnId: task.turnId }] as const))
    return (runId) => byRun.get(runId)
  }

  const { resumeActiveRun } = createThreadResumer({
    projectId: opts.projectId,
    threadId: opts.threadId,
    chatMessages: opts.chatMessages,
    sending: () => opts.sending.value,
    conv,
    collab: () => opts.collab,
    isCollaborative: () => opts.isCollaborative?.() ?? false,
    moduleOf: opts.moduleOf,
    refreshThreads: () => refreshThreads()
  })

  async function loadThreadMessages(id: string): Promise<boolean> {
    const msgs = await api.agentThreads.messages(opts.projectId(), id)
    if (opts.threadId.value !== id) return false
    opts.chatMessages.value = toChatMessages(msgs, opts.moduleOf, taskOfRun())
    if (!opts.isCollaborative?.()) {
      // 固定助手会话：从历史 plan 调用重放当前计划，Plan 卡在重新打开会话后仍可见。
      opts.conv.seedPlan?.(opts.chatMessages.value)
    }
    void resumeActiveRun(id)
    return opts.chatMessages.value.length > 0
  }

  /**
   * 轮次结束后刷新当前会话消息（不续接 run、不改选中）：以落库的正文与工具卡为准。
   * 正在发送时不刷新，避免打断实时气泡。
   */
  async function reloadThreadMessages(): Promise<void> {
    const id = opts.threadId.value
    if (!id || opts.sending.value) return
    const msgs = await api.agentThreads.messages(opts.projectId(), id).catch(() => null)
    if (msgs === null || opts.threadId.value !== id || opts.sending.value) return
    // 读到空列表而当前明明有消息：多半是落库尚未可见，保留实时气泡，不用空结果把对话擦掉。
    if (!msgs.length && opts.chatMessages.value.length) return
    opts.chatMessages.value = toChatMessages(msgs, opts.moduleOf, taskOfRun())
  }

  async function selectThread(id: string) {
    if (!id) return
    // 深链/总览的线程可能不在当前分区列表：先补齐再选（404 → 会话不存在提示）。
    if (!opts.sectionThreads.value.some((thread) => thread.id === id)) {
      // api-mock 的 get 默认返回 undefined（非 Promise）：Promise.resolve 让同步值也走 catch 路径。
      const th = await Promise.resolve(api.agentThreads.get(opts.projectId(), id)).catch(() => null)
      if (!th?.tag_id) {
        toast.error(t('components.agentWorkspace.threadNotFound'))
        return
      }
      if (th.tag_id !== opts.section.value) await selectSection(th.tag_id)
      ws.unshiftThread(opts.section.value, th)
    }
    detachRun()
    opts.threadId.value = id
    opts.replaceQuery({ thread: id })
    await opts.load.run(async () => loadThreadMessages(id), { replace: true })
  }

  /** 切换标签：重置会话列表并按 query 或首条恢复选中。 */
  async function selectSection(id: string) {
    if (!id || id === opts.section.value) return
    detachRun()
    opts.section.value = id
    opts.threadId.value = ''
    opts.replaceQuery({ thread: undefined, tag: id === 'general' ? undefined : id })
    await loadSectionThreads()
  }

  /** 拉当前分区的会话列表（首页 50 条 + 游标），并选中 query 指定的会话或首条。 */
  async function loadSectionThreads() {
    const sec = opts.section.value
    await opts.load.run(async () => {
      // 项目或分区可能在取数期间切换：workspace 的 seq / isCurrent 守卫让旧响应不落地（返回 null）。
      const threads = await ws.loadFirstPage(sec, SECTION_PAGE_SIZE, () => opts.section.value === sec)
      if (!threads) return false
      const selected = pickSectionThread(opts.queryThread(), threads)
      if (selected) {
        opts.threadId.value = selected
        opts.replaceQuery({ thread: selected })
        return loadThreadMessages(selected)
      }
      // 分区无会话：展示总览空态，不自动建会话。
      opts.threadId.value = ''
      return false
    }, { replace: true })
  }

  /** 当前标签加载下一页：竞态与去重在 workspace，这里只负责失败 toast。 */
  async function loadMoreSectionThreads() {
    const sec = opts.section.value
    if (!opts.sectionCursor.value) return
    await ws.loadMore(sec, SECTION_PAGE_SIZE)
    const page = ws.pageOf(sec)
    if (page.error) toast.error(page.error)
  }

  function reloadThread() {
    if (opts.threadId.value) void selectThread(opts.threadId.value)
    else void loadSectionThreads()
  }

  /** run 结束后刷新当前分区列表（标题/预览可能变化）；失败静默，保留本地新建但服务端未收录的会话。 */
  function refreshThreads() {
    void ws.refreshFirstPage(opts.section.value, SECTION_PAGE_SIZE)
  }

  const { resetThread, renameThread, removeThread } = createThreadActions({
    projectId: opts.projectId,
    tags: opts.tags,
    section: opts.section,
    threadId: opts.threadId,
    chatMessages: opts.chatMessages,
    sectionThreads: opts.sectionThreads,
    ws,
    settle: (hasData) => opts.load.settle(hasData),
    replaceQuery: (patch) => opts.replaceQuery(patch),
    detachRun,
    stop: () => opts.stop(),
    selectThread
  })

  /** 侧栏新建会话：按钮带群 ID，先切分区再建。 */
  async function createThreadInGroup(id: string) {
    if (id !== opts.section.value) await selectSection(id)
    await resetThread()
  }

  /** 侧栏点会话：跨群时先切分区，再选中。 */
  async function selectThreadInGroup(id: string, groupId: string) {
    if (groupId && groupId !== opts.section.value) await selectSection(groupId)
    await selectThread(id)
  }

  return {
    detachRun,
    loadThreadMessages,
    reloadThreadMessages,
    selectThread,
    selectSection,
    loadSectionThreads,
    loadMoreSectionThreads,
    reloadThread,
    resetThread,
    renameThread,
    removeThread,
    refreshThreads,
    createThreadInGroup,
    selectThreadInGroup
  }
}
