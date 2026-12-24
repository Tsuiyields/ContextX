<script setup lang="ts">
// Classic (Win10/shift+right-click) menu scanner & migration preview.
// Non-destructive: originals stay; selected entries become ContextX programs.

import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { RefreshCw } from 'lucide-vue-next'
import MenuSection from './components/MenuSection.vue'
import ContextXTag from './components/ContextXTag.vue'
import { api } from './api'
import type { ClassicMigrationEntry, ClassicMigrationRef, ClassicShellexInfo, ShellexItem } from './api'
import { notifyDetail, notifyMigration } from './notices'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const visible = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const scanning = ref(false)
const scan = ref<Awaited<ReturnType<typeof api.scanClassicMenus>> | null>(null)
const selected = ref(new Set<string>())
const migrating = ref(false)
const keepHierarchy = ref(true)
const shellexItems = reactive<Record<string, ShellexItem[]>>({})
const shellexLoading = reactive<Record<string, boolean>>({})
const enumerating = computed(() => Object.values(shellexLoading).some(Boolean))

const rootLabels: Record<string, string> = {
  '*': '文件右键',
  AllFilesystemObjects: '文件/文件夹右键',
  Directory: '文件夹右键',
  'Directory\\Background': '空白区域右键',
}

interface Group {
  root: string
  label: string
  entries: (ClassicMigrationEntry & { key: string })[]
}

const groups = computed<Group[]>(() => {
  const byRoot = new Map<string, ClassicMigrationEntry[]>()
  for (const e of scan.value?.entries ?? []) {
    if (!byRoot.has(e.root)) byRoot.set(e.root, [])
    byRoot.get(e.root)!.push(e)
  }
  const order = ['*', 'AllFilesystemObjects', 'Directory', 'Directory\\Background']
  return order
    .filter((r) => byRoot.has(r))
    .map((r) => ({
      root: r,
      label: rootLabels[r] ?? r,
      entries: byRoot.get(r)!.map((e) => ({ ...e, key: JSON.stringify(['static', e.root, e.verb, e.subVerb]) })),
    }))
})

const migrationRefs = computed(() => {
  const refs: ClassicMigrationRef[] = []
  for (const group of groups.value) {
    for (const e of group.entries) {
      if (isSelected(e.key)) {
        refs.push({ kind: 'static', root: e.root, verb: e.verb, subVerb: e.subVerb, asGroup: keepHierarchy.value && e.isChild })
      }
    }
  }
  for (const s of scan.value?.shellex ?? []) {
    const verbs = (shellexItems[handlerKey(s)] ?? [])
      .filter((e) => isSelected(shellexKey(s, e.verb)))
      .map((e) => e.verb)
    if (!verbs.length) continue
    const base = { kind: 'shellex' as const, root: s.root, clsid: s.clsid }
    if (keepHierarchy.value) refs.push({ ...base, verb: '', asGroup: true, displayName: s.name, verbs })
    else for (const verb of verbs) refs.push({ ...base, verb })
  }
  return refs
})

const checkedCount = computed(() => selected.value.size)

function toggleKey(key: string, on: boolean) {
  if (on) selected.value.add(key)
  else selected.value.delete(key)
}

function isSelected(key: string) {
  return selected.value.has(key)
}

async function doScan() {
  if (scanning.value || enumerating.value) return
  scanning.value = true
  selected.value.clear()
  scan.value = null
  for (const k of Object.keys(shellexItems)) delete shellexItems[k]
  try {
    scan.value = await api.scanClassicMenus()
  } catch (e) {
    notifyDetail('扫描失败', e)
  } finally {
    scanning.value = false
  }
}

// The same CLSID can be registered for both files and folders.
function handlerKey(s: ClassicShellexInfo) {
  return JSON.stringify([s.root, s.clsid, s.handler])
}

function shellexKey(s: ClassicShellexInfo, verb: string) {
  return JSON.stringify(['shellex', handlerKey(s), verb])
}

function handlerChildKeys(s: ClassicShellexInfo): string[] {
  return (shellexItems[handlerKey(s)] ?? []).map((e) => shellexKey(s, e.verb))
}

type CheckState = 'none' | 'some' | 'all'

function handlerCheckState(s: ClassicShellexInfo): CheckState {
  const keys = handlerChildKeys(s)
  if (keys.length === 0) return 'none'
  const n = keys.filter((k) => isSelected(k)).length
  if (n === 0) return 'none'
  return n === keys.length ? 'all' : 'some'
}

async function toggleHandlerAll(s: ClassicShellexInfo, on: boolean) {
  if (!shellexItems[handlerKey(s)]) {
    await enumShellex(s)
  }
  for (const k of handlerChildKeys(s)) toggleKey(k, on)
}

async function enumShellex(s: ClassicShellexInfo) {
  const key = handlerKey(s)
  if (shellexLoading[key] || migrating.value || scanning.value) return
  shellexLoading[key] = true
  try {
    const items = await api.scanShellexItems(s.clsid, s.root)
    const valid = new Map((items ?? []).filter((it) => it.verb && it.display).map((it) => [it.verb, it]))
    for (const previous of shellexItems[key] ?? []) {
      if (!valid.has(previous.verb)) toggleKey(shellexKey(s, previous.verb), false)
    }
    shellexItems[key] = [...valid.values()]
  } catch (e) {
    notifyDetail('读取扩展子项失败', e)
  } finally {
    shellexLoading[key] = false
  }
}

watch(visible, (v) => {
  if (v) doScan()
})

