import { ApiError, APP_STOPPED, request } from '../api/client'
import type { AIReview, AIReviewRequest, AIRewrite, AIRewriteLine, AIRewriteRequest, AITest, AIUsage, ApiErrorBody } from '../api/types'

export interface TestRequest {
  baseUrl: string
  model: string
  /** Empty: the stored key, if it was saved for this address. */
  key?: string
}

export const aiApi = {
  setKey: (key: string) => request<void>('PUT', '/api/settings/ai-key', { key }),
  removeKey: () => request<void>('DELETE', '/api/settings/ai-key'),
  test: (body: TestRequest, signal?: AbortSignal) => request<AITest>('POST', '/api/ai/test', body, { signal }),
  usage: (days = 30, signal?: AbortSignal) => request<AIUsage>('GET', `/api/ai/usage?days=${days}`, undefined, { signal }),
  review: (body: AIReviewRequest, signal?: AbortSignal) => request<AIReview>('POST', '/api/ai/review', body, { signal }),
  rewrite: (body: AIRewriteRequest, onChunk: (text: string) => void, signal?: AbortSignal) => rewrite(body, onChunk, signal),
}

const stopped = () => new ApiError(0, APP_STOPPED, 'NewsDesk is not answering. Open it again, then retry.')
const cutOff = () => new ApiError(0, 'internal', 'The answer stopped before it was complete. Try again.')

/** Sends a rewrite and passes the text on as it arrives. Resolves to the checked result. */
async function rewrite(body: AIRewriteRequest, onChunk: (text: string) => void, signal?: AbortSignal): Promise<AIRewrite> {
  let res: Response
  try {
    res = await fetch('/api/ai/rewrite', {
      method: 'POST',
      headers: { Accept: 'application/x-ndjson, application/json', 'Content-Type': 'application/json', 'X-NewsDesk': '1' },
      credentials: 'same-origin',
      body: JSON.stringify(body),
      signal,
    })
  } catch (err) {
    if (signal?.aborted) throw err
    throw stopped()
  }
  if (!res.ok) {
    const e = ((await res.json().catch(() => null)) as Partial<ApiErrorBody> | null)?.error
    throw e?.code
      ? new ApiError(res.status, e.code, e.message || 'Something went wrong.', e.issue)
      : new ApiError(res.status, 'internal', 'NewsDesk ran into a problem. Try again.')
  }
  return readRewrite(res, onChunk, signal)
}

/** Reads newline-delimited JSON: chunk lines, then done or error. */
export async function readRewrite(res: Response, onChunk: (text: string) => void, signal?: AbortSignal): Promise<AIRewrite> {
  const handle = (line: string): AIRewrite | null => {
    if (!line.trim()) return null
    let v: AIRewriteLine
    try {
      v = JSON.parse(line) as AIRewriteLine
    } catch {
      throw new ApiError(res.status, 'internal', 'NewsDesk sent an answer this page does not understand.')
    }
    if ('chunk' in v) {
      onChunk(v.chunk)
      return null
    }
    if ('done' in v) return v.done
    if ('error' in v) throw new ApiError(422, v.error.code, v.error.message, v.error.issue)
    return null
  }
  if (!res.body) {
    for (const line of (await res.text()).split('\n')) {
      const done = handle(line)
      if (done) return done
    }
    throw cutOff()
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      let part: ReadableStreamReadResult<Uint8Array>
      try {
        part = await reader.read()
      } catch (err) {
        if (signal?.aborted) throw err
        throw cutOff()
      }
      buffer += decoder.decode(part.value, { stream: !part.done })
      const lines = buffer.split('\n')
      buffer = lines.pop()!
      for (const line of lines) {
        const done = handle(line)
        if (done) return done
      }
      if (part.done) {
        // A last line without its line break is complete only if it reads.
        const last = (() => {
          try {
            return handle(buffer)
          } catch (err) {
            if (err instanceof ApiError && err.code !== 'internal') throw err
            return null
          }
        })()
        if (last) return last
        throw cutOff()
      }
    }
  } finally {
    reader.cancel().catch(() => {})
  }
}
