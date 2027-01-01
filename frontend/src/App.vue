<script setup lang="ts">
import { useTemplateRef } from 'vue'
import AudienceFinder from './audience/AudienceFinder.vue'
import CampaignList from './campaigns/CampaignList.vue'
import SystemStatus from './status/SystemStatus.vue'

const finder = useTemplateRef<InstanceType<typeof AudienceFinder>>('finder')
</script>

<template>
  <header class="top">
    <h1>Smart Campaign Composer</h1>
  </header>
  <main>
    <AudienceFinder ref="finder" />
    <CampaignList :current="finder?.campaignId" />
    <SystemStatus />
  </main>
</template>

<style scoped>
.top {
  border-bottom: 3px solid var(--accent);
  background: var(--ink);
  color: #ffffff;
}

h1 {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  max-width: 66rem;
  margin: 0 auto;
  padding: 1rem 1.5rem;
  font-size: 1.125rem;
  font-weight: 650;
  letter-spacing: -0.01em;
}

/* A message bubble. */
h1::before {
  content: '';
  width: 1.625rem;
  height: 1.375rem;
  border-radius: 0.5rem 0.5rem 0.5rem 0.125rem;
  background:
    linear-gradient(#ffffff 0 0) 0.375rem 0.4375rem / 0.875rem 0.125rem no-repeat,
    linear-gradient(#ffffff 0 0) 0.375rem 0.75rem / 0.5rem 0.125rem no-repeat,
    var(--accent);
}

@media (max-width: 40rem) {
  h1 {
    padding: 0.875rem 1rem;
  }
}
</style>
