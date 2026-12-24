// ContextXDllSmoke.exe — in-process sanity check for ContextMenu.dll.
// Loads the DLL exactly the way Explorer's dllhost surrogate would
// (LoadLibrary + DllGetClassObject + CreateInstance) and exercises every
// pre-registered slot. Config-dependent results (title/state) are reported
// per slot; PASS requires every slot CLSID to activate and answer.
// Exit code 0 = all checks passed.

#include <windows.h>
#include <shobjidl_core.h>
#include <shlwapi.h>
#include <wrl/client.h>

#include <clocale>
#include <cwchar>
#include <stdio.h>

#include "../../../shell-extension/include/slots.h"

using PFN_DllGetClassObject = HRESULT(STDAPICALLTYPE*)(REFCLSID, REFIID, LPVOID*);

// Test the real Shell selection without registering the DLL or invoking a menu.
HRESULT ReadSelectionState(PFN_DllGetClassObject getClassObject, const wchar_t* classId,
                           const wchar_t* path, EXPCMDSTATE& state, bool listChildren,
                           const wchar_t* invokeTitle, bool invokeWithoutItems, bool invokeRoot) {
    using Microsoft::WRL::ComPtr;
    GUID clsid = {};
    HRESULT hr = CLSIDFromString(classId, &clsid);
    if (FAILED(hr)) return hr;
    ComPtr<IClassFactory> factory;
    hr = getClassObject(clsid, IID_PPV_ARGS(factory.GetAddressOf()));
    if (FAILED(hr)) return hr;
    ComPtr<IExplorerCommand> command;
    hr = factory->CreateInstance(nullptr, IID_PPV_ARGS(command.GetAddressOf()));
    if (FAILED(hr)) return hr;
    ComPtr<IShellItem> item;
    hr = SHCreateItemFromParsingName(path, nullptr, IID_PPV_ARGS(item.GetAddressOf()));
    if (FAILED(hr)) return hr;
    ComPtr<IShellItemArray> selection;
    hr = SHCreateShellItemArrayFromShellItem(item.Get(), IID_PPV_ARGS(selection.GetAddressOf()));
    if (FAILED(hr)) return hr;
    hr = command->GetState(selection.Get(), FALSE, &state);
    if (SUCCEEDED(hr) && invokeRoot && state == ECS_ENABLED) return command->Invoke(nullptr, nullptr);
    if (FAILED(hr) || (!listChildren && !invokeTitle)) return hr;
    ComPtr<IEnumExplorerCommand> children;
    hr = command->EnumSubCommands(children.GetAddressOf());
    if (FAILED(hr)) return hr;

    const bool invokeByIndex = invokeTitle && invokeTitle[0] == L'#';
    const ULONG invokeIndex = invokeByIndex ? wcstoul(invokeTitle + 1, nullptr, 10) : 0;
    ULONG childCount = 0;
    while (true) {
        ComPtr<IExplorerCommand> child;
        ULONG fetched = 0;
        hr = children->Next(1, child.GetAddressOf(), &fetched);
        if (FAILED(hr)) return hr;
        if (!fetched) {
            wprintf(L"Subcommands: %lu\n", childCount);
            return childCount && !invokeTitle ? S_OK : E_FAIL;
        }
        ++childCount;
        PWSTR title = nullptr;
        hr = child->GetTitle(selection.Get(), &title);
        if (FAILED(hr)) return hr;
        if (invokeTitle && (invokeByIndex ? childCount == invokeIndex
                                          : title && wcscmp(title, invokeTitle) == 0)) {
            CoTaskMemFree(title);
            return child->Invoke(invokeWithoutItems ? nullptr : selection.Get(), nullptr);
        }
        EXPCMDFLAGS flags = ECF_DEFAULT;
        child->GetFlags(&flags);
        wprintf(L"%ls%ls\n", flags & ECF_SEPARATORBEFORE ? L"--- " : L"", title);
        CoTaskMemFree(title);
    }
}

