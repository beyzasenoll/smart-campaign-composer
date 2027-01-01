import type { Model } from './useModel'

export interface Numbers {
  matching: number
  reachable: number
  bySms: number
  byEmail: number
}

/** The selection is the audience in the API's own words. The page sends it back to get the drafts. */
export type Answer =
  | { answer: 'rule'; conditions: string[]; otherCities?: string[]; audience: Numbers; selection: unknown }
  | { answer: 'everyone'; otherCities?: string[]; audience: Numbers; selection: unknown }
  | { answer: 'unsupported'; parts: string[]; cities: string[] }
  | { answer: 'no_audience' }

const answers = ['rule', 'everyone', 'unsupported', 'no_audience']

const apiErrors = [
  'model_changed',
  'brief_refused',
  'model_failed',
  'invalid_answer',
  'database_unavailable',
  'brief_too_long',
  'brief_empty',
  'invalid_request',
] as const

export interface Failure {
  error: (typeof apiErrors)[number] | 'unreachable'
}

/**
 * Asks the API who a brief is for. The reader is the model that the marketer sees. If it isn't the right one
 * anymore, the API refuses the brief. This function never fails: every problem on the way to the API counts as
 * "unreachable", and so does canceling through the signal.
 */
export async function askAudience(brief: string, reader: Model, signal: AbortSignal): Promise<Answer | Failure> {
  try {
    const response = await fetch('/api/audience', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ brief, reader }),
      signal,
    })
    // The status code alone isn't enough, because a web server in front of the API uses the same ones.
    const body = await response.json()
    if (response.ok && answers.includes(body?.answer)) return body
    if (!response.ok && apiErrors.includes(body?.error)) return body
  } catch {
    // No connection, canceled, or not JSON.
  }
  return { error: 'unreachable' }
}
