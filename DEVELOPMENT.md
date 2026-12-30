# ContextMenuManager

## Windows 11 原生右键菜单管理工具 — 技术方案与开发文档

**项目名称：** ContextMenuManager
**项目类型：** Windows 11 右键菜单管理工具
**开发语言：** Go、C++、JavaScript
**前端框架：** Vue 3
**桌面框架：** Wails v3
**数据库：** SQLite
**Shell 扩展：** IExplorerCommand + COM
**安装机制：** Sparse MSIX Package
**目标平台：** Windows 11 x64（第一阶段）

## 当前实现与验收边界

- 第 3–5 章描述初始槽位方案。当前自定义菜单采用每程序一个 Sparse MSIX 包；固定槽位仅用于兼容旧安装。动态包为文件、文件夹和背景分别注册处理类，仍保留同一个程序身份。旧包在重新保存并注册后使用新的清单；替换 DLL 本身不会更新已注册的清单。
- 扩展名过滤适用于新版菜单，文件多选时所有选中文件必须匹配。`all` 不再截断选择；超过 Windows 命令行长度时整次启动失败。背景命令优先从资源管理器站点获得当前目录。
- 经典菜单只同步能直接启动 EXE 的静态命令。新建键带 ContextX 归属标记，不接管旧版无标记键。手动创建的项可以删除；系统和第三方项可以从当前用户的菜单移除，再从「已移除」恢复原状态，不删除原注册。经典静态命令不等同于新版命令的参数、过滤和多选引擎。
- 备份以数据库快照为源，恢复前校验版本、程序列表和身份，恢复后重新发布配置与自有菜单注册。Windows 注册失败会单独报告，不把已提交的配置误报为未保存。
- 自动化测试不写真实菜单注册表；两个当前用户偏好集成测试需显式设置 `CONTEXTX_LIVE_REGISTRY_TEST=1`。原生一级菜单布局、Sparse MSIX 安装/更新/卸载和 Windows 11 跨版本兼容性仍需实机验收。

# 1. 项目概述

## 1.1 项目背景

Windows 11 对文件资源管理器的右键菜单进行了重新设计，采用新的 Fluent Design 风格，包括圆角、半透明背景、现代化图标和新的菜单布局。

传统右键菜单扩展通常通过注册表 `shell`、`shellex` 或 `IContextMenu` 实现，很多第三方程序只能出现在「显示更多选项」中。

本项目旨在开发一个 Windows 11 原生右键菜单管理工具，使用户可以：

1. 管理 Windows 11 现有右键菜单。
2. 添加自定义打开程序。
3. 删除或禁用不需要的菜单项。
4. 修改自定义菜单名称、图标和启动参数。
5. 配置菜单适用的文件类型。
6. 配置文件、文件夹和文件夹空白区域的菜单行为。
7. 保留 Windows 11 原生右键菜单的视觉样式。

## 1.2 核心需求

### 自定义打开功能

用户可以添加任意本地 Windows 可执行程序，并将其注册为右键菜单命令。

例如：

- Visual Studio Code
- Notepad++
- Windows Terminal
- PowerShell
- 图片查看器
- 视频播放器
- 十六进制编辑器
- 用户自定义 EXE 程序

### 菜单显示要求

本项目的目标是让每个用户配置的程序成为独立的一级菜单项，而不是统一放在「自定义打开」二级菜单中。

示意：

```
Windows 11 右键菜单
│
├── 剪切
├── 复制
├── 重命名
├── 共享
├── 删除
│
├── 打开
├── 打开方式
├── 复制文件地址
├── 压缩到
│
├── Visual Studio Code
├── Notepad++
├── Windows Terminal
├── PowerShell
├── 图片查看器
│
├── 属性
└── 显示更多选项
```

**重要技术限制：**

Windows 11 对同一应用注册的多个扩展命令可能自动归组为应用浮出菜单。微软没有提供保证多个同应用命令始终作为独立一级菜单行显示的公开 API。

因此：

- 独立命令 CLSID 是必要的命令注册设计。
- 不同 CLSID 不代表 Windows 必须独立显示。
- Phase 1 必须验证真实系统的显示效果。
- 如果独立一级菜单是不可妥协的要求，必须先验证是否存在受支持的应用身份和注册架构能够满足这一要求。
- 不得通过修改 Explorer 内部代码、注入或 Hook 来强行实现。

参考：Microsoft Windows Developer Blog — Extending the Context Menu and Share Dialog in Windows 11。

## 1.3 支持范围

| 目标                | 支持                        |
| ------------------- | --------------------------- |
| 普通文件            | 是                          |
| 多个文件同时选中    | 是                          |
| 文件夹              | 是                          |
| 文件夹空白区域      | 是                          |
| 文件类型过滤        | 是                          |
| 用户自定义 EXE      | 是                          |
| 自定义启动参数      | 是                          |
| 自定义图标          | 是                          |
| 菜单启用/禁用       | 是                          |
| 菜单排序            | 尽力支持，受 Shell 布局约束 |
| 原生菜单样式        | 是                          |
| Windows 10 旧版菜单 | 不作为主要目标              |

# 2. 技术架构

## 2.1 技术栈

