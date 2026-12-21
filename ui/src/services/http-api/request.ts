// 文件说明：http-api/request.ts — 控制台各域 http-api 共用的请求解包器。
//
// 把 axios 响应统一解包为 data，并只在需要时传 config（保持请求调用形状与改造前一致）。
import { http } from '@/services/http'
import type { WireRecord } from '@/services/wire'

type RequestConfig = NonNullable<Parameters<typeof http.get>[1]>

/** 把 Axios 风格响应解包为 data；供 envdRpc 等保留原始响应对象的调用复用。 */
export function unwrap<T>(request: Promise<{ data: T }>): Promise<T> {
  return request.then((response) => response.data)
}

/** Promise<void> 收口：丢弃响应体。 */
export function done(request: Promise<unknown>): Promise<void> {
  return request.then(() => undefined)
}

export function get<T = WireRecord | undefined>(url: string, config?: RequestConfig): Promise<T> {
  return unwrap(config === undefined ? http.get<T>(url) : http.get<T>(url, config))
}

/** GET 且需要读取响应头（分页令牌等）。 */
export function getEnvelope<T = WireRecord | undefined>(
  url: string,
  config: RequestConfig
): Promise<{ data?: T; headers?: Record<string, unknown> }> {
  return http.get<T>(url, config).then((response) => ({
    data: response.data,
    headers: response.headers as Record<string, unknown> | undefined
  }))
}

export function post<T = WireRecord | undefined>(url: string, body?: unknown, config?: RequestConfig): Promise<T> {
  if (config !== undefined) return unwrap(http.post<T>(url, body, config))
  if (body !== undefined) return unwrap(http.post<T>(url, body))
  return unwrap(http.post<T>(url))
}

export function put<T = WireRecord | undefined>(url: string, body?: unknown, config?: RequestConfig): Promise<T> {
  if (config !== undefined) return unwrap(http.put<T>(url, body, config))
  if (body !== undefined) return unwrap(http.put<T>(url, body))
  return unwrap(http.put<T>(url))
}

export function patch<T = WireRecord | undefined>(url: string, body?: unknown, config?: RequestConfig): Promise<T> {
  if (config !== undefined) return unwrap(http.patch<T>(url, body, config))
  if (body !== undefined) return unwrap(http.patch<T>(url, body))
  return unwrap(http.patch<T>(url))
}

export function del<T = WireRecord | undefined>(url: string, config?: RequestConfig): Promise<T> {
  return unwrap(config === undefined ? http.delete<T>(url) : http.delete<T>(url, config))
}
