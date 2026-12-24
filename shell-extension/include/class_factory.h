#pragma once

#include <windows.h>
#include <unknwn.h>

#include <string>

// Standard out-of-proc style class factory, one per bound command key
// (legacy slot id or dynamic program CLSID). Explorer reaches it through
// DllGetClassObject and never aggregates the command, so CreateInstance
// rejects an aggregating outer unknown.
class ContextMenuClassFactory final : public IClassFactory {
public:
    ContextMenuClassFactory(std::wstring clsidKey, int slotId, int scope);
    ~ContextMenuClassFactory();

    // IUnknown
    IFACEMETHODIMP QueryInterface(REFIID riid, void** object) override;
    IFACEMETHODIMP_(ULONG) AddRef() override;
    IFACEMETHODIMP_(ULONG) Release() override;

    // IClassFactory
    IFACEMETHODIMP CreateInstance(IUnknown* outer, REFIID riid, void** object) override;
    IFACEMETHODIMP LockServer(BOOL lock) override;

private:
    const std::wstring clsidKey_;
    const int slotId_;  // handed to every ContextMenuCommand it creates
    const int scope_;
    LONG refCount_;
};
