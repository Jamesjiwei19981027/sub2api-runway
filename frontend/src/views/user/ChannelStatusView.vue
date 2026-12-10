<template>
  <ChannelStatusV1View v-if="isV1" />
  <ChannelStatusV4View v-else />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { isChannelMonitorV1Mode } from '@/utils/featureFlags'
import ChannelStatusV1View from './ChannelStatusV1View.vue'
import ChannelStatusV4View from './ChannelStatusV4View.vue'

const isV1 = computed(() => isChannelMonitorV1Mode())
</script>
