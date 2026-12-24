<script setup lang="ts">
import { ArrowDown, ArrowUp, Trash2 } from 'lucide-vue-next'

defineProps<{
  canMoveUp?: boolean
  canMoveDown?: boolean
  canTest?: boolean
  canEdit?: boolean
  canRemove?: boolean
}>()

defineEmits<{
  move: [direction: -1 | 1]
  test: []
  edit: []
  remove: []
}>()
</script>

<template>
  <div class="item-actions item-actions--program cx-main-actions">
    <el-button size="small" :icon="ArrowUp" title="上移" aria-label="上移" :disabled="!canMoveUp" @click="$emit('move', -1)" />
    <el-button size="small" :icon="ArrowDown" title="下移" aria-label="下移" :disabled="!canMoveDown" @click="$emit('move', 1)" />
    <el-button size="small" :disabled="!canTest" @click="$emit('test')">测试</el-button>
    <el-button size="small" :disabled="!canEdit" @click="$emit('edit')">编辑</el-button>
    <el-button size="small" type="danger" text :icon="Trash2" title="移除程序" aria-label="移除程序" :disabled="!canRemove" @click="$emit('remove')" />
  </div>
</template>
