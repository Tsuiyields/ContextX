#pragma once

#include <windows.h>
#include <shobjidl_core.h>
#include <ocidl.h>

#include <mutex>
#include <string>
#include <vector>

namespace config_manager {
struct ProgramConfig;
}

// IExplorerCommand implementation for one config-driven program. Two
// binding modes: legacy slot packages (slotId >= 1, clsidKey empty) and
// dynamically registered packages (clsidKey = "{GUID}", slotId == 0).
// Title/icon/state/invoke come from the shell.json config snapshot managed
// by config_manager; unconfigured or disabled entries report ECS_HIDDEN so
// Explorer hides them at no UI cost.
class ContextMenuCommand final : public IExplorerCommand, public IObjectWithSite {
public:
    ContextMenuCommand(std::wstring clsidKey, int slotId, int scope);
    ~ContextMenuCommand();

    // IUnknown
    IFACEMETHODIMP QueryInterface(REFIID riid, void** object) override;
    IFACEMETHODIMP_(ULONG) AddRef() override;
    IFACEMETHODIMP_(ULONG) Release() override;

    IFACEMETHODIMP SetSite(IUnknown* site) override;
    IFACEMETHODIMP GetSite(REFIID iid, void** site) override;

    // IExplorerCommand
    IFACEMETHODIMP GetTitle(IShellItemArray* items, LPWSTR* name) override;
    IFACEMETHODIMP GetIcon(IShellItemArray* items, LPWSTR* icon) override;
    IFACEMETHODIMP GetToolTip(IShellItemArray* items, LPWSTR* infoTip) override;
    IFACEMETHODIMP GetCanonicalName(GUID* commandName) override;
    IFACEMETHODIMP GetState(IShellItemArray* items, BOOL okToBeSlow, EXPCMDSTATE* commandState) override;
    IFACEMETHODIMP Invoke(IShellItemArray* items, IBindCtx* bindCtx) override;
    IFACEMETHODIMP GetFlags(EXPCMDFLAGS* flags) override;
    IFACEMETHODIMP EnumSubCommands(IEnumExplorerCommand** enumCommands) override;

private:
    // Loads this command's config entry (clsid-keyed or slot-keyed).
    bool LoadConfig(config_manager::ProgramConfig& out) const;
    std::vector<std::wstring> SelectionPaths(const config_manager::ProgramConfig& cfg, IShellItemArray* items);

    const std::wstring clsidKey_;  // "{GUID}" for dynamic packages; empty for legacy
    const int slotId_;             // 1-based legacy slot; 0 for dynamic
    const int scope_;
    std::mutex selectionMutex_;
    std::vector<std::wstring> menuSelection_;
    IUnknown* site_ = nullptr;
    LONG refCount_ = 1;
};
