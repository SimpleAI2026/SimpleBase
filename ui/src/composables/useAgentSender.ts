import { computed } from 'vue'
import type { ComputedRef, Ref } from 'vue'
import { toast } from 'vue-sonner'
import { t } from '@/locales'
import type { CloudAgent } from '@/services/api'
import type { AgentMentionTarget, AgentTask, AgentThread, AgentTurn, ChatMsg } from '@/services/types'
import { errorCode } from '@/utils/api-errors'
import { errorMessage } from '@/utils/format'
import type { useAgentConversation } from '@/composables/useAgentConversation'
import type { useAgentCollaboration } from '@/composables/useAgentCollaboration'

/** composer 提交的点名目标（与 AiChatComposer 的 MentionSendTarget 同构）。 */
export interface SendMentionTarget {
  agent_id?: string
  kind?: 'agent' | 'human'
}

/** 协作错误码 → 提示文案 key：命中即 warning 并结束，否则走通用 error。 */
export const COLLAB_WARNINGS: Record<string, string> = {
  agent_not_in_tag: 'components.agentWorkspace.agentNotInTag',
  group_member_unavailable: 'components.agentWorkspace.agentNotInTag',
  group_archived: 'components.agentWorkspace.groupArchived',
  turn_busy: 'components.agentWorkspace.turnBusy',
  human_assignee_required: 'components.agentWorkspace.humanRequired'
}

/** 协作轮次的错误提示：命中登记的码走 warning，其余走 error。 */
export function notifyCollabError(err: unknown): void {
  const key = COLLAB_WARNINGS[errorCode(err) ?? '']
  if (key) {
    toast.warning(t(key))
    return
  }
  toast.error(errorMessage(err, t('pages.agents.runFailed')))
}

/** 从 composer 提交的 mentions 里取出去重后的助手 id，并标记是否 @ 了「当前人」。 */
export function collectMentionTargets(mentions: SendMentionTarget[]): { agentIds: string[]; wantsHuman: boolean } {
  const agentIds: string[] = []
  let wantsHuman = false
  for (const m of mentions) {
    if (m.kind === 'human') {
      wantsHuman = true
      continue
    }
    const id = m.agent_id?.trim()
    if (id && !agentIds.includes(id)) agentIds.push(id)
  }
  return { agentIds, wantsHuman }
}

function lastMessage(list: ChatMsg[]): ChatMsg | undefined {
  return list[list.length - 1]
}

/** 末条 assistant 气泡所属的 run：刷新后 failedRunId 为空，从历史消息的 runId 还原重试入口。 */
function lastBubbleRunId(list: ChatMsg[]): string {
  const last = lastMessage(list)
  return last?.role === 'assistant' ? last.runId || '' : ''
}

function collabRecoveryReady(turn: AgentTurn | null, tasks: AgentTask[]): boolean {
  if (!turn) return false
  return ['failed', 'interrupted', 'waiting_human'].includes(turn.status) || tasks.some((task) => task.status === 'failed')
}

export interface UseAgentSenderOptions {
  threadId: Ref<string>
  draft: Ref<string>
  chatMessages: Ref<ChatMsg[]>
  conv: ReturnType<typeof useAgentConversation>
  collab: ReturnType<typeof useAgentCollaboration>
  sending: ComputedRef<boolean>
  activeThread: ComputedRef<AgentThread | undefined>
  activeThreadAgent: ComputedRef<CloudAgent | undefined>
  isCollaborativeThread: ComputedRef<boolean>
  activeCapabilityError: ComputedRef<string>
  rawAgentById: ComputedRef<Map<string, CloudAgent>>
  agentNamesById: ComputedRef<Record<string, string>>
  /** 当前群成员 id（群外助手不能点名）。 */
  sectionAgentIds: () => string[]
  /** 登录态才有「人」。 */
  hasUser: () => boolean
  /** 没有会话时先新建一个。 */
  resetThread: () => Promise<void>
  refreshThreads: () => void
  loadHumanTasks: () => Promise<void>
}

/**
 * 发送 / 重试 / 停止 / 人工待办回复。
 *
 * 协作会话（含旧 auto）走 /turns，允许一条消息里多个目标；固定助手的老会话走 /runs，只支持单目标。
 */
