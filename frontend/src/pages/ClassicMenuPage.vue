<script setup lang="ts">
// 旧版(经典)菜单页 — 全量列表(与新版页同一列表行样式):
//  静态动词按作用位置分组,可启停(LegacyDisable 遮蔽)、可删除(HKCU);
//  shellex COM 处理器可屏蔽/恢复;支持新增经典菜单项(HKCU)。

import { computed, onMounted, reactive, ref, shallowRef } from 'vue'
import { ElMessage } from 'element-plus'
import { ArrowRightLeft, Plus, Puzzle, RefreshCw, Search, Trash2 } from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import MenuSection from '../components/MenuSection.vue'
import ContextXTag from '../components/ContextXTag.vue'
import ClassicMigrateDrawer from '../ClassicMigrateDrawer.vue'
import { api } from '../api'
import type { ClassicShellexInfo, ClassicVerbInfo } from '../api'
import { confirmMenuRemoval, notifyDetail, notifyMigration, showNoticeDetail } from '../notices'

const props = defineProps<{ removalHint: string }>()

const verbs = ref<ClassicVerbInfo[]>([])
const shellex = ref<ClassicShellexInfo[]>([])
const loading = ref(false)
const iconData = reactive<Record<string, string>>({})
const filter = ref('')
const removing = reactive<Record<string, boolean>>({})

const addVisible = ref(false)
const batchMigrationVisible = ref(false)
const saving = ref(false)
const addForm = reactive({
  root: '*',
  name: '',
  command: '',
  icon: '',
})

const rootLabels: Record<string, string> = {
  '*': '文件右键',
  AllFilesystemObjects: '文件/文件夹右键',
  Directory: '文件夹右键',
  'Directory\\Background': '空白区域右键',
}

function matchesVerb(v: ClassicVerbInfo, query: string) {
  return !query || v.display.toLowerCase().includes(query) || v.command.toLowerCase().includes(query)
}

function matchesHandler(s: ClassicShellexInfo, query: string) {
  return !query || (s.name || s.clsid).toLowerCase().includes(query)
}

const verbGroups = computed(() => {
  const q = filter.value.trim().toLowerCase()
  const byRoot = new Map<string, ClassicVerbInfo[]>()
  for (const v of verbs.value) {
    if (v.removed || !matchesVerb(v, q)) continue
    if (!byRoot.has(v.root)) byRoot.set(v.root, [])
    byRoot.get(v.root)!.push(v)
  }
  const order = ['*', 'AllFilesystemObjects', 'Directory', 'Directory\\Background']
  return order
    .filter((r) => byRoot.has(r))
    .map((r) => ({ root: r, label: rootLabels[r] ?? r, items: byRoot.get(r)! }))
})

const shellexGroups = computed(() => {
  const q = filter.value.trim().toLowerCase()
  const byRoot = new Map<string, ClassicShellexInfo[]>()
  for (const s of shellex.value) {
    if (s.removed || !matchesHandler(s, q)) continue
    if (!byRoot.has(s.root)) byRoot.set(s.root, [])
    byRoot.get(s.root)!.push(s)
  }
  const order = ['*', 'AllFilesystemObjects', 'Directory', 'Directory\\Background']
  return order
    .filter((r) => byRoot.has(r))
    .map((r) => ({ root: r, label: rootLabels[r] ?? r, items: byRoot.get(r)! }))
})

// 从经典命令行中取第一个 exe 作为图标提取来源
function cmdExe(command: string): string {
  const t = command.trim()
  if (!t) return ''
  if (t.startsWith('"')) {
    const end = t.indexOf('"', 1)
    return end > 0 ? t.slice(1, end) : ''
  }
  const sp = t.indexOf(' ')
  return sp > 0 ? t.slice(0, sp) : t
}

function verbIconSource(v: ClassicVerbInfo): string {
  // Icon 字段优先(可能是 "path,index",extractIcon 已支持索引);回退命令行 exe
  return v.icon || cmdExe(v.command)
}

const verbKey = (v: ClassicVerbInfo) => `${v.root}|${v.verb}|${v.subVerb ?? ''}`

async function loadIcon(key: string, source: string) {
  if (!source) return
  try {
    const data = await api.extractIcon(source)
    if (data) iconData[key] = data
  } catch {
    /* 无图标:回退字母头像 */
  }
}

async function refresh() {
  loading.value = true
  try {
    const [activeVerbs, activeHandlers] = await api.listClassicMenuItems()
    verbs.value = activeVerbs ?? []
    shellex.value = activeHandlers ?? []
    for (const v of verbs.value) loadIcon(verbKey(v), verbIconSource(v))
  } catch (e) {
    notifyDetail('加载经典菜单失败', e)
  } finally {
    loading.value = false
  }
}

