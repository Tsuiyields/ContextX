// Keep the Explorer-facing command out of the legacy handler's execution.
#include "shellex_proxy.h"

#include "arg_template.h"
#include "shell_item_helper.h"

#include <filesystem>
#include <iterator>

HRESULT InvokeShellexItem(const std::wstring& executable, const std::vector<std::wstring>& paths) {
    if (!IsShellexExecutable(executable) || paths.empty()) return E_INVALIDARG;

    HMODULE module = nullptr;
    if (!GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS |
                            GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
                            reinterpret_cast<LPCWSTR>(&InvokeShellexItem), &module)) {
        return HRESULT_FROM_WIN32(GetLastError());
    }
    wchar_t modulePath[32768]{};
    const DWORD length = GetModuleFileNameW(module, modulePath, static_cast<DWORD>(std::size(modulePath)));
    if (!length) return HRESULT_FROM_WIN32(GetLastError());
    if (length >= std::size(modulePath)) return HRESULT_FROM_WIN32(ERROR_FILENAME_EXCED_RANGE);

    // Resolve only the worker shipped next to this DLL, never via PATH or
    // data from the user's command or selected file.
    const auto folder = std::filesystem::path(modulePath).parent_path();
    const auto worker = (folder / L"ContextXMenuWorker.exe").wstring();
    if (!shell_item_helper::ExecutableExists(worker)) return HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND);

    std::wstring parameters = L"--invoke " + arg_template::Quote(executable);
    for (const auto& path : paths) {
        parameters += L' ';
        parameters += arg_template::Quote(path);
    }
    return shell_item_helper::LaunchWithParameters(worker, parameters, folder.wstring());
}