int wmain(int argc, wchar_t** argv) {
    // In a test process, surface failures as exit codes, not desktop dialogs.
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX);
    std::setlocale(LC_CTYPE, ".UTF-8");
    const bool listChildren = argc == 5 && wcscmp(argv[4], L"subcommands") == 0;
    const bool invokeRoot = argc == 5 && wcscmp(argv[4], L"invoke-root-null") == 0;
    const bool invokeWithoutItems = argc == 6 && wcscmp(argv[4], L"invoke-null") == 0;
    const bool invokeChild = argc == 6 && (invokeWithoutItems || wcscmp(argv[4], L"invoke") == 0);
    const bool checkSelection = invokeChild || (argc == 5 &&
        (listChildren || invokeRoot || wcscmp(argv[4], L"enabled") == 0 || wcscmp(argv[4], L"hidden") == 0));
    if (argc != 2 && !checkSelection) {
        wprintf(L"usage: ContextXDllSmoke.exe <dll> [<CLSID> <item-path> <enabled|hidden|subcommands|invoke-root-null|invoke|invoke-null> [child-title or #index]]\n");
        return 2;
    }

    HMODULE dll = LoadLibraryW(argv[1]);
    if (!dll) {
        wprintf(L"FAIL: LoadLibraryW(%s) -> error %lu\n", argv[1], GetLastError());
        return 1;
    }
    wprintf(L"ok: LoadLibraryW\n");

    const auto getClassObject = reinterpret_cast<PFN_DllGetClassObject>(
        reinterpret_cast<void*>(GetProcAddress(dll, "DllGetClassObject")));
    if (!getClassObject) {
        wprintf(L"FAIL: DllGetClassObject export missing (error %lu)\n", GetLastError());
        FreeLibrary(dll);
        return 1;
    }

    if (checkSelection) {
        EXPCMDSTATE state = ECS_DISABLED;
        const HRESULT init = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
        HRESULT hr = init;
        if (SUCCEEDED(init)) {
            hr = ReadSelectionState(getClassObject, argv[2], argv[3], state, listChildren,
                                    invokeChild ? argv[5] : nullptr, invokeWithoutItems, invokeRoot);
            CoUninitialize();
        }
        FreeLibrary(dll);
        const EXPCMDSTATE expected = invokeChild || invokeRoot || listChildren || wcscmp(argv[4], L"enabled") == 0 ? ECS_ENABLED : ECS_HIDDEN;
        const bool passed = SUCCEEDED(hr) && state == expected;
        wprintf(L"%ls: %ls -> state=%u expected=%u (hr=0x%08lX)\n",
                passed ? L"PASS" : L"FAIL", argv[3], static_cast<unsigned>(state),
                static_cast<unsigned>(expected), hr);
        return passed ? 0 : 1;
    }

    int failures = 0;
    for (int i = 0; i < slots::kCount; ++i) {
        const int slot = i + 1;
        const GUID& clsid = slots::kClsids[i];

        IClassFactory* factory = nullptr;
        HRESULT hr = getClassObject(clsid, IID_IClassFactory, reinterpret_cast<void**>(&factory));
        if (FAILED(hr) || !factory) {
            wprintf(L"FAIL: slot %d DllGetClassObject -> hr=0x%08lX\n", slot, hr);
            ++failures;
            continue;
        }

        IExplorerCommand* command = nullptr;
        hr = factory->CreateInstance(nullptr, IID_IExplorerCommand, reinterpret_cast<void**>(&command));
        factory->Release();
        if (FAILED(hr) || !command) {
            wprintf(L"FAIL: slot %d CreateInstance -> hr=0x%08lX\n", slot, hr);
            ++failures;
            continue;
        }

        GUID canonical = {};
        wchar_t canonicalText[64] = L"?";
        hr = command->GetCanonicalName(&canonical);
        if (SUCCEEDED(hr)) {
            StringFromGUID2(canonical, canonicalText, 64);
        } else {
            ++failures;
        }

        PWSTR title = nullptr;
        hr = command->GetTitle(nullptr, &title);
        EXPCMDSTATE state = ECS_DISABLED;
        command->GetState(nullptr, FALSE, &state);
        const wchar_t* stateText =
            state == ECS_ENABLED ? L"ENABLED" : (state == ECS_HIDDEN ? L"HIDDEN" : L"DISABLED");

        if (SUCCEEDED(hr) && title) {
            wprintf(L"slot %d: \"%s\" [%s] %s\n", slot, title, stateText, canonicalText);
            CoTaskMemFree(title);
        } else {
            wprintf(L"slot %d: <not configured> [%s] %s\n", slot, stateText, canonicalText);
        }

        command->Release();
    }

    FreeLibrary(dll);
    if (failures) {
        wprintf(L"SMOKE FAIL (%d slot failures)\n", failures);
        return 1;
    }
    wprintf(L"SMOKE PASS\n");
    return 0;
}
