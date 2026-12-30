// Typed wrappers around the generated Wails bindings. The generated modules
// are plain JS; we re-export with local interfaces so the UI has real types.

import * as bindings from '../bindings/github.com/Tsuiyields/contextx/app.js'
import { Call } from '@wailsio/runtime'

// @ts-ignore — generated models module has no .d.ts
import * as models from '../bindings/github.com/Tsuiyields/contextx/backend/models/models.js'

export interface ProgramScopes {
  file: boolean
  directory: boolean
  background: boolean
}

export interface ProgramChild {
  name: string
  executable: string
  arguments?: string
  iconPath?: string
}

export interface Program {
  id: string
  name: string
  executable: string
  arguments: string
  workingDirectory: string
  iconPath: string
  description: string
  enabled: boolean
  slotId: number
  multiFileMode: string
  sortOrder: number
  scopes: ProgramScopes
  extensions: string[]
  isGroup: boolean
  children: ProgramChild[]
  clsid: string
  packageName: string
  packageVersion: string
  classicVerb: string
  classicDisabled: boolean
  createdAt: string
  updatedAt: string
}

export interface CreateProgramInput {
  Name: string
  Executable?: string
  Arguments?: string
  WorkingDir?: string
  IconPath?: string
  Description?: string
  MultiFileMode?: string
  Scopes?: ProgramScopes
  Extensions?: string[]
  IsGroup?: boolean
  Children?: ProgramChild[]
}

export interface UpdateProgramInput {
  Name?: string
  Executable?: string
  Arguments?: string
  WorkingDir?: string
  IconPath?: string
  Description?: string
  Enabled?: boolean
  MultiFileMode?: string
  Scopes?: ProgramScopes
  Extensions?: string[]
  IsGroup?: boolean
  Children?: ProgramChild[]
}

export interface LaunchInput {
  Executable: string
  Arguments?: string[]
  Template?: string
  WorkingDir?: string
}

export interface ExtensionPreference {
  packageFamilyName: string
  enabled: boolean
}

export interface ContextMenuExtensionItem {
  packageFamilyName: string
  packageName: string
  displayName: string
  version: string
  enabled: boolean
  recorded: boolean
  isMicrosoft: boolean
  isContextX: boolean
}

export interface CreateResult {
  program: Program
  registered: boolean
  packageName: string
  registrationError?: string
}

export interface ClassicVerbInfo {
  canDelete?: boolean
  isContextX?: boolean
  removed?: boolean
  root: string
  verb: string
  subVerb?: string
  parentDisplay?: string
  display: string
  command: string
  icon: string
  extended: boolean
  subCommands?: string[]
  source: string
  disabled: boolean
}

export interface ClassicShellexInfo {
  removed?: boolean
  root: string
  handler: string
  name: string
  clsid: string
  dll: string
  blocked: boolean
}

export interface RemovedMenuItem {
  id: string
  kind: 'program' | 'verb' | 'shellex'
  name: string
  detail: string
  removedAt: string
  expiresAt: string
}

export interface RemovedMenuRetention {
  enabled: boolean
  days: number
}

export type UIStyle = 'blue' | 'graphite'

export interface StatusInfo {
  dbPath: string
  configPath: string
  revision: number
  allocatedSlots: number[]
  maxSlots: number
  programCount: number
}

export interface BackupInfo {
  path: string
  createdAt: string
  sizeBytes: number
}

export interface ShellexItem {
  display: string
  verb: string
  index: number
}

export interface ClassicMigrationEntry {
  root: string
  verb: string
  subVerb: string
  display: string
  command: string
  extended: boolean
  isChild: boolean
  isContextX: boolean
  parentDisplay?: string
}

export interface ClassicMigrationRef {
  kind: 'static' | 'shellex'
  root: string
  verb: string
  subVerb?: string
  clsid?: string
  asGroup?: boolean
  displayName?: string
  verbs?: string[]
}

export interface MigrationReport {
  imported: string[]
  duplicate: string[]
  failed: string[]
}

