// agent-collab-events.ts — 协作轮次的事件应用层。
//
// 从 useAgentCollaboration 拆出（A-01）：任务占位与 upsert、帧驱动的任务状态、
// 快照合并（syncTasks）、运行态与气泡绑定。共享状态（turn / runtimes / messages）
// 经 createCollabEvents(deps) 注入，本层不持有连接与生命周期（留在 useAgentCollaboration）。
//
// 调用架构：useAgentCollaboration → createCollabEvents；agent-collab-plan 复用本层的
// ensureTurnContainer / ensureRuntime / ensureBubble / syncTasks。
import { computed, type Ref } from 'vue'
import type { AgentPlanDecision, AgentQuestionEvent, AgentTask, AgentTaskEvent, AgentTurn, ChatMsg } from '@/services/types'

/** 单个任务在界面上的运行态。 */
export interface TaskRuntime {
  task: AgentTask
  /** 该任务的流式正文（多个子 run 会追加到同一任务）。 */
  content: string
  thinking: string
  toolCalls: NonNullable<ChatMsg['toolCalls']>
  runId?: string
  error?: string
}

/** 待确认的工具调用（按 run + call 索引）。 */
export interface PendingConfirmation {
  runId: string
  callId: string
  argv: string[]
  message: string
}

/** 群轮次里某个子 run 正在等待回答的提问（run 停下等人，不判轮次失败）。 */
export interface PendingQuestion {
  runId: string
  callId: string
  /** 轮次任务 ID：气泡按它定位，与 showQuestion 一起决定卡片挂在哪。 */
  taskId?: string
  question: AgentQuestionEvent
}

export interface PendingPlan {
  turnId: string
  decision: AgentPlanDecision
}

export interface CollabEventsDeps {
  turn: Ref<AgentTurn | null>
  runtimes: Record<string, TaskRuntime>
  /** 现有会话消息（由页面持有）：工具卡与正文仍写回这里。 */
  messages: () => ChatMsg[]
  /** 当前帧归属（由 useAgentCollaboration 的 onFrameContext 维护）。 */
  frameContext: () => { runId: string; agentId: string }
}

/**
 * 建立事件应用层。所有函数保持拆分前的实现语义：
 * upsertTask 只补空字段不覆盖快照状态；syncTasks 以服务端为准、保留 runtime 正文。
 */
