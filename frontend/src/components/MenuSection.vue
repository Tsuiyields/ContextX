<script setup lang="ts">
defineProps<{ title: string; count?: number; description?: string }>()
</script>

<template>
  <section class="cx-panel">
    <header class="cx-panel-heading">
      <div>
        <div class="cx-section-title">
          <h2>{{ title }}</h2>
          <span v-if="count !== undefined" class="cx-count">{{ count }}</span>
        </div>
        <p v-if="description" class="cx-help">{{ description }}</p>
      </div>
      <div v-if="$slots.actions" class="cx-actions">
        <slot name="actions" />
      </div>
    </header>
    <slot />
  </section>
</template>