// Generated binding module (no types): silence the whole import.
// @ts-ignore
const app = bindings as {
  ListPrograms(): Promise<Program[]>
  GetProgram(id: string): Promise<Program | null>
  CreateProgram(input: CreateProgramInput): Promise<CreateResult | null>
  UpdateProgram(id: string, input: UpdateProgramInput): Promise<CreateResult | null>
  DeleteProgram(id: string): Promise<void>
  ToggleProgram(id: string, enabled: boolean): Promise<Program | null>
  ReorderPrograms(ids: string[]): Promise<void>
  ExportConfig(): Promise<string>
  ValidateExecutable(path: string): Promise<void>
  TestLaunch(input: LaunchInput): Promise<void>
  GetStatus(): Promise<StatusInfo>
  ExtractIcon(path: string): Promise<string>
  BrowseExecutable(): Promise<string>
  BrowseIconFile(): Promise<string>
  ExtractIconSet(path: string): Promise<string[]>
  CreateBackup(): Promise<string>
  ListBackups(): Promise<BackupInfo[]>
  RestoreBackup(path: string): Promise<number>
  ScanShellexItems(clsid: string): Promise<{ display: string; verb: string; index: number }[]>
  ScanContextMenuExtensionItems(): Promise<ContextMenuExtensionItem[]>
  OpenAppExtensionsSettings(): Promise<void>
  AddClassicVerb(root: string, verb: string, display: string, command: string, icon?: string): Promise<void>
  SetClassicVerbDisabled(root: string, verb: string, disabled: boolean): Promise<void>
  DeleteClassicVerb(root: string, verb: string): Promise<void>
  DeleteClassicVerbSystem(root: string, verb: string): Promise<void>
  SetShellexBlocked(clsid: string, blocked: boolean): Promise<void>
  UninstallContextMenuPackage(family: string): Promise<void>
  MigrateClassicVerb(root: string, verb: string, subVerbs: string[]): Promise<MigrationReport>
  MigrateShellexHandler(root: string, clsid: string, displayName: string, verbs: string[]): Promise<MigrationReport>
  DeleteShellexHandler(root: string, handler: string): Promise<void>
  GetExtensionPreferences(): Promise<ExtensionPreference[]>
  SetExtensionPreference(family: string, enabled: boolean): Promise<void>
  GetExtensionsSubmenu(): Promise<[boolean, boolean]>
  SetExtensionsSubmenu(enabled: boolean): Promise<void>
  RepairExtensionPreferences(): Promise<string[]>
  RefreshExtensionDLL(): Promise<string>
}

