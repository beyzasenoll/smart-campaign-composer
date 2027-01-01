<script setup lang="ts">
import type { Answer, Failure } from './askAudience'
import exampleBriefs from './exampleBriefs.json'

defineProps<{ result: Answer | Failure }>()

const problems: Record<Failure['error'], { title: string; advice: string }> = {
  model_failed: { title: "The model didn't answer.", advice: 'Your brief is still here. Try again in a moment.' },
  invalid_answer: {
    title: 'The model gave no usable answer.',
    advice: 'Try again, or say in simpler words who should get the message.',
  },
  model_changed: {
    title: 'The model has changed since you opened this page.',
    advice: 'Your brief has not been read yet. See above who reads it now, then send it again.',
  },
  brief_refused: { title: 'The model refused to answer this brief.', advice: 'Reword it and try again.' },
  database_unavailable: {
    title: "The customer data isn't available right now.",
    advice: 'Your brief is still here. Try again in a moment.',
  },
  brief_too_long: { title: 'The brief is too long.', advice: 'Shorten it to 2,000 characters.' },
  brief_empty: { title: 'The brief is empty.', advice: 'Write who should get the message.' },
  invalid_request: { title: "The application couldn't read the request.", advice: 'Reload the page and try again.' },
  unreachable: {
    title: "The application can't be reached.",
    advice: 'Your brief is still here. Check the system status below. Try again once the API is working.',
  },
}

const format = (count: number) => count.toLocaleString('en-US')

const cityList = new Intl.ListFormat('en-US')
function notUsed(cities: string[]) {
  return cities.length === 1
    ? `${cities[0]} is in your brief, but wasn't used to choose people.`
    : `${cityList.format(cities)} are in your brief, but weren't used to choose people.`
}
</script>

<template>
  <div class="result">
    <template v-if="'error' in result">
      <h3 class="bad">{{ problems[result.error].title }}</h3>
      <p>{{ problems[result.error].advice }}</p>
    </template>

    <template v-else-if="result.answer === 'unsupported'">
      <h3>No audience, because this can't be used to choose people:</h3>
      <ul class="parts">
        <li v-for="(part, i) in result.parts" :key="i">{{ part }}</li>
      </ul>
      <p>Remove or reword it. You can choose people by:</p>
      <ul>
        <li>the city they live in: {{ result.cities.join(', ') }}</li>
        <li>when they signed up</li>
        <li>when they last added something to their cart</li>
        <li>when they last bought something, or that they never have, or not since filling their cart</li>
        <li>how much they spent</li>
      </ul>
      <p>Periods can be up to 365 days long.</p>
    </template>

    <template v-else-if="result.answer === 'no_audience'">
      <h3>The brief doesn't say who should get the message.</h3>
      <p>Add that, or write "all customers" if you mean everyone. For example:</p>
      <ul class="examples">
        <li v-for="example in exampleBriefs.examples" :key="example">{{ example }}</li>
      </ul>
    </template>

    <template v-else>
      <h3 v-if="result.answer === 'everyone'">Everyone: all customers</h3>
      <template v-else>
        <h3>People who meet all of these:</h3>
        <ul class="conditions">
          <li v-for="condition in result.conditions" :key="condition">{{ condition }}</li>
        </ul>
      </template>
      <p v-if="result.otherCities" class="other-cities">{{ notUsed(result.otherCities) }}</p>

      <dl>
        <div class="main">
          <dt>People who match</dt>
          <dd>{{ format(result.audience.matching) }}</dd>
        </div>
        <div class="main">
          <dt>Can be reached</dt>
          <dd>{{ format(result.audience.reachable) }}</dd>
        </div>
        <div>
          <dt>By SMS</dt>
          <dd>{{ format(result.audience.bySms) }}</dd>
        </div>
        <div>
          <dt>By email</dt>
          <dd>{{ format(result.audience.byEmail) }}</dd>
        </div>
      </dl>
      <p v-if="result.audience.matching === 0">Nobody matches. Try a longer period or fewer conditions.</p>
      <p v-else-if="result.audience.reachable === 0">
        People match, but none of them can be reached. They haven't agreed to SMS or email, or the phone number or email
        address is missing.
      </p>
      <p v-else class="hint">Someone who can be reached both ways counts once under "Can be reached".</p>
    </template>
  </div>
</template>

<style scoped>
.result {
  padding: 1.5rem;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow-wrap: anywhere;
}

.result:has(> .bad) {
  border-color: var(--bad);
  background: var(--bad-tint);
  box-shadow: none;
}

.result > :first-child {
  margin-top: 0;
}

.result > :last-child {
  margin-bottom: 0;
}

h3 {
  margin: 0 0 0.75rem;
}

.bad {
  color: var(--bad);
}

ul {
  padding-left: 1.25rem;
}

li + li {
  margin-top: 0.25rem;
}

.conditions,
.parts {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  margin: 0 0 1rem;
  padding: 0;
  list-style: none;
}

.conditions li,
.parts li {
  margin: 0;
  padding: 0.3125rem 0.875rem;
  border-radius: 1.125rem;
  background: var(--sand);
  font-size: 0.9375rem;
}

.parts li {
  background: var(--notice-tint);
  color: var(--notice);
}

dl {
  display: grid;
  grid-template-columns: 1.25fr 1.25fr 1fr 1fr;
  gap: 0.75rem;
  margin: 1.25rem 0;
}

dl > div {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 1rem 1.125rem;
  border-radius: var(--radius-small);
  background: var(--page);
}

dt,
.hint {
  color: var(--neutral);
  font-size: 0.875rem;
}

dd {
  margin: 0;
  font-size: 1.5rem;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
  line-height: 1.1;
}

.main dd {
  font-size: 2.25rem;
  font-weight: 700;
}

/* "Can be reached": only these people can get a message. */
.main + .main {
  background: var(--ink);
  color: #ffffff;
}

.main + .main dt {
  color: var(--sand);
}

.other-cities {
  padding: 0.625rem 0.875rem;
  border-radius: var(--radius-small);
  background: var(--notice-tint);
  color: var(--notice);
  font-weight: 600;
}

@media (max-width: 48rem) {
  dl {
    grid-template-columns: 1fr 1fr;
  }
}

@media (max-width: 40rem) {
  .result {
    padding: 1rem;
  }

  dl > div {
    padding: 0.875rem;
  }

  .main dd {
    font-size: 1.75rem;
  }
}
</style>
