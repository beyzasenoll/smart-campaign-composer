<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import CampaignDrafts from '../drafts/CampaignDrafts.vue'
import AudienceResult from './AudienceResult.vue'
import exampleBriefs from './exampleBriefs.json'
import { useAudience } from './useAudience'
import { useModel } from './useModel'

// The API checks this too.
const maxCharacters = 2000

const brief = ref('')
const { model, refresh } = useModel()
// Nobody but the marketer can write edited texts again, so they stay when the brief changes.
const drafts = useTemplateRef<InstanceType<typeof CampaignDrafts>>('drafts')
const { result, outdated, waiting, send, reset } = useAudience(brief, () => drafts.value?.edited ?? false)

// Counts "🙂" as one character, like the API. brief.length would say two.
const characters = computed(() => [...brief.value].length)
const tooLong = computed(() => characters.value > maxCharacters)
// An approved campaign must not stand next to another brief.
const locked = computed(() => drafts.value?.locked ?? false)
const canSend = computed(() => model.value && !locked.value && !waiting.value && !tooLong.value && brief.value.trim() !== '')

/** What the messages are written for, if the audience has someone who can be reached. */
const selection = computed(() => {
  const found = result.value
  return found && 'audience' in found && found.audience.reachable > 0 ? found.selection : undefined
})
const whyNoDrafts = computed(() =>
  result.value && 'audience' in result.value ? 'nobody can be reached' : 'there is no audience',
)

// A new audience also gets new messages.
function submit() {
  if (canSend.value && model.value && (drafts.value?.mayReplace() ?? true)) send(model.value)
}

function startOver() {
  reset()
  brief.value = ''
}

// The list of campaigns below has no buttons for the one on the screen.
defineExpose({ campaignId: computed(() => drafts.value?.campaignId) })

watch(result, (latest) => {
  if (latest && 'error' in latest && latest.error === 'model_changed') refresh()
})
</script>

<template>
  <section aria-labelledby="audience">
    <h2 id="audience">Find an audience</h2>
    <p class="model-note">
      <template v-if="!model">Checking which model will read your brief…</template>
      <template v-else-if="model.provider === 'mock'">
        A mock model reads the brief, not the real Claude. It understands only simple wording, and names the words it
        can't use.
      </template>
      <template v-else>
        Claude ({{ model.model }}) reads the brief, so it is sent to Anthropic. Don't write personal data about your
        customers in it.
      </template>
    </p>

    <form @submit.prevent="submit">
      <label for="brief">Describe your campaign and who should get it</label>
      <textarea
        id="brief"
        v-model="brief"
        rows="5"
        :readonly="locked"
        aria-describedby="brief-length"
        :placeholder="exampleBriefs.placeholder"
      ></textarea>
      <div class="actions">
        <span id="brief-length" :class="{ bad: tooLong }">
          {{ characters.toLocaleString('en-US') }} / {{ maxCharacters.toLocaleString('en-US') }} characters
        </span>
        <button type="submit" :disabled="!canSend">Find audience</button>
      </div>
    </form>

    <div aria-live="polite">
      <p v-if="waiting" class="waiting">Finding the audience…</p>
      <template v-else-if="result && !outdated">
        <AudienceResult :result="result" />
        <p v-if="!selection">No messages are written, because {{ whyNoDrafts }}.</p>
      </template>
    </div>

    <!-- It disappears with the audience, and stops its request then. Both stay if texts have been edited. -->
    <CampaignDrafts
      v-if="selection"
      ref="drafts"
      :brief="brief"
      :selection="selection"
      :model="model"
      :outdated="outdated"
      @model-changed="refresh"
      @done="startOver"
    />
  </section>
</template>

<style scoped>
.model-note {
  max-width: 48rem;
  margin: -0.5rem 0 1.25rem;
  color: var(--neutral);
}

form {
  display: grid;
  gap: 0.75rem;
  margin-bottom: 1rem;
  padding: 1.5rem;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: var(--shadow);
}

label {
  font-weight: 650;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem 1rem;
  color: var(--neutral);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
}

.actions button {
  font-size: 1rem;
}

.bad {
  color: var(--bad);
  font-weight: 600;
}

.waiting {
  margin: 0;
  padding: 1.25rem 1.5rem;
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius);
  color: var(--neutral);
  animation: breathe 1.6s ease-in-out infinite;
}

@keyframes breathe {
  50% {
    border-color: var(--accent);
  }
}

@media (max-width: 40rem) {
  form {
    padding: 1rem;
  }

  .actions button {
    width: 100%;
  }
}
</style>
