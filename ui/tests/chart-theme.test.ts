// chart-theme 直测（B-01）：cssVar / withAlpha / compact 收敛为唯一实现后，
// 原三处（TrendChart / bi-chart / useBiTheme）的对照断言转为此处直测。
import { describe, expect, it } from 'vitest'
import { compact, cssVar, withAlpha } from '@/utils/chart-theme'

describe('utils/chart-theme', () => {
  it('withAlpha：#rrggbb 转 rgba；非十六进制色原样返回', () => {
    expect(withAlpha('#3b82f6', 0.5)).toBe('rgba(59, 130, 246, 0.5)')
    expect(withAlpha('#FFFFFF', 1)).toBe('rgba(255, 255, 255, 1)')
    expect(withAlpha('red', 0.5)).toBe('red')
    expect(withAlpha('#abc', 0.5)).toBe('#abc')
    expect(withAlpha('', 0.5)).toBe('')
  })

  it('compact：千 / 百万缩写，负数与非阈值原样', () => {
    expect(compact(950)).toBe('950')
    expect(compact(1200)).toBe('1.2k')
    expect(compact(3_400_000)).toBe('3.4M')
    expect(compact(-1500)).toBe('-1.5k')
    expect(compact(0)).toBe('0')
    expect(compact(999_999)).toBe('1000k')
  })

  it('cssVar：jsdom 无变量时走 fallback；设置变量后返回值', () => {
    expect(cssVar('--chart-1', '#3b82f6')).toBe('#3b82f6')
    expect(cssVar('--missing-var', 'fallback')).toBe('fallback')
    document.documentElement.style.setProperty('--test-chart-var', '#123456')
    try {
      expect(cssVar('--test-chart-var', '#000000')).toBe('#123456')
    } finally {
      document.documentElement.style.removeProperty('--test-chart-var')
    }
  })
})