| 模块       | 技术             | 说明               |
| ---------- | ---------------- | ------------------ |
| 桌面应用   | Wails v3         | Windows 桌面应用   |
| 后端       | Go               | 业务逻辑和配置管理 |
| 前端       | Vue 3            | 管理界面           |
| 前端语言   | JavaScript       | 不强制 TypeScript  |
| 包管理     | npm              | 前端依赖管理       |
| 数据库     | SQLite           | 本地配置存储       |
| Shell 扩展 | C++              | Windows 原生 COM   |
| COM 接口   | IExplorerCommand | 新版右键菜单       |
| 安装机制   | Sparse MSIX      | Package Identity   |
| 构建系统   | CMake            | C++ 项目           |
| 安装脚本   | PowerShell       | 安装、更新和卸载   |
| 版本管理   | Git              | GitHub 仓库        |

## 2.2 整体架构

```
┌─────────────────────────────────────────┐
│             Windows 11                  │
│                                         │
│          File Explorer                  │
│                                         │
│        Windows 原生右键菜单             │
└──────────────────┬──────────────────────┘
                   │
                   ▼
┌─────────────────────────────────────────┐
│          Sparse MSIX Package            │
│                                         │
│     Package Identity / COM 注册         │
│                                         │
│       windows.fileExplorerContextMenus  │
└──────────────────┬──────────────────────┘
                   │
                   ▼
┌─────────────────────────────────────────┐
│          ContextMenu.dll                │
│                                         │
│          IExplorerCommand               │
│                                         │
│  GetTitle / GetIcon / GetState           │
│  GetFlags / Invoke / EnumSubCommands     │
│                                         │
└──────────────────┬──────────────────────┘
                   │
                   ▼
┌─────────────────────────────────────────┐
│           Config Manager                │
│                                         │
│       shell.json 配置快照               │
│                                         │
│       内存缓存 / 配置热更新             │
└──────────────────▲──────────────────────┘
                   │
                   │ 配置导出
┌──────────────────┴──────────────────────┐
│             Go Backend                  │
│                                         │
│   Program Service                       │
│   Config Service                        │
│   Slot Manager                           │
│   Package Manager                        │
│                                         │
└──────────────────▲──────────────────────┘
                   │
                   ▼
┌─────────────────────────────────────────┐
│              SQLite                     │
│                                         │
│         用户自定义程序配置              │
│         菜单上下文配置                  │
│         文件类型过滤                    │
│         全局设置                        │
└─────────────────────────────────────────┘
                   ▲
                   │
┌──────────────────┴──────────────────────┐
│          Wails v3 + Vue 3               │
│                                         │
│          用户管理界面                   │
│                                         │
└─────────────────────────────────────────┘
```

## 2.3 模块职责

### Frontend

负责：

- 显示右键菜单管理列表。
- 添加自定义程序。
- 修改程序信息。
- 删除自定义程序。
- 设置图标。
- 设置文件类型。
- 设置上下文。
- 修改程序启动参数。
- 启用或禁用菜单。

### Go Backend

负责：

- SQLite 数据库操作。
- 用户程序管理。
- 程序路径验证。
- 参数模板验证。
- 槽位分配。
- JSON 配置导出。
- 配置原子更新。
- Sparse Package 安装和卸载。
- Shell 扩展状态检查。

### C++ Shell Extension

负责：

- 实现 COM 接口。
- 向 Explorer 提供菜单名称。
- 提供菜单图标。
- 判断菜单是否显示。
- 获取选中的文件和文件夹。
- 执行用户配置的程序。
- 读取本地 JSON 配置。

### Package Manager

负责：

- 生成 Package Manifest。
- 构建 MSIX。
- 证书签名。
- 注册 Sparse Package。
- 更新和卸载 Package。
- 验证 COM 注册状态。

# 3. Windows Shell 扩展设计

## 3.1 技术方案

采用：

**IExplorerCommand + COM DLL + Sparse MSIX Package**

不采用：

- 传统注册表 `shell` 静态菜单作为主要实现。
- 传统 `IContextMenu` 作为新版菜单实现。
- 自己绘制右键菜单窗口。
- Explorer 进程注入。
- 修改 Explorer 内部实现。

微软官方文档：

https://learn.microsoft.com/en-us/windows/apps/desktop/modernize/integrate-packaged-app-with-file-explorer

## 3.2 IExplorerCommand 接口

需要实现以下方法：

| 接口             | 功能          |
| ---------------- | ------------- |
| GetTitle         | 返回菜单标题  |
| GetIcon          | 返回菜单图标  |
| GetToolTip       | 返回菜单说明  |
| GetState         | 判断菜单状态  |
| GetFlags         | 返回命令标志  |
| GetCanonicalName | 返回命令 GUID |
| Invoke           | 执行命令      |
| EnumSubCommands  | 枚举子命令    |

### GetTitle

从配置缓存中读取程序名称。

```
HRESULT GetTitle(
    IShellItemArray* items,
    LPWSTR* title
);
```

要求：

- 返回正确的 UTF-16 字符串。
- 不访问数据库。
- 不执行网络操作。
- 不执行耗时操作。
- 正确处理配置不存在的情况。

### GetIcon

```
HRESULT GetIcon(
    IShellItemArray* items,
    LPWSTR* icon
);
```

支持：

