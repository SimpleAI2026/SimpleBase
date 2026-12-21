// 文件说明：会话导航的新建 / 重命名 / 删除动作（从 useThreadNavigation 拆出以降低圈复杂度）。
// 用法：由 useThreadNavigation 注入项目 / 分区 / 列表与 detach / selectThread 回调，返回三个动作函数。
// 主要符号：ThreadActionsOptions、createThreadActions。
import { toast } from 'vue-sonner'
import { api } from '@/services/api'
import { t } from '@/locales'
import type { ComputedRef, Ref } from 'vue'
import type { AgentTag, AgentThread, AgentThreadCreateOptions, ChatMsg } from '@/services/types'
import { errorMessage } from '@/utils/format'
import type { useAgentWorkspace } from '@/composables/useAgentWorkspace'

export interface ThreadActionsOptions {
  projectId: () => string
  tags: Ref<AgentTag[]>
  section: Ref<string>
  threadId: Ref<string>
  chatMessages: Ref<ChatMsg[]>
  sectionThreads: ComputedRef<AgentThread[]>
  ws: ReturnType<typeof useAgentWorkspace>
  settle: (hasData: boolean) => void
  replaceQuery: (patch: Record<string, string | undefined>) => void
  detachRun: () => void
  /** 停止当前运行（删除会话前先停）。 */
  stop: () => void | Promise<void>
  /** 删除当前会话后切到同分区首条。 */
  selectThread: (id: string) => Promise<void>
}

export function createThreadActions(opts: ThreadActionsOptions) {
  /**
   * 新建会话：所有标签都建协作会话，成员与路由规则由标签配置决定；
   * 会话类型缺省按标签推断（告警 → alert、统计 → statistics、定时 → scheduled）。
   */
  async function resetThread() {
    opts.detachRun()
    const projectId = opts.projectId()
    const sec = opts.section.value
    if (!opts.tags.value.some((item) => item.id === sec)) return
    const createOpts: AgentThreadCreateOptions = {
      title: t('nav.agents'),
      tagId: sec,
      dispatchMode: 'collaborative',
      source: 'workspace'
    }
    try {
      const th = await api.agentThreads.create(projectId, createOpts)
      if (opts.projectId() !== projectId || opts.section.value !== sec) return
      opts.ws.unshiftThread(sec, th)
      opts.threadId.value = th.id
      opts.chatMessages.value = []
      opts.settle(false)
      opts.replaceQuery({ thread: th.id })
    } catch (e) {
      toast.error(errorMessage(e, t('pages.agents.createThreadFailed')))
    }
  }

  async function renameThread(id: string, title: string) {
    try {
      const renamed = await api.agentThreads.rename(opts.projectId(), id, title)
      opts.ws.replaceThread(opts.section.value, renamed)
    } catch (e) { toast.error(errorMessage(e, t('pages.agents.renameFailed'))) }
  }

  async function removeThread(id: string) {
    void opts.stop()
    try {
      await api.agentThreads.remove(opts.projectId(), id)
      opts.ws.removeThread(opts.section.value, id)
      if (opts.threadId.value === id) {
        opts.threadId.value = ''
        // 分区还有会话就切首条（selectThread 会写 thread）；否则回到总览空态（不再自动建会话），
        // 同时删掉地址栏的 thread，免得刷新后再去请求已删除的会话。tag 等其余参数由 replaceQuery 合并保留。
        if (opts.sectionThreads.value.length) await opts.selectThread(opts.sectionThreads.value[0].id)
        else opts.replaceQuery({ thread: undefined })
      }
    } catch (e) { toast.error(errorMessage(e, t('pages.agents.deleteThreadFailed'))) }
  }

  return { resetThread, renameThread, removeThread }
}