// 启停 = LegacyDisable 遮蔽(HKCU 副本;系统键原样保留)
async function toggleVerb(v: ClassicVerbInfo, on: boolean) {
  try {
    await api.setClassicVerbDisabled(v.root, v.verb, !on)
    v.disabled = !on
    ElMessage.success(on ? '已启用' : '已停用')
  } catch (e) {
    notifyDetail('切换菜单状态失败', e)
  }
}

type MigrationTarget =
  | { kind: 'classic'; root: string; verb: string; name: string }
  | { kind: 'shellex'; root: string; clsid: string; name: string }

const migrationTarget = shallowRef<MigrationTarget>()
const mig = reactive({
  visible: false,
  name: '',
  items: [] as { verb: string; display: string }[],
  selected: [] as string[],
  loading: false,
  busy: false,
  error: '',
  errorDetail: '',
})
const allSelected = computed(() => mig.items.length > 0 && mig.selected.length === mig.items.length)

function openMigrateVerb(v: ClassicVerbInfo) {
  return openMigration({ kind: 'classic', root: v.root, verb: v.verb, name: v.parentDisplay || v.display })
}

function openMigrateHandler(s: ClassicShellexInfo) {
  return openMigration({ kind: 'shellex', root: s.root, clsid: s.clsid, name: s.name || s.clsid })
}

async function openMigration(target: MigrationTarget) {
  if (mig.busy) return
  migrationTarget.value = target
  Object.assign(mig, { visible: true, name: target.name, items: [], selected: [], loading: true, error: '', errorDetail: '' })
  try {
    const preview = target.kind === 'classic'
      ? await api.previewClassicVerbMigration(target.root, target.verb)
      : { name: target.name, items: await api.scanShellexItems(target.clsid, target.root) }
    if (migrationTarget.value !== target || !mig.visible) return
    mig.name = preview.name
    mig.items = (preview.items ?? []).filter((it) => it.verb && it.display)
    mig.selected = mig.items.map((it) => it.verb)
    if (target.kind === 'shellex' && !mig.items.length) {
      mig.error = '没有可迁移的子项'
    }
  } catch (e) {
    if (migrationTarget.value === target && mig.visible) {
      mig.error = '读取菜单项失败'
      mig.errorDetail = String(e)
    }
  } finally {
    if (migrationTarget.value === target) mig.loading = false
  }
}

function retryMigrationPreview() {
  if (migrationTarget.value) return openMigration({ ...migrationTarget.value })
}

function toggleAllSelected(checked: boolean) {
  mig.selected = checked ? mig.items.map((it) => it.verb) : []
}

async function confirmMigrate() {
  const target = migrationTarget.value
  if (!target || mig.loading || mig.busy) return
  if (mig.error) {
    ElMessage.warning('请重试预览')
    return
  }
  if (mig.items.length && !mig.selected.length) {
    ElMessage.warning('请至少选一项')
    return
  }
  const selection = [...mig.selected]
  mig.busy = true
  try {
    const report = target.kind === 'shellex'
      ? await api.migrateShellexHandler(target.root, target.clsid, target.name, selection)
      : await api.migrateClassicVerb(target.root, target.verb, selection)
    notifyMigration(report)
    if (report.imported?.length || !report.failed?.length) {
      mig.visible = false
      await refresh()
    }
  } catch (e) {
    notifyDetail('迁移失败', e)
  } finally {
    mig.busy = false
  }
}

async function removeVerb(v: ClassicVerbInfo) {
  const key = verbKey(v)
  if (removing[key]) return
  try {
    await confirmMenuRemoval(v.display, props.removalHint)
  } catch { return }
  await removeItem(key, async () => {
    await api.removeClassicVerb(v.root, v.verb, v.subVerb ?? '')
    verbs.value = verbs.value.filter((entry) => verbKey(entry) !== key)
  })
}

function handlerKey(s: ClassicShellexInfo) {
  return s.clsid.trim().toLowerCase().replace(/[{}]/g, '')
}

async function removeHandler(s: ClassicShellexInfo) {
  const key = handlerKey(s)
  if (removing[key]) return
  try {
    await confirmMenuRemoval(s.name || s.clsid, `影响所有经典菜单位置。${props.removalHint}`)
  } catch { return }
  await removeItem(key, async () => {
    await api.removeClassicShellex(s.clsid)
    shellex.value = shellex.value.filter((entry) => handlerKey(entry) !== key)
  })
}

async function removeItem(key: string, action: () => Promise<void>) {
  if (removing[key]) return
  removing[key] = true
  try {
    await action()
    ElMessage.success('已移除')
    await refresh()
  } catch (e) {
    notifyDetail('移除失败', e)
  } finally {
    delete removing[key]
  }
}

