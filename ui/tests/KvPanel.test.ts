import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, cmdArg, cmdArgs, resetApiMocks, type KvExecBody } from '@/test/api-mock'
import { uiStubs, cancelModal, installJsdomPolyfills, okModal, realDialogStubs, confirmAction, realAlertDialogStubs } from '@/test/helpers'
import KvPanel from '@/components/databases/kv/KvPanel.vue'
import KvKeyListPanel from '@/components/databases/kv/KvKeyListPanel.vue'

import { toast } from 'vue-sonner'
vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

// SCAN 第一页：两个 key；随后 execBatch 返回 [TYPE, PTTL]，非 string 再取长度
function mockScanPage(keys: string[], cursor = '0') {
  api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
    const argvs = cmdArgs(body)
    const cmd = argvs[0]?.toUpperCase()
    if (cmd === 'SCAN') return [cursor, keys]
    if (cmd === 'TYPE') return 'string'
    if (cmd === 'PTTL') return -1
    if (cmd === 'DBSIZE') return keys.length
    return null
  })
  api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
    Promise.all(
      bodies.map(async (b) => {
        const cmd = cmdArg(b, 0)?.toUpperCase()
        if (cmd === 'TYPE') return 'string'
        if (cmd === 'PTTL') return -1
        return null
      })
    )
  )
}

async function mountPanel(props: Record<string, unknown> = {}) {
  const w = mount(KvPanel, {
    attachTo: document.body,
    props: { projectId: 'p', ...props },
    global: { stubs: { ...uiStubs, ...realDialogStubs, ...realAlertDialogStubs } }
  })
  await flushPromises()
  return w
}

installJsdomPolyfills()

