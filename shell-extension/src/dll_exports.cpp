#include "module_state.h"

#include "config_manager.h"
#include "slots.h"
#include "class_factory.h"

#include <combaseapi.h>

#include <new>

namespace {
volatile LONG g_objectCount = 0;
volatile LONG g_serverLocks = 0;

// Returns the 1-based legacy slot id for a CLSID, or 0 for unknown CLSIDs.
int SlotFromClsid(REFCLSID clsid) {
    for (int i = 0; i < slots::kCount; ++i) {
        if (clsid == slots::kClsids[i]) {
            return i + 1;
        }
    }
    return 0;
}
}  // namespace

LONG ModuleAddRefObject() {
    return InterlockedIncrement(&g_objectCount);
}

LONG ModuleReleaseObject() {
    return InterlockedDecrement(&g_objectCount);
}

void ModuleLockServer(BOOL lock) {
    if (lock) {
        InterlockedIncrement(&g_serverLocks);
    } else {
        InterlockedDecrement(&g_serverLocks);
    }
}

// Entry point Explorer uses to instantiate the class factory for a slot
// CLSID. combaseapi.h already declares it as STDAPI; exports are wired up in
// ContextMenu.def, so no dllexport here.
STDAPI DllGetClassObject(REFCLSID clsid, REFIID riid, LPVOID* object) {
    if (!object) {
        return E_POINTER;
    }
    *object = nullptr;

    std::wstring clsidKey;
    int slot = SlotFromClsid(clsid);
    int scope = 0;
    if (slot == 0) {
        // Not a legacy slot CLSID: dynamic packages bind by program CLSID
        // through the config snapshot. Unknown CLSIDs stay unavailable.
        wchar_t text[64] = {};
        GUID base = clsid;
        const int tag = clsid.Data3 >> 12;
        if (tag >= 0xC && tag <= 0xE) {
            scope = tag - 0xB; // file, directory, background
            base.Data3 = (base.Data3 & 0x0FFF) | 0x4000;
        }
        if (StringFromGUID2(base, text, 64) > 0) {
            config_manager::ProgramConfig probe;
            if (config_manager::FindByClsid(text, probe)) {
                clsidKey = text;
            }
        }
        if (clsidKey.empty()) {
            return CLASS_E_CLASSNOTAVAILABLE;
        }
    }

    auto* factory = new (std::nothrow) ContextMenuClassFactory(clsidKey, slot, scope);
    if (!factory) {
        return E_OUTOFMEMORY;
    }

    const HRESULT hr = factory->QueryInterface(riid, object);
    factory->Release();
    return hr;
}

STDAPI DllCanUnloadNow() {
    return (g_objectCount == 0 && g_serverLocks == 0) ? S_OK : S_FALSE;
}
