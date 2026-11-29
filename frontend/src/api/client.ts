// One small fetch wrapper for the API. The API lives on the same origin
// (Vite proxies /api in development, Vercel rewrites it in production), so
// the session cookie travels without any CORS setup.

export const API_BASE = '/api/v1'

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

type RequestOptions = {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  signal?: AbortSignal
}

const FALLBACK_MESSAGE = 'Something went wrong. Please try again.'

export async function api<T>(path: string, { method = 'GET', body, signal }: RequestOptions = {}): Promise<T> {
  let response: Response
  try {
    response = await fetch(`${API_BASE}${path}`, {
      method,
      signal,
      credentials: 'same-origin',
      headers: body === undefined ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError(0, 'network_error', "We couldn't reach the bakery. Check your connection and try again.")
  }

  if (response.status === 204) return undefined as T

  const text = await response.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }

  if (!response.ok) {
    const shape = (data ?? {}) as { code?: unknown; message?: unknown }
    const code = typeof shape.code === 'string' ? shape.code : `http_${response.status}`
    const message = typeof shape.message === 'string' ? shape.message : FALLBACK_MESSAGE
    // The person sees the message; the code goes to the console for whoever
    // debugs it, alongside the request id the API returned.
    console.warn(`API ${method} ${path} failed: ${code}`, response.headers.get('X-Request-Id') ?? '')
    throw new ApiError(response.status, code, message)
  }
  return data as T
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message
  return FALLBACK_MESSAGE
}

export function isApiError(err: unknown, code: string): boolean {
  return err instanceof ApiError && err.code === code
}