- EXE 内嵌图标。
- DLL 图标资源。
- ICO 文件。
- 自定义图标路径。

### GetState

```
HRESULT GetState(
    IShellItemArray* items,
    BOOL allowSlow,
    EXPCMDSTATE* state
);
```

判断：

1. 程序是否启用。
2. EXE 是否存在。
3. 当前上下文是否允许显示。
4. 文件类型是否匹配。
5. 当前选择数量是否符合程序要求。

状态：

```
ECS_ENABLED
ECS_DISABLED
ECS_HIDDEN
```

不能在 Explorer UI 线程中进行耗时文件扫描或数据库操作。

### Invoke

```
HRESULT Invoke(
    IShellItemArray* items,
    IBindCtx* bindCtx
);
```

执行：

1. 获取选中的 Shell Item。
2. 获取文件路径。
3. 读取对应程序配置。
4. 解析启动参数。
5. 启动目标程序。
6. 返回执行结果。

### EnumSubCommands

本项目的目标是独立一级命令，因此初始版本不使用子菜单。

返回空子命令枚举器，或按照接口约定返回无子命令状态。

## 3.3 COM 类设计

核心类：

```
class ContextMenuCommand final
    : public IExplorerCommand
{
private:
    int slotId;
    ContextType contextType;

public:

    HRESULT GetTitle(
        IShellItemArray* items,
        LPWSTR* title
    );

    HRESULT GetIcon(
        IShellItemArray* items,
        LPWSTR* icon
    );

    HRESULT GetToolTip(
        IShellItemArray* items,
        LPWSTR* tooltip
    );

    HRESULT GetState(
        IShellItemArray* items,
        BOOL allowSlow,
        EXPCMDSTATE* state
    );

    HRESULT GetFlags(
        EXPCMDFLAGS* flags
    );

    HRESULT GetCanonicalName(
        GUID* guid
    );

    HRESULT Invoke(
        IShellItemArray* items,
        IBindCtx* bindCtx
    );

    HRESULT EnumSubCommands(
        IEnumExplorerCommand** commands
    );
};
```

实际实现还必须包含：

- QueryInterface。
- AddRef。
- Release。
- COM Class Factory。
- DllGetClassObject。
- DllCanUnloadNow。
- COM 生命周期管理。

## 3.4 COM 注册策略

采用预注册命令槽位机制。

初始版本预留 32 个程序槽位。

```
Slot 001
Slot 002
Slot 003
...
Slot 032
```

每个槽位拥有固定 CLSID。

Manifest 中提前注册这些命令。

用户添加程序时：

1. Go Backend 分配空闲槽位。
2. 写入 SQLite。
3. 更新 JSON 配置。
4. C++ DLL 读取对应槽位。
5. 命令获得对应标题和图标。

删除时：

1. 清除对应程序配置。
2. 释放槽位。
3. 不修改 Package Manifest。

### 三种上下文

采用相同命令 CLSID 对应多个 ItemType 注册，避免无必要地创建重复 COM 类。

| 上下文         | ItemType               |
| -------------- | ---------------------- |
| 文件           | `*`                    |
| 文件夹         | `Directory`            |
| 文件夹空白区域 | `Directory\Background` |

一个命令可以同时注册到多个上下文。

需要注意：一个 CLSID 对应多个 ItemType 并不代表会产生多个菜单项，它表示同一个命令在不同目标上下文中可用。

### 关于独立一级菜单的约束

同一个应用的多个菜单命令可能被 Windows 11 自动归组。

因此，32 个槽位仅解决命令注册和动态配置问题，不解决 Windows 的菜单分组策略。

第一阶段必须使用真实 Windows 11 环境验证：

- 两个命令是否独立显示。
- 多个命令是否自动归组。
- 不同文件类型下的行为。
- 文件夹和背景菜单是否一致。

如果不能满足独立一级菜单要求，必须重新评估产品方案，不能将未经支持的注册表技巧作为正式实现。

# 4. Sparse MSIX Package

## 4.1 设计目标

通过 Sparse Package 为普通 Win32 应用提供 Package Identity，使 Shell 能够识别应用身份并加载 COM 扩展。

主程序仍然是普通 Go + Wails 桌面程序。

不需要将整个应用改写为 UWP。

## 4.2 Manifest 命名空间

基础命名空间：

```
xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"

xmlns:com="http://schemas.microsoft.com/appx/manifest/com/windows10"

xmlns:desktop4="http://schemas.microsoft.com/appx/manifest/desktop/windows10/4"

xmlns:desktop5="http://schemas.microsoft.com/appx/manifest/desktop/windows10/5"

xmlns:uap10="http://schemas.microsoft.com/appx/manifest/uap/windows10/10"

xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities"
```

## 4.3 Package Identity

```
<Identity
    Name="YourCompany.ContextMenuManager"
    Publisher="CN=YourCompany"
    Version="1.0.0.0"
    ProcessorArchitecture="x64" />
```

要求：

- Package Name 固定。
- Publisher 与签名证书匹配。
- 更新时保持 Identity 一致。
- 版本号递增。
- x64 和 ARM64 构建分别管理。

## 4.4 COM Server 注册

示意：

