export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message?: string) {
    super(message ?? code)
    this.status = status
    this.code = code
  }
}

export async function apiFetch<T>(input: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const response = await fetch(input, {
    ...init,
    headers,
    credentials: 'same-origin',
  })
  if (response.status === 204) {
    return undefined as T
  }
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
    const body = data as { error?: string; message?: string } | null
    throw new ApiError(response.status, body?.error ?? 'request_failed', body?.message ?? body?.error ?? `HTTP ${response.status}`)
  }
  return data as T
}

export function postJSON<T>(url: string, body?: unknown, headers?: HeadersInit): Promise<T> {
  return apiFetch<T>(url, {
    method: 'POST',
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}
