<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import type { Model } from '../audience/useModel'
import CampaignApproval from './CampaignApproval.vue'
import DraftText from './DraftText.vue'
import type { DraftError, Part, Problem } from './streamDrafts'
import { useApproval } from './useApproval'
import { useDrafts } from './useDrafts'

const props = defineProps<{
  brief: string
  selection: unknown
  model: Model | undefined
  /** The marketer has changed the brief since these messages were written. */
  outdated?: boolean
}>()
const emit = defineEmits<{ modelChanged: []; done: [] }>()

const { draft, state, check, error, campaign, edited, start, edit, checkAgain, replaceSaved, show } = useDrafts()
const approval = useApproval()
const { locked, state: approvalState, error: approvalError } = approval

const parts: { part: Part; name: string; channel: string; limit?: number; rows: number }[] = [
  { part: 'sms', name: 'SMS', channel: 'SMS', limit: 160, rows: 3 },
  { part: 'subject', name: 'Email subject', channel: 'email', limit: 80, rows: 1 },
  { part: 'body', name: 'Email body', channel: 'email', rows: 10 },
]
const names: Record<Part, string> = { sms: 'The SMS', subject: 'The email subject', body: 'The email body' }

const errors: Record<DraftError, string> = {
  model_failed: "The model didn't finish the messages. Try again in a moment.",
  invalid_answer: 'The model gave no usable answer. Try again.',
  model_changed: 'The model has changed, so it has not read your brief yet. See above who reads it now, then start again.',
  brief_refused: 'The model refused to write for this brief. Reword the brief, or try again.',
  nobody_reachable: 'Nobody in this audience can be reached anymore. Find the audience again.',
  database_unavailable: "The customer data isn't available right now. Try again in a moment.",
  brief_too_long: 'The brief is too long.',
  draft_too_long: 'The texts are far too long. Shorten them.',
  brief_empty: 'The brief is empty.',
  invalid_request: "The application couldn't read the request. Reload the page and try again.",
  disconnected: 'The connection to the application broke off. Check the system status below, then try again.',
  unknown_campaign: 'This campaign no longer exists. Find the audience again to write a new one.',
  old_version: 'A newer version of this campaign is saved.',
  brief_changed: 'The messages were written for another brief.',
  not_ready: 'The draft is not ready.',
  recipients_changed: 'The recipients have changed since you opened this campaign. Look at the new numbers, then approve again.',
  not_approved: 'The approval was canceled, so the campaign was not started. Approve it again.',
  already_started: "The campaign has been started already, so it can't be changed.",
}

const approvalProblem = computed(() => {
  if (!approvalError.value) return ''
  if (approvalError.value !== 'old_version') return errors[approvalError.value]
  return state.value === 'checked'
    ? 'Another version of this campaign was saved, so the one on your screen was checked and saved again. Approve it if it is right.'
    : 'Another version of this campaign is saved.'
})

// An older check says nothing about the texts as they are now, and no check says anything about a new brief.
const ready = computed(() => !props.outdated && state.value === 'checked' && check.value!.ready)
const bad = computed(() => props.outdated || state.value === 'uncheckable' || state.value === 'failed' || (state.value === 'checked' && !ready.value))

const started = computed(() => parts.some(({ part }) => draft.value[part] !== ''))
const status = computed(() => {
  if (props.outdated) {
    return "Outdated: you have changed the brief since these messages were written. They can't be approved like this. Find the audience again to get new ones, or undo the change to the brief."
  }
  if (approvalState.value === 'started') return 'The campaign has been started, and can no longer be changed. See below how far it is.'
  if (locked.value && approvalState.value !== 'approving') {
    return 'Approved. Nothing has been sent yet. To change the messages, you have to cancel the approval.'
  }
  switch (state.value) {
    case 'writing':
      return started.value
        ? 'The model is still writing. These texts are not checked yet.'
        : 'The model is working on the messages…'
    case 'correcting':
      return started.value
        ? 'The model is writing the draft again. These texts are not checked yet.'
        : 'The draft had a problem, so the model is correcting it…'
    case 'checking':
      return 'Checking your change…'
    case 'checked':
      return ready.value
        ? 'Ready: the texts fit for every recipient. They are not approved, and nothing has been sent.'
        : 'Not ready. Correct these problems first:'
    case 'uncheckable':
      return `This version couldn't be checked. ${errors[error.value!]}`
    case 'failed':
      return errors[error.value!]
  }
})

const format = (count: number) => count.toLocaleString('en-US')
const people = (count: number) => (count === 1 ? '1 person' : `${format(count)} people`)

function describe(problem: Problem) {
  const name = names[problem.part]
  switch (problem.kind) {
    case 'empty':
      return `${name} is empty.`
    case 'line_break':
      return `${name} has a line break.`
    case 'unknown_variable':
      return `${name} contains "${problem.found}". Only {{first_name}} and {{city}} can be filled in, and braces can't be used for anything else.`
    case 'too_long': {
      const length = `${format(problem.longest!)} characters, and ${format(problem.limit!)} are allowed`
      return problem.people
        ? `${name} is too long for ${people(problem.people)}. With their data filled in, it has up to ${length}.`
        : `${name} is too long. It has ${length}.`
    }
  }
}

function write() {
  if (props.model) start({ brief: props.brief, reader: props.model, audience: props.selection })
}

