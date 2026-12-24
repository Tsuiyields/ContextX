#pragma once

#include <windows.h>

// Module-wide state shared between dllmain.cpp, dll_exports.cpp and the COM
// classes. DllCanUnloadNow relies on the object/lock counters so the DLL only
// unloads once Explorer (or the dllhost surrogate) is done with it.

extern HMODULE g_hModule;

LONG ModuleAddRefObject();
LONG ModuleReleaseObject();

void ModuleLockServer(BOOL lock);
