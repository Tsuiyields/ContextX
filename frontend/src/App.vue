<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Archive, ExternalLink, List, ListTree, Settings, Trash2 } from 'lucide-vue-next'
import { api } from './api'
import type { BackupInfo, RemovedMenuRetention, StatusInfo, UIStyle } from './api'
import NewMenuPage from './pages/NewMenuPage.vue'
import ClassicMenuPage from './pages/ClassicMenuPage.vue'
import RemovedMenuPage from './pages/RemovedMenuPage.vue'
import MenuSection from './components/MenuSection.vue'
import { notifyDetail } from './notices'

const navigation = [
  { key: 'new', label: '新版菜单', icon: List },
  { key: 'classic', label: '经典菜单', icon: ListTree },
  { key: 'removed', label: '已移除', icon: Trash2 },
] as const
const page = ref<(typeof navigation)[number]['key']>('new')

const backups = ref<BackupInfo[]>([])
const backupLoading = ref(false)
const settingsVisible = ref(false)
const developerMode = ref<boolean | null>(null)
const checkingDeveloperMode = ref(false)
const developerSettingsError = ref(false)
const developerModeLabel = computed(() => {
  if (checkingDeveloperMode.value) return '检测中'
  if (developerMode.value === null) return '无法读取'
  return developerMode.value ? '已开启' : '未开启'
})
const uiStyle = ref<UIStyle>('blue')
const loadingUIStyle = ref(true)
const savingUIStyle = ref(false)
watch(uiStyle, (style) => {
  document.documentElement.dataset.uiStyle = style
}, { immediate: true })
const repairing = ref(false)
const refreshingDll = ref(false)
const retention = ref<RemovedMenuRetention>()
const retainRemovedMenus = ref(true)
const retentionDays = ref<number>()
const savingRetention = ref(false)
const draftRetentionDays = computed(() =>
  retentionDays.value ?? (retainRemovedMenus.value ? undefined : retention.value?.days))
const removalHint = computed(() => {
  if (!retention.value) return '恢复期限以设置为准。'
  if (!retention.value.enabled) return '移除后无法恢复。'
  return `${retention.value.days} 天内可恢复。`
})

const status = ref<StatusInfo | null>(null)

async function loadStatus() {
  try {
    status.value = await api.getStatus()
  } catch {
    /* status is best-effort */
  }
}

async function openSettings() {
  developerSettingsError.value = false
  settingsVisible.value = true
  await Promise.all([loadBackups(), loadRetention(), checkDeveloperMode()])
}

async function checkDeveloperMode() {
  if (!settingsVisible.value || checkingDeveloperMode.value) return
  checkingDeveloperMode.value = true
  try {
    developerMode.value = await api.getDeveloperModeStatus()
  } catch {
    developerMode.value = null
  } finally {
    checkingDeveloperMode.value = false
  }
}

async function openDeveloperModeSettings() {
  developerSettingsError.value = false
  try {
    await api.openDeveloperSettings()
  } catch {
    developerSettingsError.value = true
  }
}

async function loadUIStyle() {
  try {
    uiStyle.value = await api.getUIStyle()
  } catch (e) {
    notifyDetail('读取界面配色失败', e)
  } finally {
    loadingUIStyle.value = false
  }
}

async function changeUIStyle(value: unknown) {
  if ((value !== 'blue' && value !== 'graphite') || value === uiStyle.value ||
      loadingUIStyle.value || savingUIStyle.value) return
  savingUIStyle.value = true
  try {
    await api.setUIStyle(value)
    uiStyle.value = value
  } catch (e) {
    notifyDetail('保存界面配色失败', e)
  } finally {
    savingUIStyle.value = false
  }
}

async function loadRetention() {
  if (savingRetention.value) return
  try {
    const current = await api.getRemovedMenuRetention()
    retention.value = current
    retainRemovedMenus.value = current.enabled
    retentionDays.value = current.days
  } catch (e) {
    notifyDetail('读取保留设置失败', e)
  }
}

async function saveRetention() {
  if (savingRetention.value) return
  if (!retention.value) {
    ElMessage.warning('请重新打开设置')
    return
  }
  const days = draftRetentionDays.value
  if (days === undefined || !Number.isInteger(days) || days < 1 || days > 106751) {
    ElMessage.warning('请输入有效天数')
    return
  }
  const next = { enabled: retainRemovedMenus.value, days }
  if (next.enabled === retention.value.enabled && next.days === retention.value.days) {
    ElMessage.info('没有更改')
    return
  }
  savingRetention.value = true
  try {
    await api.setRemovedMenuRetention(next)
    retention.value = next
    retentionDays.value = next.days
    ElMessage.success('已保存')
  } catch (e) {
    notifyDetail('保存设置失败', e)
  } finally {
    savingRetention.value = false
  }
}

