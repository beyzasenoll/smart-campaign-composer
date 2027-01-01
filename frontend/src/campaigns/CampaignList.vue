<script setup lang="ts">
import { computed } from 'vue'
import CampaignItem from './CampaignItem.vue'
import { useCampaigns } from './useCampaigns'

defineProps<{
  /** The campaign that the marketer is working on above. */
  current?: number
}>()

const { campaigns, lost } = useCampaigns()

const notice = computed(() => {
  if (!lost.value) return campaigns.value ? '' : 'Loading the campaigns…'
  return campaigns.value
    ? 'The connection is lost, so these numbers are old. Trying to connect again…'
    : "The campaigns can't be loaded right now. Trying again…"
})
</script>

<template>
  <section class="campaigns" aria-labelledby="campaigns">
    <h2 id="campaigns">Campaigns</h2>
    <p role="status" :class="{ bad: lost }">{{ notice }}</p>
    <p v-if="campaigns?.length === 0">No campaign has been approved yet.</p>
    <div :class="{ old: lost }">
      <CampaignItem v-for="campaign in campaigns" :key="campaign.id" :campaign="campaign" :current="campaign.id === current" />
    </div>
  </section>
</template>

<style scoped>
.campaigns {
  margin-top: 2rem;
}

.bad {
  color: var(--bad);
}

.old {
  opacity: 0.5;
}
</style>
