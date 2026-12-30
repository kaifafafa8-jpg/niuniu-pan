<script setup lang="ts">
// A cover as it looks in 网盘: of a video at 16:9, of a folder (square) with its middle. The hills are what users see too when
// there is none (Blank.vue of the shell).
defineProps<{ url: string | null; shape?: 'small' | 'square' }>()
</script>

<template>
  <div class="cover" :class="shape">
    <img v-if="url" v-picture="url" alt="封面" />
    <svg v-else viewBox="0 0 160 90" preserveAspectRatio="xMidYMid slice" role="img" aria-label="没有封面">
      <circle cx="104" cy="30" r="9" fill="#f7f4ec" />
      <path d="M0 74 46 38l26 21 22-15 66 40v6H0z" fill="#dcd7ca" />
      <path d="M0 90V79l38-15 34 13 40-19 48 23v9z" fill="#cdc7b8" />
    </svg>
  </div>
</template>
