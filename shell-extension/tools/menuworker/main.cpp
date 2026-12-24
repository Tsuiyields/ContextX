// A normal desktop process for one legacy Shell verb invocation at a time.
#include "shellex_proxy.h"

#include <combaseapi.h>
#include <shellapi.h>

#include <cwchar>
#include <memory>
#include <string>
#include <vector>

namespace {
struct FreeArgv {
    void operator()(LPWSTR* argv) const { LocalFree(argv); }
};
}

int WINAPI wWinMain(HINSTANCE, HINSTANCE, PWSTR, int) {
    int argc = 0;
    const std::unique_ptr<LPWSTR, FreeArgv> argv(CommandLineToArgvW(GetCommandLineW(), &argc));
    if (!argv || argc < 4 || wcscmp(argv.get()[1], L"--invoke") != 0) return E_INVALIDARG;

    const HRESULT init = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    if (FAILED(init)) return init;
    const std::vector<std::wstring> paths(argv.get() + 3, argv.get() + argc);
    const HWND owner = GetForegroundWindow();
    const HRESULT result = InvokeLegacyShellexItem(argv.get()[2], paths, owner);
    CoUninitialize();

    if (FAILED(result)) {
        wchar_t code[24]{};
        swprintf_s(code, L"0x%08lX", static_cast<unsigned long>(result));
        const auto message = std::wstring(L"无法运行原右键菜单命令。请确认原程序仍已安装，并且该命令适用于选中的项目。\n\n错误：") + code;
        MessageBoxW(owner, message.c_str(), L"ContextX", MB_OK | MB_ICONERROR);
    }
    return result;
}