/** Asks the marketer before edited texts are lost. Without edits, there is nothing to ask. */
function mayReplace() {
  return !edited.value || window.confirm('The model will write all three texts again, and your changes will be lost. Continue?')
}

function writeAgain() {
  if (mayReplace()) write()
}

async function approve() {
  const changed = await approval.approve(campaign.value!, props.brief)
  if (changed) show(changed)
  else keepThisVersion()
}

async function startSending() {
  await approval.start(campaign.value!)
  keepThisVersion()
}

/** If the API has another version, the marketer gets the one on the screen to approve. */
function keepThisVersion() {
  if (approvalError.value === 'old_version') replaceSaved(approval.savedVersion.value)
}

defineExpose({ edited, mayReplace, locked, campaignId: computed(() => campaign.value?.id) })

onMounted(write)
watch(error, (latest) => {
  if (latest === 'model_changed') emit('modelChanged')
})
</script>

<template>
  <section class="drafts" aria-labelledby="drafts">
    <h2 id="drafts">Messages</h2>
    <p role="status" :class="{ bad, good: ready }">{{ status }}</p>

    <!-- During a new check, the old result stays in gray. Otherwise the page would jump while typing. -->
    <div :class="{ old: outdated || state !== 'checked' }">
      <ul v-if="check && !check.ready" class="problems">
        <li v-for="(problem, i) in check.problems" :key="i">{{ describe(problem) }}</li>
      </ul>
      <p v-if="check?.split" class="warning">
        Phone networks will split this SMS for {{ people(check.split.people) }}, into up to {{ check.split.parts }} parts.
        That can cost more. It happens with long texts, and with letters such as "ş" or emojis already after 70
        characters.
      </p>
    </div>
    <!-- A model would read the old brief, so an outdated draft has no buttons. -->
    <button v-if="!outdated && state === 'uncheckable'" type="button" @click="checkAgain">Check again</button>
    <button v-else-if="!outdated && bad" type="button" :disabled="!model" @click="writeAgain">Write the messages again</button>

    <div class="texts" :class="{ 'old-previews': outdated || (check && state !== 'checked') }">
      <template v-for="{ part, ...details } in parts" :key="part">
        <DraftText
          v-if="check || draft[part] !== ''"
          v-bind="details"
          :class="part"
          :text="draft[part]"
          :checked="check !== undefined"
          :preview="check?.preview[part]"
          :locked="locked"
          @edit="(text) => edit(part, text)"
        />
      </template>
    </div>

    <p v-if="approvalProblem" role="alert" class="bad">{{ approvalProblem }}</p>
    <CampaignApproval
      v-if="campaign && (ready || locked)"
      :campaign="campaign"
      :state="approvalState"
      @approve="approve"
      @cancel="approval.cancel(campaign)"
      @start="startSending"
      @done="emit('done')"
    />
  </section>
</template>

<style scoped>
.drafts {
  margin-top: 3rem;
}

[role='status'],
[role='alert'] {
  margin: 0 0 1rem;
  padding: 0.75rem 1rem;
  border-radius: var(--radius-small);
  background: var(--sand);
}

.good {
  background: var(--good-tint);
  color: var(--good);
}

.bad {
  background: var(--bad-tint);
  color: var(--bad);
}

.problems {
  margin: 0 0 1rem;
  padding: 0 0 0 2.25rem;
}

.problems li + li {
  margin-top: 0.25rem;
}

.warning {
  margin: 0 0 1rem;
  padding: 0.75rem 1rem;
  border-radius: var(--radius-small);
  background: var(--notice-tint);
  color: var(--notice);
}

.drafts > button {
  margin-bottom: 1rem;
}

/* The SMS on the left. On the right, the subject and the body look like one email. */
.texts {
  display: grid;
  grid-template-columns: minmax(0, 5fr) minmax(0, 7fr);
  grid-template-rows: auto 1fr;
  column-gap: 1rem;
}

.sms {
  grid-area: 1 / 1 / span 2;
  align-self: start;
  position: sticky; /* next to the much longer email */
  top: 1rem;
}

/* Room for 160 characters. */
.sms :deep(textarea) {
  min-height: 9.125rem;
}

.subject {
  grid-area: 1 / 2;
}

.subject:not(:last-child) {
  padding-bottom: 0;
  border-bottom: 0;
  border-radius: var(--radius) var(--radius) 0 0;
}

.body {
  grid-area: 2 / 2;
}

.subject + .body {
  border-top: 0;
  border-radius: 0 0 var(--radius) var(--radius);
}

.sms :deep(.preview p) {
  justify-self: start;
  max-width: 21rem;
  padding: 0.625rem 0.875rem;
  border-radius: 1.125rem 1.125rem 1.125rem 0.25rem;
  background: var(--ink);
  color: #ffffff;
}

.subject :deep(.preview p) {
  font-weight: 650;
}

.old,
.old-previews :deep(.preview) {
  opacity: 0.5;
}

@media (max-width: 48rem) {
  .drafts {
    margin-top: 2.25rem;
  }

  .texts {
    display: block;
  }

  .sms {
    position: static;
    margin-bottom: 1rem;
  }

  /* Room for 80 characters. */
  .subject :deep(textarea) {
    min-height: 6.125rem;
  }
}
</style>
