#pragma once

#include <windows.h>

#include <string>
#include <vector>

// Reads the shell.json config snapshot (doc §6) published by the Go backend
// and serves per-slot program settings to the command objects. The cache
// refreshes whenever the file's timestamp changes; parse failures leave the
// cache empty (all slots hidden) so a broken config can never crash or hang
// Explorer.
namespace config_manager {

struct ProgramScopes {
    bool file = false;
    bool directory = false;
    bool background = false;
};

// One entry of a group program's native submenu (EnumSubCommands).
struct GroupChild {
    std::wstring name;
    std::wstring executable; // exe path or shellex:// scheme
    std::wstring arguments;
    std::wstring icon_path;
};

struct ProgramConfig {
    int slot_id = 0;
    std::wstring clsid;            // "{GUID}" for dynamically registered packages
    std::wstring name;
    std::wstring executable;
    std::wstring arguments;        // raw template; substituted at Invoke time
    std::wstring working_directory;
    std::wstring icon_path;        // empty = menu shows without icon
    std::wstring multi_file_mode;  // all | first | disabled (doc §7.2)
    ProgramScopes scopes;
    bool match_all_extensions = true;
    std::vector<std::wstring> extensions;
    bool enabled = false;
    bool is_group = false;         // parent with ECF_HASSUBCOMMANDS submenu
    std::vector<GroupChild> children;
};

// Fills `out` with the config for a 1-based slot id. Returns false when the
// slot is absent or disabled-by-config (state callers treat as hidden).
bool FindSlot(int slot_id, ProgramConfig& out);

// Finds the program whose "clsid" field matches (case-insensitive braces
// form). Used by dynamically registered packages: DllGetClassObject receives
// arbitrary program CLSIDs and binds commands through this lookup.
bool FindByClsid(const wchar_t* clsid, ProgramConfig& out);

// Stage-by-stage result of the most recent load attempt (call after
// FindSlot). Exposed so the management UI can show why commands are hidden.
struct LoadStatus {
    bool pathResolved = false;  // %LOCALAPPDATA% resolved to a usable path
    bool fileFound = false;     // stat succeeded
    bool readOk = false;        // file read into memory
    bool parseOk = false;       // JSON parsed; programs populated
    int parseErrorOffset = -1;  // byte offset of first hard parse failure
};
LoadStatus LastLoadStatus();

// Absolute path the loader reads (for diagnostics in the UI).
std::wstring ConfigFilePath();

// Test hook: forces the next lookup to re-read the file.
void InvalidateCache();

}  // namespace config_manager
