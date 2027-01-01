<script setup lang="ts">
import { computed } from 'vue'
import { useApproval } from '../drafts/useApproval'
import { describeMessages } from './describeMessages'
import type { CampaignProgress, ChannelProgress } from './useCampaigns'

const props = defineProps<{
  campaign: CampaignProgress
  /** Whether it has its buttons somewhere else on the page. */
  current: boolean
}>()

const { state, error, start, cancel } = useApproval()
// The next numbers show what has become of the campaign. Until then, a second click makes no sense.
const busy = computed(() => ['starting', 'started', 'canceling'].includes(state.value))

const problem = computed(() => {
  switch (error.value) {
    case undefined:
      return ''
    case 'not_approved':
    case 'old_version':
      return 'This campaign was changed somewhere else, so it was not started.'
    case 'already_started':
      return 'This campaign has been started already.'
    default:
      return "That didn't work. Try again in a moment."
  }
})

const total = (channel: ChannelProgress) => channel.waiting + channel.sent + channel.skipped + channel.failed + channel.unknown
const sum = (count: (channel: ChannelProgress) => number) => props.campaign.channels.reduce((all, channel) => all + count(channel), 0)
const all = computed(() => sum(total))
const done = computed(() => all.value - sum((channel) => channel.waiting))
const finished = computed(() => props.campaign.started && done.value === all.value)
// Decided only once, so that nothing folds up while the marketer is looking at it.
const open = !finished.value

const format = (count: number) => count.toLocaleString('en-US', { maximumFractionDigits: 1 })
const names = { sms: 'SMS', email: 'Email' }
const messages = computed(() => {
  const count = (name: string) => sum((channel) => (channel.channel === name ? total(channel) : 0))
  return describeMessages(count('sms'), count('email'))
})

const summary = computed(() => {
  if (!props.campaign.started) return 'Approved, not started'
  if (finished.value) return `Finished: ${format(sum((channel) => channel.sent))} of ${format(all.value)} messages were sent`
  return `Sending: ${format(done.value)} of ${format(all.value)} messages are done`
})

function describe(channel: ChannelProgress) {
  if (channel.waiting === 0) return 'Done'
  return channel.pausedSeconds > 0 ? `Paused for ${Math.ceil(channel.pausedSeconds)} s` : 'Sending'
}

const rows: [string, (channel: ChannelProgress) => string][] = [
  ['Status', describe],
  ['Waiting', (channel) => format(channel.waiting)],
  ['Sent', (channel) => format(channel.sent)],
  ['Skipped', (channel) => format(channel.skipped)],
  ['Failed', (channel) => format(channel.failed)],
  ['Unknown', (channel) => format(channel.unknown)],
  ['Requests per second', (channel) => format(channel.requestsPerSecond)],
  ['Repeated requests', (channel) => format(channel.repeats)],
  ['Answers “too many requests”', (channel) => format(channel.throttled)],
  ['Average response time', (channel) => (channel.averageMs > 0 ? `${Math.round(channel.averageMs)} ms` : '–')],
]
</script>

<template>
  <details :open="open">
    <summary>
      <span class="brief">{{ campaign.brief }}</span>
      <span class="summary">{{ summary }}</span>
    </summary>

    <template v-if="campaign.started">
      <progress :value="done" :max="all" :aria-label="summary"></progress>
      <table>
        <thead>
          <tr>
            <th></th>
            <th v-for="channel in campaign.channels" :key="channel.channel" scope="col">{{ names[channel.channel] }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="[name, value] in rows" :key="name">
            <th scope="row">{{ name }}</th>
            <td v-for="channel in campaign.channels" :key="channel.channel">{{ value(channel) }}</td>
          </tr>
        </tbody>
      </table>
      <p v-if="sum((channel) => channel.skipped) > 0" class="note">
        Skipped: these people withdrew their consent after the approval.
      </p>
      <p v-if="sum((channel) => channel.unknown) > 0" class="note">
        Unknown: the provider may have sent these messages, but it never confirmed that.
      </p>
    </template>

    <template v-else>
      <p>{{ messages }} are ready. Nothing has been sent yet.</p>
      <p v-if="current">You can start or change this campaign above.</p>
      <div v-else class="actions">
        <button type="button" :disabled="busy" @click="start(campaign)">Start sending</button>
        <button type="button" class="secondary" :disabled="busy" @click="cancel(campaign)">Cancel approval</button>
      </div>
    </template>
    <p v-if="problem" role="alert" class="bad">{{ problem }}</p>
  </details>
</template>

<style scoped>
details {
  margin-bottom: 0.75rem;
  padding: 0.75rem;
  border: 1px solid var(--border);
  border-radius: 0.5rem;
}

summary {
  cursor: pointer;
}

.brief {
  font-weight: 600;
  overflow-wrap: anywhere;
}

.summary {
  display: block;
  color: var(--neutral);
}

progress {
  width: 100%;
  margin-top: 0.75rem;
  accent-color: var(--good);
}

table {
  width: 100%;
  border-collapse: collapse;
  font-variant-numeric: tabular-nums; /* so that the numbers don't jump */
}

th,
td {
  padding: 0.25rem 0;
  border-bottom: 1px solid var(--border);
  text-align: right;
}

th:first-child {
  font-weight: 400;
  text-align: left;
}

.note {
  color: var(--neutral);
}

.actions {
  display: flex;
  gap: 0.5rem;
}

.bad {
  color: var(--bad);
}
</style>
