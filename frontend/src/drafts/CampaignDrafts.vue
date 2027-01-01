<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import type { Model } from '../audience/useModel'
import type { DraftError, Part, Problem } from './streamDrafts'
import { useDrafts } from './useDrafts'

const props = defineProps<{ brief: string; selection: unknown; model: Model | undefined }>()
const emit = defineEmits<{ modelChanged: [] }>()

const { draft, state, check, error, start } = useDrafts()

const parts: { part: Part; title: string }[] = [
  { part: 'sms', title: 'SMS' },
  { part: 'subject', title: 'Email subject' },
  { part: 'body', title: 'Email body' },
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
  brief_empty: 'The brief is empty.',
  invalid_request: "The application couldn't read the request. Reload the page and try again.",
  disconnected: 'The connection to the application broke off. Check the system status below, then try again.',
}

const started = computed(() => parts.some(({ part }) => draft.value[part] !== ''))
const status = computed(() => {
  switch (state.value) {
    case 'writing':
      return started.value
        ? 'The model is still writing. These texts are not checked yet.'
        : 'The model is working on the messages…'
    case 'correcting':
      return started.value
        ? 'The model is writing the draft again. These texts are not checked yet.'
        : 'The draft had a problem, so the model is correcting it…'
    case 'finished':
      return check.value!.ready
        ? 'Ready: the texts fit for every recipient. They are not approved, and nothing has been sent.'
        : 'Not ready. These problems have to be corrected first:'
    case 'failed':
      return errors[error.value!]
  }
})
const canRetry = computed(() => state.value === 'failed' || check.value?.ready === false)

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

onMounted(write)
watch(error, (latest) => {
  if (latest === 'model_changed') emit('modelChanged')
})
</script>

<template>
  <section class="drafts" aria-labelledby="drafts">
    <h2 id="drafts">Messages</h2>
    <p role="status" :class="{ bad: canRetry, good: check?.ready }">{{ status }}</p>
    <ul v-if="check && !check.ready" class="problems">
      <li v-for="(problem, i) in check.problems" :key="i">{{ describe(problem) }}</li>
    </ul>
    <p v-if="check?.split" class="warning">
      Phone networks will split this SMS for {{ people(check.split.people) }}, into up to {{ check.split.parts }} parts.
      That can cost more. It happens with long texts, and with letters such as "ş" or emojis already after 70 characters.
    </p>
    <button v-if="canRetry" type="button" :disabled="!model" @click="write">Write the messages again</button>

    <template v-for="{ part, title } in parts" :key="part">
      <div v-if="draft[part] !== '' || check" class="text" :class="{ unchecked: !check }">
        <h3>{{ title }}</h3>
        <p>{{ draft[part] }}</p>
      </div>
    </template>
  </section>
</template>

<style scoped>
.drafts {
  margin-top: 1.5rem;
}

h3 {
  margin: 0;
  color: var(--neutral);
  font-size: 0.875rem;
}

.good {
  color: var(--good);
}

.bad {
  color: var(--bad);
}

.warning {
  padding: 0.5rem 0.75rem;
  border-left: 3px solid var(--neutral);
}

.text {
  margin-top: 0.75rem;
  padding: 0.75rem 1rem;
  border: 1px solid var(--border);
  border-radius: 0.5rem;
  overflow-wrap: anywhere;
}

.text p {
  margin: 0.25rem 0 0;
  white-space: pre-wrap;
}

.unchecked {
  border-style: dashed;
  color: var(--neutral);
}
</style>
