import { computed, onUnmounted, readonly, ref } from 'vue'
import { knownError, type Campaign, type Check, type DraftError, type Failure } from './streamDrafts'

// A little longer than the API takes at most, which is 10 seconds.
const timeout = 12_000

/** Approving, canceling and starting wait for the API. Only the API decides what a campaign is. */
type State = 'open' | 'approving' | 'approved' | 'canceling' | 'starting' | 'started'

/** What the marketer has to approve instead, because the recipients have changed. */
export interface Changed {
  check: Check
  campaign: Campaign
}

/** Lets the marketer approve and start the campaign on the page. */
export function useApproval() {
  const state = ref<State>('open')
  const error = ref<DraftError>()
  const savedVersion = ref<number>() // only for "old_version"
  let request: AbortController | undefined

  async function approve(campaign: Campaign, brief: string): Promise<Changed | undefined> {
    const failure = await send('approving', 'POST', `${campaign.id}/approval`, { version: campaign.version, brief })
    if (!failure) {
      state.value = 'approved'
      return
    }
    state.value = 'open'
    if (failure.error === 'recipients_changed' && failure.check && failure.campaign) {
      return { check: failure.check, campaign: failure.campaign }
    }
  }

  async function cancel(campaign: Pick<Campaign, 'id'>) {
    const failure = await send('canceling', 'DELETE', `${campaign.id}/approval`)
    if (!failure) state.value = 'open'
    else state.value = failure.error === 'already_started' ? 'started' : 'approved'
  }

  async function start(campaign: Pick<Campaign, 'id' | 'version'>) {
    const failure = await send('starting', 'POST', `${campaign.id}/start`, { version: campaign.version })
    if (!failure) state.value = 'started'
    else state.value = failure.error === 'not_approved' || failure.error === 'old_version' ? 'open' : 'approved'
  }

  /** Returns nothing if the API has done it. */
  async function send(next: State, method: string, path: string, body?: object): Promise<Refusal | undefined> {
    state.value = next
    error.value = undefined
    const controller = new AbortController()
    request = controller
    const timer = setTimeout(() => controller.abort(), timeout)
    const failure = await ask(method, path, body, controller.signal)
    clearTimeout(timer)
    error.value = failure?.error
    savedVersion.value = failure?.version
    return failure
  }

  onUnmounted(() => request?.abort())

  return {
    state: readonly(state),
    error: readonly(error),
    savedVersion: readonly(savedVersion),
    /** Whether the texts and the brief must stay as they are. */
    locked: computed(() => state.value !== 'open'),
    approve,
    cancel,
    start,
  }
}

type Refusal = Failure & Partial<Changed>

async function ask(method: string, path: string, body: object | undefined, signal: AbortSignal): Promise<Refusal | undefined> {
  try {
    const response = await fetch(`/api/campaigns/${path}`, {
      method,
      signal,
      ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
    })
    if (response.status === 204) return
    const answer = await response.json()
    return { ...answer, ...knownError(answer) }
  } catch {
    // No connection, canceled, or not JSON.
  }
  return { error: 'disconnected' }
}