async function toggleShellex(s: ClassicShellexInfo, blocked: boolean) {
  try {
    await api.setShellexBlocked(s.clsid, blocked)
    s.blocked = blocked
    ElMessage.success(blocked ? '已屏蔽' : '已恢复显示')
  } catch (e) {
    notifyDetail('切换扩展状态失败', e)
  }
}

async function addVerb() {
  if (saving.value) return
  if (!addForm.name.trim() || !addForm.command.trim()) {
    ElMessage.warning('名称和命令必填')
    return
  }
  saving.value = true
  try {
    await api.addClassicVerb(addForm.root, '', addForm.name, addForm.command, addForm.icon)
    ElMessage.success('已添加到经典菜单')
    addVisible.value = false
    await refresh()
  } catch (e) {
    notifyDetail('创建失败', e)
  } finally {
    saving.value = false
  }
}

onMounted(refresh)
</script>

<template>
  <div class="cx-page">
    <PageHeader title="经典菜单" description="管理 Shift + 右键中的命令与扩展，也可迁移到新版菜单。">
      <template #actions>
        <el-button :icon="RefreshCw" :loading="loading" @click="refresh">刷新</el-button>
        <el-button :icon="ArrowRightLeft" :disabled="loading" @click="batchMigrationVisible = true">批量迁移</el-button>
        <el-button type="primary" :icon="Plus" @click="addVisible = true">添加菜单项</el-button>
      </template>
    </PageHeader>

    <div class="cx-actions classic-filter">
      <el-input v-model="filter" :prefix-icon="Search" placeholder="筛选名称或命令" aria-label="筛选经典菜单" clearable />
    </div>
    <div v-loading="loading" class="cx-stack">
      <MenuSection v-if="!loading && !verbGroups.length && !shellexGroups.length" title="菜单项" :count="0">
        <el-empty class="cx-empty" :description="filter.trim() ? '没有匹配的菜单项' : '没有发现经典菜单项'" :image-size="52" />
      </MenuSection>
      <MenuSection v-for="g in verbGroups" :key="g.root" :title="g.label + ' · 静态命令'" :count="g.items.length">
        <div v-for="v in g.items" :key="v.root + '|' + v.verb + '|' + (v.subVerb ?? '')" class="list-row">
          <img v-if="iconData[verbKey(v)]" :src="iconData[verbKey(v)]" class="item-icon" alt="" />
          <span v-else class="item-icon item-icon-fallback">{{ (v.display || '?').charAt(0) }}</span>
          <div class="item-main">
            <div class="item-title">
              <span class="item-name" :class="{ off: v.disabled }">{{ v.display }}</span>
              <ContextXTag v-if="v.isContextX || v.canDelete" />
              <el-tag v-if="v.extended" size="small" type="warning" effect="plain">仅 Shift</el-tag>
              <el-tag v-if="v.subCommands?.length" size="small" effect="plain">子项 × {{ v.subCommands.length }}</el-tag>
              <el-tag v-if="!v.isContextX && !v.canDelete" size="small" :type="v.source === 'HKCU' ? 'success' : 'info'" effect="plain">
                {{ v.source === 'HKCU' ? '本机添加' : '系统' }}
              </el-tag>
            </div>
            <div class="item-sub" :title="v.command">{{ v.command || '(无命令 — 容器/子菜单)' }}</div>
          </div>
          <div class="cx-row-controls">
            <div class="cx-toggle">
              <span>{{ v.disabled ? '已停用' : '已启用' }}</span>
              <el-switch :model-value="!v.disabled" :aria-label="'启用 ' + v.display" @change="(value) => toggleVerb(v, !!value)" />
            </div>
            <div class="item-actions item-actions--classic cx-main-actions">
              <el-button
                size="small" :icon="ArrowRightLeft" :disabled="!v.command.trim()"
                :title="v.command.trim() ? '预览并选择要迁移的项目' : '没有可迁移的命令'"
                :aria-label="'迁移 ' + v.display" @click="openMigrateVerb(v)"
              >迁移</el-button>
              <el-button size="small" type="danger" text :icon="Trash2" :loading="removing[verbKey(v)]"
                :aria-label="'移除 ' + v.display" title="移除菜单项"
                @click="removeVerb(v)" />
            </div>
          </div>
        </div>
      </MenuSection>

      <MenuSection v-for="g in shellexGroups" :key="g.root + 'sh'" :title="g.label + ' · Shell 扩展'" :count="g.items.length">
        <div v-for="s in g.items" :key="s.clsid" class="list-row">
          <span class="item-icon item-icon-fallback"><Puzzle aria-hidden="true" /></span>
          <div class="item-main">
            <div class="item-title">
              <span class="item-name" :class="{ off: s.blocked }">{{ s.name || s.clsid }}</span>
            </div>
            <div class="item-sub" :title="s.dll">{{ s.dll }}</div>
          </div>
          <div class="cx-row-controls">
            <div class="cx-toggle">
              <span>{{ s.blocked ? '已屏蔽' : '已启用' }}</span>
              <el-switch :model-value="!s.blocked" :aria-label="'启用 ' + (s.name || s.clsid)" @change="(value) => toggleShellex(s, !!value)" />
            </div>
            <div class="item-actions item-actions--classic cx-main-actions">
              <el-button
                size="small" :icon="ArrowRightLeft"
                :aria-label="'迁移 ' + (s.name || s.clsid)" @click="openMigrateHandler(s)"
              >迁移</el-button>
              <el-button size="small" type="danger" text :icon="Trash2" :loading="removing[handlerKey(s)]"
                :aria-label="'移除 ' + (s.name || s.clsid)" title="移除扩展" @click="removeHandler(s)" />
            </div>
          </div>
        </div>
      </MenuSection>

    </div>

    <ClassicMigrateDrawer v-model="batchMigrationVisible" />

    <el-dialog v-model="addVisible" title="添加经典菜单项" width="700px" class="cx-dialog" destroy-on-close>
      <el-form label-width="110px">
        <el-form-item label="适用位置">
          <el-radio-group v-model="addForm.root">
            <el-radio value="*">文件</el-radio>
            <el-radio value="Directory">文件夹</el-radio>
            <el-radio value="Directory\\Background">空白区域</el-radio>
            <el-radio value="AllFilesystemObjects">文件+文件夹</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="菜单名称" required>
          <el-input v-model="addForm.name" placeholder="显示在经典菜单里的名字" />
        </el-form-item>
        <el-form-item label="命令" required>
          <el-input v-model="addForm.command" placeholder='"C:\path\tool.exe" "%1"  — %1 = 右键的文件' />
        </el-form-item>
        <el-form-item label="图标路径">
          <el-input v-model="addForm.icon" placeholder="exe/dll/ico,留空 = 无图标" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="addVerb">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="mig.visible" title="确认迁移" width="560px" class="cx-dialog" destroy-on-close
      :close-on-click-modal="!mig.busy" :close-on-press-escape="!mig.busy" :show-close="!mig.busy"
    >
      <div class="cx-stack">
        <div>
          <div class="item-title">{{ mig.name }}</div>
          <div class="cx-help">保留原菜单项。</div>
        </div>
        <div v-if="mig.loading" v-loading="true" class="migration-loading" role="status">正在读取菜单项…</div>
        <template v-else-if="mig.error">
          <el-alert type="warning" :title="mig.error" :closable="false" />
          <div class="cx-actions">
            <el-button size="small" @click="retryMigrationPreview">重试</el-button>
            <el-button v-if="mig.errorDetail" size="small" @click="showNoticeDetail(mig.error, mig.errorDetail)">详情</el-button>
          </div>
        </template>
        <div v-else-if="mig.items.length">
          <div class="cx-actions">
            <el-checkbox
              :model-value="allSelected"
              :indeterminate="mig.selected.length > 0 && !allSelected"
              :disabled="mig.busy"
              @update:model-value="(value) => toggleAllSelected(!!value)"
            >全选</el-checkbox>
            <span class="cx-help" aria-live="polite">已选 {{ mig.selected.length }} / {{ mig.items.length }} 项</span>
          </div>
          <el-checkbox-group v-model="mig.selected" :disabled="mig.busy" class="mig-items" aria-label="要迁移的子项">
            <div v-for="it in mig.items" :key="it.verb" class="mig-item">
              <el-checkbox :value="it.verb" :title="it.verb">{{ it.display }}</el-checkbox>
            </div>
          </el-checkbox-group>
        </div>
      </div>
      <template #footer>
        <el-button :disabled="mig.busy" @click="mig.visible = false">取消</el-button>
        <el-button
          type="primary" :loading="mig.busy || mig.loading"
          @click="confirmMigrate"
        >{{ mig.items.length ? '迁移所选' : '确认迁移' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.classic-filter { margin-bottom: var(--cx-space-4); }
.classic-filter :deep(.el-input) { max-width: 320px; }
.migration-loading { min-height: 72px; color: var(--cx-muted); }
.mig-items { max-height: 280px; overflow-y: auto; border: 1px solid var(--cx-stroke); border-radius: var(--cx-radius-control); }
.mig-item { padding: 2px 6px; }
</style>
