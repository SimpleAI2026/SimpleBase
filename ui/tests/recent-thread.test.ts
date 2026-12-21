import { beforeEach, describe, expect, it } from 'vitest'
import { clearLastThread, readLastThread, rememberLastThread } from '@/utils/recent-thread'

describe('recent-thread 项目级最近会话', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('按项目隔离读写并覆盖旧值', () => {
    rememberLastThread('p1', 'th-1')
    rememberLastThread('p2', 'th-2')
    expect(readLastThread('p1')).toBe('th-1')
    expect(readLastThread('p2')).toBe('th-2')

    rememberLastThread('p1', 'th-3')
    expect(readLastThread('p1')).toBe('th-3')
    expect(readLastThread('p2')).toBe('th-2')
  })

  it('空项目或空会话不写入，删除后读取为空', () => {
    rememberLastThread('', 'th-1')
    rememberLastThread('p1', '')
    expect(readLastThread('p1')).toBe('')
    rememberLastThread('p1', 'th-1')
    clearLastThread('p1')
    expect(readLastThread('p1')).toBe('')
    expect(readLastThread('')).toBe('')
  })

  it('localStorage 抛错时降级为空/忽略', () => {
    const original = Storage.prototype.getItem
    const originalSet = Storage.prototype.setItem
    const originalRemove = Storage.prototype.removeItem
    Storage.prototype.getItem = () => { throw new Error('denied') }
    Storage.prototype.setItem = () => { throw new Error('denied') }
    Storage.prototype.removeItem = () => { throw new Error('denied') }
    try {
      expect(readLastThread('p1')).toBe('')
      expect(() => rememberLastThread('p1', 'th-1')).not.toThrow()
      expect(() => clearLastThread('p1')).not.toThrow()
    } finally {
      Storage.prototype.getItem = original
      Storage.prototype.setItem = originalSet
      Storage.prototype.removeItem = originalRemove
    }
  })
})
