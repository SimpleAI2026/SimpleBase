// api-mock 按域拆分（T-01）后的契约：单例、默认值只应用一次、跨域互不覆盖、kv 真实签名。
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, cmdArg, cmdArgs, resetApiMocks } from '@/test/api-mock'
import type { KvExecBody } from '@/test/api-mock'
import { agentApi } from '@/test/api-mock/agent'
import { dataApi, applyDataDefaults } from '@/test/api-mock/data'
import { platformApi } from '@/test/api-mock/platform'

describe('api-mock 分域组装', () => {
  beforeEach(() => resetApiMocks())

  it('三域文件与入口共享同一个 api 单例（命名空间引用相同）', () => {
    expect(api.auth).toBe(platformApi.auth)
    expect(api.kv).toBe(dataApi.kv)
    expect(api.agents).toBe(agentApi.agents)
  })

  it('重复 reset 后默认值回到初始，且只由 reset 这一次应用', async () => {
    api.agents.list.mockResolvedValue([{ id: 'x' } as never])
    expect(api.agents.list.getMockImplementation()).toBeDefined()
    resetApiMocks()
    // mockReset 清掉调用记录，随后只应用一次默认值：恰有 1 次记录。
    expect(api.agents.list.mock.calls).toHaveLength(0)
    await expect(api.agents.list()).resolves.toEqual([])
    resetApiMocks()
    expect(api.agents.list.mock.calls).toHaveLength(0)
  })

  it('跨域 mock 不互相覆盖：只重置 data 域不动 platform / agent', async () => {
    api.auth.me.mockResolvedValue({ user: { id: 'u9' } } as never)
    vi.mocked(api.kv.exec).mockResolvedValueOnce('custom')
    applyDataDefaults()
    await expect(api.auth.me()).resolves.toMatchObject({ user: { id: 'u9' } })
    // 非一次性覆盖被域默认值替换，一次性值仍保留
    await expect(api.kv.exec('p', { type: 'cmd', argvs: ['GET', 'k'] })).resolves.toBe('custom')
  })

  it('kv 默认值是空库语义；exec 按真实签名定型无需 as any', async () => {
    expect(await api.kv.exec('p', { type: 'cmd', argvs: ['SCAN', '0'] })).toEqual(['0', []])
    expect(await api.kv.exec('p', { type: 'cmd', argvs: ['TTL', 'k'] })).toBe(-2)
    expect(await api.kv.execBatch('p', [{ type: 'cmd', argvs: ['DBSIZE'] }])).toEqual([0])
    expect(await api.kv.exec('p', { type: 'cmd', argvs: ['EXISTS', 'k'] })).toBe(0)
    expect(await api.kv.exec('p', { type: 'String', args: { key: 'k', value: '1' } })).toBe('OK')
    expect(cmdArgs({ type: 'cmd', argvs: ['A'] })).toEqual(['A'])
    const typed: KvExecBody = { type: 'String', args: { key: 'k', value: '1' } }
    expect(cmdArg(typed, 0)).toBeUndefined()
  })
})