```
<com:Extension Category="windows.comServer">
    <com:ComServer>
        <com:SurrogateServer
            DisplayName="ContextMenuManager">

            <com:Class
                Id="{YOUR-CLSID}"
                Path="ContextMenu.dll"
                ThreadingModel="STA" />

        </com:SurrogateServer>
    </com:ComServer>
</com:Extension>
```

真实 Manifest 必须为每个预注册 CLSID 生成对应的 Class 声明。

## 4.5 文件菜单注册

```
<desktop4:Extension
    Category="windows.fileExplorerContextMenus">

    <desktop4:FileExplorerContextMenus>

        <desktop5:ItemType Type="*">

            <desktop5:Verb
                Id="CustomProgram001"
                Clsid="{YOUR-CLSID}" />

        </desktop5:ItemType>

    </desktop4:FileExplorerContextMenus>

</desktop4:Extension>
```

## 4.6 文件夹菜单注册

```
<desktop4:Extension
    Category="windows.fileExplorerContextMenus">

    <desktop4:FileExplorerContextMenus>

        <desktop5:ItemType Type="Directory">

            <desktop5:Verb
                Id="CustomProgram001Directory"
                Clsid="{YOUR-CLSID}" />

        </desktop5:ItemType>

    </desktop4:FileExplorerContextMenus>

</desktop4:Extension>
```

## 4.7 文件夹背景注册

```
<desktop4:Extension
    Category="windows.fileExplorerContextMenus">

    <desktop4:FileExplorerContextMenus>

        <desktop5:ItemType Type="Directory\Background">

            <desktop5:Verb
                Id="CustomProgram001Background"
                Clsid="{YOUR-CLSID}" />

        </desktop5:ItemType>

    </desktop4:FileExplorerContextMenus>

</desktop4:Extension>
```

上述三个示例用于说明注册结构，最终应合并到同一个 Manifest 的 Extensions 中。

## 4.8 Sparse Package 注意事项

必须正确配置：

- Package Identity。
- External Content。
- 外部安装位置。
- `runFullTrust` 等必要能力。
- COM Server。
- File Explorer Context Menu Extension。
- 签名证书。
- Package 注册参数。

不要直接复制局部 XML 后认为可以构建成功。

最终 Manifest 必须通过 Windows SDK 的 MakeAppx 和系统部署校验。

# 5. 数据库设计

数据库使用 SQLite。

数据库文件：

```
%LOCALAPPDATA%\ContextMenuManager\data\context.db
```

## 5.1 context_programs

保存用户自定义程序。

```
CREATE TABLE context_programs (
    id TEXT PRIMARY KEY,

    name TEXT NOT NULL,

    executable TEXT NOT NULL,

    arguments TEXT DEFAULT '',

    working_directory TEXT DEFAULT '',

    icon_path TEXT DEFAULT '',

    description TEXT DEFAULT '',

    enabled INTEGER NOT NULL DEFAULT 1,

    slot_id INTEGER UNIQUE,

    multi_file_mode TEXT NOT NULL DEFAULT 'all',

    sort_order INTEGER NOT NULL DEFAULT 0,

    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
```

## 5.2 context_program_scopes

保存上下文配置。

```
CREATE TABLE context_program_scopes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,

    program_id TEXT NOT NULL,

    scope_type TEXT NOT NULL,

    enabled INTEGER NOT NULL DEFAULT 1,

    FOREIGN KEY(program_id)
        REFERENCES context_programs(id)
        ON DELETE CASCADE,

    UNIQUE(program_id, scope_type)
);
```

`scope_type`：

```
file
directory
background
```

## 5.3 context_program_extensions

保存文件扩展名过滤。

```
CREATE TABLE context_program_extensions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,

    program_id TEXT NOT NULL,

    extension TEXT NOT NULL,

    FOREIGN KEY(program_id)
        REFERENCES context_programs(id)
        ON DELETE CASCADE,

    UNIQUE(program_id, extension)
);
```

## 5.4 context_settings

全局设置。

```
CREATE TABLE context_settings (
    key TEXT PRIMARY KEY,

    value TEXT NOT NULL
);
```

## 5.5 context_slot_registry

记录槽位状态。

```
CREATE TABLE context_slot_registry (
    slot_id INTEGER PRIMARY KEY,

    program_id TEXT UNIQUE,

    allocated INTEGER NOT NULL DEFAULT 0,

    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    FOREIGN KEY(program_id)
        REFERENCES context_programs(id)
        ON DELETE SET NULL
);
```

## 5.6 初始化数据

```
INSERT INTO context_settings(key, value)
VALUES
    ('max_slots', '32'),
    ('enable_file_menu', 'true'),
    ('enable_directory_menu', 'true'),
    ('enable_background_menu', 'true');
```

# 6. JSON 配置协议

## 6.1 配置文件路径

```
%LOCALAPPDATA%\ContextMenuManager\config\shell.json
```

## 6.2 配置示例

```
{
  "version": 1,
  "revision": 1,
  "programs": [
    {
      "slot_id": 1,
      "id": "vscode",
      "name": "Visual Studio Code",
      "executable": "D:\\Apps\\VSCode\\Code.exe",
      "arguments": "{file}",
      "working_directory": "",
      "icon_path": "D:\\Apps\\VSCode\\Code.exe",
      "enabled": true,
      "multi_file_mode": "all",
      "scopes": {
        "file": true,
        "directory": true,
        "background": true
      },
      "extensions": {
        "match_all": false,
        "items": [
          ".txt",
          ".json",
          ".js",
          ".go"
        ]
      }
    }
  ]
}
```

