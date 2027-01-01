import type { Model } from '../audience/useModel'

export type Part = 'sms' | 'subject' | 'body'
export type Draft = Record<Part, string>

export interface Problem {
  part: Part
  kind: 'empty' | 'line_break' | 'unknown_variable' | 'too_long'
  found?: string
  limit?: number
  longest?: number
  people?: number
}

export interface Check {
  ready: boolean
  problems: Problem[]
  split?: { people: number; parts: number }
  /** Each text as the recipient with the longest result gets it. It is missing if nobody gets this text. */
  preview: Partial<Draft>
}

/** The saved campaign. An approval is only for this version and these numbers. */
export interface Campaign {
  id: number
  version: number
  bySms: number
  byEmail: number
}

export interface FinishedDrafts {
  draft: Draft
  check: Check
  campaign: Campaign
}

const apiErrors = [
  'model_changed',
  'brief_refused',
  'model_failed',
  'invalid_answer',
  'nobody_reachable',
  'database_unavailable',
  'brief_too_long',
  'draft_too_long',
  'brief_empty',
  'invalid_request',
  'unknown_campaign',
  'old_version',
  'brief_changed',
  'not_ready',
  'recipients_changed',
  'not_approved',
  'already_started',
] as const

export type DraftError = (typeof apiErrors)[number] | 'disconnected'

export interface DraftsRequest {
  brief: string
  reader: Model // the model that the marketer sees
  audience: unknown // what the API sent with the audience
}

interface Watcher {
  onText(part: Part, piece: string): void
  onCorrecting(): void // all pieces so far are void
}

/**
 * Asks the API to write the drafts, and passes them on while they arrive. This function never fails: every
 * problem on the way to the API counts as "disconnected", and so does canceling through the signal.
 */
export async function streamDrafts(
  request: DraftsRequest,
  signal: AbortSignal,
  watcher: Watcher,
): Promise<FinishedDrafts | { error: DraftError }> {
  try {
    const response = await fetch('/api/drafts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
      signal,
    })
    if (!response.ok) return knownError(await response.json())
    for await (const { name, data } of readEvents(response.body!)) {
      if (name === 'text') watcher.onText(data.part, data.text)
      if (name === 'correcting') watcher.onCorrecting()
      if (name === 'finished') return data
      if (name === 'failed') return knownError(data)
    }
  } catch {
    // No connection, canceled, or not what the API sends.
  }
  return { error: 'disconnected' }
}

export interface Failure {
  error: DraftError
  /** What is saved, if the error is "old_version". */
  version?: number
}

/** The error in an answer of the API. Everything else isn't from the API. */
export function knownError(body: Partial<Failure>): Failure {
  const error = apiErrors.find((known) => known === body?.error)
  return error === 'old_version' ? { error, version: body.version } : { error: error ?? 'disconnected' }
}

/** Reads Server-Sent Events. EventSource can't do this, because it only sends GET requests. */
async function* readEvents(body: ReadableStream<Uint8Array>) {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let text = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) return
      text += decoder.decode(value, { stream: true })
      const complete = text.split('\n\n')
      text = complete.pop()!
      for (const event of complete) {
        const [name, data] = event.split('\n')
        yield { name: name!.replace('event: ', ''), data: JSON.parse(data!.replace('data: ', '')) }
      }
    }
  } finally {
    reader.cancel().catch(() => {}) // fails if the connection is broken already
  }
}
