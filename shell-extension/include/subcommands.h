#pragma once

#include <windows.h>
#include <shobjidl_core.h>

#include <memory>
#include <string>
#include <vector>

// Group submenus (doc §3.2 EnumSubCommands): a parent command flagged with
// ECF_HASSUBCOMMANDS enumerates GroupChildCommand children. The parent holds
// the slot; children are pure in-memory objects created per menu build.

// One entry of a migrated group (e.g. a 7-Zip submenu item).
struct GroupChild {
    std::wstring name;
    std::wstring executable; // exe path or shellex:// scheme
    std::wstring arguments;
    std::wstring iconPath;
    bool separatorBefore = false;
    bool enabled = true;
    DWORD maxItems = MAXDWORD;
    std::shared_ptr<const std::vector<std::wstring>> selection;
};

// Resolve migrated children against the native menu for this selection.
// Keep configuration order and don't introduce verbs the user didn't select.
void ApplyShellexPresentation(std::vector<GroupChild>& children, const std::vector<std::wstring>& paths);

// IExplorerCommand for one child entry.
class GroupChildCommand final : public IExplorerCommand {
public:
    explicit GroupChildCommand(const GroupChild& data);
    ~GroupChildCommand();

    IFACEMETHODIMP QueryInterface(REFIID riid, void** object) override;
    IFACEMETHODIMP_(ULONG) AddRef() override;
    IFACEMETHODIMP_(ULONG) Release() override;

    IFACEMETHODIMP GetTitle(IShellItemArray* items, LPWSTR* name) override;
    IFACEMETHODIMP GetIcon(IShellItemArray* items, LPWSTR* icon) override;
    IFACEMETHODIMP GetToolTip(IShellItemArray* items, LPWSTR* infoTip) override;
    IFACEMETHODIMP GetCanonicalName(GUID* commandName) override;
    IFACEMETHODIMP GetState(IShellItemArray* items, BOOL okToBeSlow, EXPCMDSTATE* commandState) override;
    IFACEMETHODIMP Invoke(IShellItemArray* items, IBindCtx* bindCtx) override;
    IFACEMETHODIMP GetFlags(EXPCMDFLAGS* flags) override;
    IFACEMETHODIMP EnumSubCommands(IEnumExplorerCommand** enumCommands) override;

private:
    GroupChild data_;
    LONG refCount_ = 1;
};

// IEnumExplorerCommand over the group's children, in config order.
class GroupChildEnumerator final : public IEnumExplorerCommand {
public:
    explicit GroupChildEnumerator(const std::vector<GroupChild>& items);
    ~GroupChildEnumerator();

    IFACEMETHODIMP QueryInterface(REFIID riid, void** object) override;
    IFACEMETHODIMP_(ULONG) AddRef() override;
    IFACEMETHODIMP_(ULONG) Release() override;

    IFACEMETHODIMP Next(ULONG count, IExplorerCommand** commands, ULONG* fetched) override;
    IFACEMETHODIMP Skip(ULONG count) override;
    IFACEMETHODIMP Reset() override;
    IFACEMETHODIMP Clone(IEnumExplorerCommand** clone) override;

private:
    std::vector<GroupChildCommand*> items_; // holds one ref each
    size_t cursor_ = 0;
    LONG refCount_ = 1;
};
