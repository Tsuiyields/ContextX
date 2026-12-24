#include "shell_item_helper.h"
#include "arg_template.h"
#include "shellex_proxy.h"

#include <shellapi.h>
#include <shlwapi.h>

namespace shell_item_helper {

HRESULT InvokeMenuTarget(const std::wstring& target, const std::wstring& args,
                         const std::vector<std::wstring>& paths, const std::wstring& workingDir) {
    if (paths.empty()) return HRESULT_FROM_WIN32(ERROR_NOT_FOUND);
    if (IsShellexExecutable(target)) return InvokeShellexItem(target, paths);
    if (!ExecutableExists(target)) return HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND);
    const auto folder = ResolveFolder(paths.front(), paths.size() == 1);
    return LaunchExecutable(target, args, paths, folder, workingDir);
}

HRESULT CollectItemPaths(IShellItemArray* items, std::vector<std::wstring>& paths, DWORD maxItems) {
    if (!items) {
        return S_FALSE;
    }

    DWORD count = 0;
    HRESULT hr = items->GetCount(&count);
    if (FAILED(hr)) {
        return hr;
    }
    if (count > maxItems) {
        count = maxItems;
    }

    paths.reserve(count);
    for (DWORD i = 0; i < count; ++i) {
        IShellItem* item = nullptr;
        if (FAILED(items->GetItemAt(i, &item))) {
            return E_FAIL;
        }
        PWSTR path = nullptr;
        if (SUCCEEDED(item->GetDisplayName(SIGDN_FILESYSPATH, &path)) && path) {
            paths.emplace_back(path);
            CoTaskMemFree(path);
        } else {
            item->Release();
            return E_FAIL;
        }
        item->Release();
    }

    return paths.empty() ? S_FALSE : S_OK;
}

bool ExecutableExists(const std::wstring& exe) {
    if (exe.empty() || PathIsRelativeW(exe.c_str()) ||
        _wcsicmp(PathFindExtensionW(exe.c_str()), L".exe") != 0) return false;
    // GetState must not probe network paths on the Explorer menu thread.
    if (PathIsUNCW(exe.c_str())) return false;
    wchar_t root[MAX_PATH] = {};
    if (exe.size() >= MAX_PATH) return false;
    wcscpy_s(root, exe.c_str());
    if (!PathStripToRootW(root) || GetDriveTypeW(root) == DRIVE_REMOTE) return false;
    const DWORD attr = GetFileAttributesW(exe.c_str());
    return attr != INVALID_FILE_ATTRIBUTES && !(attr & FILE_ATTRIBUTE_DIRECTORY);
}

std::wstring ResolveFolder(const std::wstring& path, bool singleItem) {
    const DWORD attr = GetFileAttributesW(path.c_str());
    if (singleItem && attr != INVALID_FILE_ATTRIBUTES && (attr & FILE_ATTRIBUTE_DIRECTORY)) return path;
    return arg_template::ParentDirectory(path);
}

HRESULT LaunchExecutable(const std::wstring& exe, const std::wstring& args,
                         const std::vector<std::wstring>& paths,
                         const std::wstring& folder, const std::wstring& workingDir) {
    const std::wstring parameters = arg_template::BuildParameters(args, paths, folder);
    return LaunchWithParameters(exe, parameters, workingDir.empty() ? folder : workingDir);
}

HRESULT LaunchWithParameters(const std::wstring& exe, const std::wstring& parameters,
                             const std::wstring& workingDir) {
    // Reject the whole launch if it cannot fit; never drop selected files.
    if (exe.size() + parameters.size() + 4 > 32767) return HRESULT_FROM_WIN32(ERROR_FILENAME_EXCED_RANGE);
    SHELLEXECUTEINFOW info = {};
    info.cbSize = sizeof(info);
    info.fMask = SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI;
    info.nShow = SW_SHOWNORMAL;
    info.lpFile = exe.c_str();
    info.lpParameters = parameters.c_str();
    info.lpDirectory = workingDir.empty() ? nullptr : workingDir.c_str();
    if (!ShellExecuteExW(&info)) return HRESULT_FROM_WIN32(GetLastError());
    return S_OK;
}
}  // namespace shell_item_helper
