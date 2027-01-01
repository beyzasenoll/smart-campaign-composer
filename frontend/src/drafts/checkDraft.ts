import { knownError, type Check, type Draft, type DraftError } from './streamDrafts'

export interface CheckRequest {
  brief: string
  audience: unknown // what the API sent with the audience
  draft: Draft
}

/** Asks the API to check a changed draft. Like streamDrafts, it never fails. */
export async function checkDraft(request: CheckRequest, signal: AbortSignal): Promise<Check | { error: DraftError }> {
  try {
    const response = await fetch('/api/drafts/check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
      signal,
    })
    const body = await response.json()
    if (!response.ok) return knownError(body)
    if (typeof body?.ready === 'boolean') return body
  } catch {
    // No connection, canceled, or not JSON.
  }
  return { error: 'disconnected' }
}
