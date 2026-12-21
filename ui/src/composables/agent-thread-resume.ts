// 文件说明：会话导航的后台续接逻辑（从 useThreadNavigation 拆出以降低圈复杂度）。
// 用法：由 useThreadNavigation 注入项目 / 选中态 / 会话消息与 attach 回调，返回 resumeActiveRun。
// 主要符号：ThreadResumeOptions、createThreadResumer。
import { api } from '@/services/api'
import type { Ref } from 'vue'
import type { ChatMsg } from '@/services/types'
import { toChatMessages } from '@/utils/chat-messages'
import type { useAgentConversation } from '@/composables/useAgentConversation'
import type { useAgentCollaboration } from '@/composables/useAgentCollaboration'

/** 可续接（或仅需刷新快照）的协作轮次状态。 */
const RESUMABLE_TURN_STATUSES = new Set([
  'running',
  'planning',
  'awaiting_plan_confirm',
  'waiting_human',
  'failed',
  'interrupted'
])

export interface ThreadResumeOptions {
  projectId: () => string
  threadId: Ref<string>
  chatMessages: Ref<ChatMsg[]>
  sending: () => boolean
  conv: ReturnType<typeof useAgentConversation>
  collab: () => ReturnType<typeof useAgentCollaboration> | undefined
  isCollaborative?: () => boolean
  moduleOf: (agentId: string) => string | undefined
  refreshThreads: () => void
}

export function createThreadResumer(opts: ThreadResumeOptions) {
  /**
   * 回到会话时续接后台仍在运行的 run：切换界面只断开 SSE，不取消 run，
   * 这里查最新一次 run，仍在运行就回放事件并继续跟随。
   */
  async function resumeActiveRun(id: string) {
    if (opts.sending()) return
    const projectId = opts.projectId()
    const collab = opts.collab()
    if (collab && opts.isCollaborative?.()) {
      const turns = await api.agentThreads.turns(projectId, id, 1).catch(() => [])
      const latest = turns?.[0]
      if (opts.threadId.value !== id || opts.sending()) return
      if (latest) {
        // 未终态：续接实时流；failed / interrupted：只刷新快照，让「继续本轮」入口出现（不自动续跑）。
        if (RESUMABLE_TURN_STATUSES.has(latest.status)) {
          await collab.refresh(latest.id)
        }
        return
      }
    }
    const runs = await api.agentThreads.runs(projectId, id, 1).catch(() => [])
    const run = runs?.[0]
    if (opts.threadId.value !== id || opts.sending()) return
    if (!run || (run.status !== 'running' && run.status !== 'queued')) return
    opts.conv.attach(run.id, {
      module: opts.moduleOf(run.agent_id),
      onEnd: () => opts.refreshThreads(),
      // 事件缓存已过期等：重新拉一次已落库的消息。
      onError: () => {
        void api.agentThreads.messages(projectId, id).then((list) => {
          if (opts.threadId.value !== id || opts.sending()) return
          opts.chatMessages.value = toChatMessages(list, opts.moduleOf)
        }).catch(() => undefined)
      }
    })
  }

  return { resumeActiveRun }
}
