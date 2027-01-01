<script setup lang="ts">
import { computed, useId } from 'vue'

const props = defineProps<{
  name: string
  text: string
  /** Without a check, the text is still arriving and can't be edited. */
  checked: boolean
  /** As the recipient with the longest result gets it. */
  preview?: string
  /** Where the limit counts for each recipient. */
  limit?: number
  rows: number
  channel: string
  /** After the approval, the text must stay as it is. */
  locked: boolean
}>()
defineEmits<{ edit: [text: string] }>()

const id = useId()
// Counts "🙂" as one character, like the API. length would say two.
const length = computed(() => [...(props.preview ?? '')].length)
const format = (count: number) => count.toLocaleString('en-US')
</script>

<template>
  <div class="text" :class="{ unchecked: !checked }">
    <template v-if="checked">
      <label class="name" :for="id">{{ name }}</label>
      <!-- Also for the subject, because an input field would hide a line break. -->
      <textarea
        :id="id"
        :value="text"
        :rows="rows"
        :readonly="locked"
        @input="$emit('edit', ($event.target as HTMLTextAreaElement).value)"
      ></textarea>
      <div class="preview">
        <template v-if="preview !== undefined">
          <span class="hint">
            Longest version that a recipient gets, {{ format(length)
            }}<template v-if="limit"> / {{ format(limit) }}</template> characters:
          </span>
          <p>{{ preview }}</p>
        </template>
        <span v-else-if="text.trim() !== ''" class="hint">Nobody in this audience can be reached by {{ channel }}.</span>
      </div>
    </template>
    <template v-else>
      <span class="name">{{ name }}</span>
      <p>{{ text }}</p>
    </template>
  </div>
</template>

<style scoped>
.text {
  display: grid;
  align-content: start;
  gap: 0.625rem;
  padding: 1.25rem;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  overflow-wrap: anywhere;
}

/* No shadow, because the subject and the body are two boxes that look like one. */
.unchecked {
  border-style: dashed;
  border-color: var(--border-strong);
  color: var(--neutral);
}

.name {
  color: var(--text);
  font-size: 0.9375rem;
  font-weight: 650;
}

.preview:not(:empty) {
  display: grid;
  gap: 0.5rem;
  padding: 0.875rem 1rem;
  border-radius: var(--radius-small);
  background: var(--page);
}

.hint {
  color: var(--neutral);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
}

p {
  margin: 0;
  white-space: pre-wrap;
}

@media (max-width: 40rem) {
  .text {
    padding: 1rem;
  }
}
</style>
