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
  <details :open="open" :class="{ finished, 'not-started': !campaign.started }">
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
          <tr v-for="[name, value] in rows" :key="name" :class="{ 'requests-per-second': name === 'Requests per second' }">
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
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: var(--shadow);

  --state: var(--accent);
  --state-text: var(--accent-stronger);
  --state-tint: var(--accent-tint);
}

.finished {
  --state: var(--good);
  --state-text: var(--good);
  --state-tint: var(--good-tint);
}

.not-started {
  --state: var(--notice);
  --state-text: var(--notice);
  --state-tint: var(--notice-tint);
}

summary {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 0.5rem 1rem;
  padding: 1.125rem 1.5rem;
  border-radius: var(--radius);
  list-style: none;
  cursor: pointer;
}

summary::-webkit-details-marker {
  display: none;
}

/* The arrow. */
summary::after {
  content: '';
  width: 0.5rem;
  height: 0.5rem;
  border: solid var(--neutral);
  border-width: 0 2px 2px 0;
  transform: translateY(-25%) rotate(45deg);
  transition: transform 0.15s;
}

[open] > summary::after {
  transform: translateY(25%) rotate(225deg);
}

.brief {
  font-weight: 650;
  overflow-wrap: anywhere;
}

/* A brief can have 2,000 characters. It is complete when the campaign is open. */
details:not([open]) .brief {
  display: -webkit-box;
  overflow: hidden;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
}

.summary {
  padding: 0.25rem 0.75rem;
  border-radius: 1rem;
  background: var(--state-tint);
  color: var(--state-text);
  font-size: 0.875rem;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.summary::before {
  content: '';
  display: inline-block;
  width: 0.5rem;
  height: 0.5rem;
  margin-right: 0.5rem;
  border-radius: 50%;
  background: var(--state);
}

details > :not(summary) {
  margin: 0 1.5rem 1.25rem;
}

progress {
  display: block;
  width: calc(100% - 3rem);
  height: 0.625rem;
  border: 0;
  border-radius: 1rem;
  background: var(--sand);
  appearance: none;
  overflow: hidden;
}

/* Each browser only knows its own of these, and ignores a rule that names both. */
progress::-webkit-progress-bar {
  background: var(--sand);
}

progress::-webkit-progress-value {
  border-radius: 1rem;
  background: var(--state);
  transition: width 0.4s;
}

progress::-moz-progress-bar {
  border-radius: 1rem;
  background: var(--state);
}

table {
  width: calc(100% - 3rem);
  border-collapse: collapse;
  font-size: 0.9375rem;
  font-variant-numeric: tabular-nums; /* so that the numbers don't jump */
}

th,
td {
  width: 27%;
  padding: 0.5rem 0.75rem;
  border-bottom: 1px solid var(--border);
  text-align: right;
}

thead th {
  color: var(--neutral);
  font-size: 0.8125rem;
  font-weight: 600;
}

td {
  font-weight: 600;
}

th:first-child {
  width: auto;
  color: var(--neutral);
  font-weight: 400;
  text-align: left;
}

tbody tr:last-child > * {
  border-bottom: 0;
}

tbody tr:hover {
  background: var(--page);
}

/* What happened to the messages comes first, then how the provider is doing. */
.requests-per-second > * {
  border-top: 2px solid var(--border-strong);
}

.note {
  color: var(--neutral);
  font-size: 0.875rem;
}

.note:not(:last-child) {
  margin-bottom: 0.375rem;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
}

.bad {
  padding: 0.75rem 1rem;
  border-radius: var(--radius-small);
  background: var(--bad-tint);
  color: var(--bad);
}

@media (max-width: 48rem) {
  summary {
    grid-template-columns: minmax(0, 1fr) auto;
  }

  .summary {
    grid-row: 2;
    grid-column: 1 / -1;
    justify-self: start;
  }
}

@media (max-width: 40rem) {
  summary {
    padding: 1rem;
  }

  details > :not(summary) {
    margin-inline: 1rem;
  }

  progress,
  table {
    width: calc(100% - 2rem);
  }

  th,
  td {
    width: 24%;
    padding-inline: 0.25rem;
  }

  .actions button {
    flex: 1 1 auto;
  }
}
</style>
