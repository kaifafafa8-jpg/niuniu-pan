<script setup lang="ts">
// The real 发现 page as a user's phone shows it, with nobody logged in. at: '' is 推荐, '#/kols/7' the page of a KOL.
const { at } = defineProps<{ at: string }>()
const find = import.meta.env.VITE_FIND_URL
</script>

<template>
  <div class="phone"><iframe :src="find + at" title="用户手机上看到的页面" /></div>
</template>