export const api = {
  listPrograms: () => app.ListPrograms(),
  createProgram: (input: CreateProgramInput) => app.CreateProgram(input),
  updateProgram: (id: string, input: UpdateProgramInput) => app.UpdateProgram(id, input),
  deleteProgram: (id: string) => app.DeleteProgram(id),
  toggleProgram: (id: string, enabled: boolean) => app.ToggleProgram(id, enabled),
  reorderPrograms: (ids: string[]) => app.ReorderPrograms(ids),
  exportConfig: () => app.ExportConfig(),
  validateExecutable: (path: string) => app.ValidateExecutable(path),
  testLaunch: (input: LaunchInput) => app.TestLaunch(input),
  getStatus: () => app.GetStatus(),
  extractIcon: (path: string) => app.ExtractIcon(path),
  browseExecutable: () => app.BrowseExecutable(),
  browseIconFile: () => app.BrowseIconFile(),
  extractIconSet: (path: string) => app.ExtractIconSet(path),
  createBackup: () => app.CreateBackup(),
  listBackups: () => app.ListBackups(),
  restoreBackup: (path: string) => app.RestoreBackup(path),
  scanClassicMenus: (): Promise<{ entries: ClassicMigrationEntry[]; shellex: ClassicShellexInfo[] }> =>
    Call.ByName('main.App.ScanClassicMenus'),
  migrateClassicMenus: (refs: ClassicMigrationRef[]): Promise<MigrationReport> =>
    Call.ByName('main.App.MigrateClassicMenus', refs),
  scanShellexItems: (clsid: string, root?: string): ReturnType<typeof app.ScanShellexItems> =>
    root ? Call.ByName('main.App.ScanShellexItemsForRoot', clsid, root) : app.ScanShellexItems(clsid),
  scanContextMenuExtensionItems: () => app.ScanContextMenuExtensionItems(),
  openAppExtensionsSettings: () => app.OpenAppExtensionsSettings(),
  openDeveloperSettings: (): Promise<void> => Call.ByName('main.App.OpenDeveloperSettings'),
  getDeveloperModeStatus: (): Promise<boolean> => Call.ByName('main.App.GetDeveloperModeStatus'),
  getExtensionPreferences: () => app.GetExtensionPreferences(),
  setExtensionPreference: (family: string, enabled: boolean) =>
    app.SetExtensionPreference(family, enabled),
  getExtensionsSubmenu: () => app.GetExtensionsSubmenu(),
  setExtensionsSubmenu: (enabled: boolean) => app.SetExtensionsSubmenu(enabled),
  repairExtensionPreferences: () => app.RepairExtensionPreferences(),
  refreshExtensionDLL: () => app.RefreshExtensionDLL(),
  listClassicMenuItems: (): Promise<[ClassicVerbInfo[], ClassicShellexInfo[]]> =>
    Call.ByName('main.App.ListClassicMenuItems'),
  listRemovedMenuItems: (): Promise<RemovedMenuItem[]> => Call.ByName('main.App.ListRemovedMenuItems'),
  getRemovedMenuRetention: (): Promise<RemovedMenuRetention> => Call.ByName('main.App.GetRemovedMenuRetention'),
  getUIStyle: (): Promise<UIStyle> => Call.ByName('main.App.GetUIStyle'),
  setUIStyle: (style: UIStyle): Promise<void> => Call.ByName('main.App.SetUIStyle', style),
  setRemovedMenuRetention: (retention: RemovedMenuRetention): Promise<void> =>
    Call.ByName('main.App.SetRemovedMenuRetention', retention),
  restoreRemovedMenuItem: (id: string): Promise<void> => Call.ByName('main.App.RestoreRemovedMenuItem', id),
  forgetRemovedMenuItem: (id: string): Promise<void> => Call.ByName('main.App.ForgetRemovedMenuItem', id),
  addClassicVerb: (root: string, verb: string, display: string, command: string, icon?: string) =>
    app.AddClassicVerb(root, verb, display, command, icon ?? ''),
  setClassicVerbDisabled: (root: string, verb: string, disabled: boolean) =>
    app.SetClassicVerbDisabled(root, verb, disabled),
  deleteClassicVerb: (root: string, verb: string) => app.DeleteClassicVerb(root, verb),
  removeClassicVerb: (root: string, verb: string, subVerb: string): Promise<void> =>
    Call.ByName('main.App.SetClassicVerbRemoved', root, verb, subVerb, true),
  removeClassicShellex: (clsid: string): Promise<void> =>
    Call.ByName('main.App.SetClassicShellexRemoved', clsid, true),
  deleteClassicVerbSystem: (root: string, verb: string) => app.DeleteClassicVerbSystem(root, verb),
  setShellexBlocked: (clsid: string, blocked: boolean) => app.SetShellexBlocked(clsid, blocked),
  uninstallContextMenuPackage: (family: string) => app.UninstallContextMenuPackage(family),
  migrateClassicVerb: (root: string, verb: string, subVerbs: string[]) => app.MigrateClassicVerb(root, verb, subVerbs),
  previewClassicVerbMigration: (root: string, verb: string): Promise<{ name: string; items: { verb: string; display: string }[] }> =>
    Call.ByName('main.App.PreviewClassicVerbMigration', root, verb),
  migrateShellexHandler: (root: string, clsid: string, displayName: string, verbs: string[]) =>
    app.MigrateShellexHandler(root, clsid, displayName, verbs),
  deleteShellexHandler: (root: string, handler: string) => app.DeleteShellexHandler(root, handler),
}

export const emptyInput = (): CreateProgramInput => ({
  Name: '',
  Executable: '',
  Arguments: '',
  WorkingDir: '',
  IconPath: '',
  Description: '',
  MultiFileMode: 'all',
  Scopes: { file: true, directory: true, background: true },
  Extensions: [],
})

export default models
