// TestCommand.exe — the program the Phase 1 context-menu command launches.
// Shows every argument it received so a right-click → click in Explorer
// proves the whole IExplorerCommand pipeline worked end to end.

#include <windows.h>
#include <shellapi.h>
#include <stdio.h>

int WINAPI wWinMain(HINSTANCE, HINSTANCE, PWSTR, int) {
    int argc = 0;
    LPWSTR* argv = CommandLineToArgvW(GetCommandLineW(), &argc);

    wchar_t message[8192];
    int used = swprintf_s(message, L"ContextX TestCommand ran successfully.\n\nArguments (%d):\n", argc);
    if (argv && used > 0) {
        for (int i = 0; i < argc && used < (int)(ARRAYSIZE(message) - 2); ++i) {
            used += swprintf_s(message + used, ARRAYSIZE(message) - used, L"%d: %s\n", i + 1, argv[i]);
        }
    }

    MessageBoxW(nullptr, message, L"ContextX Test Command", MB_OK | MB_ICONINFORMATION);

    if (argv) {
        LocalFree(argv);
    }
    return 0;
}
