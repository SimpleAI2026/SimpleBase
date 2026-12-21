/**
 * 统一「执行异步操作 + 失败 toast」：把重复的 try/catch 错误提示收敛到一处。
 * 调用方只关心传什么动作与失败文案，成功提示 / 后续加载写在动作体内。
 */
import { toast } from 'vue-sonner'
import { errorMessage } from '@/utils/format'

/** 执行异步动作，失败时用 errorMessage 归一化并弹出错误提示；成功返回值透传。 */
export async function runAction(action: () => Promise<unknown>, fail: string): Promise<void> {
  try {
    await action()
  } catch (e) {
    toast.error(errorMessage(e, fail))
  }
}
