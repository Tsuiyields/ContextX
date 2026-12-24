// Read and invoke the original IContextMenu handler for a migrated selection.
#include "shellex_proxy.h"


#include <shellapi.h>
#include <shlobj.h>
#include <wrl/client.h>

#include <algorithm>
#include <filesystem>
#include <iterator>
#include <memory>
#include <type_traits>

namespace {
using Microsoft::WRL::ComPtr;
constexpr UINT kFirstId = 1;
constexpr UINT kLastId = 0x7FFF;

struct SchemeParts {
    CLSID clsid{};
    std::wstring verb;
};

bool ParseShellexScheme(const std::wstring& executable, SchemeParts& parts) {
    constexpr wchar_t prefix[] = L"shellex://";
    if (executable.rfind(prefix, 0) != 0) return false;
    const size_t verbAt = executable.find(L"?verb=", std::size(prefix) - 1);
    if (verbAt == std::wstring::npos) return false;
    parts.verb = executable.substr(verbAt + 6);
    const auto clsid = executable.substr(std::size(prefix) - 1, verbAt - (std::size(prefix) - 1));
    return clsid.size() == 38 && clsid.front() == L'{' && clsid.back() == L'}' &&
        !parts.verb.empty() && SUCCEEDED(CLSIDFromString(clsid.c_str(), &parts.clsid));
}

struct FreePidl {
    using pointer = PIDLIST_ABSOLUTE;
    void operator()(pointer pidl) const { CoTaskMemFree(pidl); }
};

struct DestroyPopup {
    void operator()(HMENU menu) const { DestroyMenu(menu); }
};

struct LegacyMenu {
    // Release the menu before releasing the handler that populated it.
    ComPtr<IContextMenu> handler;
    std::unique_ptr<std::remove_pointer_t<HMENU>, DestroyPopup> popup;
};

HRESULT BindSelection(const std::vector<std::wstring>& paths, IDataObject** result) {
    if (paths.empty()) return E_INVALIDARG;
    if (paths.size() == 1) {
        ComPtr<IShellItem> item;
        const HRESULT hr = SHCreateItemFromParsingName(paths[0].c_str(), nullptr, IID_PPV_ARGS(item.GetAddressOf()));
        if (FAILED(hr)) return hr;
        return item->BindToHandler(nullptr, BHID_DataObject, IID_IDataObject, reinterpret_cast<void**>(result));
    }

    std::vector<std::unique_ptr<ITEMIDLIST, FreePidl>> owned;
    std::vector<PCIDLIST_ABSOLUTE> pidls;
    for (const auto& path : paths) {
        PIDLIST_ABSOLUTE pidl = nullptr;
        const HRESULT hr = SHParseDisplayName(path.c_str(), nullptr, &pidl, 0, nullptr);
        if (FAILED(hr)) return hr;
        owned.emplace_back(pidl);
        pidls.push_back(pidl);
    }
    ComPtr<IShellItemArray> array;
    const HRESULT hr = SHCreateShellItemArrayFromIDLists(static_cast<UINT>(pidls.size()), pidls.data(),
                                                         array.GetAddressOf());
    if (FAILED(hr)) return hr;
    return array->BindToHandler(nullptr, BHID_DataObject, IID_IDataObject, reinterpret_cast<void**>(result));
}

HRESULT OpenLegacyMenu(REFCLSID clsid, const std::vector<std::wstring>& paths, LegacyMenu& menu) {
    ComPtr<IDataObject> data;
    HRESULT hr = BindSelection(paths, data.GetAddressOf());
    if (FAILED(hr)) return hr;

    ComPtr<IShellExtInit> init;
    hr = CoCreateInstance(clsid, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(init.GetAddressOf()));
    if (FAILED(hr)) return hr;
    hr = init->Initialize(nullptr, data.Get(), nullptr);
    if (FAILED(hr)) return hr;
    hr = init.As(&menu.handler);
    if (FAILED(hr)) return hr;

    menu.popup.reset(CreatePopupMenu());
    if (!menu.popup) return HRESULT_FROM_WIN32(GetLastError());
    return menu.handler->QueryContextMenu(menu.popup.get(), 0, kFirstId, kLastId, CMF_NORMAL);
}

std::wstring GetVerb(IContextMenu* handler, UINT offset) {
    wchar_t wide[512] = {};
    if (SUCCEEDED(handler->GetCommandString(offset, GCS_VERBW, nullptr, reinterpret_cast<char*>(wide),
                                            static_cast<UINT>(std::size(wide)))) && wide[0]) {
        wide[std::size(wide) - 1] = L'\0';
        return wide;
    }
    char ansi[512] = {};
    if (FAILED(handler->GetCommandString(offset, GCS_VERBA, nullptr, ansi,
                                          static_cast<UINT>(std::size(ansi)))) || !ansi[0]) return {};
    ansi[std::size(ansi) - 1] = '\0';
    if (!MultiByteToWideChar(CP_ACP, 0, ansi, -1, wide, static_cast<int>(std::size(wide)))) return {};
    return wide;
}

std::wstring GetMenuTitle(HMENU menu, UINT index, MENUITEMINFOW& info) {
    if (!info.cch) return {};
    std::wstring raw(info.cch + 1, L'\0');
    info.fMask = MIIM_STRING;
    info.dwTypeData = raw.data();
    info.cch = static_cast<UINT>(raw.size());
    if (!GetMenuItemInfoW(menu, index, TRUE, &info)) return {};
    raw.resize(info.cch);

    std::wstring title;
    for (size_t i = 0; i < raw.size() && raw[i] != L'\t'; ++i) {
        if (raw[i] == L'&') {
            if (i + 1 >= raw.size() || raw[i + 1] != L'&') continue;
            ++i;
        }
        title += raw[i];
    }
    return title;
}

void InitializeSubmenu(IContextMenu* handler, HMENU submenu, UINT index) {
    ComPtr<IContextMenu3> v3;
    if (SUCCEEDED(handler->QueryInterface(IID_PPV_ARGS(v3.GetAddressOf())))) {
        LRESULT result{};
        v3->HandleMenuMsg2(WM_INITMENUPOPUP, reinterpret_cast<WPARAM>(submenu), MAKELPARAM(index, FALSE), &result);
        return;
    }
    ComPtr<IContextMenu2> v2;
    if (SUCCEEDED(handler->QueryInterface(IID_PPV_ARGS(v2.GetAddressOf())))) {
        v2->HandleMenuMsg(WM_INITMENUPOPUP, reinterpret_cast<WPARAM>(submenu), MAKELPARAM(index, FALSE));
    }
}

void WalkMenu(HMENU menu, IContextMenu* handler, const std::wstring& category, unsigned depth,
              std::vector<ShellexMenuItem>& items) {
    if (depth >= 32) return;
    const int count = GetMenuItemCount(menu);
    bool separatorBefore = false;
    for (int i = 0; i < count; ++i) {
        MENUITEMINFOW info{};
        info.cbSize = sizeof(info);
        info.fMask = MIIM_ID | MIIM_SUBMENU | MIIM_FTYPE | MIIM_STATE | MIIM_STRING;
        if (!GetMenuItemInfoW(menu, static_cast<UINT>(i), TRUE, &info)) continue;
        if (info.fType & MFT_SEPARATOR) {
            separatorBefore = true;
            continue;
        }
        const HMENU submenu = info.hSubMenu;
        const UINT id = info.wID;
        const bool enabled = !(info.fState & (MFS_DISABLED | MFS_GRAYED));
        auto title = GetMenuTitle(menu, static_cast<UINT>(i), info);
        if (submenu) {
            if (!enabled) continue;
            InitializeSubmenu(handler, submenu, static_cast<UINT>(i));
            const size_t first = items.size();
            const auto nestedCategory = category.empty() ? title : category + L" / " + title;
            WalkMenu(submenu, handler, nestedCategory, depth + 1, items);
            if (items.size() > first) {
                items[first].separatorBefore = true;
                separatorBefore = true;
            }
            continue;
        }
        if (id < kFirstId || id > kLastId || title.empty()) continue;
        const UINT offset = id - kFirstId;
        auto verb = GetVerb(handler, offset);
        if (verb.empty()) continue;
        items.push_back({std::move(verb), std::move(title), category, offset, enabled, separatorBefore});
        separatorBefore = false;
    }
}

void CollectMenu(const LegacyMenu& menu, std::vector<ShellexMenuItem>& items) {
    HMENU root = menu.popup.get();
    // The group's name already represents a single wrapper from the handler.
    if (GetMenuItemCount(root) == 1) {
        if (const HMENU child = GetSubMenu(root, 0)) {
            InitializeSubmenu(menu.handler.Get(), child, 0);
            root = child;
        }
    }
    WalkMenu(root, menu.handler.Get(), {}, 0, items);
}
}  // namespace

