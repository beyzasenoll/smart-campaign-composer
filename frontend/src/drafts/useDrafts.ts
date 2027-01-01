import { onMounted, onUnmounted, readonly, ref, shallowReadonly, shallowRef } from 'vue'
import { streamDrafts, type Check, type Draft, type DraftError, type DraftsRequest } from './streamDrafts'

// A little longer than the API takes at most, which is 60 seconds.
const timeout = 65_000

const nothing: Draft = { sms: '', subject: '', body: '' }

/** Gets drafts from the API. A component that uses it gets them for one audience only, and stops when it goes. */
export function useDrafts() {
  const draft = ref({ ...nothing })
  const state = ref<'writing' | 'correcting' | 'finished' | 'failed'>('writing')
  const check = shallowRef<Check>() // only for a finished draft
  const error = ref<DraftError>() // only for a failed one
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  async function start(details: DraftsRequest) {
    stop()
    const controller = new AbortController()
    request = controller
    draft.value = { ...nothing }
    check.value = undefined
    error.value = undefined
    state.value = 'writing'

    timer = setTimeout(() => controller.abort(), timeout)
    const result = await streamDrafts(details, controller.signal, {
      onText: (part, piece) => (draft.value[part] += piece),
      onCorrecting() {
        draft.value = { ...nothing }
        state.value = 'correcting'
      },
    })
    if (request !== controller) return // stopped in the meantime

    clearTimeout(timer)
    if ('error' in result) {
      draft.value = { ...nothing }
      error.value = result.error
      state.value = 'failed'
    } else {
      draft.value = result.draft
      check.value = result.check
      state.value = 'finished'
    }
  }

  function stop() {
    clearTimeout(timer)
    request?.abort()
    request = undefined
  }

  // Going to another page doesn't end a request, because the browser keeps the old page for the back button.
  // The state becomes "failed" then, so the marketer can start again after coming back.
  const leave = () => request?.abort()
  onMounted(() => window.addEventListener('pagehide', leave))
  onUnmounted(() => {
    window.removeEventListener('pagehide', leave)
    stop()
  })

  return {
    draft: readonly(draft),
    state: readonly(state),
    check: shallowReadonly(check),
    error: readonly(error),
    start,
  }
}
