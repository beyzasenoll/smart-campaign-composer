import { computed, onUnmounted, readonly, ref, shallowReadonly, shallowRef, watch, type Ref } from 'vue'
import { askAudience, type Answer, type Failure } from './askAudience'
import type { Model } from './useModel'

// Longer than the API takes at most, which is 30 seconds.
const timeout = 35_000

/**
 * Asks for the audience of the brief. When the brief changes, the result disappears. If it has to be kept, it is
 * outdated until the brief is the same again.
 */
export function useAudience(brief: Ref<string>, keep: () => boolean) {
  const result = shallowRef<Answer | Failure>()
  const waiting = ref(false)
  let askedBrief = ''
  const outdated = computed(() => result.value !== undefined && brief.value !== askedBrief)
  let request: AbortController | undefined

  async function send(reader: Model) {
    if (waiting.value) return
    const controller = new AbortController()
    request = controller
    result.value = undefined
    askedBrief = brief.value
    waiting.value = true

    const timer = setTimeout(() => controller.abort(), timeout)
    const answer = await askAudience(brief.value, reader, controller.signal)
    clearTimeout(timer)
    if (request !== controller) return // the brief has changed in the meantime

    result.value = answer
    waiting.value = false
  }

  function reset() {
    request?.abort()
    request = undefined
    result.value = undefined
    waiting.value = false
  }

  watch(
    brief,
    () => {
      if (!result.value || !keep()) reset()
    },
    { flush: 'sync' },
  )
  onUnmounted(reset)

  return {
    result: shallowReadonly(result),
    outdated,
    waiting: readonly(waiting),
    send,
    reset,
  }
}