async function loadBackups() {
  try {
    backups.value = (await api.listBackups()) ?? []
  } catch {
    backups.value = []
  }
}

async function createBackup() {
  backupLoading.value = true
  try {
    const path = await api.createBackup()
    notifyDetail('已备份', path, 'success')
    await loadBackups()
  } catch (e) {
    notifyDetail('备份失败', e)
  } finally {
    backupLoading.value = false
  }
}

async function restoreBackup(b: BackupInfo) {
  try {
    await ElMessageBox.confirm(
      `将用 ${new Date(b.createdAt).toLocaleString()} 的备份覆盖当前程序配置。`,
      '恢复备份？',
      { type: 'warning', confirmButtonText: '恢复', cancelButtonText: '取消' },
    )
  } catch { return }
  try {
    const count = await api.restoreBackup(b.path)
    ElMessage.success(`已恢复 ${count} 个程序`)
    await loadBackups()
  } catch (e) {
    notifyDetail('恢复备份失败', e)
  }
}

async function repairPrefs() {
  repairing.value = true
  try {
    const fixed = (await api.repairExtensionPreferences()) ?? []
    ElMessage.success(fixed.length ? `已修复 ${fixed.length} 项` : '扩展开关正常')
  } catch (e) {
    notifyDetail('修复失败', e)
  } finally {
    repairing.value = false
  }
}

async function refreshDll() {
  refreshingDll.value = true
  try {
    const msg = await api.refreshExtensionDLL()
    ElMessage.success(`${msg}，重启资源管理器生效`)
  } catch (e) {
    notifyDetail('刷新扩展失败', e)
  } finally {
    refreshingDll.value = false
  }
}

onMounted(() => {
  window.addEventListener('focus', checkDeveloperMode)
  void loadUIStyle()
  void loadStatus()
  void loadRetention()
})
onUnmounted(() => window.removeEventListener('focus', checkDeveloperMode))
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar">
      <div class="brand">
        <img class="brand-icon" src="/contextx-logo.png" width="36" height="36" alt="" />
        <div class="brand-label">
          <strong>ContextX</strong>
          <span>右键菜单管理</span>
        </div>
      </div>

      <nav class="navigation" aria-label="主导航">
        <button
          v-for="item in navigation"
          :key="item.key"
          type="button"
          class="nav-item"
          :class="{ 'is-active': page === item.key }"
          :aria-current="page === item.key ? 'page' : undefined"
          :aria-label="item.label"
          :title="item.label"
          @click="page = item.key"
        >
          <component :is="item.icon" :size="18" aria-hidden="true" />
          <span>{{ item.label }}</span>
        </button>
      </nav>

      <div class="sidebar-footer">
        <button type="button" class="nav-item" aria-label="设置" title="设置" @click="openSettings">
          <Settings :size="18" aria-hidden="true" />
          <span>设置</span>
        </button>
        <div v-if="status" class="config-revision">配置版本 r{{ status.revision }}</div>
      </div>
    </aside>

    <main class="content">
      <NewMenuPage v-if="page === 'new'" :removal-hint="removalHint" />
      <ClassicMenuPage v-else-if="page === 'classic'" :removal-hint="removalHint" />
      <RemovedMenuPage v-else :retention="retention" />
    </main>

    <el-drawer v-model="settingsVisible" title="设置" size="min(490px, 100vw)" class="cx-drawer">
      <div class="cx-stack">
        <MenuSection title="外观">
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">界面配色</div>
            </div>
            <el-radio-group
              :model-value="uiStyle" :disabled="loadingUIStyle || savingUIStyle"
              aria-label="界面配色" size="small" @change="changeUIStyle"
            >
              <el-radio-button value="blue">经典蓝</el-radio-button>
              <el-radio-button value="graphite">石墨橙</el-radio-button>
            </el-radio-group>
          </div>
        </MenuSection>

        <MenuSection title="移除项保留" description="仅影响之后移除的菜单项，已有记录的到期时间不变。">
          <template #actions>
            <el-button size="small" type="primary" :loading="savingRetention" @click="saveRetention">保存</el-button>
          </template>
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">保留恢复记录</div>
              <div class="cx-help">关闭后，新移除的菜单项将永久删除。</div>
            </div>
            <el-switch v-model="retainRemovedMenus" aria-label="保留恢复记录" :disabled="!retention || savingRetention" />
          </div>
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">保留天数</div>
            </div>
            <div class="retention-control">
              <el-input-number
                v-model="retentionDays" size="small" :min="1" :max="106751" :precision="0"
                aria-label="保留天数" :disabled="!retention || !retainRemovedMenus || savingRetention"
              />
              <span>天</span>
            </div>
          </div>
        </MenuSection>

        <MenuSection title="应用扩展">
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">
                开发人员模式
                <el-tag size="small" effect="plain" :type="checkingDeveloperMode || developerMode === null ? 'info' : developerMode ? 'success' : 'warning'" aria-live="polite">
                  {{ developerModeLabel }}
                </el-tag>
              </div>
              <div class="cx-help">注册未签名的新版菜单扩展时需要在 Windows 中开启。</div>
              <div v-if="developerSettingsError && developerMode !== true" class="cx-help" role="status">
                无法打开系统设置，请在 Windows 设置中搜索「开发人员模式」。
              </div>
            </div>
            <div v-if="!checkingDeveloperMode && developerMode !== true" class="item-actions item-actions--single">
              <el-button size="small" :icon="ExternalLink" @click="openDeveloperModeSettings">
                {{ developerMode === false ? '去开启' : '开发人员设置' }}
              </el-button>
            </div>
          </div>
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">主菜单显示</div>
              <div class="cx-help">管理 Windows 主菜单中的扩展</div>
            </div>
            <div class="item-actions item-actions--single">
              <el-button size="small" :icon="ExternalLink" @click="api.openAppExtensionsSettings()">系统设置</el-button>
            </div>
          </div>
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">修复扩展开关</div>
              <div class="cx-help">恢复 ContextX 项的主菜单显示</div>
            </div>
            <div class="item-actions item-actions--single">
              <el-button size="small" :loading="repairing" @click="repairPrefs">修复开关</el-button>
            </div>
          </div>
          <div class="list-row">
            <div class="item-main">
              <div class="item-title">扩展文件</div>
              <div class="cx-help">更新已注册的扩展和执行器</div>
            </div>
            <div class="item-actions item-actions--single">
              <el-button size="small" :loading="refreshingDll" @click="refreshDll">刷新扩展 DLL</el-button>
            </div>
          </div>
        </MenuSection>

        <MenuSection title="备份与恢复" :count="backups.length" description="恢复会替换当前程序配置。">
          <template #actions>
            <el-button type="primary" size="small" :icon="Archive" :loading="backupLoading" @click="createBackup">立即备份</el-button>
          </template>
          <el-empty v-if="!backupLoading && backups.length === 0" class="cx-empty" description="还没有备份" :image-size="44" />
          <div v-for="b in backups" :key="b.path" class="list-row">
            <span class="item-icon item-icon-fallback"><Archive aria-hidden="true" /></span>
            <div class="item-main">
              <div class="item-title">{{ new Date(b.createdAt).toLocaleString() }}</div>
              <div class="item-sub">{{ b.sizeBytes < 1024 ? b.sizeBytes + ' B' : (b.sizeBytes / 1024).toFixed(1) + ' KB' }}</div>
            </div>
            <el-button size="small" @click="restoreBackup(b)">恢复</el-button>
          </div>
        </MenuSection>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.app-shell { display: grid; grid-template-columns: 200px minmax(0, 1fr); height: 100%; }
