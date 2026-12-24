#include "subcommands.h"

#include "arg_template.h"
#include "module_state.h"
#include "shell_item_helper.h"
#include "shellex_proxy.h"

#include <shellapi.h>
#include <shlwapi.h>

#include <algorithm>
#include <map>
#include <string_view>

namespace {
bool TargetAvailable(const std::wstring& exe) {
    return IsShellexExecutable(exe) || shell_item_helper::ExecutableExists(exe);
}

HRESULT ExecuteChild(const GroupChild& data, IShellItemArray* items) {
    std::vector<std::wstring> paths;
    const HRESULT hr = shell_item_helper::CollectItemPaths(items, paths, data.maxItems);
    if (FAILED(hr)) return hr;
    if (paths.empty() && data.selection) paths = *data.selection;
    if (paths.empty()) return HRESULT_FROM_WIN32(ERROR_NOT_FOUND);
    return shell_item_helper::InvokeMenuTarget(data.executable, data.arguments, paths, {});
}

struct ShellexPresentation {
    std::vector<ShellexMenuItem> items;
    bool matchedSavedVerb = false;
};

const ShellexMenuItem* FindLiveVerb(const ShellexPresentation& menu, std::wstring_view verb) {
    const auto found = std::find_if(menu.items.begin(), menu.items.end(),
        [&](const ShellexMenuItem& item) { return item.verb == verb; });
    return found == menu.items.end() ? nullptr : &*found;
}

// Don't imply the probe file's name is the output name for this selection.
void RemoveProbeName(std::wstring& title) {
    for (const std::wstring_view probe : {L"Example_2", L"Example", L"ctxprobe"}) {
        const auto pos = title.find(probe);
        if (pos == std::wstring::npos) continue;
        const auto end = pos + probe.size();
        const bool after = end == title.size() || title[end] == L'.' ||
                           title[end] == L'\\' || title[end] == L'"';
        const bool before = pos == 0 || title[pos - 1] == L' ' || title[pos - 1] == L'"';
        if (before && after) {
            title.replace(pos, probe.size(), L"所选文件");
        }
    }
}
}  // namespace

void ApplyShellexPresentation(std::vector<GroupChild>& children, const std::vector<std::wstring>& paths) {
    std::map<std::wstring, ShellexPresentation> menus;
    for (const auto& child : children) {
        if (!IsShellexExecutable(child.executable)) continue;
        const size_t verbAt = child.executable.find(L"?verb=");
        if (verbAt == std::wstring::npos || verbAt + 6 == child.executable.size()) continue;
        auto [menu, inserted] = menus.try_emplace(child.executable.substr(0, verbAt));
        if (inserted && !paths.empty() &&
            FAILED(ReadShellexMenu(child.executable, paths, menu->second.items))) {
            menu->second.items.clear();
        }
        const auto verb = std::wstring_view(child.executable).substr(verbAt + 6);
        menu->second.matchedSavedVerb |= FindLiveVerb(menu->second, verb) != nullptr;
    }

    std::vector<GroupChild> visible;
    visible.reserve(children.size());
    std::wstring previousCategory;
    for (auto& child : children) {
        if (!IsShellexExecutable(child.executable)) {
            previousCategory.clear();
            visible.push_back(std::move(child));
            continue;
        }
        const size_t verbAt = child.executable.find(L"?verb=");
        if (verbAt == std::wstring::npos || verbAt + 6 == child.executable.size()) continue;
        const auto handler = child.executable.substr(0, verbAt);
        const auto& menu = menus.at(handler);
        const auto verb = std::wstring_view(child.executable).substr(verbAt + 6);
        const auto* item = FindLiveVerb(menu, verb);
        if (!item && menu.matchedSavedVerb) continue;

        std::wstring category;
        bool separatorBefore = false;
        if (item) {
            child.name = item->title;
            child.enabled = item->enabled;
            category = item->category;
            separatorBefore = item->separatorBefore;
        } else {
            // A failed or incompatible query is not evidence that every
            // saved verb disappeared. Keep this handler's configured rows.
            RemoveProbeName(child.name);
        }

        // Explorer can't nest subcommands. Keep their original group names
        // visible in the only supported submenu, separating each section.
        if (!category.empty()) child.name = category + L" · " + child.name;
        child.separatorBefore = !visible.empty() && (separatorBefore || previousCategory != category);
        previousCategory = std::move(category);
        visible.push_back(std::move(child));
    }
    children = std::move(visible);
}

GroupChildCommand::GroupChildCommand(const GroupChild& data) : data_(data) {
    ModuleAddRefObject();
}

GroupChildCommand::~GroupChildCommand() {
    ModuleReleaseObject();
}

IFACEMETHODIMP GroupChildCommand::QueryInterface(REFIID riid, void** object) {
    if (!object) return E_POINTER;
    *object = nullptr;
    if (riid == IID_IUnknown) {
        *object = static_cast<IUnknown*>(this);
    } else if (riid == IID_IExplorerCommand) {
        *object = static_cast<IExplorerCommand*>(this);
    } else {
        return E_NOINTERFACE;
    }
    AddRef();
    return S_OK;
}

