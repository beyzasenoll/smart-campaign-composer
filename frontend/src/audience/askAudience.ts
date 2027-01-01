export interface Numbers {
  matching: number
  reachable: number
  bySms: number
  byEmail: number
}

export type Answer =
  | { answer: 'rule'; conditions: string[]; otherCities?: string[]; audience: Numbers }
  | { answer: 'everyone'; otherCities?: string[]; audience: Numbers }
  | { answer: 'unsupported'; parts: string[]; cities: string[] }
  | { answer: 'no_audience' }

const answers = ['rule', 'everyone', 'unsupported', 'no_audience']

const apiErrors = [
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
 * Asks the API who a brief is for. It never fails: every problem on the way to the API counts as
 * "unreachable", and so does canceling through the signal.
 */
export async function askAudience(brief: string, signal: AbortSignal): Promise<Answer | Failure> {
  try {
    const response = await fetch('/api/audience', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ brief }),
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
