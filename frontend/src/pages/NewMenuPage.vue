<script setup lang="ts">
// 新版菜单页:程序卡片、编辑器与应用扩展全量列表。
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import MenuSection from '../components/MenuSection.vue'
import ContextXTag from '../components/ContextXTag.vue'
import ProgramActions from '../components/ProgramActions.vue'
import { api, emptyInput } from '../api'
import type { ContextMenuExtensionItem, CreateProgramInput, Program, StatusInfo } from '../api'
import { confirmMenuRemoval, notifyDetail } from '../notices'

const props = defineProps<{ removalHint: string }>()

const programs = ref<Program[]>([])
const status = ref<StatusInfo | null>(null)
const loading = ref(false)
const iconData = reactive<Record<string, string>>({})

const editorVisible = ref(false)
const editingId = ref<string | null>(null)
const editingIsGroup = ref(false)
const childrenHeld = ref<import('../api').ProgramChild[]>([])
const saving = ref(false)
const form = reactive<CreateProgramInput>(emptyInput())
const extensionsText = ref('')
const exeChecked = ref<'' | 'ok' | 'bad'>('')
const iconPreview = ref('')
const extracting = ref(false)
const iconPicker = reactive({ visible: false, items: [] as string[], source: '' })

// Per-package "show in main context menu" toggles (Windows 11 25H2+).
const extPrefs = ref<Record<string, boolean>>({})
const submenuEnabled = ref(true)

// 全量应用扩展(系统自带 + 第三方,含未记录项)
const allExtensions = ref<ContextMenuExtensionItem[]>([])
const externalExtensions = computed(() => allExtensions.value.filter((item) => !programForExt(item)))
const scanningExts = ref(false)
const scanningAll = ref(false)
const showExts = ref(false)
const extIconData = reactive<Record<string, string>>({})

function loadExtIconRow(it: ContextMenuExtensionItem) {
  // 键名与模板读取一致(family 名),图标来源:自有包映射到程序 exe
  const key = it.packageFamilyName
  const mine = programForExt(it)
  if (mine) {
    const source = mine.iconPath || mine.executable
    if (source) loadIcon(key, source)
    return
  }
}

const scopeOptions = [
  { key: 'file', label: '文件右键' },
  { key: 'directory', label: '文件夹右键' },
  { key: 'background', label: '空白区域右键' },
] as const

const multiFileOptions = [
  { value: 'all', label: '全部传递' },
  { value: 'first', label: '只传第一个' },
  { value: 'disabled', label: '多选时隐藏' },
]

const iconSource = (p: { iconPath: string; executable: string }) => p.iconPath || p.executable

async function loadIcon(key: string, source: string) {
  if (!source) return
  try {
    const data = await api.extractIcon(source)
    if (data) iconData[key] = data
  } catch {
    /* no icon: card falls back to the letter avatar */
  }
}

async function refresh() {
  loading.value = true
  try {
    programs.value = (await api.listPrograms()) ?? []
    status.value = await api.getStatus()
    await loadExtPrefs()
    const items = (await api.scanContextMenuExtensionItems()) ?? []
    allExtensions.value = items
    for (const it of items) extPrefs.value[it.packageFamilyName] = it.enabled
    for (const p of programs.value) loadIcon(p.id, iconSource(p))
    for (const it of items) loadExtIconRow(it)
  } catch (e) {
    notifyDetail('加载新版菜单失败', e)
  } finally {
    loading.value = false
  }
}

async function loadExtPrefs() {
  try {
    const prefs = (await api.getExtensionPreferences()) ?? []
    extPrefs.value = Object.fromEntries(prefs.map((p) => [p.packageFamilyName, p.enabled]))
    const [on, recorded] = await api.getExtensionsSubmenu()
    submenuEnabled.value = on && !!recorded
  } catch (e) {
    notifyDetail('读取扩展开关失败', e)
  }
}

const extEnabled = (it: ContextMenuExtensionItem): boolean => {
  const v = extPrefs.value[it.packageFamilyName]
  return v === undefined ? it.enabled : v
}


async function setExtEnabled(it: ContextMenuExtensionItem, on: boolean) {
  try {
    await api.setExtensionPreference(it.packageFamilyName, on)
    extPrefs.value[it.packageFamilyName] = on
    ElMessage.success(on ? '已移到主菜单' : '已移到子菜单')
  } catch (e) {
    extPrefs.value[it.packageFamilyName] = !on
    notifyDetail('切换显示位置失败', e)
  }
}

