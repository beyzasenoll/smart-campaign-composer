import { knownError, type Campaign, type Check, type Draft, type DraftError } from './streamDrafts'

/** Asks the API to save and check a changed draft. Like streamDrafts, it never fails. */
export async function saveDraft(
  id: number,
  request: { version: number; draft: Draft },
  signal: AbortSignal,
): Promise<{ check: Check; campaign: Campaign } | { error: DraftError }> {
  try {
    const response = await fetch(`/api/campaigns/${id}/draft`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
      signal,
    })
    const body = await response.json()
    if (!response.ok) return knownError(body)
    if (typeof body?.check?.ready === 'boolean' && body.campaign) return body
  } catch {
    // No connection, canceled, or not JSON.
  }
  return { error: 'disconnected' }
}
