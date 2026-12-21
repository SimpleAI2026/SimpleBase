import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import zhCN from '@/locales/zh-CN'
import enUS from '@/locales/en-US'
import router from '@/router'

function walkFiles(dir: string, exts: string[]): string[] {
  if (!existsSync(dir)) return []
  const out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = resolve(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...walkFiles(full, exts))
    } else if (exts.some((ext) => entry.name.endsWith(ext))) {
      out.push(full)
    }
  }
  return out
}

function hasNestedKey(obj: Record<string, unknown>, dotted: string): boolean {
  let cur: unknown = obj
  for (const part of dotted.split('.')) {
    if (!cur || typeof cur !== 'object' || !(part in cur)) return false
    cur = (cur as Record<string, unknown>)[part]
  }
  return typeof cur === 'string' && cur.length > 0
}

const uiRoot = resolve(__dirname, '..')
const srcRoot = resolve(uiRoot, 'src')

describe('ui architecture & style conventions', () => {
  it('keeps the dev proxy from swallowing front-end routes that merely start with an API prefix', () => {
    // 回归（G-23）：'/go' 按前缀匹配会把 /gofunctions 转发给后端，dev 下返回旧构建 index.html 导致空白页。
    // 匹配规则与 Vite 一致：以 ^ 开头按正则，否则按前缀。
    const src = readFileSync(resolve(uiRoot, 'vite.config.ts'), 'utf-8')
    const keys = [...src.matchAll(/^\s*'([^']+)':\s*\{\s*target:\s*apiTarget/gm)].map((m) => m[1])
    expect(keys).toEqual(expect.arrayContaining(['/v1', '/e2b']))
    const proxied = (url: string) =>
      keys.some((key) => (key.startsWith('^') ? new RegExp(key).test(url) : url.startsWith(key)))
    // 云函数调用面仍然可代理（GoFuncTestModal 展示的 invokeUrl）。
    expect(proxied('/go/p1/math/Add')).toBe(true)
    expect(proxied('/v1/projects')).toBe(true)
    // 前端路由不能被代理；/gofunctions 与 /go 同前缀但属于 SPA。
    expect(proxied('/gofunctions')).toBe(false)
    expect(proxied('/gofunctions?x=1')).toBe(false)
    expect(proxied('/console/gofunctions')).toBe(false)
  })

  it('uses reka-ui data-[state=...] instead of bare data-checked/open/closed variants', () => {
    const offenders: string[] = []
    for (const sub of ['pages', 'components', 'layouts']) {
      for (const file of walkFiles(resolve(srcRoot, sub), ['.vue', '.ts'])) {
        const rel = file.slice(srcRoot.length + 1).replace(/\\/g, '/')
        if (rel.startsWith('components/ui/')) continue
        const src = readFileSync(file, 'utf-8')
        if (/\bdata-(?:checked|unchecked|open|closed):/.test(src)) {
          offenders.push(rel)
        }
      }
    }
    expect(offenders).toEqual([])
  })

  it('uses ui/select instead of native <select> or <option> elements', () => {
    const offenders: string[] = []
    for (const sub of ['pages', 'components', 'layouts']) {
      for (const file of walkFiles(resolve(srcRoot, sub), ['.vue', '.ts'])) {
        const rel = file.slice(srcRoot.length + 1).replace(/\\/g, '/')
        if (rel.startsWith('components/ui/')) continue
        const src = readFileSync(file, 'utf-8')
        if (/<select[\s>]|<option[\s>]/.test(src)) {
          offenders.push(rel)
        }
      }
    }
    expect(offenders).toEqual([])
  })

  it('uses 100dvh/100svh instead of 100vh in ui/src', () => {
    const offenders: string[] = []
    for (const file of walkFiles(srcRoot, ['.vue', '.ts', '.css'])) {
      const src = readFileSync(file, 'utf-8')
      if (src.includes('100vh')) {
        offenders.push(file.slice(srcRoot.length + 1).replace(/\\/g, '/'))
      }
    }
    expect(offenders).toEqual([])
  })

  it('keeps components/ui/ free of data-tour anchors and forbids empty SelectItem values', () => {
    const tourOffenders: string[] = []
    for (const file of walkFiles(resolve(srcRoot, 'components/ui'), ['.vue', '.ts'])) {
      if (readFileSync(file, 'utf-8').includes('data-tour')) {
        tourOffenders.push(file.slice(srcRoot.length + 1).replace(/\\/g, '/'))
      }
    }
    expect(tourOffenders).toEqual([])

    const emptySelectOffenders: string[] = []
    for (const file of walkFiles(srcRoot, ['.vue'])) {
      if (/<SelectItem\b[^>]*\bvalue=""/.test(readFileSync(file, 'utf-8'))) {
        emptySelectOffenders.push(file.slice(srcRoot.length + 1).replace(/\\/g, '/'))
      }
    }
    expect(emptySelectOffenders).toEqual([])
  })

  it('keeps components/modal/ restricted to generic SbModal.vue only', () => {
    const files = readdirSync(resolve(srcRoot, 'components/modal')).sort()
    expect(files).toEqual(['SbModal.vue'])
  })

  it('uses semantic design tokens instead of raw hex or fixed Tailwind palette colors in pages/', () => {
    const hexOffenders: string[] = []
    const twOffenders: string[] = []
    const twRe = /\b(?:text|bg|border|ring)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d{2,3}\b/
    for (const file of walkFiles(resolve(srcRoot, 'pages'), ['.vue', '.ts'])) {
      const rel = file.slice(srcRoot.length + 1).replace(/\\/g, '/')
      const lines = readFileSync(file, 'utf-8').split('\n')
      for (const line of lines) {
        const trimmed = line.trim()
        if (trimmed.startsWith('//') || trimmed.startsWith('*')) continue
        if (/#[0-9a-fA-F]{3,8}\b/.test(line)) hexOffenders.push(rel)
        if (twRe.test(line)) twOffenders.push(rel)
      }
    }
    expect(hexOffenders).toEqual([])
    expect(twOffenders).toEqual([])
  })

  it('registers valid i18n meta.titleKey on every non-redirect named route', () => {
    const missing: string[] = []
    for (const r of router.getRoutes()) {
      if (!r.name || r.redirect) continue
      const key = r.meta?.titleKey
      if (typeof key !== 'string' || !hasNestedKey(zhCN as unknown as Record<string, unknown>, key) || !hasNestedKey(enUS as unknown as Record<string, unknown>, key)) {
        missing.push(`${String(r.name)} (${String(key)})`)
      }
    }
    expect(missing).toEqual([])
  })
})