.sidebar {
  display: flex;
  flex-direction: column;
  padding: 24px 14px 16px;
  min-height: 0;
  background: var(--cx-sidebar);
  border-right: 1px solid var(--cx-stroke);
}
.brand { display: flex; align-items: center; gap: 10px; padding-inline: 6px; margin-bottom: 32px; }
.brand-icon {
  display: block;
  flex: none;
  object-fit: contain;
}
.brand-label strong { display: block; font-size: 17px; font-weight: 700; line-height: 1.23; letter-spacing: -.025em; }
.brand-label span, .config-revision { color: var(--cx-muted); font-size: 12px; }
.navigation { display: flex; flex-direction: column; gap: 5px; flex: 1; }
.nav-item {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 11px;
  padding: 9px 12px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--cx-radius-control);
  color: var(--el-text-color-regular);
  cursor: pointer;
  text-align: left;
}
.nav-item:hover { background: var(--cx-hover); color: var(--cx-text); }
.nav-item.is-active {
  background: var(--cx-selected);
  border-color: var(--cx-selected-stroke);
  box-shadow: var(--cx-selected-marker);
  color: var(--cx-selected-text);
  font-weight: 650;
}
.sidebar-footer { padding-top: 12px; border-top: 1px solid var(--cx-stroke); }
.config-revision { padding: 4px 12px 0; font-variant-numeric: tabular-nums; }
.content { min-width: 0; overflow-y: auto; padding: 30px clamp(16px, 3vw, 32px); }
.cx-drawer .cx-help { line-height: 1.45; }
.retention-control { display: flex; align-items: center; gap: var(--cx-space-2); white-space: nowrap; }

@media (max-width: 760px) {
  .app-shell { grid-template-columns: 62px minmax(0, 1fr); }
  .sidebar { padding: 18px 9px 12px; }
  .brand { padding: 0; justify-content: center; margin-bottom: 20px; }
  .brand-label, .nav-item span, .config-revision { display: none; }
  .nav-item { justify-content: center; padding: 10px; }
  .content { padding-block: 20px; }
}
</style>