## 6.3 配置同步流程

```
用户修改配置
      |
      v
Go Backend
      |
      v
SQLite 事务提交
      |
      v
生成 shell.json.tmp
      |
      v
JSON Schema 校验
      |
      v
原子替换 shell.json
      |
      v
更新 revision
      |
      v
COM DLL 刷新配置缓存
```

配置文件要求：

- 使用 UTF-8。
- 保证 JSON 结构有效。
- 使用原子替换。
- 保留上一个有效版本。
- 配置读取失败时安全隐藏命令。
- 不允许无效配置导致 Explorer 崩溃。

C++ DLL 不直接操作 SQLite。

# 7. 程序启动引擎

## 7.1 参数模板

支持：

| 参数          | 说明         |
| ------------- | ------------ |
| `{file}`      | 第一个文件   |
| `{files}`     | 全部选中文件 |
| `{folder}`    | 当前文件夹   |
| `{selection}` | 所有选中对象 |
| `{filename}`  | 文件名       |
| `{directory}` | 文件所在目录 |

示例：

Visual Studio Code：

```
Code.exe "{file}"
```

Notepad++：

```
notepad++.exe "{file}"
```

Windows Terminal：

```
wt.exe -d "{folder}"
```

## 7.2 多文件处理

支持三种策略：

```
all
first
disabled
```

含义：

- all：将所有选中对象传递给程序。
- first：只传递第一个对象。
- disabled：多选时隐藏或禁用菜单。

## 7.3 空白区域处理

`Directory\Background` 对应当前文件夹的背景区域。

执行时必须获取当前目录，而不是尝试获取不存在的选中文件。

例如：

```
当前目录：

D:\Projects\Demo

启动：

wt.exe -d "D:\Projects\Demo"
```

## 7.4 进程启动

优先使用：

```
ShellExecuteExW(...)
```

对于需要更精细控制的场景使用：

```
CreateProcessW(...)
```

要求：

- 正确处理 UTF-16。
- 正确转义命令行参数。
- 正确处理路径中的空格。
- 防止参数注入。
- 检查 EXE 是否存在。
- 不默认以管理员权限运行。
- 不通过拼接未经校验的命令字符串启动程序。

# 8. 前端功能设计

## 8.1 页面规划

```
Dashboard
    ├── 系统菜单概览
    ├── 自定义菜单数量
    └── Shell 扩展状态

Programs
    ├── 自定义程序列表
    ├── 添加程序
    ├── 编辑程序
    ├── 删除程序
    ├── 启用/禁用
    └── 排序

ProgramEditor
    ├── 基本信息
    ├── EXE 路径
    ├── 图标
    ├── 参数模板
    ├── 工作目录
    ├── 文件类型
    ├── 文件右键
    ├── 文件夹右键
    └── 空白区域右键

Settings
    ├── Shell 扩展状态
    ├── 槽位管理
    ├── 配置备份
    ├── 配置恢复
    ├── 安装/卸载
    └── 系统兼容性

About
    ├── 版本信息
    ├── 开源许可
    └── 项目地址
```

## 8.2 添加程序界面

必须支持：

1. 手动输入 EXE 路径。
2. 浏览文件选择 EXE。
3. 自动获取程序名称。
4. 自动提取程序图标。
5. 手动修改菜单名称。
6. 自定义启动参数。
7. 自定义工作目录。
8. 配置文件类型。
9. 配置三个上下文。
10. 测试程序启动。

## 8.3 菜单预览

管理工具可以展示用户配置的菜单预览。

需要明确：

预览仅用于显示配置效果，不代表 Windows Explorer 最终实际布局。实际菜单由 Windows Shell 决定。

# 9. Go Backend API

Wails 采用 Go 方法绑定，不需要为了本地桌面应用强行增加 HTTP 服务。

建议服务接口：

## ProgramService

```
type ProgramService struct{}

func (s *ProgramService) ListPrograms() ([]Program, error)

func (s *ProgramService) GetProgram(id string) (*Program, error)

func (s *ProgramService) CreateProgram(input CreateProgramInput) error

func (s *ProgramService) UpdateProgram(id string, input UpdateProgramInput) error

func (s *ProgramService) DeleteProgram(id string) error

func (s *ProgramService) ToggleProgram(id string, enabled bool) error

func (s *ProgramService) ReorderPrograms(ids []string) error
```

## ConfigService

```
type ConfigService struct{}

func (s *ConfigService) ExportConfig() error

func (s *ConfigService) ImportConfig(path string) error

func (s *ConfigService) ValidateConfig() error

func (s *ConfigService) GetConfigRevision() (int64, error)
```

## SlotService

```
type SlotService struct{}

func (s *SlotService) GetAvailableSlots() ([]int, error)

func (s *SlotService) AllocateSlot(programID string) (int, error)

func (s *SlotService) ReleaseSlot(programID string) error
```

## ShellService

