<script setup lang="ts">
import { computed, ref } from 'vue'
import AudienceResult from './AudienceResult.vue'
import { useAudience } from './useAudience'

// The API checks this too.
const maxCharacters = 2000

const brief = ref('')
const { result, waiting, send } = useAudience(brief)

// Counts "🙂" as one character, like the API. brief.length would say two.
const characters = computed(() => [...brief.value].length)
const tooLong = computed(() => characters.value > maxCharacters)
const canSend = computed(() => !waiting.value && !tooLong.value && brief.value.trim() !== '')

function submit() {
  if (canSend.value) send()
}
</script>

<template>
  <section aria-labelledby="audience">
    <h2 id="audience">Find an audience</h2>
    <p class="mock-note">
      A mock model reads the brief, not the real Claude. It understands only simple wording, and names the words it
      can't use.
    </p>

    <form @submit.prevent="submit">
      <label for="brief">Describe your campaign and who should get it</label>
      <textarea
        id="brief"
        v-model="brief"
        rows="5"
        aria-describedby="brief-length"
        placeholder="Remind shoppers in Istanbul who left items in their basket in the last 30 days without buying. Offer 30% off, and sound friendly and brief."
      ></textarea>
      <div class="actions">
        <span id="brief-length" :class="{ bad: tooLong }">
          {{ characters.toLocaleString('en-US') }} / {{ maxCharacters.toLocaleString('en-US') }} characters
        </span>
        <button type="submit" :disabled="!canSend">Find audience</button>
      </div>
    </form>

    <div aria-live="polite">
      <p v-if="waiting">Finding the audience…</p>
      <AudienceResult v-else-if="result" :result="result" />
    </div>
  </section>
</template>

<style scoped>
.mock-note {
  padding: 0.5rem 0.75rem;
  border-left: 3px solid var(--neutral);
  color: var(--neutral);
}

form {
  display: grid;
  gap: 0.5rem;
  margin-bottom: 1rem;
}

label {
  font-weight: 600;
}

textarea {
  box-sizing: border-box;
  width: 100%;
  padding: 0.5rem 0.75rem;
  border: 1px solid var(--border);
  border-radius: 0.5rem;
  font: inherit;
  resize: vertical;
}

.actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  color: var(--neutral);
}

.bad {
  color: var(--bad);
  font-weight: 600;
}

button {
  padding: 0.5rem 1rem;
  border: 0;
  border-radius: 0.5rem;
  background: var(--text);
  color: #ffffff;
  font: inherit;
  cursor: pointer;
}

button:disabled {
  opacity: 0.5;
  cursor: default;
}
</style>