IFACEMETHODIMP_(ULONG) GroupChildCommand::AddRef() {
    return InterlockedIncrement(&refCount_);
}

IFACEMETHODIMP_(ULONG) GroupChildCommand::Release() {
    const ULONG count = InterlockedDecrement(&refCount_);
    if (count == 0) delete this;
    return count;
}

IFACEMETHODIMP GroupChildCommand::GetTitle(IShellItemArray*, LPWSTR* name) {
    if (!name) return E_POINTER;
    *name = nullptr;
    return SHStrDupW(data_.name.c_str(), name);
}

IFACEMETHODIMP GroupChildCommand::GetIcon(IShellItemArray*, LPWSTR* icon) {
    if (!icon) return E_POINTER;
    *icon = nullptr;
    if (data_.iconPath.empty()) return E_NOTIMPL;
    std::wstring iconRef = data_.iconPath;
    if (iconRef.find(L',') == std::wstring::npos) iconRef += L",0";
    return SHStrDupW(iconRef.c_str(), icon);
}

IFACEMETHODIMP GroupChildCommand::GetToolTip(IShellItemArray*, LPWSTR* infoTip) {
    if (!infoTip) return E_POINTER;
    *infoTip = nullptr;
    return E_NOTIMPL;
}

IFACEMETHODIMP GroupChildCommand::GetCanonicalName(GUID* commandName) {
    if (!commandName) return E_POINTER;
    *commandName = GUID_NULL;
    return S_OK;
}

IFACEMETHODIMP GroupChildCommand::GetState(IShellItemArray*, BOOL, EXPCMDSTATE* commandState) {
    if (!commandState) return E_POINTER;
    *commandState = !TargetAvailable(data_.executable) ? ECS_HIDDEN : (data_.enabled ? ECS_ENABLED : ECS_DISABLED);
    return S_OK;
}

IFACEMETHODIMP GroupChildCommand::Invoke(IShellItemArray* items, IBindCtx*) {
    return ExecuteChild(data_, items);
}

IFACEMETHODIMP GroupChildCommand::GetFlags(EXPCMDFLAGS* flags) {
    if (!flags) return E_POINTER;
    *flags = data_.separatorBefore ? ECF_SEPARATORBEFORE : ECF_DEFAULT;
    return S_OK;
}

IFACEMETHODIMP GroupChildCommand::EnumSubCommands(IEnumExplorerCommand** enumCommands) {
    if (!enumCommands) return E_POINTER;
    *enumCommands = nullptr;
    return E_NOTIMPL;
}

GroupChildEnumerator::GroupChildEnumerator(const std::vector<GroupChild>& items) {
    items_.reserve(items.size());
    for (const auto& item : items) {
        items_.push_back(new GroupChildCommand(item));
    }
    ModuleAddRefObject();
}

GroupChildEnumerator::~GroupChildEnumerator() {
    for (GroupChildCommand* item : items_) {
        item->Release();
    }
    ModuleReleaseObject();
}

IFACEMETHODIMP GroupChildEnumerator::QueryInterface(REFIID riid, void** object) {
    if (!object) return E_POINTER;
    *object = nullptr;
    if (riid == IID_IUnknown) {
        *object = static_cast<IUnknown*>(this);
    } else if (riid == IID_IEnumExplorerCommand) {
        *object = static_cast<IEnumExplorerCommand*>(this);
    } else {
        return E_NOINTERFACE;
    }
    AddRef();
    return S_OK;
}

IFACEMETHODIMP_(ULONG) GroupChildEnumerator::AddRef() {
    return InterlockedIncrement(&refCount_);
}

IFACEMETHODIMP_(ULONG) GroupChildEnumerator::Release() {
    const ULONG count = InterlockedDecrement(&refCount_);
    if (count == 0) delete this;
    return count;
}

IFACEMETHODIMP GroupChildEnumerator::Next(ULONG count, IExplorerCommand** commands, ULONG* fetched) {
    if (!commands || !fetched) return E_POINTER;
    *fetched = 0;
    if (count == 0) return S_OK;

    ULONG emitted = 0;
    while (emitted < count && cursor_ < items_.size()) {
        GroupChildCommand* item = items_[cursor_++];
        item->AddRef();
        commands[emitted++] = item;
    }
    *fetched = emitted;
    return emitted < count ? S_FALSE : S_OK;
}

IFACEMETHODIMP GroupChildEnumerator::Skip(ULONG count) {
    if (cursor_ + count > items_.size()) {
        cursor_ = items_.size();
        return S_FALSE;
    }
    cursor_ += count;
    return S_OK;
}

IFACEMETHODIMP GroupChildEnumerator::Reset() {
    cursor_ = 0;
    return S_OK;
}

IFACEMETHODIMP GroupChildEnumerator::Clone(IEnumExplorerCommand** clone) {
    if (!clone) return E_POINTER;
    *clone = nullptr;
    return E_NOTIMPL; // Explorer never clones mid-enumeration for menus
}
