// chart-theme.ts — 图表主题公共纯函数（B-01 收敛）。
//
// TrendChart.vue / utils/bi-chart.ts / composables/useBiTheme.ts 原本各自复制了
// 逐字一致的 cssVar / withAlpha / compact；此处收敛为唯一实现，三个调用方改引用。
// 各自的主题色板与 fallback（TrendChart.themeColors 与 BI 的 FALLBACK_PALETTE）
// 保留在原处，不为本合并参数化。

/** 读 CSS 变量，保持与现有 UI 同一套 token。 */
export function cssVar(name: string, fallback: string): string {
  /* v8 ignore next 4 -- jsdom/SSR 无 getComputedStyle 变量时走 fallback */
  if (typeof window === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return v || fallback
}

/** #rrggbb → rgba()；非十六进制色值原样返回（渐变退化为纯色）。 */
export function withAlpha(color: string, alpha: number): string {
  const m = /^#([0-9a-f]{6})$/i.exec(color)
  if (!m) return color
  const n = parseInt(m[1], 16)
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`
}

/** 纵轴刻度：1200 → 1.2k，避免长数字挤压绘图区。 */
export function compact(v: number): string {
  if (Math.abs(v) >= 1e6) return `${+(v / 1e6).toFixed(1)}M`
  if (Math.abs(v) >= 1e3) return `${+(v / 1e3).toFixed(1)}k`
  return String(v)
}
