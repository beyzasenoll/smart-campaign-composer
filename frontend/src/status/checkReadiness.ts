export type Readiness = 'ready' | 'database-down' | 'unreachable'

/**
 * Asks the API whether it can use the database. It never fails: every problem on the way to the API
 * counts as "unreachable", and so does canceling through the signal.
 */
export async function checkReadiness(signal: AbortSignal): Promise<Readiness> {
  try {
    const response = await fetch('/readyz', { signal, cache: 'no-store' })
    // The status code alone isn't enough, because a web server in front of the API uses the same ones.
    const body = await response.json()
    if (response.status === 200 && body?.status === 'ok') return 'ready'
    if (response.status === 503 && body?.status === 'unavailable') return 'database-down'
  } catch {
    // No connection, canceled, or not JSON.
  }
  return 'unreachable'
}
