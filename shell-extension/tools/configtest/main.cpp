// configtest — standalone diagnostic for the shell.json config loader.
// Links config_manager.cpp directly so failures can be isolated from COM.

#include "config_manager.h"

#include <stdio.h>

int wmain() {
    for (int slot = 1; slot <= 8; ++slot) {
        config_manager::ProgramConfig cfg;
        const bool found = config_manager::FindSlot(slot, cfg);
        if (found) {
            wprintf(L"slot %d: \"%s\" exe=%s icon=%s enabled=%d\n", slot, cfg.name.c_str(),
                    cfg.executable.c_str(), cfg.icon_path.c_str(), cfg.enabled ? 1 : 0);
        } else {
            wprintf(L"slot %d: <none>\n", slot);
        }
    }

    const config_manager::LoadStatus st = config_manager::LastLoadStatus();
    wprintf(L"diagnostics: path=%s resolved=%d found=%d read=%d parse=%d errOffset=%d\n",
            config_manager::ConfigFilePath().c_str(), st.pathResolved ? 1 : 0,
            st.fileFound ? 1 : 0, st.readOk ? 1 : 0, st.parseOk ? 1 : 0, st.parseErrorOffset);
    return 0;
}