bool IsShellexExecutable(const std::wstring& executable) {
    return executable.rfind(L"shellex://", 0) == 0;
}

HRESULT ReadShellexMenu(const std::wstring& executable, const std::vector<std::wstring>& paths,
                        std::vector<ShellexMenuItem>& items) {
    SchemeParts parts;
    if (!ParseShellexScheme(executable, parts)) return E_INVALIDARG;
    return ReadLegacyShellexMenu(parts.clsid, paths, items);
}

HRESULT ReadLegacyShellexMenu(REFCLSID clsid, const std::vector<std::wstring>& paths,
                             std::vector<ShellexMenuItem>& items) {
    LegacyMenu menu;
    const HRESULT hr = OpenLegacyMenu(clsid, paths, menu);
    if (FAILED(hr)) return hr;
    CollectMenu(menu, items);
    return S_OK;
}

HRESULT InvokeLegacyShellexItem(const std::wstring& executable, const std::vector<std::wstring>& paths,
                               HWND owner) {
    SchemeParts parts;
    if (!ParseShellexScheme(executable, parts)) return E_INVALIDARG;
    LegacyMenu menu;
    const HRESULT hr = OpenLegacyMenu(parts.clsid, paths, menu);
    if (FAILED(hr)) return hr;

    std::vector<ShellexMenuItem> items;
    CollectMenu(menu, items);
    const auto it = std::find_if(items.begin(), items.end(), [&](const ShellexMenuItem& item) {
        return item.enabled && item.verb == parts.verb;
    });
    if (it == items.end()) return HRESULT_FROM_WIN32(ERROR_NOT_FOUND);

    CMINVOKECOMMANDINFOEX ci{};
    ci.cbSize = sizeof(ci);
    ci.fMask = CMIC_MASK_UNICODE | CMIC_MASK_NOASYNC;
    ci.hwnd = owner;
    const auto folder = std::filesystem::path(paths.front()).parent_path().wstring();
    ci.lpDirectoryW = folder.empty() ? nullptr : folder.c_str();
    ci.nShow = SW_SHOWNORMAL;
    // The ordinal belongs to this menu instance, not to the migration probe.
    ci.lpVerb = MAKEINTRESOURCEA(it->offset);
    ci.lpVerbW = MAKEINTRESOURCEW(it->offset);
    return menu.handler->InvokeCommand(reinterpret_cast<CMINVOKECOMMANDINFO*>(&ci));
}
