<script setup lang="ts">
import { gradeColumns } from '../../shared/grades'
import Trend from '../../shared/Trend.vue'

const { id } = defineProps<{ id: string }>()
</script>

<template>
  <RouterLink to="/stats" class="back">返回全部 KOL</RouterLink>
  <Trend :path="`/kols/${id}/stats`" :extra="gradeColumns" />
</template>
