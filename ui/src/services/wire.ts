/**
 * 后端响应（wire）读取小工具：集中处理「字段缺失 / 类型不对 → 安全默认值」，
 * 取代散落各处的 `Array.isArray(x) ? x : []`。
 */

/** 后端 JSON 对象：字段类型未知，读取时必须显式转换。 */
export interface WireRecord {
  [key: string]: unknown
}

/**
 * 非数组一律得到 []。
 * - `listOf(v, map)`：逐项映射，入参类型由 map 决定（后端 JSON 无静态类型，信任点集中在 map）。
 * - `listOf<T>(v)`：元素类型由调用方断言；省略 T 时是 `never[]`，可直接 `.map(fn)`，
 *   与改造前 axios `r.data.x`（any）的使用方式一致，且不引入显式 any。
 */
export function listOf<T = never>(value: unknown): T[]
export function listOf<T, R>(value: unknown, map: (raw: T) => R): R[]
export function listOf<T, R>(value: unknown, map?: (raw: T) => R): T[] | R[] {
  const list = (Array.isArray(value) ? value : []) as T[]
  return map ? list.map((item) => map(item)) : list
}

/** 单个字段名，或按优先级排列的候选字段名（兼容 snake_case / camelCase / PascalCase）。 */
export type WireKeys = string | readonly string[]

/** 按 nullish 语义取首个字段值（等价于 `raw?.a ?? raw?.b`）。 */
function fieldValue(raw: WireRecord | null | undefined, keys: WireKeys): unknown {
  if (!raw) return undefined
  if (typeof keys === 'string') return raw[keys]
  for (const key of keys) {
    const value = raw[key]
    if (value !== undefined && value !== null) return value
  }
  return undefined
}

/** 按真值语义取首个字段值（等价于 `raw?.a || raw?.b`）。 */
function truthyValue(raw: WireRecord | null | undefined, keys: WireKeys): unknown {
  if (!raw) return undefined
  if (typeof keys === 'string') return raw[keys] || undefined
  for (const key of keys) {
    const value = raw[key]
    if (value) return value
  }
  return undefined
}

/**
 * 逐字段读取：把「信任后端字段类型」收成一次显式的类型断言，转换函数里不再需要 `any`。
 * 语义与改造前的 `raw.x` / `raw.x ?? d` / `raw.x || undefined` / `raw.x || d` 一一对应，运行时行为不变。
 */

/** 原样读取（等价于 `raw.x`）；缺失时是 undefined，不做转换。 */
export function pick<T>(raw: WireRecord | null | undefined, key: WireKeys): T {
  return fieldValue(raw, key) as T
}

/** 缺失（null / undefined）才用默认值（等价于 `raw.x ?? d`）。 */
export function orDefault<T>(raw: WireRecord | null | undefined, key: WireKeys, fallback: T): T {
  return (fieldValue(raw, key) ?? fallback) as T
}

/** 假值（'' / 0 / false / null / undefined）一律当作「未设置」（等价于 `raw.x || undefined`）。 */
export function orUndefined<T = string>(raw: WireRecord | null | undefined, key: WireKeys): T | undefined {
  return (truthyValue(raw, key) || undefined) as T | undefined
}

/** 假值时用默认值（等价于 `raw.x || d`）。 */
export function orElse<T>(raw: WireRecord | null | undefined, key: WireKeys, fallback: T): T {
  return (truthyValue(raw, key) || fallback) as T
}

/** 字符串字段（等价于 `String(raw?.x ?? '')`）。 */
export function str(raw: WireRecord | null | undefined, key: WireKeys, fallback = ''): string {
  return String(fieldValue(raw, key) ?? fallback)
}

/** 字符串字段，假值回退（等价于 `String(raw?.x || fallback)`）。 */
export function strOr(raw: WireRecord | null | undefined, key: WireKeys, fallback = ''): string {
  return String(truthyValue(raw, key) || fallback)
}

/** 数字字段（等价于 `Number(raw?.x ?? 0)`）。 */
export function num(raw: WireRecord | null | undefined, key: WireKeys, fallback = 0): number {
  return Number(fieldValue(raw, key) ?? fallback)
}

/** 数字字段，假值回退（等价于 `Number(raw?.x || 0)`，保留 NaN 透传语义）。 */
export function numOr(raw: WireRecord | null | undefined, key: WireKeys, fallback = 0): number {
  return Number(truthyValue(raw, key) || fallback)
}

/** 布尔字段（等价于 `Boolean(raw?.x)`）。 */
export function bool(raw: WireRecord | null | undefined, key: WireKeys): boolean {
  return Boolean(fieldValue(raw, key))
}

/** 严格布尔真（等价于 `raw?.x === true`）。 */
export function isTrue(raw: WireRecord | null | undefined, key: WireKeys): boolean {
  return fieldValue(raw, key) === true
}

/** 可选字符串（等价于 `raw?.x ? String(raw.x) : undefined`）。 */
export function optStr(raw: WireRecord | null | undefined, key: WireKeys): string | undefined {
  const value = truthyValue(raw, key)
  return value ? String(value) : undefined
}

/** 可选数字（等价于 `raw?.x != null ? Number(raw.x) : undefined`）。 */
export function optNum(raw: WireRecord | null | undefined, key: WireKeys): number | undefined {
  const value = fieldValue(raw, key)
  return value === undefined || value === null ? undefined : Number(value)
}

/** 可选数字，假值视为未设置（等价于 `raw?.x ? Number(raw.x) : undefined`）。 */
export function optNumTruthy(raw: WireRecord | null | undefined, key: WireKeys): number | undefined {
  const value = truthyValue(raw, key)
  return value ? Number(value) : undefined
}

/** 有限数字（非有限数回退 0），用于宽松的 wire 数值读取。 */
export function finiteNum(value: unknown): number {
  const n = Number(value)
  return Number.isFinite(n) ? n : 0
}

/** 嵌套对象：不是对象得到 undefined，便于继续用上面的读取器。 */
export function objectOf(value: unknown): WireRecord | undefined {
  return value && typeof value === 'object' ? (value as WireRecord) : undefined
}
