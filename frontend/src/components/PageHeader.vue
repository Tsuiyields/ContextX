<script setup lang="ts">
defineProps<{ title: string; description: string }>()
</script>

<template>
  <header class="cx-page-header">
    <div class="cx-page-heading">
      <h1>{{ title }}</h1>
      <p>{{ description }}</p>
    </div>
    <div v-if="$slots.actions" class="cx-actions cx-page-actions cx-main-actions">
      <slot name="actions" />
    </div>
  </header>
</template>
