<script setup lang="ts">
import { computed } from 'vue'
import StatusItem, { type Tone } from '../components/StatusItem.vue'
import { useReadiness } from './useReadiness'

type Item = { text: string; tone: Tone }

const checking: Item = { text: 'Checking…', tone: 'neutral' }
const working: Item = { text: 'Working', tone: 'good' }

const views: Record<ReturnType<typeof useReadiness>['value'], { api: Item; database: Item }> = {
  checking: { api: checking, database: checking },
  ready: { api: working, database: working },
  'database-down': { api: working, database: { text: 'Not available', tone: 'bad' } },
  unreachable: {
    api: { text: "Can't be reached", tone: 'bad' },
    // Only the API can tell how the database is doing.
    database: { text: 'Unknown', tone: 'neutral' },
  },
}

const readiness = useReadiness()
const view = computed(() => views[readiness.value])
</script>

<template>
  <section aria-labelledby="system-status">
    <h2 id="system-status">System status</h2>
    <dl class="status-list" aria-live="polite">
      <StatusItem label="API" v-bind="view.api" />
      <StatusItem label="Database" v-bind="view.database" />
    </dl>
  </section>
</template>

<style scoped>
.status-list {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr));
  gap: 1rem;
  margin: 0;
}
</style>
