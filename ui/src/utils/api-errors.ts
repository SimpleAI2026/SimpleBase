import type { ApiError } from '@/services/types'

/**
 * 「资源尚未建立」类错误码。
 *
 * 这类 404 的含义是「当前项目/实例上还没有这份存储」，属于**空**而不是**失败**：
 * 界面应当展示空态，而不是红色错误块 + toast。
 *
 * 只有明确登记的码才走空态。其他 404（例如指定 ID 不存在）仍然按错误处理，
 * 否则会把真正的失败吞掉。
 */
export const EMPTY_RESOURCE_CODES = ['kv_store_not_found']

/** 是否为「资源尚未建立」的 404：status 为 404 且 code 在登记表内。 */
export function isEmptyResourceError(e: unknown): boolean {
  if (!e || typeof e !== 'object') return false
  const err = e as ApiError
  if (err.status !== 404) return false
  return typeof err.code === 'string' && EMPTY_RESOURCE_CODES.includes(err.code)
}

/** 后端业务错误码（`code` 字段）；非对象或无 code 时为 undefined。 */
export function errorCode(e: unknown): string | undefined {
  if (!e || typeof e !== 'object') return undefined
  const code = (e as ApiError).code
  return typeof code === 'string' ? code : undefined
}

/**
 * 「能力未启用」类稳定错误码：后端用它表达「实例没开这项能力」（备份 / MCP 运行时），
 * 控制台据此展示本地化说明，而不是裸 Not Found、重试按钮或英文内部消息。
 *
 * 只按错误码判断，不匹配英文文案；新增码时同步 locales 里对应的说明文案。
 */
export const FEATURE_DISABLED_CODES = ['backup_disabled', 'mcp_disabled'] as const

export type FeatureDisabledCode = (typeof FEATURE_DISABLED_CODES)[number]

/** 是否为「能力未启用」错误；传 code 时只认该码，不传则认登记表内任一码。 */
export function isFeatureDisabled(e: unknown, code?: FeatureDisabledCode): boolean {
  const c = errorCode(e)
  if (!c) return false
  if (code) return c === code
  return (FEATURE_DISABLED_CODES as readonly string[]).includes(c)
}

/** 普通用户项目数量已达到上限。 */
export function isProjectQuotaExceeded(e: unknown): boolean {
  return errorCode(e) === 'project_quota_exceeded'
}

/** 是否为 HTTP 409（并发版本冲突、ID 冲突等）。 */
export function isConflict(e: unknown): boolean {
  return !!e && typeof e === 'object' && (e as ApiError).status === 409
}
