// useRowAction：行级操作锁（D-01）。
//
// 只负责一件事：对同一行的同一种操作做「重复调用短路 + 加锁 + finally 解锁」。
// 不接管 toast、canWrite、reload——那些语义留在各页面，避免统一提示策略改变可见行为。
//
// 用法（每种操作各持一个实例，模板用 `xxx.has(id)` 驱动 disabled）：
//   const toggling = useRowAction()
//   async function toggle(item) {
//     if (!canWrite.value) return
//     await toggling.run(item.id, async () => { ...各页自己的 API 与提示... })
//   }
import { reactive } from 'vue'

export interface UseRowAction {
  /** 该行是否正在执行此操作（响应式，可直接用于 disabled）。 */
  has: (id: string) => boolean
  /** 执行行操作：重复调用短路，异常也保证解锁；不同 id 并行互不影响。 */
  run: (id: string, task: () => Promise<void>) => Promise<void>
}

export function useRowAction(): UseRowAction {
  const locked = reactive(new Set<string>())
  return {
    has: (id) => locked.has(id),
    async run(id, task) {
      if (locked.has(id)) return
      locked.add(id)
      try {
        await task()
      } finally {
        locked.delete(id)
      }
    }
  }
}
