import { onMounted, onUnmounted, readonly, ref, shallowRef } from 'vue'

// The API sends new numbers every second.
const silence = 5_000
const retryAfter = 2_000

export interface ChannelProgress {
  channel: 'sms' | 'email'
  waiting: number
  sent: number
  skipped: number
  failed: number
  unknown: number
  /** In the last 5 seconds. */
  requestsPerSecond: number
  repeats: number
  throttled: number
  /** 0 if there was no answer yet. */
  averageMs: number
  /** 0 if the channel isn't paused. */
  pausedSeconds: number
}

export interface CampaignProgress {
  id: number
  version: number
  brief: string
  started: boolean
  channels: readonly ChannelProgress[]
}

/**
 * Receives all campaigns with their numbers, again and again. The browser would also connect again by itself, but not
 * after every error, and it doesn't notice a connection that is only silent.
 */
export function useCampaigns() {
  /** Undefined until they arrive for the first time. */
  const campaigns = shallowRef<CampaignProgress[]>()
  const lost = ref(false)
  let source: EventSource | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function connect() {
    source = new EventSource('/api/campaigns/events')
    source.addEventListener('campaigns', (event) => {
      campaigns.value = JSON.parse(event.data)
      lost.value = false
      waitForNext()
    })
    source.addEventListener('error', tryAgain)
    waitForNext()
  }

  function waitForNext() {
    clearTimeout(timer)
    timer = setTimeout(tryAgain, silence)
  }

  function tryAgain() {
    lost.value = true
    stop()
    timer = setTimeout(connect, retryAfter)
  }

  function stop() {
    source?.close()
    clearTimeout(timer)
  }

  onMounted(connect)
  onUnmounted(stop)

  return { campaigns: readonly(campaigns), lost: readonly(lost) }
}
