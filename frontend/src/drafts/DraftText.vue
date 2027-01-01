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
  gap: 0.25rem;
  margin-top: 0.75rem;
  padding: 0.75rem 1rem;
  border: 1px solid var(--border);
  border-radius: 0.5rem;
  overflow-wrap: anywhere;
}

.unchecked {
  border-style: dashed;
  color: var(--neutral);
}

.name {
  color: var(--neutral);
  font-size: 0.875rem;
  font-weight: 600;
}

.hint {
  color: var(--neutral);
  font-size: 0.875rem;
}

p {
  margin: 0;
  white-space: pre-wrap;
}
</style>