```
type ShellService struct{}

func (s *ShellService) GetShellStatus() (ShellStatus, error)

func (s *ShellService) Install() error

func (s *ShellService) Uninstall() error

func (s *ShellService) RestartExplorer() error

func (s *ShellService) ValidateRegistration() error
```

## LauncherService

```
type LauncherService struct{}

func (s *LauncherService) ValidateExecutable(path string) error

func (s *LauncherService) ExtractIcon(path string) (string, error)

func (s *LauncherService) TestLaunch(input LaunchInput) error
```

所有服务需要进行输入校验，并返回结构化错误信息。

# 10. 项目目录结构

```
ContextMenuManager/
│
├── README.md
├── LICENSE
├── .gitignore
│
├── frontend/
│   ├── package.json
│   ├── vite.config.js
│   └── src/
│       ├── components/
│       │   ├── ProgramCard.vue
│       │   ├── ProgramEditor.vue
│       │   ├── IconPicker.vue
│       │   ├── ScopeSelector.vue
│       │   └── ExtensionStatus.vue
│       │
│       ├── views/
│       │   ├── Dashboard.vue
│       │   ├── Programs.vue
│       │   ├── Settings.vue
│       │   └── About.vue
│       │
│       ├── stores/
│       │   └── programs.js
│       │
│       ├── api/
│       │   └── contextMenu.js
│       │
│       └── App.vue
│
├── backend/
│   ├── app.go
│   │
│   ├── internal/
│   │   ├── database/
│   │   │   ├── sqlite.go
│   │   │   └── migrations.go
│   │   │
│   │   ├── models/
│   │   │   └── program.go
│   │   │
│   │   ├── services/
│   │   │   ├── program_service.go
│   │   │   ├── config_service.go
│   │   │   ├── slot_service.go
│   │   │   ├── shell_service.go
│   │   │   └── launcher_service.go
│   │   │
│   │   └── shell/
│   │       ├── installer.go
│   │       ├── manifest.go
│   │       └── registrar.go
│   │
│   └── migrations/
│       └── 001_init.sql
│
├── shell-extension/
│   ├── CMakeLists.txt
│   │
│   ├── include/
│   │   ├── command_handler.h
│   │   ├── class_factory.h
│   │   ├── config_manager.h
│   │   ├── shell_item_helper.h
│   │   ├── process_launcher.h
│   │   └── types.h
│   │
│   ├── src/
│   │   ├── dllmain.cpp
│   │   ├── dll_exports.cpp
│   │   ├── command_handler.cpp
│   │   ├── class_factory.cpp
│   │   ├── config_manager.cpp
│   │   ├── shell_item_helper.cpp
│   │   └── process_launcher.cpp
│   │
│   └── tests/
│       ├── test_config.cpp
│       ├── test_launcher.cpp
│       └── test_shell_items.cpp
│
├── package/
│   ├── manifest/
│   │   ├── Package.appxmanifest
│   │   └── manifest_generator.go
│   │
│   ├── assets/
│   │
│   └── scripts/
│       ├── build.ps1
│       ├── sign.ps1
│       ├── install.ps1
│       ├── uninstall.ps1
│       └── update.ps1
│
├── shared/
│   ├── schemas/
│   │   └── shell-config.schema.json
│   │
│   └── constants/
│       └── command_slots.json
│
├── docs/
│   ├── ARCHITECTURE.md
│   ├── DATABASE.md
│   ├── SHELL_EXTENSION.md
│   ├── PACKAGE.md
│   ├── DEVELOPMENT.md
│   └── TESTING.md
│
└── scripts/
    ├── dev.ps1
    └── build-all.ps1
```

# 11. 开发环境准备

## 11.1 Windows 环境

推荐：

- Windows 11 x64。
- Visual Studio 2022。
- Desktop development with C++。
- Windows 11 SDK。
- CMake。
- Go。
- Node.js LTS。
- npm。
- Git。
- PowerShell 7。

## 11.2 Visual Studio 组件

安装：

- MSVC C++ x64/x86 Build Tools。
- Windows 11 SDK。
- C++ CMake tools。
- C++ ATL（如果采用 ATL 辅助实现 COM）。

ATL 不是强制依赖，可以选择纯 Win32 COM 实现。

## 11.3 验证开发环境

```
go version

node --version

npm --version

git --version

cmake --version

cl
```

确认 Windows SDK 和 MakeAppx：

```
Get-Command makeappx.exe -ErrorAction SilentlyContinue

Get-Command signtool.exe -ErrorAction SilentlyContinue
```

# 12. 分阶段开发计划

## Phase 1：C++ Shell 扩展技术验证

**目标：验证新版 Windows 11 右键菜单扩展机制。**

任务：

- 创建 Visual Studio C++ DLL 工程。
- 配置 Windows SDK。
- 实现最小 COM 类。
- 实现 IExplorerCommand。
- 实现 DllGetClassObject。
- 实现 COM Class Factory。
- 创建最小 Sparse Package。
- 注册 COM 类。
- 注册一个文件右键命令。
- 验证新版右键菜单显示。
- 验证命令点击执行。

交付物：

```
ContextMenu.dll
Package.appxmanifest
TestCommand.exe
install.ps1
uninstall.ps1
```

验收条件：

