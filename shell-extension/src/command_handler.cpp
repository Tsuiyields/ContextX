#include "command_handler.h"

#include "arg_template.h"
#include "config_manager.h"
#include "module_state.h"
#include "shell_item_helper.h"
#include "shellex_proxy.h"
#include "slots.h"
#include "subcommands.h"

#include <shellapi.h>
#include <shlwapi.h>
#include <shlobj.h>

#include <string>
#include <vector>

namespace {
bool TargetAvailable(const std::wstring& exe) {
    return IsShellexExecutable(exe) || shell_item_helper::ExecutableExists(exe);
}

bool HiddenForMultiSelect(const config_manager::ProgramConfig& cfg, IShellItemArray* items) {
    if (cfg.multi_file_mode != L"disabled" || !items) return false;
    DWORD count = 0;
    return FAILED(items->GetCount(&count)) || count > 1;
}

enum Scope { File = 1, Directory, Background };

int SelectionScope(IShellItemArray* items) {
    DWORD count = 0;
    if (!items) return Background;
    if (FAILED(items->GetCount(&count))) return 0;
    if (count == 0) return Background;
    for (DWORD i = 0; i < count; ++i) {
        IShellItem* item = nullptr;
        if (FAILED(items->GetItemAt(i, &item))) return 0;
        SFGAOF attr = 0;
        const HRESULT hr = item->GetAttributes(SFGAO_FOLDER | SFGAO_FILESYSTEM | SFGAO_STREAM, &attr);
        item->Release();
        if (FAILED(hr) || !(attr & SFGAO_FILESYSTEM)) return 0;
        // Explorer treats browsable archives (e.g. ZIP) as folders and
        // streams. Apply file scope and extension filters to the archive.
        if (!(attr & SFGAO_FOLDER) || (attr & SFGAO_STREAM)) return File;
    }
    return Directory;
}

bool MatchesExtensions(const std::vector<std::wstring>& extensions, IShellItemArray* items) {
    DWORD count = 0;
    if (!items || FAILED(items->GetCount(&count)) || count == 0) return false;
    std::vector<std::wstring> paths;
    if (FAILED(shell_item_helper::CollectItemPaths(items, paths, count)) || paths.size() != count) return false;
    for (const auto& path : paths) {
        const wchar_t* ext = PathFindExtensionW(path.c_str());
        bool matches = false;
        for (const auto& allowed : extensions) {
            if (CompareStringOrdinal(allowed.c_str(), -1, ext, -1, TRUE) == CSTR_EQUAL) {
                matches = true;
                break;
            }
        }
        if (!matches) return false;
    }
    return true;
}

bool InScope(const config_manager::ProgramConfig& cfg, IShellItemArray* items, int scope) {
    if (scope == Background) return cfg.scopes.background;
    const int selected = SelectionScope(items);
    if (scope != 0 && scope != selected) return false;
    switch (selected) {
        case Background: return cfg.scopes.background;
        case Directory: return cfg.scopes.directory;
        case File: return cfg.scopes.file &&
            (cfg.match_all_extensions || MatchesExtensions(cfg.extensions, items));
        default: return false;
    }
}

std::wstring CurrentFolder(IUnknown* site) {
    if (!site) return {};
    IFolderView* view = nullptr;
    if (FAILED(IUnknown_QueryService(site, SID_SFolderView, IID_PPV_ARGS(&view)))) return {};
    IPersistFolder2* folder = nullptr;
    const HRESULT hr = view->GetFolder(IID_PPV_ARGS(&folder));
    view->Release();
    if (FAILED(hr)) return {};
    PIDLIST_ABSOLUTE pidl = nullptr;
    const HRESULT gotFolder = folder->GetCurFolder(&pidl);
    folder->Release();
    if (FAILED(gotFolder)) return {};
    PWSTR name = nullptr;
    const HRESULT gotName = SHGetNameFromIDList(pidl, SIGDN_FILESYSPATH, &name);
    CoTaskMemFree(pidl);
    if (FAILED(gotName)) return {};
    std::wstring path(name);
    CoTaskMemFree(name);
    return path;
}
}  // namespace

