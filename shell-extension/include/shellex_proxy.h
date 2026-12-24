#pragma once

#include <windows.h>

#include <string>
#include <vector>

// True when a configured executable string uses the shellex proxy scheme.
bool IsShellexExecutable(const std::wstring& executable);

struct ShellexMenuItem {
    std::wstring verb;
    std::wstring title;
    std::wstring category;
    UINT offset = 0;
    bool enabled = true;
    bool separatorBefore = false;
};

// Read the original handler's menu for the actual selection, without invoking it.
// `executable` supplies the handler CLSID; its particular verb is not used.
HRESULT ReadShellexMenu(const std::wstring& executable, const std::vector<std::wstring>& paths,
                        std::vector<ShellexMenuItem>& items);
HRESULT ReadLegacyShellexMenu(REFCLSID clsid, const std::vector<std::wstring>& paths,
                              std::vector<ShellexMenuItem>& items);

// Starts the desktop worker with the target verb and actual selection.
HRESULT InvokeShellexItem(const std::wstring& executable, const std::vector<std::wstring>& paths);

// In the desktop worker, invoke the canonical verb through the original handler.
HRESULT InvokeLegacyShellexItem(const std::wstring& executable, const std::vector<std::wstring>& paths,
                               HWND owner);