export function createCollabEvents(deps: CollabEventsDeps) {
  const { turn, runtimes } = deps
  const tasks = computed(() => turn.value?.tasks ?? [])

  function runtimeOf(taskId: string): TaskRuntime | undefined {
    return runtimes[taskId]
  }

  /** runtimeByRun 按子 run id 找运行态（二级续接的内容帧归属）。 */
  function runtimeByRun(runId: string): TaskRuntime | undefined {
    return Object.values(runtimes).find((rt) => rt.runId === runId)
  }

  function ensureRuntime(task: AgentTask): TaskRuntime {
    if (!runtimes[task.id]) {
      runtimes[task.id] = { task, content: '', thinking: '', toolCalls: [] }
    }
    runtimes[task.id].task = task
    return runtimes[task.id]
  }

  /** 快照未到时建立最小轮次容器（拿到真实快照后由 syncTasks 覆盖）。 */
  function ensureTurnContainer(turnId: string): void {
    if (turn.value) return
    turn.value = {
      id: turnId,
      threadId: '',
      status: 'running',
      version: 0,
      createdAt: '',
      updatedAt: '',
      tasks: [],
      lastEventSeq: 0
    }
  }

  /**
   * 建立或更新一条任务（帧驱动的唯一入口）。
   *
   * 轮次快照是异步的，帧可能先到；这里用帧里的最小字段建占位任务，
   * 后续 syncTasks 用服务端快照覆盖，内容（正文/工具卡）保留在 runtime 里。
   */
  function upsertTask(seed: Pick<AgentTask, 'id' | 'seq' | 'targetKind' | 'targetId' | 'instruction' | 'status'>): AgentTask {
    const existing = tasks.value.find((t) => t.id === seed.id)
    if (existing) {
      // 只补空字段，不覆盖已由快照填好的状态。
      if (!existing.targetId) existing.targetId = seed.targetId
      if (!existing.instruction) existing.instruction = seed.instruction
      ensureRuntime(existing)
      return existing
    }
    const task: AgentTask = {
      id: seed.id,
      turnId: turn.value?.id ?? '',
      seq: seed.seq,
      targetKind: seed.targetKind,
      targetId: seed.targetId,
      instruction: seed.instruction,
      status: seed.status,
      attempt: 0,
      dependsOn: [],
      version: 0,
      createdAt: new Date().toISOString()
    }
    ensureTurnContainer(task.turnId)
    turn.value!.tasks.push(task)
    ensureRuntime(task)
    return task
  }

  /** 由 SSE 帧更新任务状态（不依赖快照刷新）。 */
  function applyTaskEvent(ev: AgentTaskEvent): void {
    const target = ev.taskId
      ? upsertTask({
          id: ev.taskId,
          seq: ev.index,
          targetKind: ev.targetKind ?? 'agent',
          targetId: ev.agentId ?? '',
          instruction: ev.message ?? '',
          status: ev.status
        })
      : tasks.value.find((t) => t.seq === ev.index)
    if (!target) return
    if (ev.agentId && !target.targetId) target.targetId = ev.agentId
    if (ev.ref) target.ref = ev.ref
    if (ev.dependsOn) target.dependsOn = ev.dependsOn
    if (ev.result) target.result = ev.result
    if (ev.runId) target.runId = ev.runId
    target.status = ev.status as AgentTask['status']
    const runtime = ensureRuntime(target)
    runtime.task = target
    if (ev.runId) runtime.runId = ev.runId
    // 气泡在任务出现时即按 taskId 建好（applyPlan / 这里），token 实时写入；
    // 任务结束不再另插一条「结果气泡」（修复 CB-FE-04 的重复气泡）。
    if (target.targetKind === 'agent' && ev.status !== 'pending') ensureBubble(target)
    // 任务结束但气泡还没有正文（没有收到流式帧）：用任务帧携带的结果回填，避免留下空气泡。
    if (target.targetKind === 'agent' && ev.result && !runtime.content.trim()) {
      runtime.content = ev.result
      const bubble = bubbleOf(target)
      if (bubble && !bubble.content.trim()) bubble.content = ev.result
    }
  }

  /**
   * activeRuntime 返回当前帧所属任务的运行态。
   *
   * 优先用帧上下文（agentId / runId）精确匹配；都没有时才回退到
   * 「最后一个 running 任务」，保证单助手/无上下文的旧帧仍能工作。
   */
  function activeRuntime(scope?: { runId?: string; agentId?: string }): TaskRuntime | undefined {
    const framed = deps.frameContext()
    const currentRunId = scope?.runId ?? framed.runId
    const currentAgentId = scope?.agentId ?? framed.agentId
    if (currentRunId) {
      const byRun = Object.values(runtimes).find((rt) => rt.runId === currentRunId)
      if (byRun) return byRun
    }
    if (currentAgentId) {
      const list = tasks.value.filter((t) => t.targetId === currentAgentId && t.targetKind === 'agent')
      const candidate = list[list.length - 1]
      if (candidate) return ensureRuntime(candidate)
    }
    const runningTasks = tasks.value.filter((t) => t.status === 'running')
    const last = runningTasks[runningTasks.length - 1]
    if (last) return ensureRuntime(last)
    const all = Object.values(runtimes)
    return all[all.length - 1]
  }

  /**
   * bubbleOf 找到任务对应的会话气泡：按 taskId 绑定（修复 CB-FE-03）。
   * 不能按 agentId 找：同一助手在历史里回答过、或同一轮有两个任务指向同一助手时，
   * 按 agentId 会把新 token 写进旧气泡。
   */
  function bubbleOf(task: AgentTask): ChatMsg | undefined {
    return deps.messages().find((m) => m.role === 'assistant' && m.taskId === task.id)
  }

  /** ensureBubble 为任务补一条 assistant 气泡（没有就建）；已流式到达的正文 / 工具卡一并带上。 */
  function ensureBubble(task: AgentTask): ChatMsg {
    const found = bubbleOf(task)
    if (found) return found
    const rt = runtimes[task.id]
    const bubble: ChatMsg = {
      role: 'assistant',
      content: rt?.content ?? '',
      toolCalls: rt?.toolCalls.length ? [...rt.toolCalls] : undefined,
      agentId: task.targetId,
      taskId: task.id,
      turnId: task.turnId
    }
    deps.messages().push(bubble)
    return bubble
  }

  /** syncToolCards 把任务内的工具卡同步到气泡（触发重渲染）。 */
  function syncToolCards(rt: TaskRuntime): void {
    const bubble = bubbleOf(rt.task)
    if (bubble) bubble.toolCalls = [...rt.toolCalls]
  }

  /**
   * 用快照覆盖本地任务（以服务端为准，保留已流式正文）。
   *
   * 轮次快照可能还没拉到（/turns 是异步的），但任务帧已经先到：
   * 这种情况下按任务建一个最小轮次容器，保证 tasks / progress 派生立即可用。
   */
  function syncTasks(list: AgentTask[]): void {
    const current = turn.value
    if (!current) {
      turn.value = {
        id: list[0]?.turnId || '',
        threadId: '',
        status: 'running',
        version: 0,
        createdAt: '',
        updatedAt: '',
        tasks: list,
        lastEventSeq: 0
      }
    } else {
      current.tasks = list
    }
    for (const task of list) {
      ensureRuntime(task)
      // 切回会话 / 重连后，仍在执行的任务没有服务端消息（run 未结束），补回它的实时气泡。
      if (task.targetKind === 'agent' && task.status !== 'pending' && task.status !== 'completed') ensureBubble(task)
    }
  }

  function clearRuntimes(): void {
    for (const key of Object.keys(runtimes)) delete runtimes[key]
  }

  return {
    runtimeOf,
    runtimeByRun,
    ensureRuntime,
    ensureTurnContainer,
    upsertTask,
    applyTaskEvent,
    activeRuntime,
    bubbleOf,
    ensureBubble,
    syncToolCards,
    syncTasks,
    clearRuntimes
  }
}


/** 协作事件应用层的返回类型。 */
export type CollabEvents = ReturnType<typeof createCollabEvents>