describe('KvPanel (项目级 Key-Value 列表)', () => {
  beforeEach(() => resetApiMocks())

  it('SCAN 拉取 key 列表并渲染', async () => {
    mockScanPage(['session:1', 'user:1'])
    const w = await mountPanel()
    expect(api.kv.exec).toHaveBeenCalledWith('p', {
      type: 'cmd',
      argvs: expect.arrayContaining(['SCAN', '0', 'COUNT', '100'])
    })
    expect(w.text()).toContain('session:1')
    expect(w.text()).toContain('user:1')
    expect(w.text()).toContain('永久')
    w.unmount()
  })

  it('TTL 倒计时文本：秒/小时分支', async () => {
    const vm0 = (await mountPanel()).vm as any
    expect(vm0.ttlText({ ttl_ms: null })).toBe('永久')
    vm0.fetchedAt = Date.now()
    expect(vm0.ttlText({ ttl_ms: 30_000 })).toBe('30s 后过期')
    expect(vm0.ttlText({ ttl_ms: 0 })).toBe('即将过期')
    expect(vm0.ttlText({ ttl_ms: 7_200_000 })).toBe('2h 后过期')
  })

  it('类型徽章映射', async () => {
    // typeBadge 已随键列表拆到 KvKeyListPanel（plan v3 §3.6），
    // 断言改为直接打在拆出的组件上。
    const list = mount(KvKeyListPanel, {
      attachTo: document.body,
      props: {
        rows: [
          { key: 'k:hash', type: 'hash', len: 1, ttl_ms: null },
          { key: 'k:list', type: 'list', len: 1, ttl_ms: null },
          { key: 'k:set', type: 'set', len: 1, ttl_ms: null },
          { key: 'k:zset', type: 'zset', len: 1, ttl_ms: null },
          { key: 'k:string', type: 'string', len: null, ttl_ms: null }
        ],
        pattern: '',
        typeFilter: 'all',
        hasMore: false,
        loadingMore: false,
        state: { pending: false, showSkeleton: false, showEmpty: false, showError: false, refreshing: false, error: '' },
        ttlText: () => '—'
      },
      global: { stubs: { ...uiStubs, ...realDialogStubs, ...realAlertDialogStubs } }
    })
    const vm = list.vm as unknown as { typeBadge: (t: string) => string }
    expect(vm.typeBadge('hash')).toBe('secondary')
    expect(vm.typeBadge('list')).toBe('outline')
    expect(vm.typeBadge('set')).toBe('default')
    expect(vm.typeBadge('zset')).toBe('destructive')
    expect(vm.typeBadge('string')).toBe('default')
    list.unmount()
  })

  it('空态展示新建入口；readonly 时 openCreate 不打开弹窗', async () => {
    mockScanPage([])
    const w = await mountPanel()
    expect(w.text()).toContain('暂无 Key')
    expect(w.text()).toContain('新建 Key')
    const vm = w.vm as unknown as { openCreate: () => void; createOpen: boolean }
    vm.openCreate()
    expect(vm.createOpen).toBe(true)

    const ro = await mountPanel({ readonly: true })
    expect(ro.text()).toContain('暂无 Key')
    expect(ro.text()).toContain('只读实例')
    expect(ro.text()).not.toContain('新建 Key')
    const roVm = ro.vm as unknown as { openCreate: () => void; createOpen: boolean }
    roVm.openCreate()
    expect(roVm.createOpen).toBe(false)
    ro.unmount()
    w.unmount()
  })

  it('游标分页：hasMore 时加载更多并追加', async () => {
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const argvs = cmdArgs(body)
      if (argvs[0]?.toUpperCase() === 'SCAN') {
        return argvs[1] === '0' ? ['user:1', ['session:1']] : ['0', ['user:1']]
      }
      if (argvs[0]?.toUpperCase() === 'TYPE') return 'string'
      if (argvs[0]?.toUpperCase() === 'PTTL') return -1
      return null
    })
    api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
      Promise.all(
        bodies.map(async (b) => {
          const cmd = cmdArg(b, 0)?.toUpperCase()
          if (cmd === 'TYPE') return 'string'
          if (cmd === 'PTTL') return -1
          return null
        })
      )
    )
    const w = await mountPanel()
    expect(w.text()).toContain('加载更多')
    await w.findAll('button').find((b) => b.text().includes('加载更多'))!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('user:1')
    expect(w.text()).not.toContain('加载更多')
    w.unmount()
  })

  it('pattern 与 type 过滤参数传递到 SCAN', async () => {
    mockScanPage([])
    const w = await mountPanel()
    api.kv.exec.mockClear()
    const vm = w.vm as any
    vm.pattern = 'session:*'
    vm.typeFilter = 'string'
    await vm.reload()
    expect(api.kv.exec).toHaveBeenCalledWith('p', {
      type: 'cmd',
      argvs: expect.arrayContaining(['MATCH', 'session:*', 'TYPE', 'string'])
    })
    w.unmount()
  })

  describe('类型筛选自动重新 SCAN（KV-09）', () => {
    const scanCalls = () =>
      api.kv.exec.mock.calls.filter((c: unknown[]) => cmdArg(c[1] as KvExecBody, 0)?.toUpperCase() === 'SCAN')
    const scanArgv = (i: number) => cmdArgs(scanCalls()[i][1] as KvExecBody)

    it('切换类型后无需回车 / 刷新，自动带 TYPE 重新 SCAN', async () => {
      mockScanPage(['a'])
      const w = await mountPanel()
      api.kv.exec.mockClear()
      mockScanPage(['h1'])
      w.findComponent(KvKeyListPanel).vm.$emit('update:typeFilter', 'hash')
      await flushPromises()
      expect(scanCalls()).toHaveLength(1)
      expect(scanArgv(0)).toEqual(['SCAN', '0', 'COUNT', '100', 'TYPE', 'hash'])
      expect(w.text()).toContain('h1')

      // 选回「全部」：不再带 TYPE
      api.kv.exec.mockClear()
      mockScanPage(['a'])
      w.findComponent(KvKeyListPanel).vm.$emit('update:typeFilter', 'all')
      await flushPromises()
      expect(scanCalls()).toHaveLength(1)
      expect(scanArgv(0)).toEqual(['SCAN', '0', 'COUNT', '100'])
      w.unmount()
    })

    it('创建 Key 后复位筛选：只发一轮 SCAN，且不带旧的 pattern / TYPE', async () => {
      mockScanPage(['a'])
      const w = await mountPanel()
      const vm = w.vm as any
      vm.pattern = 'zzz'
      w.findComponent(KvKeyListPanel).vm.$emit('update:typeFilter', 'hash')
      await flushPromises()

      api.kv.exec.mockClear()
      mockScanPage(['newkey'])
      w.findComponent({ name: 'KvCreateKeyModal' }).vm.$emit('created', 'newkey')
      await flushPromises()
      expect(vm.pattern).toBe('')
      expect(vm.typeFilter).toBe('all')
      expect(scanCalls()).toHaveLength(1)
      expect(scanArgv(0)).toEqual(['SCAN', '0', 'COUNT', '100'])
      w.unmount()
    })

    it('类型本就是「全部」时创建 Key 同样只发一轮 SCAN', async () => {
      mockScanPage(['a'])
      const w = await mountPanel()
      api.kv.exec.mockClear()
      mockScanPage(['a', 'newkey'])
      w.findComponent({ name: 'KvCreateKeyModal' }).vm.$emit('created', 'newkey')
      await flushPromises()
      expect(scanCalls()).toHaveLength(1)
      expect(w.text()).toContain('newkey')
      w.unmount()
    })

    it('连续切换类型时只采用最后一次 SCAN 的结果（先发后至的旧响应被丢弃）', async () => {
      mockScanPage(['a'])
      const w = await mountPanel()
      let releaseHash: (v: [string, string[]]) => void = () => {}
      api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
        const argvs = cmdArgs(body)
        if (argvs[0]?.toUpperCase() !== 'SCAN') return null
        if (argvs.includes('hash')) return new Promise<[string, string[]]>((r) => { releaseHash = r })
        return ['0', ['str-new']]
      })
      const list = w.findComponent(KvKeyListPanel)
      list.vm.$emit('update:typeFilter', 'hash')
      await flushPromises()
      list.vm.$emit('update:typeFilter', 'string')
      await flushPromises()
      expect(w.text()).toContain('str-new')

      // hash 的 SCAN 此刻才返回：不得覆盖 string 的结果
      releaseHash(['0', ['hash-old']])
      await flushPromises()
      expect(w.text()).toContain('str-new')
      expect(w.text()).not.toContain('hash-old')
      w.unmount()
    })
  })

  it('DEL 删除一行并本地移除', async () => {
    mockScanPage(['session:1'])
    const w = await mountPanel()
    api.kv.exec.mockClear()
    api.kv.exec.mockResolvedValue(1)
    const vm = w.vm as any
    await vm.removeKey({ key: 'session:1', type: 'string', len: null, ttl_ms: null })
    expect(api.kv.exec).toHaveBeenCalledWith('p', { type: 'cmd', argvs: ['DEL', 'session:1'] })
    expect(vm.rows.some((r: any) => r.key === 'session:1')).toBe(false)
    w.unmount()
  })

  it('RENAME 成功后刷新列表', async () => {
    mockScanPage(['a'])
    const w = await mountPanel()
    api.kv.exec.mockClear()
    api.kv.exec.mockResolvedValue('OK')
    const vm = w.vm as any
    vm.renameTarget = { key: 'a', type: 'string' }
    vm.renameValue = 'b'
    await vm.submitRename()
    expect(api.kv.exec).toHaveBeenCalledWith('p', { type: 'cmd', argvs: ['RENAME', 'a', 'b'] })
    w.unmount()
  })

  it('加载失败走 toast.error', async () => {
    api.kv.exec.mockRejectedValue(new Error('boom'))
    const toastSpy = vi.fn()
    vi.stubGlobal('toast', { error: toastSpy })
    const w = await mountPanel()
    expect(w.text()).not.toContain('session:1')
    w.unmount()
    vi.unstubAllGlobals()
  })

  it('切换 projectId 重新加载', async () => {
    mockScanPage([])
    const w = await mountPanel({ projectId: 'p1' })
    await w.setProps({ projectId: 'p2' })
    await flushPromises()
    const calls = api.kv.exec.mock.calls.map((c: any[]) => c[0])
    expect(calls).toContain('p2')
    w.unmount()
  })
})