- 不使用传统「显示更多选项」。
- 测试命令出现在 Windows 11 新版菜单。
- 点击命令能够正常执行。
- Explorer 没有崩溃。
- 能够正常卸载。

## Phase 2：三种上下文支持

任务：

- 文件上下文。
- 文件夹上下文。
- 文件夹空白区域上下文。
- 获取文件路径。
- 获取文件夹路径。
- 获取当前目录。
- 测试多文件选择。
- 测试不同文件类型。

交付物：

完整 Shell 上下文获取模块。

## Phase 3：多命令和槽位管理

任务：

- 设计 CLSID。
- 实现 Class Factory。
- 预注册命令槽位。
- 实现槽位分配。
- 实现动态标题。
- 实现动态图标。
- 实现启用/禁用。
- 测试 Windows 菜单分组行为。
- 验证独立一级菜单要求是否可实现。

交付物：

多命令 Shell 扩展原型。

## Phase 4：Go 配置管理

任务：

- 创建 Go Backend。
- 集成 SQLite。
- 创建数据库表。
- 实现程序 CRUD。
- 实现槽位管理。
- 实现 JSON 导出。
- 实现 JSON Schema 校验。
- 实现原子更新。
- 实现配置版本控制。

交付物：

完整本地配置管理模块。

## Phase 5：程序启动引擎

任务：

- 获取 Shell Item。
- 获取选中文件。
- 获取选中文件夹。
- 获取空白区域目录。
- 实现参数模板。
- 实现多文件传递。
- 实现路径校验。
- 实现 ShellExecuteEx。
- 实现异常处理。

交付物：

自定义程序启动引擎。

## Phase 6：Wails + Vue 管理界面

任务：

- 创建 Wails v3 项目。
- 创建 Vue 3 前端。
- 创建 Dashboard。
- 创建程序列表。
- 创建程序添加界面。
- 创建程序编辑界面。
- 创建图标提取功能。
- 创建文件类型过滤。
- 创建上下文配置。
- 创建 Shell 状态页面。
- 实现配置备份和恢复。

交付物：

完整桌面管理程序。

## Phase 7：安装、升级与卸载

任务：

- 自动生成 Manifest。
- 构建 MSIX。
- 证书签名。
- 注册 Sparse Package。
- 验证 Package Identity。
- 验证 COM 注册。
- 实现升级。
- 实现卸载。
- 实现配置保留。
- 实现 Explorer 刷新提示。

交付物：

正式安装包。

## Phase 8：测试和发布

任务：

- 文件测试。
- 文件夹测试。
- 空白区域测试。
- 多文件测试。
- 多程序测试。
- 图标测试。
- 参数测试。
- 中文路径测试。
- 特殊字符路径测试。
- Explorer 重启测试。
- 系统重启测试。
- 配置损坏恢复测试。
- 卸载残留检查。
- 安装升级测试。

交付物：

ContextMenuManager v1.0。

# 13. 测试方案

## 13.1 功能测试

| 测试项         | 预期结果           |
| -------------- | ------------------ |
| 右键 TXT 文件  | 显示适用程序       |
| 右键 JSON 文件 | 显示适用程序       |
| 右键 EXE 文件  | 根据过滤规则显示   |
| 右键文件夹     | 显示文件夹适用程序 |
| 右键空白区域   | 显示背景适用程序   |
| 多文件选择     | 按多文件策略处理   |
| 删除程序       | 对应菜单消失       |
| 禁用程序       | 对应菜单消失       |
| 修改程序名称   | 菜单标题更新       |
| 修改图标       | 菜单图标更新       |
| 修改参数       | 启动参数更新       |
| EXE 不存在     | 隐藏或禁用菜单     |

## 13.2 稳定性测试

重点检查：

- Explorer 是否崩溃。
- COM 对象是否正确释放。
- 配置并发读取是否安全。
- 配置更新时是否出现文件读取冲突。
- 程序启动是否阻塞菜单。
- 异常路径是否导致访问违规。
- DLL 是否存在内存泄漏。

## 13.3 兼容性测试

第一阶段：

```
Windows 11 x64
```

后续：

```
Windows 11 ARM64
```

不同 Windows 11 构建版本需要单独验证 Manifest 部署和 Shell 行为。

# 14. 安全设计

1. 不允许 Shell DLL 执行未经验证的配置。
2. 不允许直接执行任意用户输入的命令字符串。
3. 对 EXE 路径进行验证。
4. 对参数模板进行严格解析。
5. 不默认以管理员身份启动程序。
6. 不在 Explorer UI 线程访问网络。
7. 不在 Explorer UI 线程访问 SQLite。
8. 不进行 Explorer 注入。
9. 不修改系统关键注册表。
10. 不删除其他软件注册的菜单项。
11. 不在卸载时误删用户文件。
12. 不使用不可信的图标路径执行代码。

对于配置文件，建议加入版本号和校验机制。

# 15. GitHub 项目管理

建议仓库名称：

```
ContextMenuManager
```

仓库描述：

```
A native Windows 11 context menu manager built with Go, Wails, Vue 3 and C++ COM Shell Extensions.
```

建议分支：

```
main
develop
feature/shell-extension
feature/package-manager
feature/backend
feature/frontend
```

提交规范：

