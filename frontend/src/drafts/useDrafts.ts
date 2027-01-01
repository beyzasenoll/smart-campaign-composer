import { computed, onMounted, onUnmounted, readonly, ref, shallowReadonly, shallowRef } from 'vue'
import { saveDraft } from './saveDraft'
import { streamDrafts, type Campaign, type Check, type Draft, type DraftError, type DraftsRequest, type Part } from './streamDrafts'

// Both are a little longer than the API takes at most, which is 60 and 10 seconds.
const writeTimeout = 65_000
const checkTimeout = 12_000

// A check starts when the marketer stops typing for this long.
const typingPause = 400

const nothing: Draft = { sms: '', subject: '', body: '' }

/**
 * - writing, correcting: the texts are arriving. Nobody has checked them, and there is nothing to edit yet.
 * - checked: the check is for exactly these texts.
 * - checking, uncheckable: the texts have changed since the last check.
 * - failed: there are no texts.
 */
type State = 'writing' | 'correcting' | 'checked' | 'checking' | 'uncheckable' | 'failed'

/** Gets drafts from the API. A component that uses it gets them for one audience only, and stops when it goes. */
export function useDrafts() {
  const draft = ref({ ...nothing })
  const state = ref<State>('writing')
  const check = shallowRef<Check>() // the latest one, which can be older than the texts
  const written = shallowRef<Draft>() // what the model wrote, once it has finished
  const edited = computed(() => {
    const original = written.value
    return original !== undefined && (Object.keys(original) as Part[]).some((part) => draft.value[part] !== original[part])
  })
  const error = ref<DraftError>() // only for "uncheckable" and "failed"
  const campaign = shallowRef<Campaign>() // as saved by the API, which can be older than the texts
  let version = 0 // of the texts on the page. A late request can't replace a newer one.
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  async function start(details: DraftsRequest) {
    campaign.value = undefined
    draft.value = { ...nothing }
    written.value = undefined
    check.value = undefined
    begin('writing')
    const result = await send(writeTimeout, (signal) =>
      streamDrafts(details, signal, {
        onText: (part, piece) => (draft.value[part] += piece),
        onCorrecting() {
          draft.value = { ...nothing }
          state.value = 'correcting'
        },
      }),
    )
    if (!result) return
    if ('error' in result) {
      draft.value = { ...nothing }
      error.value = result.error
      state.value = 'failed'
    } else {
      draft.value = { ...result.draft }
      written.value = result.draft
      show(result)
    }
  }

  function edit(part: Part, text: string) {
    draft.value[part] = text
    begin('checking')
    timer = setTimeout(checkAgain, typingPause)
  }

  async function checkAgain() {
    begin('checking')
    const { id } = campaign.value!
    const request = { version: ++version, draft: draft.value }
    const result = await send(checkTimeout, (signal) => saveDraft(id, request, signal))
    if (!result) return
    if ('error' in result) {
      skipTo(result.version)
      error.value = result.error
      state.value = 'uncheckable'
    } else {
      show(result)
    }
  }

  /** Saves the texts on the page as the newest version, although the API has another one. */
  function replaceSaved(saved?: number) {
    skipTo(saved)
    return checkAgain()
  }

  /** The API accepts only a higher number than the saved one. */
  function skipTo(saved = 0) {
    version = Math.max(version, saved)
  }

  /** Shows what the API says about exactly the texts on the page. */
  function show(latest: { check: Check; campaign: Campaign }) {
    check.value = latest.check
    campaign.value = latest.campaign
    version = latest.campaign.version
    state.value = 'checked'
  }

  function begin(next: State) {
    stop()
    error.value = undefined
    state.value = next
  }

  /** Returns nothing if something else has started in the meantime. */
  async function send<T>(timeout: number, ask: (signal: AbortSignal) => Promise<T>) {
    const controller = new AbortController()
    request = controller
    timer = setTimeout(() => controller.abort(), timeout)
    const result = await ask(controller.signal)
    if (request !== controller) return
    clearTimeout(timer)
    return result
  }

  function stop() {
    clearTimeout(timer)
    request?.abort()
    request = undefined
  }

  // Going to another page doesn't end a request, because the browser keeps the old page for the back button.
  // The request then counts as failed, so the marketer can start again after coming back.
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
    campaign: shallowReadonly(campaign),
    edited,
    start,
    edit,
    checkAgain,
    replaceSaved,
    show,
  }
}
