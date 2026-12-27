<script setup lang="ts">
// The real 发现 page as a user's phone shows it, with nobody logged in. find: where it is now, https://find.example.
// at: '' is 推荐, '#/kols/7' the page of a KOL.
defineProps<{ find: string; at: string }>()
</script>

<template>
  <!-- As the shell embeds it: a script injected over there must not take this page to a copy of its login. -->
  <div class="phone"><iframe :src="`${find}/${at}`" sandbox="allow-scripts allow-same-origin" allow="autoplay" title="用户手机上看到的页面" /></div>
</template>