```
feat: add IExplorerCommand implementation

feat: add sparse package registration

feat: add custom program management

feat: add JSON configuration exporter

feat: add program launcher

fix: resolve shell item path handling

fix: improve COM object lifetime management

docs: update architecture documentation

test: add shell extension integration tests
```

# 16. 项目开发优先级

| 优先级 | 模块                   | 重要性 |
| ------ | ---------------------- | ------ |
| P0     | IExplorerCommand       | 必须   |
| P0     | Sparse Package         | 必须   |
| P0     | 新版菜单验证           | 必须   |
| P0     | 独立一级菜单可行性验证 | 必须   |
| P1     | 三种上下文支持         | 必须   |
| P1     | COM 多命令注册         | 必须   |
| P1     | 程序启动引擎           | 必须   |
| P1     | Go 配置管理            | 必须   |
| P2     | Vue 管理界面           | 必须   |
| P2     | 图标管理               | 必须   |
| P2     | 文件类型过滤           | 必须   |
| P3     | 菜单排序               | 增强   |
| P3     | 配置备份恢复           | 增强   |
| P3     | ARM64 支持             | 后续   |

# 17. 第一阶段开发任务清单

第一阶段不要开发完整桌面管理程序。

先完成最小可验证工程：

```
ContextMenuManager/
│
├── shell-extension/
│   ├── CMakeLists.txt
│   ├── include/
│   │   ├── command_handler.h
│   │   └── class_factory.h
│   └── src/
│       ├── dllmain.cpp
│       ├── dll_exports.cpp
│       ├── command_handler.cpp
│       └── class_factory.cpp
│
├── package/
│   ├── Package.appxmanifest
│   └── scripts/
│       ├── build.ps1
│       ├── install.ps1
│       └── uninstall.ps1
│
└── README.md
```

第一阶段只实现：

```
右键文件
    |
    v
Windows 11 原生菜单
    |
    v
Test Command
    |
    v
点击
    |
    v
启动测试程序
```

随后增加文件夹和文件夹空白区域支持。

**第一阶段验收成功后，才开始开发动态命令槽位、Go Backend 和 Vue 管理界面。**

# 18. 官方技术参考

| 文档                                 | 地址                                                         |
| ------------------------------------ | ------------------------------------------------------------ |
| File Explorer Context Menu Extension | https://learn.microsoft.com/en-us/windows/apps/desktop/modernize/integrate-packaged-app-with-file-explorer |
| IExplorerCommand                     | https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/nn-shobjidl_core-iexplorercommand |
| FileExplorerContextMenus             | https://learn.microsoft.com/en-us/uwp/schemas/appxpackage/uapmanifestschema/element-desktop4-fileexplorercontextmenus |
| desktop5:ItemType                    | https://learn.microsoft.com/en-us/uwp/schemas/appxpackage/uapmanifestschema/element-desktop5-itemtype |
| Desktop App Packaging Extensions     | https://learn.microsoft.com/en-us/windows/apps/desktop/modernize/desktop-to-uwp-extensions |
| Windows 11 Context Menu Design       | https://blogs.windows.com/windowsdeveloper/2021/07/19/extending-the-context-menu-and-share-dialog-in-windows-11/ |
| Wails                                | https://wails.io/                                            |
| Go                                   | https://go.dev/                                              |
| Vue 3                                | https://vuejs.org/                                           |
| SQLite                               | https://www.sqlite.org/docs.html                             |

# 19. 最终项目目标

ContextMenuManager 最终应该成为一个完整的 Windows 11 右键菜单管理工具：

- 使用 Windows 11 原生右键菜单外观。
- 支持管理现有右键菜单。
- 支持用户添加自定义 EXE。
- 支持文件、文件夹和文件夹空白区域。
- 支持自定义图标。
- 支持启动参数。
- 支持文件类型过滤。
- 支持启用、禁用和删除。
- 支持配置备份和恢复。
- 支持完整安装、升级和卸载。
- 不依赖在线服务。
- 不需要传统服务器。
- 所有配置在本地保存。

**核心开发原则：先验证 Windows Shell 的原生扩展能力，再开发管理系统。不要先开发 UI，最后才发现 Windows 11 的菜单分组策略无法满足产品要求。**


## 发布

提交源码和锁文件，不提交 `dist/` 里的 ZIP。先把 [Windows Release 工作流](./.github/workflows/release.yml) 推送到仓库；在 **Actions → Windows release → Run workflow** 中留空 `release_tag`，就只构建和保存产物，不会创建 Release。

正式发版时，将 `build/windows/info.json` 的版本与发布标签对齐，例如版本 `1.0.0` 对应标签 `v1.0.0`。在包含工作流的发布提交上打标签并推送。工作流会从标签检出源码，在 Windows x64 上构建与测试，把 ZIP 和 `.sha256` 上传到 Release 草稿，然后由维护者检查并发布。已存在的 Release 不会被覆盖。

为已有标签补建草稿时，从包含新版工作流的分支手动运行并填写 `release_tag`（例如 `v1.0.0`）。工作流会构建标签指向的源码，不需要移动标签。若 Release 已存在但缺少 Windows 包，请从运行的 **Artifacts → windows-release** 下载并手动添加附件。

> 重新运行旧任务仍会使用原来的工作流；修改工作流后，请发起一次新的运行。
