<script setup lang="ts">
import { followed } from './api'
import Avatar from './Avatar.vue'
import { openKol } from './router'
</script>

<template>
  <nav v-if="followed?.length" class="following" aria-label="已关注">
    <button v-for="k in followed" :key="k.id" class="plain" @click="openKol(k)">
      <Avatar :kol="k" /><i v-if="k.has_new" class="dot" role="img" aria-label="有新视频" /><span>{{ k.name }}</span>
    </button>
  </nav>
</template>

<style>
.following { display: flex; gap: 4px; padding: 14px 10px 12px; border-bottom: 1px solid var(--line); overflow-x: auto; scrollbar-width: none; }
.following::-webkit-scrollbar { display: none; }
.following button { position: relative; flex: none; width: 68px; display: flex; flex-direction: column; align-items: center; gap: 6px; }
.following .avatar { --size: 56px; }
.following .dot { position: absolute; top: 0; left: calc(50% + 14px); width: 14px; height: 14px; border: 2px solid var(--paper); border-radius: 50%; background: #d9362b; }
.following span:last-child { max-width: 100%; overflow: hidden; text-overflow: ellipsis; font-size: 12px; line-height: 16px; }
</style>
