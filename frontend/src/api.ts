import { said, t } from './language'

export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method }
  if (body instanceof Blob) {
    init.body = body
    init.headers = { 'Content-Type': 'application/octet-stream' }
  } else if (body !== undefined) {
    init.body = JSON.stringify(body)
    init.headers = { 'Content-Type': 'application/json' }
  }
  let response: Response
  try {
    response = await fetch(`/api/v1${path}`, init)
  } catch {
    throw new ApiError(0, t('KeepTrack can’t reach its server. Check that it is running.'))
  }
  const data: unknown = await response.json().catch(() => null)
  if (!response.ok) {
    const message =
      data !== null && typeof data === 'object' && 'error' in data && typeof data.error === 'string'
        ? said(data.error)
        : t('The server answered with an error ({status}).', { status: response.status })
    throw new ApiError(response.status, message)
  }
  return data as T
}

export const messageOf = (error: unknown): string => (error instanceof Error ? error.message : t('Something went wrong.'))
