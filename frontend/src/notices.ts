import { h } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { MigrationReport } from './api'

export function showNoticeDetail(title: string, text: string) {
  void ElMessageBox.alert(h('div', { class: 'cx-notice-detail' }, text), title, {
    confirmButtonText: '关闭',
  }).catch(() => {})
}

export function notifyDetail(title: string, detail: unknown, type: 'error' | 'warning' | 'success' = 'error') {
  const text = detail == null ? '' : String(detail).trim()
  if (!text) {
    ElMessage({ message: title, type })
    return
  }
  ElMessage({
    type,
    duration: 8000,
    showClose: true,
    message: () => h('span', { class: 'cx-notice' }, [
      title,
      h('button', {
        type: 'button',
        class: 'cx-notice-link',
        onClick: () => showNoticeDetail(title, text),
      }, '详情'),
    ]),
  })
}

export function notifyMigration(report: MigrationReport) {
  const imported = report.imported?.length ?? 0
  const duplicate = report.duplicate?.length ?? 0
  const failed = report.failed ?? []
  const counts: string[] = []
  if (imported) counts.push(`已迁移 ${imported} 项`)
  if (duplicate) counts.push(`重复 ${duplicate} 项`)
  if (failed.length) counts.push(`失败 ${failed.length} 项`)
  const summary = counts.join(' · ') || '未迁移任何项目'
  if (failed.length) notifyDetail(summary, failed.join('\n'), 'warning')
  else if (imported) ElMessage.success(summary)
  else ElMessage.info(summary)
}

export function confirmMenuRemoval(name: string, hint: string) {
  return ElMessageBox.confirm(`移除「${name}」？${hint}`, '移除菜单项', {
    type: 'warning',
    confirmButtonText: '移除',
    cancelButtonText: '取消',
    confirmButtonClass: 'el-button--danger',
  })
}
