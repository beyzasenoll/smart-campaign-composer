<script setup lang="ts">
import { computed } from 'vue'
import { describeMessages } from '../campaigns/describeMessages'
import type { Campaign } from './streamDrafts'
import type { useApproval } from './useApproval'

const props = defineProps<{
  campaign: Campaign
  state: ReturnType<typeof useApproval>['state']['value']
}>()
defineEmits<{ approve: []; cancel: []; start: []; done: [] }>()

const messages = computed(() => describeMessages(props.campaign.bySms, props.campaign.byEmail))
</script>

<template>
  <div class="approval">
    <button v-if="state === 'open' || state === 'approving'" type="button" :disabled="state !== 'open'" @click="$emit('approve')">
      Approve {{ messages }}
    </button>
    <button v-else-if="state === 'started'" type="button" @click="$emit('done')">New campaign</button>
    <template v-else>
      <button type="button" :disabled="state !== 'approved'" @click="$emit('start')">Start sending</button>
      <button type="button" class="secondary" :disabled="state !== 'approved'" @click="$emit('cancel')">Change</button>
    </template>
  </div>
</template>

<style scoped>
.approval {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.75rem;
  margin-top: 1.25rem;
}

@media (max-width: 40rem) {
  .approval button {
    flex: 1 1 auto;
  }
}
</style>