async function doMigrate() {
  if (migrating.value || scanning.value || enumerating.value) return
  if (!migrationRefs.value.length) {
    ElMessage.warning('请先选一项')
    return
  }
  migrating.value = true
  try {
    const report = await api.migrateClassicMenus(migrationRefs.value)
    notifyMigration(report)
    if (!report.failed?.length) visible.value = false
  } catch (e) {
    notifyDetail('迁移失败', e)
  } finally {
    migrating.value = false
  }
}

</script>

<template>
  <el-drawer
    v-model="visible" title="批量迁移" size="min(620px, 100vw)" class="cx-drawer"
    :show-close="!migrating && !enumerating" :close-on-click-modal="!migrating && !enumerating"
    :close-on-press-escape="!migrating && !enumerating"
  >
    <div v-loading="scanning" class="cx-stack">
      <MenuSection title="迁移方式" description="保留原菜单项。">
        <div class="list-row">
          <el-radio-group v-model="keepHierarchy" :disabled="migrating">
            <el-radio-button :value="true">按原菜单分组</el-radio-button>
            <el-radio-button :value="false">拆为独立菜单项</el-radio-button>
          </el-radio-group>
        </div>
      </MenuSection>

      <MenuSection v-if="scan && groups.length === 0 && !scan.shellex.length" title="可迁移项目" :count="0">
        <el-empty class="cx-empty" description="未发现可迁移的菜单项" :image-size="50" />
      </MenuSection>

      <MenuSection v-for="g in groups" :key="g.root" :title="g.label + ' · 静态命令'" :count="g.entries.length">
        <div v-for="e in g.entries" :key="e.key" class="list-row" :class="{ 'is-child': e.isChild }">
          <el-checkbox
            :model-value="isSelected(e.key)"
            :disabled="migrating"
            :aria-label="'选择 ' + e.display"
            @update:model-value="(value) => toggleKey(e.key, !!value)"
          />
          <div class="item-main">
            <div class="item-title">
              <span class="item-name">{{ e.display }}</span>
              <el-tag v-if="e.parentDisplay" size="small" effect="plain">{{ e.parentDisplay }}</el-tag>
              <ContextXTag v-if="e.isContextX" />
              <el-tag v-if="e.extended" size="small" type="warning" effect="plain">仅 Shift</el-tag>
            </div>
            <div class="item-sub" :title="e.command">{{ e.command }}</div>
          </div>
        </div>
      </MenuSection>

      <MenuSection v-if="scan?.shellex.length" title="Shell 扩展" :count="scan.shellex.length" description="枚举后可单独勾选子项；迁移后的命令由原处理器执行。">
        <div v-for="s in scan.shellex" :key="handlerKey(s)" class="handler-block">
          <div class="list-row">
            <el-checkbox
              :model-value="handlerCheckState(s) === 'all'"
              :indeterminate="handlerCheckState(s) === 'some'"
              :disabled="migrating || shellexLoading[handlerKey(s)]"
              :aria-label="'全选 ' + (s.name || s.clsid)"
              @update:model-value="(value) => toggleHandlerAll(s, !!value)"
            />
            <div class="item-main">
              <div class="item-title">
                <span class="item-name">{{ s.name || s.clsid }}</span>
                <el-tag size="small" type="info" effect="plain">{{ rootLabels[s.root] ?? s.root }}</el-tag>
              </div>
              <div class="item-sub" :title="s.dll">{{ s.dll }}</div>
            </div>
            <el-button size="small" :loading="shellexLoading[handlerKey(s)]" :disabled="migrating" @click="enumShellex(s)">枚举菜单项</el-button>
          </div>
          <div v-if="shellexItems[handlerKey(s)]" class="handler-children">
            <p v-if="shellexItems[handlerKey(s)].length === 0" class="cx-help handler-empty">没有可迁移的子项</p>
            <div
              v-for="e in shellexItems[handlerKey(s)]"
              :key="shellexKey(s, e.verb)"
              class="list-row is-child"
            >
              <el-checkbox
                :model-value="isSelected(shellexKey(s, e.verb))"
                :disabled="migrating || shellexLoading[handlerKey(s)]"
                :aria-label="'选择 ' + e.display"
                @update:model-value="(value) => toggleKey(shellexKey(s, e.verb), !!value)"
              />
              <div class="item-main">
                <div class="item-title"><span class="item-name">{{ e.display }}</span></div>
                <div class="item-sub" :title="e.verb">{{ e.verb }}</div>
              </div>
            </div>
          </div>
        </div>
      </MenuSection>
    </div>

    <template #footer>
      <div class="migration-footer">
        <span class="cx-help" aria-live="polite">已选 {{ checkedCount }} 项</span>
        <div class="cx-actions">
          <el-button :icon="RefreshCw" :loading="scanning" :disabled="migrating || enumerating" @click="doScan">重新扫描</el-button>
          <el-button type="primary" :loading="migrating" :disabled="scanning || enumerating" @click="doMigrate">迁移所选</el-button>
        </div>
      </div>
    </template>
  </el-drawer>
</template>

<style scoped>
.handler-block + .handler-block { border-top: 1px solid var(--el-border-color-lighter); }
.handler-children { background: var(--el-fill-color-blank); }
.list-row.is-child { padding-left: calc(2 * var(--cx-space-4)); }
.handler-empty { margin: 0; padding: var(--cx-space-2) calc(2 * var(--cx-space-4)); }
.migration-footer { display: flex; align-items: center; justify-content: space-between; gap: var(--cx-space-2); flex-wrap: wrap; }
.migration-footer .cx-help { margin: 0; }
</style>
