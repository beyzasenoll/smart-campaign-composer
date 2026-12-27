import { onMounted, onUnmounted, readonly, ref } from 'vue'
import { checkReadiness, type Readiness } from './checkReadiness'

// Together they must stay below 10 seconds, the longest a change may take to show.
const checkTimeout = 3_000
const pauseBetweenChecks = 5_000

/** Checks the API again and again for as long as the component is on the page. */
export function useReadiness() {
  const readiness = ref<Readiness | 'checking'>('checking')
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let stopped = false

  async function check() {
    const controller = new AbortController()
    request = controller
    timer = setTimeout(() => controller.abort(), checkTimeout)
    const result = await checkReadiness(controller.signal)
    clearTimeout(timer)
    if (stopped) return

    readiness.value = result
    timer = setTimeout(check, pauseBetweenChecks)
  }

  onMounted(check)
  onUnmounted(() => {
    stopped = true
    clearTimeout(timer)
    request?.abort()
  })

  return readonly(readiness)
}
