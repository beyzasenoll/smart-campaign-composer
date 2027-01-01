<script setup lang="ts">
import { computed } from 'vue'
import CampaignItem from './CampaignItem.vue'
import { useCampaigns } from './useCampaigns'

// The API always sends this many, and older ones only while they have messages to send.
const newest = 10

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
    <p v-if="campaigns && campaigns.length >= newest">
      These are the {{ newest }} newest campaigns, and older ones that still have messages to send.
    </p>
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