ContextMenuCommand::ContextMenuCommand(std::wstring clsidKey, int slotId, int scope)
    : clsidKey_(std::move(clsidKey)), slotId_(slotId), scope_(scope), refCount_(1) {
    ModuleAddRefObject();
}

bool ContextMenuCommand::LoadConfig(config_manager::ProgramConfig& out) const {
    if (!clsidKey_.empty()) {
        return config_manager::FindByClsid(clsidKey_.c_str(), out);
    }
    if (slotId_ > 0) {
        return config_manager::FindSlot(slotId_, out);
    }
    return false;
}

ContextMenuCommand::~ContextMenuCommand() {
    if (site_) site_->Release();
    ModuleReleaseObject();
}

IFACEMETHODIMP ContextMenuCommand::QueryInterface(REFIID riid, void** object) {
    if (!object) {
        return E_POINTER;
    }
    *object = nullptr;

    if (riid == IID_IUnknown) {
        *object = static_cast<IExplorerCommand*>(this);
    } else if (riid == IID_IExplorerCommand) {
        *object = static_cast<IExplorerCommand*>(this);
    } else if (riid == IID_IObjectWithSite) {
        *object = static_cast<IObjectWithSite*>(this);
    } else {
        return E_NOINTERFACE;
    }

    AddRef();
    return S_OK;
}

IFACEMETHODIMP ContextMenuCommand::SetSite(IUnknown* site) {
    if (site == site_) return S_OK;
    if (site) site->AddRef();
    if (site_) site_->Release();
    site_ = site;
    std::lock_guard lock(selectionMutex_);
    menuSelection_.clear();
    return S_OK;
}

IFACEMETHODIMP ContextMenuCommand::GetSite(REFIID iid, void** site) {
    if (!site) return E_POINTER;
    *site = nullptr;
    return site_ ? site_->QueryInterface(iid, site) : E_FAIL;
}

IFACEMETHODIMP_(ULONG) ContextMenuCommand::AddRef() {
    return InterlockedIncrement(&refCount_);
}

IFACEMETHODIMP_(ULONG) ContextMenuCommand::Release() {
    const ULONG count = InterlockedDecrement(&refCount_);
    if (count == 0) {
        delete this;
    }
    return count;
}

std::vector<std::wstring> ContextMenuCommand::SelectionPaths(const config_manager::ProgramConfig& cfg,
                                                           IShellItemArray* items) {
    std::vector<std::wstring> paths;
    const bool background = scope_ == Background || (scope_ == 0 && SelectionScope(items) == Background);
    if (background) {
        auto folder = CurrentFolder(site_);
        if (!folder.empty()) return {std::move(folder)};
    }
    const DWORD limit = background || cfg.multi_file_mode == L"first" ? 1 : MAXDWORD;
    if (shell_item_helper::CollectItemPaths(items, paths, limit) != S_OK) return {};
    if (background && shell_item_helper::ResolveFolder(paths.front(), true) != paths.front()) return {};
    return paths;
}

IFACEMETHODIMP ContextMenuCommand::GetTitle(IShellItemArray*, LPWSTR* name) {
    if (!name) {
        return E_POINTER;
    }
    *name = nullptr;

    config_manager::ProgramConfig cfg;
    if (!LoadConfig(cfg) || cfg.name.empty()) {
        return E_NOTIMPL;  // unconfigured slot: Explorer drops the command
    }
    return SHStrDupW(cfg.name.c_str(), name);
}

IFACEMETHODIMP ContextMenuCommand::GetIcon(IShellItemArray* /*items*/, LPWSTR* icon) {
    if (!icon) {
        return E_POINTER;
    }
    *icon = nullptr;

    config_manager::ProgramConfig cfg;
    if (!LoadConfig(cfg) || cfg.icon_path.empty()) {
        return E_NOTIMPL;  // no icon configured: menu shows text-only
    }

    // Icon reference is "path[,index]"; default to the first icon.
    std::wstring iconRef = cfg.icon_path;
    if (iconRef.find(L',') == std::wstring::npos) {
        iconRef += L",0";
    }
    return SHStrDupW(iconRef.c_str(), icon);
}

