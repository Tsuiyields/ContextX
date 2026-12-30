# ContextX

ContextX 是一款 Windows 11 右键菜单管理工具。它能管理新版右键菜单，也能管理通过 **Shift + 右键** 或「显示更多选项」打开的经典菜单。

## 下载与使用

从 [GitHub Releases](https://github.com/Tsuiyields/ContextX/releases) 下载 `ContextX-<版本>-windows-x64.zip`，完整解压后运行 `ContextX.exe`。请保留同目录的 `MenuEnum.exe` 和 `layout/`，不要只复制主程序。

- 运行环境：Windows 11 x64 和 Microsoft Edge WebView2 Runtime。
- 添加、迁移或恢复需要注册的新版菜单项时，Windows 可能显示管理员授权提示。当前 ZIP 使用未签名的松散扩展包，不需要预先安装旧槽位包。

**遇到 `0x80073CFF` 时**：在 ContextX 的「设置 → 应用扩展」查看开发人员模式状态。若未开启，点「去开启」直达 Windows 的开发人员模式设置，在那里开启开关。切回 ContextX 时状态会更新。然后对刚保存的菜单项点「编辑 → 保存」重试注册，不用重新添加。若开关由组织管理，请联系管理员。

## 功能

- **新版菜单**：添加和编辑自定义命令，设置文件类型、作用位置、参数与子菜单，并管理应用扩展的显示位置。
- **经典菜单**：启停或移除静态命令和 Shell 扩展；支持逐项和批量迁移，可选子项，并可保留分组或拆成独立项。迁移保留原菜单。
- **已移除**：恢复新版自定义项和经典菜单项。默认保留 14 天，可在设置中调整，或关闭恢复记录。也可立即清除单条记录。
- **备份与恢复**：备份自定义程序配置；恢复备份会替换当前程序配置。
- **界面配色**：默认经典蓝，也可在「设置 → 外观」切换为石墨橙。选择会自动保存。

应用的数据库和菜单配置保存在当前用户的 `%LOCALAPPDATA%\ContextX`，不在程序目录内。

## 从源码构建

需要 Windows 11 x64、Go 1.26+、Node.js 22.12+ 与 npm、Visual Studio 的「使用 C++ 的桌面开发」工作负载（含 CMake 和 Windows SDK），以及与项目一致的 Wails v3 CLI：

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
powershell -NoProfile -ExecutionPolicy Bypass -File .\package\scripts\build-release.ps1
```

确保 `wails3` 位于 `PATH`。ContextX 仅支持 Windows；完整发布包面向 Windows x64。构建脚本会生成 `dist/ContextX-<版本>-windows-x64.zip`，不会安装或注册系统扩展。

版本由 Git 标签驱动。推送 `vX.Y.Z` 标签时，发布工作流用该版本生成 ZIP 名、EXE 文件及产品版本和 Windows 清单，不需要改版本模板。无标签的本地构建使用 `0.0.0`，平时使用当前提交可达的最新正式标签；也可以用 `-Version X.Y.Z` 显式指定本地构建版本。

运行测试（先构建前端，因为 Go 会嵌入前端产物）：

```powershell
npm.cmd --prefix frontend ci
npm.cmd --prefix frontend run build
go test -mod=readonly ./...
```

修改 Go 对前端公开的接口后，在前端已构建的情况下运行 `wails3 generate bindings` 更新 JavaScript 绑定。

## 开源许可

ContextX 自有代码和文档采用 [MIT 许可](./LICENSE)。第三方内容仍按各自的许可分发，例如 [Wails](./licenses/Wails-MIT.txt)。