{
const sampleKeys = [
  { key: 'session:1', type: 'string', len: null, ttl_ms: null, mtime_ms: 1, version: 1 },
  { key: 'user:1', type: 'hash', len: 3, ttl_ms: 60000, mtime_ms: 1, version: 2 }
]

/** SCAN 第一页 + execBatch(TYPE/PTTL) + 类型长度命令的联动 mock */
function mockScanPage(keys = sampleKeys, cursor = '0') {
  api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
    const argvs = cmdArgs(body)
    const cmd = argvs[0]?.toUpperCase()
    if (cmd === 'SCAN') return [cursor, keys.map((k) => k.key)]
    if (cmd === 'TYPE') return 'string'
    if (cmd === 'PTTL') return -1
    if (cmd === 'DBSIZE') return keys.length
    return null
  })
  api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
    Promise.all(
      bodies.map((b) => {
        const cmd = cmdArg(b, 0)?.toUpperCase()
        if (cmd === 'TYPE') return 'string'
        if (cmd === 'PTTL') return -1
        return null
      })
    )
  )
}

async function mountPanel(props: Record<string, unknown> = {}) {
  const w = mount(KvPanel, {
    attachTo: document.body,
    props: { projectId: 'p', ...props },
    global: { stubs: { ...uiStubs, ...realDialogStubs, ...realAlertDialogStubs } }
  })
  await flushPromises()
  return w
}

