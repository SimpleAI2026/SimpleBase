// 文件说明：recent-thread.ts — 云助手工作台「上次会话」的项目级本地记忆。
//
// 用法
//   rememberLastThread(project.id, threadId)
//   const id = readLastThread(project.id)
//
// 调用架构
//   AgentWorkspace 写入；AgentFleet 读取并在打开前由服务端校验。
//
// 主要符号
//   readLastThread / rememberLastThread / clearLastThread

const PREFIX = 'sb_last_thread:'

function key(projectId: string): string {
  return `${PREFIX}${projectId}`
}

/** 读取项目的最近会话 id；localStorage 不可用时返回空串。 */
export function readLastThread(projectId: string): string {
  if (!projectId) return ''
  try {
    return localStorage.getItem(key(projectId)) || ''
  } catch {
    return ''
  }
}

/** 记下项目最近打开的会话；空 id 不覆盖旧值。 */
export function rememberLastThread(projectId: string, threadId: string): void {
  if (!projectId || !threadId) return
  try {
    localStorage.setItem(key(projectId), threadId)
  } catch {
    /* 隐私模式等场景不影响主流程 */
  }
}

export function clearLastThread(projectId: string): void {
  if (!projectId) return
  try {
    localStorage.removeItem(key(projectId))
  } catch {
    /* 忽略 */
  }
}
