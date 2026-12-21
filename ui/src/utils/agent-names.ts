import { i18n } from '@/locales'
import type { LocaleCode } from '@/locales'
import type { CloudAgent } from '@/services/types'

/**
 * 内置助手通用名称映射表（与后端 `internal/systemdb/agent_seed.go` 对齐）。
 *
 * - seedName：后端播种写入的原始名称；
 * - i18nKey：前端展示与新建助手默认名称使用的统一文案键（`pages.agents.builtinNames.<key>`）。
 */
export interface AgentNameMappingEntry {
  seedName: string
  i18nKey: string
}

export const AGENT_NAME_MAPPING: Readonly<Record<string, AgentNameMappingEntry>> = {
  general: { seedName: '通用助手', i18nKey: 'pages.agents.builtinNames.general' },
  database: { seedName: 'Database', i18nKey: 'pages.agents.builtinNames.database' },
  s3: { seedName: 'S3', i18nKey: 'pages.agents.builtinNames.s3' },
  logs: { seedName: 'Logs', i18nKey: 'pages.agents.builtinNames.logs' },
  kv: { seedName: '键值助手', i18nKey: 'pages.agents.builtinNames.kv' },
  gofunction: { seedName: '云函数助手', i18nKey: 'pages.agents.builtinNames.gofunction' },
  cron: { seedName: '定时任务助手', i18nKey: 'pages.agents.builtinNames.cron' },
  sandbox: { seedName: '沙盒助手', i18nKey: 'pages.agents.builtinNames.sandbox' }
}

/** 后端种子助手的默认名（逐字与 `internal/systemdb/agent_seed.go` 一致）。 */
export const BUILTIN_SEED_NAMES: Readonly<Record<string, string>> = Object.fromEntries(
  Object.entries(AGENT_NAME_MAPPING).map(([key, entry]) => [key, entry.seedName])
)

/** 历史版本里 kv 助手叫过 `KV助手`，旧草稿里的 @KV助手 仍要能解析。 */
const LEGACY_ALIASES: Readonly<Record<string, readonly string[]>> = { kv: ['KV助手'] }

function currentLocale(locale?: LocaleCode): LocaleCode {
  return locale ?? (i18n.global.locale.value as LocaleCode)
}

/** 助手名仍是后端种子名（用户未改名）。 */
export function isSeedName(agent: Pick<CloudAgent, 'builtin_key' | 'name'>): boolean {
  const key = agent.builtin_key || ''
  return Boolean(key && AGENT_NAME_MAPPING[key] && agent.name === AGENT_NAME_MAPPING[key].seedName)
}

/** 根据模块 / 内置 key 取新建助手的统一默认显示名。 */
export function defaultAgentName(moduleOrKey: string, locale?: LocaleCode): string {
  const key = moduleOrKey.trim().toLowerCase()
  const entry = AGENT_NAME_MAPPING[key]
  if (!entry) return moduleOrKey.trim()
  return i18n.global.t(entry.i18nKey, {}, { locale: currentLocale(locale) })
}

/**
 * 统一的助手显示名解析（协作群、助手卡片、运行监控、新建默认名共用）：
 * - 内置助手未改名（等于种子名、历史别名或为空）时按映射表本地化显示；
 * - 用户自定义过名称时原样保留；
 * - 名称为空且存在已知模块时按模块取默认名。
 */
export function agentDisplayName(
  agent: { name?: string; builtin_key?: string; module?: string },
  locale?: LocaleCode
): string {
  const loc = currentLocale(locale)
  const rawName = agent.name?.trim() ?? ''
  const builtinKey = agent.builtin_key?.trim().toLowerCase() ?? ''
  if (builtinKey && AGENT_NAME_MAPPING[builtinKey]) {
    const entry = AGENT_NAME_MAPPING[builtinKey]
    if (!rawName || rawName === entry.seedName || LEGACY_ALIASES[builtinKey]?.includes(rawName)) {
      return i18n.global.t(entry.i18nKey, {}, { locale: loc })
    }
    return agent.name as string
  }
  if (rawName) return agent.name as string
  if (agent.module?.trim()) return defaultAgentName(agent.module, loc)
  return ''
}

/** 种子名助手按指定语言显示，其余原样返回名字。 */
export function displayAgentName(agent: Pick<CloudAgent, 'builtin_key' | 'name'>, locale: LocaleCode): string {
  return agentDisplayName(agent, locale)
}

/** 一个内置助手在 @ 解析时可能出现的全部名字（两种界面语言 + 历史别名）。 */
export function builtinAliases(key: string): string[] {
  const entry = AGENT_NAME_MAPPING[key]
  const names: string[] = [...(LEGACY_ALIASES[key] ?? [])]
  for (const locale of ['zh-CN', 'en-US'] as const) {
    const translated = entry
      ? i18n.global.t(entry.i18nKey, {}, { locale })
      : i18n.global.t(`pages.agents.builtinNames.${key}`, {}, { locale })
    if (!names.includes(translated)) names.push(translated)
  }
  return names
}
