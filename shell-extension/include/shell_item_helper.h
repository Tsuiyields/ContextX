#pragma once

#include <windows.h>
#include <shobjidl_core.h>

#include <string>
#include <vector>

// Collects filesystem paths from the selection array Explorer hands to
// IExplorerCommand. Works for files (ItemType *), folders (Directory) and
// the folder background (Directory\Background — Explorer passes the folder
// itself as the single item).
namespace shell_item_helper {

HRESULT InvokeMenuTarget(const std::wstring& target, const std::wstring& args,
                         const std::vector<std::wstring>& paths, const std::wstring& workingDir);

// Launch already-quoted arguments without treating filenames as templates.
HRESULT LaunchWithParameters(const std::wstring& exe, const std::wstring& parameters,
                             const std::wstring& workingDir);

// Returns S_OK with paths filled, or S_FALSE when the array yielded nothing
// usable (items was null / no filesystem paths / all items skipped).
HRESULT CollectItemPaths(IShellItemArray* items, std::vector<std::wstring>& paths, DWORD maxItems);

bool ExecutableExists(const std::wstring& exe);
std::wstring ResolveFolder(const std::wstring& path, bool singleItem);
HRESULT LaunchExecutable(const std::wstring& exe, const std::wstring& args,
                         const std::vector<std::wstring>& paths, const std::wstring& folder,
                         const std::wstring& workingDir);
}  // namespace shell_item_helper
