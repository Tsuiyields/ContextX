// MenuEnum — enumerates the items a shellex context-menu handler adds.
//
// Usage: MenuEnum.exe <clsid-with-braces> <probe-path> [more-probe-paths...]
//
// Instantiates the handler (CoCreateInstance), feeds it a real selection via
// IShellExtInit::Initialize, collects its items through QueryContextMenu and
// prints one JSON object per leaf item:
//   {"display": "...", "verb": "...", "index": n}
// Exit code 0 = at least the handler activated (even with zero items).

#include <windows.h>
#include <shobjidl.h>
#include <shlobj.h>
#include "shellex_proxy.h"

#include <iostream>
#include <string>
#include <vector>

namespace {

std::string ToUtf8(const std::wstring& s) {
    if (s.empty()) return "";
    int size = WideCharToMultiByte(CP_UTF8, 0, s.c_str(), (int)s.size(), nullptr, 0, nullptr, nullptr);
    std::string out(size, 0);
    WideCharToMultiByte(CP_UTF8, 0, s.c_str(), (int)s.size(), out.data(), size, nullptr, nullptr);
    return out;
}

std::wstring JsonEscape(const std::wstring& s) {
    std::wstring out;
    for (wchar_t c : s) {
        switch (c) {
            case L'"': out += L"\\\""; break;
            case L'\\': out += L"\\\\"; break;
            case L'\n': out += L"\\n"; break;
            case L'\r': out += L"\\r"; break;
            case L'\t': out += L"\\t"; break;
            default:
                if (c < 0x20) {
                    wchar_t buf[8];
                    swprintf(buf, 8, L"\\u%04x", c);
                    out += buf;
                } else {
                    out += c;
                }
        }
    }
    return out;
}

void EmitUtf8(const std::string& line) {
    fwrite(line.data(), 1, line.size(), stdout);
    fputc('\n', stdout);
    fflush(stdout);
}

}  // namespace

int wmain(int argc, wchar_t** argv) {
    if (argc < 3) {
        std::wcerr << L"usage: MenuEnum.exe <clsid> <probe-path> [more-probe-paths...]\n";
        return 2;
    }
    CLSID clsid{};
    if (FAILED(CLSIDFromString(argv[1], &clsid))) return 2;
    const HRESULT init = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    if (FAILED(init)) return 1;

    HRESULT lastError = E_FAIL;
    bool readAny = false;
    for (int i = 2; i < argc; ++i) {
        std::vector<ShellexMenuItem> items;
        const HRESULT hr = ReadLegacyShellexMenu(clsid, {argv[i]}, items);
        if (FAILED(hr)) {
            lastError = hr;
            continue;
        }
        readAny = true;
        for (const auto& item : items) {
            const auto json = L"{\"display\":\"" + JsonEscape(item.title) +
                L"\",\"verb\":\"" + JsonEscape(item.verb) +
                L"\",\"index\":" + std::to_wstring(item.offset) + L"}";
            EmitUtf8(ToUtf8(json));
        }
    }
    CoUninitialize();
    if (!readAny) {
        std::wcerr << L"menu read failed: 0x" << std::hex << static_cast<unsigned>(lastError) << L"\n";
    }
    return readAny ? 0 : 1;
}
