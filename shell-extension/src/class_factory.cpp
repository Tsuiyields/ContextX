#include "class_factory.h"

#include "command_handler.h"
#include "module_state.h"

#include <new>

ContextMenuClassFactory::ContextMenuClassFactory(std::wstring clsidKey, int slotId, int scope)
    : clsidKey_(std::move(clsidKey)), slotId_(slotId), scope_(scope), refCount_(1) {
    ModuleLockServer(TRUE);
}

ContextMenuClassFactory::~ContextMenuClassFactory() {
    ModuleLockServer(FALSE);
}

IFACEMETHODIMP ContextMenuClassFactory::QueryInterface(REFIID riid, void** object) {
    if (!object) {
        return E_POINTER;
    }
    *object = nullptr;

    if (riid == IID_IUnknown) {
        *object = static_cast<IUnknown*>(this);
    } else if (riid == IID_IClassFactory) {
        *object = static_cast<IClassFactory*>(this);
    } else {
        return E_NOINTERFACE;
    }

    AddRef();
    return S_OK;
}

IFACEMETHODIMP_(ULONG) ContextMenuClassFactory::AddRef() {
    return InterlockedIncrement(&refCount_);
}

IFACEMETHODIMP_(ULONG) ContextMenuClassFactory::Release() {
    const ULONG count = InterlockedDecrement(&refCount_);
    if (count == 0) {
        delete this;
    }
    return count;
}

IFACEMETHODIMP ContextMenuClassFactory::CreateInstance(IUnknown* outer, REFIID riid, void** object) {
    if (!object) {
        return E_POINTER;
    }
    *object = nullptr;

    if (outer) {
        return CLASS_E_NOAGGREGATION;
    }

    auto* command = new (std::nothrow) ContextMenuCommand(clsidKey_, slotId_, scope_);
    if (!command) {
        return E_OUTOFMEMORY;
    }

    const HRESULT hr = command->QueryInterface(riid, object);
    command->Release();
    return hr;
}

IFACEMETHODIMP ContextMenuClassFactory::LockServer(BOOL lock) {
    ModuleLockServer(lock);
    return S_OK;
}
