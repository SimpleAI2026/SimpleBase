// 文件说明：useAgentCapabilities.ts — 运行引擎可用性的三态探测（云助手四页共用）。
//
// 用法 / 调用架构：
//   能力接口 GET /agent-workspace-capabilities 只有在「成功返回」时才能给出结论。
//   请求失败（401 / 404 / 5xx / 网络中断）不是「引擎不可用」，而是「状态未知」：
//   页面显示可重试提示，但不阻断发送 —— 服务端仍会以 acp_unavailable /
//   llm_not_configured 兜底。四页共享同一套判定，避免各自在 catch 里写死
//   acpReady: false（这是「运行引擎不可用」误报的主要来源）。
//
// 主要符号：useAgentCapabilities / CapabilityState
import { computed, ref } from 'vue'
import { api } from '@/services/api'
import { t } from '@/locales'
import {
  capabilityFlags,
  type CapabilityFlags
} from '@/components/agent/agent-view'

/** 能力状态：加载中 / 未知（探测失败）/ 可用 / 已确认不可用。 */
export type CapabilityState =
  | { kind: 'loading' }
  | { kind: 'unknown' }
  | { kind: 'ready'; caps: CapabilityFlags }
  | { kind: 'blocked'; caps: CapabilityFlags }

export interface UseAgentCapabilitiesOptions {
  projectId: () => string
}

/** 前后端协议版本（SSE v4）。 */
const PROTOCOL_VERSION = 4

export function useAgentCapabilities(opts: UseAgentCapabilitiesOptions) {
  const state = ref<CapabilityState>({ kind: 'loading' })
  const pending = ref(false)
  let seq = 0

  /** 前后端版本不匹配：只有拿到响应才能判断。 */
  const versionMismatch = computed(() => {
    const caps = state.value.kind === 'ready' || state.value.kind === 'blocked' ? state.value.caps : null
    if (!caps || caps.protocolVersion <= 0) return false
    return caps.protocolVersion !== PROTOCOL_VERSION
  })

  /** 已明确不可用（探活失败 / 未启用 / 内核缺失）。未知不算不可用。 */
  const engineUnavailable = computed(() => state.value.kind === 'blocked')

  /** 项目模型出口是否已配置；未知时按「已配置」处理，避免误拦。 */
  const modelConfigured = computed(() => {
    const caps = state.value.kind === 'ready' || state.value.kind === 'blocked' ? state.value.caps : null
    return caps ? caps.llmConfigured !== false : true
  })

  /** 原始能力快照（加载中 / 未知时为 null）。 */
  const caps = computed<CapabilityFlags | null>(() =>
    state.value.kind === 'ready' || state.value.kind === 'blocked' ? state.value.caps : null
  )

  /** 阻断发起运行的原因；空串表示当前可以发起（未知也不阻断）。 */
  const blockReason = computed(() => {
    if (versionMismatch.value) return t('components.agentRun.versionMismatch')
    if (!engineUnavailable.value) return ''
    const detail = state.value.kind === 'blocked' ? state.value.caps.acpDetail : ''
    return detail === 'disabled'
      ? t('components.agentRun.engineDisabled')
      : t('components.agentRun.engineUnavailable')
  })

  async function reload(): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    const current = ++seq
    pending.value = true
    try {
      const raw = await api.agentThreads.capabilities(projectId)
      if (current !== seq || opts.projectId() !== projectId) return
      const flags = capabilityFlags(raw)
      // 未启用 ACP 运行时也属于「已确认不可用」；执行器注入时后端会报 ready。
      state.value = flags.acpReady ? { kind: 'ready', caps: flags } : { kind: 'blocked', caps: flags }
    } catch {
      if (current !== seq || opts.projectId() !== projectId) return
      // 请求失败只代表「无法判断」，不能写成 acpReady: false。
      state.value = { kind: 'unknown' }
    } finally {
      if (current === seq) pending.value = false
    }
  }

  /** 切项目时丢弃旧项目的能力快照，避免旧 blocked 状态沿用。 */
  function reset(): void {
    seq += 1
    pending.value = false
    state.value = { kind: 'loading' }
  }

  return { state, pending, caps, versionMismatch, engineUnavailable, modelConfigured, blockReason, reload, reset }
}