IFACEMETHODIMP ContextMenuCommand::GetToolTip(IShellItemArray* /*items*/, LPWSTR* infoTip) {
    if (!infoTip) {
        return E_POINTER;
    }
    *infoTip = nullptr;
    return E_NOTIMPL;
}

IFACEMETHODIMP ContextMenuCommand::GetCanonicalName(GUID* commandName) {
    if (!commandName) {
        return E_POINTER;
    }
    if (!clsidKey_.empty()) {
        // Dynamic packages: the canonical name IS the program CLSID.
        if (SUCCEEDED(CLSIDFromString(clsidKey_.c_str(), commandName))) {
            return S_OK;
        }
        return E_FAIL;
    }
    *commandName = slots::kCommandNames[slotId_ - 1];
    return S_OK;
}

IFACEMETHODIMP ContextMenuCommand::GetState(IShellItemArray* items, BOOL /*okToBeSlow*/,
                                            EXPCMDSTATE* commandState) {
    if (!commandState) {
        return E_POINTER;
    }

    *commandState = ECS_HIDDEN;
    config_manager::ProgramConfig cfg;
    std::vector<std::wstring> selection;
    if (LoadConfig(cfg) && cfg.enabled && InScope(cfg, items, scope_) &&
        !HiddenForMultiSelect(cfg, items) &&
        (cfg.is_group ? !cfg.children.empty() : TargetAvailable(cfg.executable))) {
        selection = SelectionPaths(cfg, items);
        *commandState = ECS_ENABLED;
    }
    std::lock_guard lock(selectionMutex_);
    menuSelection_ = std::move(selection);
    return S_OK;
}

IFACEMETHODIMP ContextMenuCommand::GetFlags(EXPCMDFLAGS* flags) {
    if (!flags) {
        return E_POINTER;
    }
    config_manager::ProgramConfig cfg;
    if (LoadConfig(cfg) && cfg.is_group && !cfg.children.empty()) {
        *flags = ECF_HASSUBCOMMANDS;
    } else {
        *flags = ECF_DEFAULT;
    }
    return S_OK;
}

// Group programs expose their children as a native submenu (doc §3.2).
IFACEMETHODIMP ContextMenuCommand::EnumSubCommands(IEnumExplorerCommand** enumCommands) {
    if (!enumCommands) {
        return E_POINTER;
    }
    *enumCommands = nullptr;

    config_manager::ProgramConfig cfg;
    if (!LoadConfig(cfg) || !cfg.is_group || cfg.children.empty()) {
        return E_NOTIMPL;
    }

    // Explorer may invoke a child without passing the original item array.
    std::shared_ptr<const std::vector<std::wstring>> selection;
    {
        std::lock_guard lock(selectionMutex_);
        selection = std::make_shared<const std::vector<std::wstring>>(menuSelection_);
    }
    std::vector<GroupChild> children;
    children.reserve(cfg.children.size());
    for (const auto& c : cfg.children) {
        children.push_back(GroupChild{c.name, c.executable, c.arguments, c.icon_path,
                                      false, true, cfg.multi_file_mode == L"first" ? 1ul : MAXDWORD,
                                      selection});
    }
    ApplyShellexPresentation(children, *selection);
    *enumCommands = new (std::nothrow) GroupChildEnumerator(children);
    if (!*enumCommands) {
        return E_OUTOFMEMORY;
    }
    return S_OK;
}

IFACEMETHODIMP ContextMenuCommand::Invoke(IShellItemArray* items, IBindCtx* /*bindCtx*/) {
    config_manager::ProgramConfig cfg;
    if (!LoadConfig(cfg) || !cfg.enabled || cfg.is_group) return E_FAIL;
    std::vector<std::wstring> paths;
    if (items || scope_ == Background) {
        if (!InScope(cfg, items, scope_) || HiddenForMultiSelect(cfg, items)) return E_INVALIDARG;
        paths = SelectionPaths(cfg, items);
    } else {
        std::lock_guard lock(selectionMutex_);
        paths = menuSelection_;
    }
    return shell_item_helper::InvokeMenuTarget(cfg.executable, cfg.arguments, paths, cfg.working_directory);
}