async function scanAllExtensions() {
  scanningAll.value = true
  try {
    await loadExtPrefs()
    const items = (await api.scanContextMenuExtensionItems()) ?? []
    allExtensions.value = items
    for (const it of items) extPrefs.value[it.packageFamilyName] = it.enabled
  } catch (e) {
    notifyDetail('扫描扩展失败', e)
  } finally {
    scanningAll.value = false
  }
}

function extDisplayName(it: import('../api').ContextMenuExtensionItem): string {
  if (it.packageFamilyName.startsWith('ContextX.Custom.')) {
    const pkgKey = it.packageFamilyName.substring(0, it.packageFamilyName.lastIndexOf('_'))
    const mine = programs.value.find((p) => p.packageName === pkgKey)
    if (mine) return mine.name
  }
  return it.displayName || it.packageName
}

// ContextX 自有包 → 对应程序(作用域标签/编辑入口用)
function programForExt(it: import('../api').ContextMenuExtensionItem): Program | undefined {
  return programs.value.find((p) => p.packageName && it.packageFamilyName.startsWith(p.packageName + '_'))
}

async function toggleSubmenu(on: boolean) {
  try {
    await api.setExtensionsSubmenu(on)
    submenuEnabled.value = on
    ElMessage.success(on ? '已显示子菜单' : '已隐藏子菜单')
  } catch (e) {
    notifyDetail('切换子菜单失败', e)
  }
}

function openCreate() {
  editingId.value = null
  editingIsGroup.value = false
  childrenHeld.value = []
  Object.assign(form, emptyInput())
  extensionsText.value = ''
  exeChecked.value = ''
  iconPreview.value = ''
  editorVisible.value = true
}

function openEdit(p: Program) {
  editingId.value = p.id
  editingIsGroup.value = p.isGroup
  childrenHeld.value = p.children.map((c) => ({ ...c }))
  Object.assign(form, {
    Name: p.name,
    Executable: p.executable,
    Arguments: p.arguments,
    WorkingDir: p.workingDirectory,
    IconPath: p.iconPath,
    Description: p.description,
    MultiFileMode: p.multiFileMode,
    Scopes: { ...p.scopes },
    Extensions: [...p.extensions],
    IsGroup: p.isGroup,
    Children: childrenHeld.value,
  })
  extensionsText.value = p.extensions.join(', ')
  exeChecked.value = ''
  iconPreview.value = iconData[p.id] ?? ''
  editorVisible.value = true
}

async function extractPreview() {
  const source = form.IconPath?.trim() || form.Executable?.trim()
  if (!source) {
    ElMessage.warning('请填写程序或图标路径')
    return
  }
  extracting.value = true
  try {
    iconPreview.value = await api.extractIcon(source)
  } catch (e) {
    iconPreview.value = ''
    notifyDetail('图标提取失败', e)
  } finally {
    extracting.value = false
  }
}

// 浏览选程序:自动填路径 + 自动提取图标 + 名称留空时用文件名
async function browseExe() {
  const path = await api.browseExecutable()
  if (!path) return
  form.Executable = path
  if (!form.Name.trim()) {
    const m = path.match(/[\\/]([^\\/]+)$/)
    form.Name = m ? m[1].replace(/\.exe$/i, '') : path
  }
  if (!(form.IconPath ?? '').trim()) form.IconPath = path
  await extractPreview()
}

// 浏览选图标文件
async function browseIcon() {
  const path = await api.browseIconFile()
  if (!path) return
  form.IconPath = path
  await extractPreview()
}

// 从 exe 内提取多个图标供选择
async function pickIconFromExe() {
  const source = form.IconPath || form.Executable
  if (!source) {
    ElMessage.warning('请填写程序或图标路径')
    return
  }
  extracting.value = true
  try {
    const base = source.replace(/,\d+$/, '')
    const items = (await api.extractIconSet(base)) ?? []
    if (items.length === 0) {
      ElMessage.warning('未找到图标')
      return
    }
    if (items.length === 1) {
      form.IconPath = base
      iconPreview.value = items[0]
      ElMessage.success('已选用图标')
      return
    }
    iconPicker.items = items
    iconPicker.source = base
    iconPicker.visible = true
  } catch (e) {
    notifyDetail('图标提取失败', e)
  } finally {
    extracting.value = false
  }
}

function chooseIcon(index: number) {
  form.IconPath = index === 0 ? iconPicker.source : `${iconPicker.source},${index}`
  iconPreview.value = iconPicker.items[index]
  iconPicker.visible = false
}

