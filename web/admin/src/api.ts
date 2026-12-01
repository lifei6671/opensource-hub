import type { Envelope } from './types'
let csrf = ''
let authenticationVersion = 0
export function setCSRF(value: string) { csrf = value; authenticationVersion++ }
export class ApiError extends Error { status:number;code:string;constructor(status:number,code:string,message:string){super(message);this.status=status;this.code=code} }
export async function api<T>(path: string, options: RequestInit = {}): Promise<Envelope<T>> {
  const requestAuthenticationVersion = authenticationVersion
  const headers = new Headers(options.headers)
  if (options.body && !(options.body instanceof FormData)) headers.set('Content-Type', 'application/json')
  if (csrf && options.method && options.method !== 'GET') headers.set('X-CSRF-Token', csrf)
  const response = await fetch(`/api/admin/v1${path}`, { ...options, headers, credentials: 'same-origin' })
  if (response.status === 204) return { data: undefined as T }
  const body = await response.json()
  if (!response.ok) {
    if (response.status === 401 && path !== '/auth/login' && requestAuthenticationVersion === authenticationVersion) window.dispatchEvent(new Event('hub-session-expired'))
    throw new ApiError(response.status, body.error?.code ?? 'request_failed', body.error?.message ?? '操作失败，请重试')
  }
  return body as Envelope<T>
}
export function mutation(method: string, body: unknown): RequestInit { return { method, body: JSON.stringify(body) } }
