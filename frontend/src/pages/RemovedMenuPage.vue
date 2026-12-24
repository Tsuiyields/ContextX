<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { List, ListTree, RefreshCw, RotateCcw, Trash2 } from 'lucide-vue-next'
import { api, type RemovedMenuItem, type RemovedMenuRetention } from '../api'
import ContextXTag from '../components/ContextXTag.vue'
import MenuSection from '../components/MenuSection.vue'
import PageHeader from '../components/PageHeader.vue'
import { notifyDetail } from '../notices'

const props = defineProps<{ retention?: RemovedMenuRetention }>()
const description = computed(() => {
  if (!props.retention) return '菜单项到期后不能恢复。'
  return props.retention.enabled
    ? `新移除的菜单项保留 ${props.retention.days} 天。到期后不能恢复。`
    : '恢复记录已关闭。之后移除的菜单项将永久删除，已有记录仍可在原期限内恢复。'
})

const items = ref<RemovedMenuItem[]>([])
const loading = ref(false)
const pending = ref<{ id: string; action: 'restore' | 'forget' }>()
const now = ref(Date.now())
const available = computed(() => items.value.filter((item) => !expired(item)))
const groups = computed(() => [
  { title: '新版菜单', icon: List, items: available.value.filter((item) => item.kind === 'program') },
  { title: '经典菜单', icon: ListTree, items: available.value.filter((item) => item.kind !== 'program') },
])
const dateFormat = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
const rootLabels: Record<string, string> = {
  '*': '文件',
  AllFilesystemObjects: '文件和文件夹',
  Directory: '文件夹',
  'Directory\\Background': '文件夹空白处',
}
let timer: ReturnType<typeof setInterval>

function detail(item: RemovedMenuItem) {
  if (item.kind !== 'verb') return item.detail
  const [root, ...parent] = item.detail.split(' · ')
  return [rootLabels[root] ?? root, ...parent].join(' · ')
}

function expired(item: RemovedMenuItem) {
  return Date.parse(item.expiresAt) <= now.value
}

async function load() {
  loading.value = true
  now.value = Date.now()
  try {
    items.value = (await api.listRemovedMenuItems()) ?? []
  } catch (e) {
    notifyDetail('加载已移除列表失败', e)
  } finally {
    loading.value = false
  }
}

async function changeItem(item: RemovedMenuItem, action: 'restore' | 'forget') {
  if (pending.value || loading.value || expired(item)) return
  pending.value = { id: item.id, action }
  const restoring = action === 'restore'
  const label = restoring ? '恢复' : '永久移除'
  try {
    if (restoring) await api.restoreRemovedMenuItem(item.id)
    else await api.forgetRemovedMenuItem(item.id)
    items.value = items.value.filter((entry) => entry.id !== item.id)
    ElMessage.success(`已${label}`)
  } catch (e) {
    notifyDetail(`${label}失败`, e)
    await load()
  } finally {
    pending.value = undefined
  }
}

onMounted(() => {
  void load()
  timer = setInterval(() => {
    now.value = Date.now()
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div class="cx-page">
    <PageHeader title="已移除" :description="description">
      <template #actions>
        <el-button :icon="RefreshCw" :loading="loading" :disabled="!!pending" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <div v-loading="loading" class="cx-stack">
      <MenuSection v-for="group in groups" :key="group.title" :title="group.title" :count="group.items.length">
        <el-empty v-if="!group.items.length && !loading" class="cx-empty" description="没有可恢复的菜单项" :image-size="44" />
        <div v-for="item in group.items" :key="item.id" class="list-row">
          <span class="item-icon item-icon-fallback"><component :is="group.icon" aria-hidden="true" /></span>
          <div class="item-main">
            <div class="item-title">
              <span class="item-name">{{ item.name }}</span>
              <ContextXTag v-if="item.kind === 'program'" />
            </div>
            <div v-if="item.detail" class="item-sub" :title="detail(item)">{{ detail(item) }}</div>
            <div class="item-sub">
              {{ dateFormat.format(new Date(item.removedAt)) }} 移除 · {{ dateFormat.format(new Date(item.expiresAt)) }} 到期
            </div>
          </div>
          <div class="item-actions item-actions--removed cx-main-actions">
            <el-button
              size="small" :icon="RotateCcw" :loading="pending?.id === item.id && pending.action === 'restore'"
              :disabled="loading || !!pending || expired(item)" :aria-label="'恢复 ' + item.name"
              @click="changeItem(item, 'restore')"
            >恢复</el-button>
            <el-button
              size="small" type="danger" text :icon="Trash2"
              :loading="pending?.id === item.id && pending.action === 'forget'"
              :disabled="loading || !!pending || expired(item)" :aria-label="'永久移除 ' + item.name"
              title="永久移除（不可撤销）" @click="changeItem(item, 'forget')"
            />
          </div>
        </div>
      </MenuSection>
    </div>
  </div>
</template>
