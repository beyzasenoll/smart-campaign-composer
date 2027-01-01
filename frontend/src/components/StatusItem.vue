<script lang="ts">
export type Tone = 'good' | 'bad' | 'neutral'
</script>

<script setup lang="ts">
defineProps<{ label: string; text: string; tone: Tone }>()
</script>

<!-- One entry of a <dl>: what it is, and how it's doing. The text must make sense without the color. -->
<template>
  <div class="status-item">
    <dt>{{ label }}</dt>
    <dd :class="tone">{{ text }}</dd>
  </div>
</template>

<style scoped>
.status-item {
  display: flex;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.75rem 1rem;
  border: 1px solid var(--border);
  border-radius: var(--radius-small);
  background: var(--surface);
  font-size: 0.9375rem;
}

dt {
  color: var(--neutral);
}

dd {
  margin: 0;
  font-weight: 600;
}

dd::before {
  content: '';
  display: inline-block;
  width: 0.5rem;
  height: 0.5rem;
  margin-right: 0.5rem;
  border-radius: 50%;
  background: currentColor;
}

.good {
  color: var(--good);
}

.bad {
  color: var(--bad);
}

.neutral {
  color: var(--neutral);
}
</style>
