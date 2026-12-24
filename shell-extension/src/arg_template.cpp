#include "arg_template.h"

#include <windows.h>
#include <shellapi.h>

#include <memory>
#include <string_view>

namespace arg_template {
namespace {
constexpr std::wstring_view kTokens[] = {
    L"{file}", L"{files}", L"{selection}", L"{folder}", L"{filename}", L"{directory}"
};

std::wstring Value(std::wstring_view token, const std::vector<std::wstring>& paths,
                   const std::wstring& folder) {
    if (token == L"{folder}") return folder;
    if (paths.empty()) return {};
    if (token == L"{filename}") return FileNameOnly(paths.front());
    if (token == L"{directory}") return ParentDirectory(paths.front());
    return paths.front();
}

struct FreeArgv {
    void operator()(LPWSTR* argv) const { LocalFree(argv); }
};
}  // namespace

std::wstring Quote(const std::wstring& s) {
    std::wstring out = L"\"";
    size_t slashes = 0;
    for (wchar_t c : s) {
        if (c == L'\\') {
            ++slashes;
        } else {
            out.append(c == L'"' ? slashes * 2 + 1 : slashes, L'\\');
            out += c;
            slashes = 0;
        }
    }
    out.append(slashes * 2, L'\\');
    return out + L'"';
}

std::wstring ParentDirectory(const std::wstring& path) {
    const size_t slash = path.find_last_of(L"\\/");
    if (slash == std::wstring::npos) return {};
    // Keep the separator for drive roots: C: is drive-relative, not C:\.
    return path.substr(0, slash + (slash > 0 && path[slash - 1] == L':' ? 1 : 0));
}

std::wstring FileNameOnly(const std::wstring& path) {
    const size_t slash = path.find_last_of(L"\\/");
    return slash == std::wstring::npos ? path : path.substr(slash + 1);
}

bool UsesTemplate(const std::wstring& tmpl) {
    for (auto token : kTokens) {
        if (tmpl.find(token) != std::wstring::npos) return true;
    }
    return false;
}

std::wstring BuildParameters(const std::wstring& tmpl,
                             const std::vector<std::wstring>& paths,
                             const std::wstring& folder) {
    int argc = 0;
    const std::unique_ptr<LPWSTR, FreeArgv> argv(
        CommandLineToArgvW((L"contextx " + tmpl).c_str(), &argc));
    if (!argv) return {};

    std::wstring out;
    const auto append = [&out](const std::wstring& arg) {
        if (!out.empty()) out += L' ';
        if (arg.empty() || arg.find_first_of(L" \t\"") != std::wstring::npos ||
            arg.find(L'\\') != std::wstring::npos) {
            out += Quote(arg);
        } else {
            out += arg;
        }
    };
    bool expanded = false;
    for (int i = 1; i < argc; ++i) {
        const std::wstring_view arg(argv.get()[i]);
        if (arg == L"{files}" || arg == L"{selection}") {
            expanded = true;
            for (const auto& path : paths) append(path);
            continue;
        }
        std::wstring value;
        for (size_t at = 0; at < arg.size();) {
            bool replaced = false;
            if (arg[at] == L'{') {
                for (auto token : kTokens) {
                    if (arg.substr(at, token.size()) != token) continue;
                    value += Value(token, paths, folder);
                    at += token.size();
                    replaced = expanded = true;
                    break;
                }
            }
            if (!replaced) value += arg[at++];
        }
        if (!value.empty() || arg.empty()) append(value);
    }
    if (!expanded) {
        for (const auto& path : paths) append(path);
    }
    return out;
}
}  // namespace arg_template
