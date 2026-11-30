// useRowAction（D-01）：行锁的重复调用短路、异常解锁与不同 id 并行。
import { describe, expect, it, vi } from 'vitest'
import { useRowAction } from '@/composables/useRowAction'

function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>((r) => { resolve = r })
  return { promise, resolve }
}

describe('useRowAction', () => {
  it('重复调用短路：同一 id 第二次 run 不执行任务', async () => {
    const rows = useRowAction()
    const first = deferred()
    const task = vi.fn(() => first.promise)
    const p1 = rows.run('a', task)
    await rows.run('a', task) // 第二次：短路，不新增执行
    expect(task).toHaveBeenCalledTimes(1)
    expect(rows.has('a')).toBe(true)
    first.resolve()
    await p1
    expect(rows.has('a')).toBe(false)
  })

  it('异常解锁：任务抛错后锁释放，可再次执行', async () => {
    const rows = useRowAction()
    const task = vi.fn(async () => { throw new Error('boom') })
    await expect(rows.run('a', task)).rejects.toThrow('boom')
    expect(rows.has('a')).toBe(false)
    await rows.run('a', vi.fn(async () => undefined))
    expect(task).toHaveBeenCalledTimes(1)
  })

  it('不同 id 并行互不影响', async () => {
    const rows = useRowAction()
    const a = deferred()
    const b = deferred()
    const pA = rows.run('a', () => a.promise)
    const pB = rows.run('b', () => b.promise)
    expect(rows.has('a')).toBe(true)
    expect(rows.has('b')).toBe(true)
    b.resolve()
    await pB
    expect(rows.has('b')).toBe(false)
    expect(rows.has('a')).toBe(true)
    a.resolve()
    await pA
    expect(rows.has('a')).toBe(false)
  })
})