function parseExtensions(): string[] {
  return extensionsText.value
    .split(/[,;\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

async function checkExe() {
  const executable = form.Executable?.trim()
  if (!executable) {
    ElMessage.warning('请填写程序路径')
    return
  }
  try {
    await api.validateExecutable(executable)
    exeChecked.value = 'ok'
    ElMessage.success('程序路径有效')
  } catch (e) {
    exeChecked.value = 'bad'
    notifyDetail('路径校验失败', e)
  }
}

async function save() {
  if (saving.value) return
  const executable = form.Executable?.trim()
  if (!editingIsGroup.value && !executable) {
    ElMessage.warning('程序路径必填')
    return
  }
  // Default the menu label to the executable's file name so a forgotten
  // name never degrades into a raw path on the menu.
  if (!form.Name.trim() && executable) {
    const m = executable.match(/[\\/]([^\\/]+)$/)
    form.Name = m ? m[1].replace(/\.exe$/i, '') : executable
  }
  if (!form.Name.trim()) {
    ElMessage.warning('名称必填')
    return
  }
  if (editingIsGroup.value) {
    if (childrenHeld.value.length === 0) {
      ElMessage.warning('请添加子项')
      return
    }
    for (const c of childrenHeld.value) {
      if (!c.name.trim() || !c.executable.trim()) {
        ElMessage.warning('子项名称和路径必填')
        return
      }
    }
  }
  saving.value = true
  try {
    const payload: CreateProgramInput = {
      Name: form.Name,
      Scopes: form.Scopes,
      Extensions: parseExtensions(),
      IconPath: form.IconPath,
      Description: form.Description,
    }
    if (editingIsGroup.value) {
      payload.IsGroup = true
      payload.Children = childrenHeld.value
    } else {
      payload.Executable = executable
      payload.Arguments = form.Arguments
      payload.WorkingDir = form.WorkingDir
      payload.MultiFileMode = form.MultiFileMode
    }

    let result: import('../api').CreateResult | null
    if (editingId.value) {
      result = await api.updateProgram(editingId.value, payload as any)
    } else {
      result = await api.createProgram(payload)
    }

    editorVisible.value = false
    await refresh()

    if (result?.registrationError) {
      notifyDetail('已保存，注册未完成', `再次保存可重试。\n\n${result.registrationError}`, 'warning')
      return
    }
    ElMessage.success('已保存')
  } catch (e) {
    notifyDetail('保存失败', e)
  } finally {
    saving.value = false
  }
}

async function move(index: number, delta: number) {
  const target = index + delta
  if (target < 0 || target >= programs.value.length) return
  const ids = programs.value.map((p) => p.id)
  const moved = ids.splice(index, 1)[0]
  ids.splice(target, 0, moved)
  try {
    await api.reorderPrograms(ids)
    ElMessage.success('已调整顺序')
    await refresh()
  } catch (e) {
    notifyDetail('调整顺序失败', e)
  }
}

async function toggle(p: Program, enabled: boolean) {
  try {
    await api.toggleProgram(p.id, enabled)
    ElMessage.success(enabled ? '已启用' : '已停用')
    await refresh()
  } catch (e) {
    notifyDetail('切换菜单状态失败', e)
    await refresh()
  }
}

async function remove(p: Program) {
  try {
    await confirmMenuRemoval(p.name, props.removalHint)
  } catch { return }
  try {
    await api.deleteProgram(p.id)
    programs.value = programs.value.filter((entry) => entry.id !== p.id)
    allExtensions.value = allExtensions.value.filter((entry) => entry.packageName !== p.packageName)
    ElMessage.success('已移除')
    await refresh()
  } catch (e) {
    notifyDetail('移除失败', e)
    await refresh()
  }
}

async function testLaunch(executable: string, template: string, workingDir?: string) {
  try {
    await api.testLaunch({ Executable: executable, Template: template, WorkingDir: workingDir || undefined })
    ElMessage.success('已启动测试')
  } catch (e) {
    notifyDetail('测试启动失败', e)
  }
}

onMounted(refresh)
</script>

<template>
  <div class="cx-page">
    <PageHeader title="新版菜单" description="管理 Windows 11 右键菜单中的自定义命令和应用扩展。">
      <template #actions>
        <el-button :icon="RefreshCw" :loading="loading" @click="refresh">刷新</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">添加程序</el-button>
      </template>
    </PageHeader>

    <div v-loading="loading" class="cx-stack">
      <MenuSection title="自定义程序" :count="programs.length">
        <el-empty v-if="!loading && !programs.length" class="cx-empty" description="还没有自定义程序" :image-size="52" />
        <!-- 自有项:完整程序行(图标/开关/作用域/路径/▲▼/测试/编辑/删除) -->
        <div v-for="(p, i) in programs" :key="p.id" class="list-row">
          <img v-if="iconData[p.id]" :src="iconData[p.id]" class="item-icon" alt="" />
          <span v-else class="item-icon item-icon-fallback">{{ p.name.charAt(0) }}</span>
          <div class="item-main">
            <div class="item-title">
              <span class="item-name" :class="{ off: !p.enabled }">{{ p.name }}</span>
              <ContextXTag />
              <el-tag v-if="p.isGroup" size="small" type="info" effect="plain">子菜单 · {{ p.children.length }}</el-tag>
              <el-tag
                v-for="s in scopeOptions.filter((o) => p.scopes[o.key])"
                :key="s.key" size="small" effect="plain"
              >
                {{ s.label }}
              </el-tag>
              <el-tag v-if="p.extensions.length" size="small" type="info" effect="plain">
                {{ p.extensions.join(' ') }}
              </el-tag>
            </div>
            <div v-if="!p.isGroup" class="item-sub" :title="p.executable">
              {{ p.executable }}<template v-if="p.arguments"> · 参数 <code>{{ p.arguments }}</code></template>
            </div>
            <div v-else class="item-sub" :title="p.children.map(c => c.name).join('、')">
              {{ p.children.map(c => c.name).join('、') }}
            </div>
          </div>
          <div class="cx-row-controls">
            <div class="cx-toggle">
              <span>{{ p.enabled ? '已启用' : '已停用' }}</span>
              <el-switch :model-value="p.enabled" :aria-label="'启用 ' + p.name" @change="(value) => toggle(p, !!value)" />
            </div>
            <ProgramActions
              :can-move-up="i > 0" :can-move-down="i < programs.length - 1"
              :can-test="!p.isGroup && !p.executable.startsWith('shellex://') && !!p.executable.trim()"
              can-edit can-remove
              @move="(direction) => move(i, direction)"
              @test="testLaunch(p.executable, p.arguments, p.workingDirectory)"
              @edit="openEdit(p)" @remove="remove(p)"
            />
          </div>
        </div>

      </MenuSection>
      <MenuSection title="应用扩展" :count="externalExtensions.length" description="控制系统和其他应用的扩展显示位置。">
        <template #actions>
          <div class="cx-toggle">
            <span>显示「应用扩展」子菜单</span>
            <el-switch :model-value="submenuEnabled" aria-label="显示「应用扩展」子菜单" @change="(value) => toggleSubmenu(!!value)" />
          </div>
          <div class="cx-main-actions">
            <el-button size="small" :icon="RefreshCw" :loading="scanningAll" @click="scanAllExtensions">重新扫描</el-button>
          </div>
        </template>
        <el-empty v-if="!loading && !scanningAll && !externalExtensions.length" class="cx-empty" description="没有发现其他应用扩展" :image-size="44" />
        <div v-for="it in externalExtensions" :key="it.packageFamilyName" class="list-row">
          <span class="item-icon item-icon-fallback">{{ (extDisplayName(it) || '?').charAt(0) }}</span>
          <div class="item-main">
            <div class="item-title">
              <span class="item-name">{{ extDisplayName(it) }}</span>
              <ContextXTag v-if="it.isContextX" />
              <el-tag v-if="it.isMicrosoft" size="small" type="info" effect="plain">系统</el-tag>
              <el-tag v-if="!it.recorded" size="small" type="warning" effect="plain">默认状态</el-tag>
            </div>
            <div class="item-sub">{{ it.packageFamilyName }} · v{{ it.version }}</div>
          </div>
          <div class="cx-row-controls">
            <div class="cx-toggle">
              <span>{{ extEnabled(it) ? '主菜单' : '不在主菜单' }}</span>
              <el-switch :model-value="extEnabled(it)" :aria-label="'在主菜单显示 ' + extDisplayName(it)" @change="(value) => setExtEnabled(it, !!value)" />
            </div>
            <ProgramActions title="应用扩展仅能调整显示位置" />
          </div>
        </div>
      </MenuSection>
    </div>

    <el-dialog v-model="editorVisible" :title="editingId ? '编辑程序' : '添加程序'" width="700px" class="cx-dialog" destroy-on-close>
      <el-form label-width="110px">
        <el-form-item label="菜单名称" required>
          <el-input v-model="form.Name" placeholder="显示在右键菜单里的名字" />
        </el-form-item>
        <template v-if="editingIsGroup">
          <el-form-item label="子菜单项">
            <div class="children-edit">
              <div v-for="(c, ci) in childrenHeld" :key="ci" class="child-edit-row">
                <el-input v-model="c.name" placeholder="子项名称" :aria-label="`子项 ${ci + 1} 名称`" />
                <el-input v-model="c.executable" placeholder="程序路径或 Shell 扩展标识" class="child-exe" />
                <el-input v-model="c.arguments" placeholder="参数（可选）" :aria-label="`子项 ${ci + 1} 参数`" />
                <el-button type="danger" text :icon="Trash2" :aria-label="`删除子项 ${ci + 1}`" @click="childrenHeld.splice(ci, 1)" />
              </div>
              <el-button size="small" @click="childrenHeld.push({ name: '', executable: '', arguments: '' })">+ 添加子项</el-button>
              <div class="cx-help">Shell 扩展子项由原处理器执行。</div>
            </div>
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item label="程序路径" required>
            <div class="exe-row">
              <el-input v-model="form.Executable" placeholder="C:\...\program.exe" @blur="exeChecked = ''" />
              <el-button @click="browseExe">浏览</el-button>
              <el-button @click="checkExe">校验</el-button>
            </div>
            <div v-if="exeChecked === 'ok'" class="field-ok">✓ 路径有效</div>
            <div v-else-if="exeChecked === 'bad'" class="field-bad">✕ 路径无效</div>
          </el-form-item>
          <el-form-item label="启动参数">
            <el-input v-model="form.Arguments" placeholder='{file} {files} {folder} {filename} {directory} — 留空则追加全部选中路径' />
          </el-form-item>
          <el-form-item label="多选行为">
            <el-radio-group v-model="form.MultiFileMode">
              <el-radio v-for="m in multiFileOptions" :key="m.value" :value="m.value">{{ m.label }}</el-radio>
            </el-radio-group>
          </el-form-item>
        </template>
        <el-form-item label="显示位置">
          <el-checkbox v-model="form.Scopes!.file">文件右键</el-checkbox>
          <el-checkbox v-model="form.Scopes!.directory">文件夹右键</el-checkbox>
          <el-checkbox v-model="form.Scopes!.background">空白区域右键</el-checkbox>
        </el-form-item>
        <el-form-item label="文件类型">
          <el-input v-model="extensionsText" placeholder=".txt, .md — 留空 = 全部文件类型" />
        </el-form-item>
        <el-form-item label="工作目录" v-if="!editingIsGroup">
          <el-input v-model="form.WorkingDir" placeholder="留空 = 使用选中文件所在目录" />
        </el-form-item>
        <el-form-item label="图标">
          <div class="exe-row">
            <el-input v-model="form.IconPath" placeholder="exe/dll/ico 路径,留空 = 使用程序自身图标" />
            <el-button @click="browseIcon">浏览</el-button>
            <el-button :loading="extracting" @click="pickIconFromExe">选图标</el-button>
          </div>
          <img v-if="iconPreview" :src="iconPreview" class="icon-preview" alt="图标预览" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="iconPicker.visible" title="选择图标" width="560px" class="cx-dialog">
      <div class="icon-grid">
        <button v-for="(img, i) in iconPicker.items" :key="i" type="button" class="icon-cell" :aria-label="`选择图标 ${i + 1}`" @click="chooseIcon(i)">
          <img :src="img" alt="" />
        </button>
      </div>
    </el-dialog>

  </div>
</template>

<style scoped>
.exe-row { display: flex; gap: var(--cx-space-2); width: 100%; }
.exe-row :deep(.el-button) { margin-left: 0; min-inline-size: 70px; }
.field-ok, .field-bad { font-size: 12px; margin-top: 4px; }
.field-ok { color: var(--el-color-success); }
.field-bad { color: var(--el-color-danger); }
.icon-preview { width: 40px; height: 40px; margin-top: 8px; object-fit: contain; }
.children-edit { width: 100%; display: flex; flex-direction: column; gap: var(--cx-space-2); }
.child-edit-row { display: grid; grid-template-columns: minmax(80px, 1fr) minmax(115px, 2fr) minmax(70px, 1fr) auto; gap: 6px; }
.icon-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(60px, 1fr)); gap: var(--cx-space-2); }
.icon-cell {
  display: grid;
  place-items: center;
  padding: var(--cx-space-2);
  border: 1px solid var(--cx-stroke);
  border-radius: var(--cx-radius-control);
  background: var(--el-fill-color-blank);
  cursor: pointer;
}
.icon-cell:hover { border-color: var(--cx-accent); }
.icon-cell img { width: 36px; height: 36px; object-fit: contain; }
</style>