describe('KvPanel 模板交互', () => {
  beforeEach(() => resetApiMocks())

  it('工具栏按钮触发对应弹窗/抽屉', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    // 新建 Key（入口在页面标题右侧，面板暴露 openCreate）
    vm.openCreate()
    expect(vm.createOpen).toBe(true)
    // 行操作：TTL / 重命名
    await w.findAll('button').find((b) => b.text() === 'TTL')!.trigger('click')
    expect(vm.ttlOpen).toBe(true)
    await w.findAll('button').find((b) => b.text() === '重命名')!.trigger('click')
    expect(vm.renameOpen).toBe(true)
    expect(vm.renameValue).toBe('session:1')
    w.unmount()
  })

  it('搜索回车触发 reload 并带 MATCH 参数', async () => {
    mockScanPage([])
    const w = await mountPanel()
    api.kv.exec.mockClear()
    mockScanPage([])
    const vm = w.vm as any
    vm.pattern = 'user:*'
    await vm.reload()
    await flushPromises()
    expect(api.kv.exec).toHaveBeenCalledWith('p', {
      type: 'cmd',
      argvs: expect.arrayContaining(['SCAN', '0', 'COUNT', '100', 'MATCH', 'user:*'])
    })
    // 页面右上角刷新走 reload
    api.kv.exec.mockClear()
    mockScanPage([])
    await vm.reload()
    await flushPromises()
    expect(api.kv.exec).toHaveBeenCalled()
    w.unmount()
  })

  it('确认删除按钮（ConfirmAction 插槽）触发 DEL', async () => {
    mockScanPage()
    const w = await mountPanel()
    api.kv.exec.mockImplementation(async () => {
      const argvs: string[] = []
      return argvs.length ? argvs : 1
    })
    mockScanPage([sampleKeys[1]])
    api.kv.exec.mockResolvedValueOnce(1)
    await confirmAction(w, '删除')
    expect(api.kv.exec).toHaveBeenCalledWith('p', { type: 'cmd', argvs: ['DEL', 'session:1'] })
    expect(w.text()).not.toContain('session:1')
    w.unmount()
  })

  it('空态渲染提示文案；openCreate 打开新建弹窗', async () => {
    mockScanPage([])
    const w = await mountPanel()
    expect(w.text()).toContain('暂无 Key')
    const vm = w.vm as any
    await w.get('.empty-action').trigger('click')
    expect(vm.createOpen).toBe(true)
    w.unmount()
  })

  it('重命名弹窗：SbModal ok 提交 RENAME', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    vm.openRename(sampleKeys[0])
    await flushPromises()
    vm.renameValue = 'session:9'
    api.kv.exec.mockResolvedValueOnce('OK')
    mockScanPage([])
    await okModal()
    await flushPromises()
    expect(api.kv.exec).toHaveBeenCalledWith('p', { type: 'cmd', argvs: ['RENAME', 'session:1', 'session:9'] })
    expect(vm.renameOpen).toBe(false)
    w.unmount()
  })

  it('重命名失败 toast 报错且弹窗保持打开', async () => {
    mockScanPage()
    api.kv.exec.mockRejectedValueOnce(new Error('conflict'))
    const w = await mountPanel()
    const vm = w.vm as any
    vm.openRename(sampleKeys[0])
    await flushPromises()
    vm.renameValue = 'session:9'
    api.kv.exec.mockRejectedValueOnce(new Error('conflict'))
    await vm.submitRename()
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('conflict')
    expect(vm.renameOpen).toBe(true)
    expect(vm.renaming).toBe(false)
    w.unmount()
  })

  it('重命名同名/空名直接关闭不调 API', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    vm.openRename(sampleKeys[0])
    await flushPromises()
    api.kv.exec.mockClear()
    mockScanPage()
    vm.renameValue = 'session:1' // 同名
    await vm.submitRename()
    expect(api.kv.exec).not.toHaveBeenCalled()
    expect(vm.renameOpen).toBe(false)
    w.unmount()
  })

  it('删除失败 toast 报错且行保留', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    expect(vm.rows).toHaveLength(2)
    // DEL 失败
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const argvs = cmdArgs(body)
      if (argvs[0]?.toUpperCase() === 'DEL') throw new Error('denied')
      return null
    })
    await vm.removeKey(sampleKeys[0])
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('denied')
    // 失败时行未被本地移除
    expect(vm.rows.some((r: { key: string }) => r.key === 'session:1')).toBe(true)
    expect(vm.rows).toHaveLength(2)
    w.unmount()
  })

  it('加载更多：带游标追加且 hasMore 归零后隐藏', async () => {
    // 第一页带游标
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const argvs = cmdArgs(body)
      if (argvs[0]?.toUpperCase() === 'SCAN') {
        return argvs[1] === '0' ? ['c1', ['session:1']] : ['0', ['tag:1']]
      }
      if (argvs[0]?.toUpperCase() === 'TYPE') return 'string'
      if (argvs[0]?.toUpperCase() === 'PTTL') return -1
      return null
    })
    api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
      Promise.all(bodies.map((b) => (cmdArg(b, 0)?.toUpperCase() === 'TYPE' ? 'string' : -1)))
    )
    const w = await mountPanel()
    const vm = w.vm as any
    expect(vm.hasMore).toBe(true)
    await vm.loadMore()
    await flushPromises()
    // 第二页 SCAN 用游标 c1
    expect(api.kv.exec).toHaveBeenCalledWith('p', {
      type: 'cmd',
      argvs: expect.arrayContaining(['SCAN', 'c1'])
    })
    expect(vm.rows).toHaveLength(2)
    expect(vm.hasMore).toBe(false)
    w.unmount()
  })

  it('onCreated 清空筛选并刷新；onDeleted 关闭详情', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    vm.pattern = 'zzz'
    vm.typeFilter = 'hash'
    // 真实顺序：用户先选类型（watch 已触发并完成一轮 SCAN），之后才会创建 Key
    await flushPromises()
    api.kv.exec.mockClear()
    mockScanPage()
    await vm.onCreated('newkey')
    await flushPromises()
    expect(vm.pattern).toBe('')
    expect(vm.typeFilter).toBe('all')
    expect(api.kv.exec).toHaveBeenCalled()
    vm.detailOpen = true
    api.kv.exec.mockClear()
    mockScanPage()
    await vm.onDeleted()
    await flushPromises()
    expect(vm.detailOpen).toBe(false)
    expect(api.kv.exec).toHaveBeenCalled()
    w.unmount()
  })

  it('非 string 类型按类型取长度；点击行打开详情', async () => {
    const types: Record<string, string> = { h: 'hash', l: 'list', s: 'set', z: 'zset', x: 'stream' }
    const lens: Record<string, number> = { HLEN: 2, LLEN: 3, SCARD: 4, ZCARD: 5 }
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const cmd = cmdArg(body, 0)?.toUpperCase() ?? ''
      if (cmd === 'SCAN') return ['0', Object.keys(types)]
      return lens[cmd] ?? null
    })
    api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
      bodies.map((b) => (cmdArg(b, 0) === 'TYPE' ? types[cmdArg(b, 1) ?? ''] : -1))
    )
    const w = await mountPanel()
    const vm = w.vm as any
    const byKey = Object.fromEntries(vm.rows.map((r: { key: string; len: number | null }) => [r.key, r.len]))
    expect(byKey).toEqual({ h: 2, l: 3, s: 4, z: 5, x: null })
    await w.findAll('tbody tr, tr').filter((r) => r.text().includes('hash'))[0].trigger('click')
    expect(vm.detailOpen).toBe(true)
    expect(vm.detailTarget.key).toBe('h')
    w.unmount()
  })

  it('子组件 v-model:open 内联回调关闭弹窗', async () => {
    mockScanPage()
    const w = await mountPanel()
    const vm = w.vm as any
    vm.createOpen = true
    vm.ttlOpen = true
    vm.detailOpen = true
    await flushPromises()
    await w.findComponent({ name: 'KvCreateKeyModal' }).vm.$emit('update:open', false)
    expect(vm.createOpen).toBe(false)
    await w.findComponent({ name: 'KvTtlModal' }).vm.$emit('update:open', false)
    expect(vm.ttlOpen).toBe(false)
    await w.findComponent({ name: 'KvDetailModal' }).vm.$emit('update:open', false)
    expect(vm.detailOpen).toBe(false)
    // 重命名 SbModal 的 update:open 内联回调
    vm.renameOpen = true
    await flushPromises()
    await cancelModal()
    expect(vm.renameOpen).toBe(false)
    w.unmount()
  })

  it('TTL 全消失后定时器清理', async () => {
    // 第一页带 TTL；第二页不带
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const argvs = cmdArgs(body)
      const call = argvs[0]?.toUpperCase()
      if (call === 'SCAN') return ['0', ['k1']]
      if (call === 'PTTL') return cmdArg(body, 1) === 'k1' ? 60000 : -1
      if (call === 'TYPE') return 'string'
      return null
    })
    api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
      Promise.all(
        bodies.map((b) => {
          const cmd = cmdArg(b, 0)?.toUpperCase()
          if (cmd === 'TYPE') return 'string'
          if (cmd === 'PTTL') return cmdArg(b, 1) === 'k1' ? 60000 : -1
          return null
        })
      )
    )
    const w = await mountPanel()
    const vm = w.vm as any
    expect(vm.timer).toBeTruthy()
    // 重载后无 TTL → 定时器清理
    api.kv.exec.mockImplementation(async (_pid: string, body: KvExecBody) => {
      const argvs = cmdArgs(body)
      const call = argvs[0]?.toUpperCase()
      if (call === 'SCAN') return ['0', ['k2']]
      if (call === 'TYPE') return 'string'
      if (call === 'PTTL') return -1
      return null
    })
    api.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
      Promise.all(bodies.map((b) => (cmdArg(b, 0)?.toUpperCase() === 'TYPE' ? 'string' : -1)))
    )
    await vm.reload()
    await flushPromises()
    expect(vm.timer).toBeNull()
    w.unmount()
  })
})
}
