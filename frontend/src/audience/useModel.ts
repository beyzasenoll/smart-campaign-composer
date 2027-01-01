import { onMounted, onUnmounted, readonly, ref } from 'vue'

export type Model = { provider: 'mock' } | { provider: 'claude'; model: string }

const requestTimeout = 3_000
const pauseBeforeNextTry = 5_000

/**
 * Asks the API who reads the briefs, until it knows. Until then, the model is undefined. Refresh it when the
 * API says that the model has changed.
 */
export function useModel() {
  const model = ref<Model>()
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let stopped = false

  async function ask() {
    const controller = new AbortController()
    request = controller
    timer = setTimeout(() => controller.abort(), requestTimeout)
    const answer = await askModel(controller.signal)
    clearTimeout(timer)
    if (stopped) return

    model.value = answer
    if (!answer) timer = setTimeout(ask, pauseBeforeNextTry)
  }

  function refresh() {
    clearTimeout(timer)
    model.value = undefined
    ask()
  }

  onMounted(ask)
  onUnmounted(() => {
    stopped = true
    clearTimeout(timer)
    request?.abort()
  })

  return { model: readonly(model), refresh }
}

async function askModel(signal: AbortSignal): Promise<Model | undefined> {
  try {
    const response = await fetch('/api/model', { signal, cache: 'no-store' })
    const body = await response.json()
    if (response.ok && (body?.provider === 'mock' || (body?.provider === 'claude' && body.model))) return body
  } catch {
    // No connection, canceled, or not JSON.
  }
}