export function useAgentSender(opts: UseAgentSenderOptions) {
  const { conv, collab } = opts

  /** 最后一条消息失败时可重试：复用最近一次失败的 run（从头执行）。 */
  const canRetry = computed(() => {
    if (opts.sending.value) return false
    const last = lastMessage(opts.chatMessages.value)
    if (last?.role !== 'assistant') return false
    if (!last.error || last.retryable === false) return false
    return opts.isCollaborativeThread.value
      ? collabRecoveryReady(opts.collab.turn.value, opts.collab.tasks.value)
      : !!(conv.failedRunId.value || last.runId)
  })

  /** 最后一条消息「可继续」：保留历史与工具摘要，从中断处接着做。 */
  const canContinue = computed(() => {
    if (opts.sending.value) return false
    const last = lastMessage(opts.chatMessages.value)
    if (last?.role !== 'assistant' || !last.resumable) return false
    return opts.isCollaborativeThread.value
      ? collabRecoveryReady(opts.collab.turn.value, opts.collab.tasks.value)
      : true
  })

  /** 发送前校验：返回要提示的文案（空串 = 通过）。 */
  function validateMentions(agentIds: string[], mentioned: CloudAgent[], wantsHuman: boolean): string {
    if (wantsHuman && !opts.hasUser()) return t('components.agentWorkspace.humanRequired')
    if (agentIds.length && mentioned.length !== agentIds.length) return t('pages.agents.selectAgentFirst')
    // 群分区点名了群外助手：提示后保留草稿（服务端也会拒绝，这里提前说清楚）。
    const members = opts.sectionAgentIds()
    if (mentioned.some((a) => !members.includes(a.id))) return t('components.agentWorkspace.agentNotInTag')
    return opts.activeCapabilityError.value
  }

  /** 单助手 run 的结束 / 失败处理：`warnCode` 命中时 warning（可附带回调），否则 error。 */
  function runHandlers(warnCode: string, warnKey: string, onWarn?: () => void) {
    return {
      onEnd: () => opts.refreshThreads(),
      onError: (e: unknown) => {
        if (errorCode(e) === warnCode) {
          toast.warning(t(warnKey))
          onWarn?.()
          return
        }
        toast.error(errorMessage(e, t('pages.agents.runFailed')))
      }
    }
  }

  function mentionedAgents(agentIds: string[]): CloudAgent[] {
    return agentIds
      .map((id) => opts.rawAgentById.value.get(id))
      .filter((a): a is CloudAgent => !!a)
  }

  function startCollabTurn(content: string, agents: CloudAgent[], wantsHuman: boolean): void {
    const thread = opts.activeThread.value
    opts.draft.value = ''
    const targets: AgentMentionTarget[] = agents.map((a) => ({ kind: 'agent', id: a.id }))
    if (wantsHuman) targets.push({ kind: 'human', id: 'me' })
    if (!targets.length && thread?.agent_id) targets.push({ kind: 'agent', id: thread.agent_id })
    collab.start(opts.threadId.value, content, targets, thread?.thread_kind)
  }

  function startFixedRun(content: string, agentIds: string[], agents: CloudAgent[]): void {
    opts.draft.value = ''
    const threadAgentId = opts.activeThread.value?.agent_id
    // 无 @ 时回到会话绑定的助手（老语义：每个助手一份会话）。
    const targetIds = agentIds.length ? agentIds : threadAgentId ? [threadAgentId] : []
    conv.start(
      { content, mentions: targetIds.map((id) => ({ agent_id: id })), module: (agents[0] || opts.activeThreadAgent.value)?.module },
      runHandlers('agent_not_in_tag', 'components.agentWorkspace.agentNotInTag', () => { opts.draft.value = content })
    )
  }

  /**
   * 发送：一轮可以 @ 多位助手，全部执行（按依赖串行）。
   * 显式 @ 的目标交给服务端校验成员资格；无 @ 时由群路由提示词决定分工。
   */
  async function onSend(text: string, mentions: SendMentionTarget[]) {
    const content = text.trim()
    if (!content || opts.sending.value) return
    const { agentIds, wantsHuman } = collectMentionTargets(mentions)
    const agents = mentionedAgents(agentIds)
    const warning = validateMentions(agentIds, agents, wantsHuman)
    if (warning) {
      toast.warning(warning)
      return
    }
    if (!opts.threadId.value) await opts.resetThread()
    if (!opts.threadId.value) return
    // 协作会话：走 /turns（Plan 栅栏），允许一条消息里多个目标。
    if (opts.isCollaborativeThread.value) {
      startCollabTurn(content, agents, wantsHuman)
      return
    }
    // 固定助手的老会话：/runs 只支持单目标，多目标仍明确拒绝并保留草稿。
    if (agentIds.length > 1) {
      toast.warning(t('pages.agents.multipleAgentsNotSupported'))
      return
    }
    startFixedRun(content, agentIds, agents)
  }

  function findFailedTask(taskId: string | undefined): AgentTask | undefined {
    if (!taskId) return undefined
    return opts.collab.tasks.value.find((item) => item.id === taskId && item.status === 'failed')
  }

  function recoverCollab(preferTask: boolean): void {
    const turn = opts.collab.turn.value
    if (!turn) return
    const last = lastMessage(opts.chatMessages.value)
    const task = findFailedTask(last?.taskId)
    if (preferTask && task) {
      void opts.collab.retryTask(task.id)
      return
    }
    const human = opts.collab.tasks.value.find((item) => item.targetKind === 'human' && item.status === 'waiting_human')
    if (human) {
      void replyHumanTask(human.id, 'continue')
      return
    }
    if (turn.status === 'failed' || turn.status === 'interrupted') {
      void opts.collab.resume(turn.id)
      return
    }
    if (task) void opts.collab.retryTask(task.id)
  }

  /** 发送中或运行能力不可用：提示并阻断重试 / 继续。 */
  function recoveryBlocked(): boolean {
    if (opts.sending.value) return true
    if (opts.activeCapabilityError.value) {
      toast.warning(opts.activeCapabilityError.value)
      return true
    }
    return false
  }

  /**
   * 重试最近一次失败：普通 run 复用原消息。
   * 原助手已被删除/移出标签时服务端拒绝，提示重新发送。
   */
  function retryLast() {
    if (recoveryBlocked()) return
    if (opts.isCollaborativeThread.value) {
      recoverCollab(true)
      return
    }
    const list = opts.chatMessages.value
    const last = lastMessage(list)
    // 刷新后内存里的 failedRunId 已清空：退回历史消息携带的 runId（后端校验其为该线程最新失败 run）。
    const retryId = conv.failedRunId.value || lastBubbleRunId(list)
    if (!retryId) return
    // 移除末尾失败气泡（user 消息保留展示）。
    if (last?.role === 'assistant' && (last.error || last.canceled)) list.pop()
    conv.start(
      { content: '', mentions: [], retry_of_run_id: retryId },
      runHandlers('agent_unavailable', 'components.agentWorkspace.retryAgentUnavailable')
    )
  }

  /**
   * 继续：基于最后一条气泡所属的 run 续跑。
   * 失败气泡保留在原位（续跑不是重做，用户需要看到之前做到哪）。
   */
  function continueLast() {
    if (recoveryBlocked()) return
    const last = lastMessage(opts.chatMessages.value)
    if (last?.role !== 'assistant' || !last.resumable) return
    if (opts.isCollaborativeThread.value) {
      recoverCollab(false)
      return
    }
    const runId = conv.failedRunId.value || last.runId || conv.runId.value
    if (!runId) return
    conv.start(
      { content: '', mentions: [], continue_of_run_id: runId },
      runHandlers('agent_unavailable', 'components.agentWorkspace.retryAgentUnavailable')
    )
  }

  /** 停止：协作会话取消整轮（服务端置 canceled），固定助手会话沿用旧 stop。 */
  async function onStop() {
    if (opts.sending.value) {
      const reply = lastMessage(opts.chatMessages.value)
      if (reply?.role === 'assistant') reply.canceled = true
    }
    if (opts.isCollaborativeThread.value) {
      await collab.cancel()
      return
    }
    conv.stop()
  }

  /** 人工待办：回复并继续 / 无法处理（与工具审批严格分离）。 */
  async function replyHumanTask(taskId: string, outcome: 'continue' | 'unable', text?: string) {
    await collab.replyHuman(taskId, outcome, text)
    await opts.loadHumanTasks()
  }

  return { canRetry, canContinue, validateMentions, onSend, retryLast, continueLast, onStop, replyHumanTask }
}
