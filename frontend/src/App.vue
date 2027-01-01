<script setup lang="ts">
import { useTemplateRef } from 'vue'
import AudienceFinder from './audience/AudienceFinder.vue'
import CampaignList from './campaigns/CampaignList.vue'
import SystemStatus from './status/SystemStatus.vue'

const finder = useTemplateRef<InstanceType<typeof AudienceFinder>>('finder')
</script>

<template>
  <main>
    <h1>Smart Campaign Composer</h1>
    <AudienceFinder ref="finder" />
    <CampaignList :current="finder?.campaignId" />
    <SystemStatus />
  </main>
</template>
