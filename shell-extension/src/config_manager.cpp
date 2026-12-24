#include "config_manager.h"

#include <shlobj.h>

#include <charconv>
#include <cstring>
#include <vector>

namespace config_manager {
namespace {

constexpr wchar_t kConfigRelativeDir[] = L"ContextX\\config";
constexpr wchar_t kConfigFileName[] = L"shell.json";
constexpr ULONGLONG kMaxConfigBytes = 1 * 1024 * 1024;

// ---------------------------------------------------------------------------
// Minimal JSON subset parser (doc §6 shape). No dependencies; any deviation
// from valid JSON makes the whole load fail, never half-populate.
// ---------------------------------------------------------------------------
struct JsonParser {
    const char* p;
    const char* end;
    bool ok = true;
    const char* failPos = nullptr;  // first hard-failure position

    bool fail() {
        if (ok) {
            ok = false;
            failPos = p;
        }
        return false;
    }

    void SkipWs() {
        while (p < end && (*p == ' ' || *p == '\t' || *p == '\n' || *p == '\r')) ++p;
    }

    bool Consume(char c) {
        if (p < end && *p == c) { ++p; return true; }
        return fail();
    }

    // Lookahead for OPTIONAL separators (empty container checks). Unlike
    // Consume, a mismatch here is a normal "no" answer, not a parse error,
    // so it must not poison ok.
    bool ConsumeOpt(char c) {
        if (p < end && *p == c) { ++p; return true; }
        return false;
    }

    bool ConsumeWord(const char* word) {
        SkipWs();
        const size_t len = strlen(word);
        if (static_cast<size_t>(end - p) >= len && memcmp(p, word, len) == 0) { p += len; return true; }
        return fail();
    }

    // Literal check that may legitimately fail (true-vs-false dispatch):
    // mismatch is a "no", not a parse error, so ok stays clean.
    bool ConsumeWordOpt(const char* word) {
        SkipWs();
        const size_t len = strlen(word);
        if (static_cast<size_t>(end - p) >= len && memcmp(p, word, len) == 0) { p += len; return true; }
        return false;
    }

    void AppendUtf8(unsigned cp, std::string& out) {
        if (cp < 0x80) {
            out += static_cast<char>(cp);
        } else if (cp < 0x800) {
            out += static_cast<char>(0xC0 | (cp >> 6));
            out += static_cast<char>(0x80 | (cp & 0x3F));
        } else if (cp < 0x10000) {
            out += static_cast<char>(0xE0 | (cp >> 12));
            out += static_cast<char>(0x80 | ((cp >> 6) & 0x3F));
            out += static_cast<char>(0x80 | (cp & 0x3F));
        } else {
            out += static_cast<char>(0xF0 | (cp >> 18));
            out += static_cast<char>(0x80 | ((cp >> 12) & 0x3F));
            out += static_cast<char>(0x80 | ((cp >> 6) & 0x3F));
            out += static_cast<char>(0x80 | (cp & 0x3F));
        }
    }

    bool ParseHex4(unsigned& code) {
        code = 0;
        if (end - p < 4) return fail();
        for (int i = 0; i < 4; ++i) {
            const char c = *p++;
            code <<= 4;
            if (c >= '0' && c <= '9') code |= static_cast<unsigned>(c - '0');
            else if (c >= 'a' && c <= 'f') code |= static_cast<unsigned>(c - 'a' + 10);
            else if (c >= 'A' && c <= 'F') code |= static_cast<unsigned>(c - 'A' + 10);
            else return fail();
        }
        return true;
    }

    bool ParseString(std::string& out) {
        SkipWs();
        out.clear();
        if (p >= end || *p != '"') return fail();
        ++p;
        while (p < end) {
            const char c = *p++;
            if (c == '"') return true;
            if (c != '\\') { out += c; continue; }
            if (p >= end) return fail();
            const char e = *p++;
            switch (e) {
                case '"': out += '"'; break;
                case '\\': out += '\\'; break;
                case '/': out += '/'; break;
                case 'b': out += '\b'; break;
                case 'f': out += '\f'; break;
                case 'n': out += '\n'; break;
                case 'r': out += '\r'; break;
                case 't': out += '\t'; break;
                case 'u': {
                    unsigned code = 0;
                    if (!ParseHex4(code)) return false;
                    if (code >= 0xD800 && code <= 0xDBFF && end - p >= 6 && p[0] == '\\' && p[1] == 'u') {
                        p += 2;
                        unsigned low = 0;
                        if (!ParseHex4(low)) return false;
                        if (low >= 0xDC00 && low <= 0xDFFF) {
                            code = 0x10000 + ((code - 0xD800) << 10) + (low - 0xDC00);
                        }
                    }
                    AppendUtf8(code, out);
                    break;
                }
                default:
                    return fail();
            }
        }
        return fail();  // unterminated string
    }

    bool ParseInt(int& value) {
        SkipWs();
        const auto parsed = std::from_chars(p, end, value);
        if (parsed.ec != std::errc()) return fail();
        p = parsed.ptr;
        return true;
    }

    bool SkipValue(unsigned depth = 0) {
        if (depth >= 32) return fail();
        SkipWs();
        if (p >= end) return fail();
        const char c = *p;
        if (c == '"') { std::string tmp; return ParseString(tmp); }
        if (c == 't') return ConsumeWord("true");
        if (c == 'f') return ConsumeWord("false");
        if (c == 'n') return ConsumeWord("null");
        if (c == '-' || (c >= '0' && c <= '9')) {
            while (p < end && (*p == '-' || *p == '+' || *p == '.' || *p == 'e' || *p == 'E' ||
                               (*p >= '0' && *p <= '9'))) ++p;
            return true;
        }
        if (c == '[') {
            ++p; SkipWs();
            if (ConsumeOpt(']')) return true;
            for (;;) {
                if (!SkipValue(depth + 1)) return false;
                SkipWs();
                if (ConsumeOpt(',')) { SkipWs(); continue; }
                return Consume(']');
            }
        }
        if (c == '{') {
            ++p; SkipWs();
            if (ConsumeOpt('}')) return true;
            for (;;) {
                SkipWs();
                std::string key;
                if (!ParseString(key)) return false;
                SkipWs();
                if (!Consume(':')) return false;
                if (!SkipValue(depth + 1)) return false;
                SkipWs();
                if (ConsumeOpt(',')) continue;
                return Consume('}');
            }
        }
        return fail();
    }

    static bool Utf8ToWide(const std::string& in, std::wstring& out) {
        if (in.empty()) { out.clear(); return true; }
        if (in.find('\0') != std::string::npos) return false;
        const int needed = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS,
                                               in.data(), static_cast<int>(in.size()), nullptr, 0);
        if (needed <= 0) return false;
        out.resize(static_cast<size_t>(needed));
        return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, in.data(),
                                   static_cast<int>(in.size()), out.data(), needed) > 0;
    }
};

bool ReadFileBytes(const std::wstring& path, std::vector<char>& bytes) {
    HANDLE handle = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                                nullptr, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (handle == INVALID_HANDLE_VALUE) return false;
    LARGE_INTEGER size = {};
    bool result = false;
    if (GetFileSizeEx(handle, &size) && size.QuadPart >= 0 && static_cast<ULONGLONG>(size.QuadPart) <= kMaxConfigBytes) {
        bytes.resize(static_cast<size_t>(size.QuadPart));
        DWORD read = 0;
        result = ReadFile(handle, bytes.data(), static_cast<DWORD>(bytes.size()), &read, nullptr) &&
                 read == bytes.size();
    }
    CloseHandle(handle);
    return result;
}

const std::wstring& ConfigPath() {
    static const std::wstring path = [] {
        const DWORD size = GetEnvironmentVariableW(L"LOCALAPPDATA", nullptr, 0);
        if (size > 1) {
            std::wstring localDir(size, L'\0');
            const DWORD length = GetEnvironmentVariableW(L"LOCALAPPDATA", localDir.data(), size);
            if (length > 0 && length < size) {
                localDir.resize(length);
                return localDir + L"\\" + kConfigRelativeDir + L"\\" + kConfigFileName;
            }
        }
        std::wstring built;
        PWSTR local = nullptr;
        if (SUCCEEDED(SHGetKnownFolderPath(FOLDERID_LocalAppData, 0, nullptr, &local))) {
            built = std::wstring(local) + L"\\" + kConfigRelativeDir + L"\\" + kConfigFileName;
            CoTaskMemFree(local);
        }
        return built;
    }();
    return path;
}

struct Cache {
    SRWLOCK lock = SRWLOCK_INIT;
    bool stampValid = false;   // false = force reload on next lookup
    FILETIME stamp = {};
    bool loadFailed = false;   // last load failed; retry only on stamp change
    std::vector<ProgramConfig> programs;
    LoadStatus status;
};

Cache g_cache;

// Parses { "file": bool, ... } and the group children array. Both share the
// same JSON subset walker.
// Parses { "file": bool, "directory": bool, "background": bool }; unknown
// keys are skipped. Missing keys stay false.
bool LoadScopes(JsonParser& jp, ProgramScopes& scopes) {
    jp.SkipWs();
    if (!jp.Consume('{')) return false;
    jp.SkipWs();
    if (jp.ConsumeOpt('}')) return true;
    for (;;) {
        jp.SkipWs();
        std::string key;
        if (!jp.ParseString(key)) return false;
        jp.SkipWs();
        if (!jp.Consume(':')) return false;

        bool* target = nullptr;
        if (key == "file") target = &scopes.file;
        else if (key == "directory") target = &scopes.directory;
        else if (key == "background") target = &scopes.background;

        if (target) {
            if (jp.ConsumeWordOpt("true")) {
                *target = true;
            } else if (!jp.ConsumeWordOpt("false")) {
                jp.fail();
                return false;
            }
        } else {
            if (!jp.SkipValue()) return false;
        }

        jp.SkipWs();
        if (jp.ConsumeOpt(',')) continue;
        return jp.Consume('}');
    }
}

bool LoadExtensions(JsonParser& jp, ProgramConfig& cfg) {
    jp.SkipWs();
    if (!jp.Consume('{')) return false;
    jp.SkipWs();
    if (jp.ConsumeOpt('}')) return true;
    for (;;) {
        std::string key;
        jp.SkipWs();
        if (!jp.ParseString(key)) return false;
        jp.SkipWs();
        if (!jp.Consume(':')) return false;
        jp.SkipWs();
        if (key == "match_all") {
            cfg.match_all_extensions = jp.ConsumeWordOpt("true");
            if (!cfg.match_all_extensions && !jp.ConsumeWord("false")) return false;
        } else if (key == "items" && !jp.ConsumeWordOpt("null")) {
            if (!jp.Consume('[')) return false;
            jp.SkipWs();
            if (!jp.ConsumeOpt(']')) {
                for (;;) {
                    std::string item;
                    std::wstring extension;
                    jp.SkipWs();
                    if (!jp.ParseString(item) || !JsonParser::Utf8ToWide(item, extension)) return jp.fail();
                    cfg.extensions.push_back(std::move(extension));
                    jp.SkipWs();
                    if (!jp.ConsumeOpt(',')) break;
                }
                if (!jp.Consume(']')) return false;
            }
        } else if (key != "items" && !jp.SkipValue()) {
            return false;
        }
        jp.SkipWs();
        if (!jp.ConsumeOpt(',')) return jp.Consume('}');
    }
}

// Parses [{ "name": ..., "executable": ..., "arguments": ..., "icon_path": ... }, ...]
bool LoadChildren(JsonParser& jp, std::vector<GroupChild>& children) {
    jp.SkipWs();
    if (!jp.Consume('[')) return false;
    jp.SkipWs();
    if (jp.ConsumeOpt(']')) return true;
    for (;;) {
        jp.SkipWs();
        GroupChild child;
        if (!jp.Consume('{')) return false;
        jp.SkipWs();
        if (!jp.ConsumeOpt('}')) {
            for (;;) {
                jp.SkipWs();
                std::string key;
                if (!jp.ParseString(key)) return false;
                jp.SkipWs();
                if (!jp.Consume(':')) return false;

                std::wstring* target = nullptr;
                if (key == "name") target = &child.name;
                else if (key == "executable") target = &child.executable;
                else if (key == "arguments") target = &child.arguments;
                else if (key == "icon_path") target = &child.icon_path;

                if (target) {
                    std::string s;
                    if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, *target)) { jp.fail(); return false; }
                } else {
                    if (!jp.SkipValue()) return false;
                }

                jp.SkipWs();
                if (jp.ConsumeOpt(',')) continue;
                break;
            }
            jp.Consume('}');
        }
        if (!child.name.empty() && !child.executable.empty()) {
            children.push_back(std::move(child));
        }
        jp.SkipWs();
        if (jp.ConsumeOpt(',')) { jp.SkipWs(); continue; }
        return jp.Consume(']');
    }
}

void LoadProgramObject(JsonParser& jp, ProgramConfig& cfg) {
    // Caller positioned at '{'. Walks known keys; skips everything else.
    ++jp.p;
    jp.SkipWs();
    if (!jp.ok) return;
    if (jp.ConsumeOpt('}')) return;
    for (;;) {
        jp.SkipWs();
        std::string key;
        if (!jp.ParseString(key)) return;
        jp.SkipWs();
        if (!jp.Consume(':')) return;
        if (key == "slot_id") {
            if (!jp.ParseInt(cfg.slot_id)) return;
        } else if (key == "name") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.name)) { jp.fail(); return; }
        } else if (key == "clsid") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.clsid)) { jp.fail(); return; }
        } else if (key == "executable") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.executable)) { jp.fail(); return; }
        } else if (key == "arguments") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.arguments)) { jp.fail(); return; }
        } else if (key == "working_directory") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.working_directory)) { jp.fail(); return; }
        } else if (key == "icon_path") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.icon_path)) { jp.fail(); return; }
        } else if (key == "multi_file_mode") {
            std::string s;
            if (!jp.ParseString(s) || !JsonParser::Utf8ToWide(s, cfg.multi_file_mode)) { jp.fail(); return; }
        } else if (key == "scopes") {
            if (!LoadScopes(jp, cfg.scopes)) return;
        } else if (key == "extensions") {
            if (!LoadExtensions(jp, cfg)) return;
        } else if (key == "is_group") {
            if (jp.ConsumeWordOpt("true")) {
                cfg.is_group = true;
            } else if (!jp.ConsumeWordOpt("false")) {
                jp.fail();
                return;
            }
        } else if (key == "children") {
            if (!LoadChildren(jp, cfg.children)) return;
        } else if (key == "enabled") {
            if (jp.ConsumeWordOpt("true")) {
                cfg.enabled = true;
            } else if (!jp.ConsumeWordOpt("false")) {
                jp.fail();
                return;
            }
        } else {
            if (!jp.SkipValue()) return;
        }
        jp.SkipWs();
        if (jp.ConsumeOpt(',')) continue;
        jp.Consume('}');
        return;
    }
}

bool ParseConfigTextImpl(const char* /*data*/, size_t /*len*/, std::vector<ProgramConfig>& out, JsonParser& jp) {
    jp.SkipWs();
    if (!jp.Consume('{')) return false;
    jp.SkipWs();
    int version = 0;
    bool programsSeen = false;

    for (;;) {
        jp.SkipWs();
        std::string key;
        if (!jp.ParseString(key)) return false;
        jp.SkipWs();
        if (!jp.Consume(':')) return false;

        if (key == "version") {
            if (!jp.ParseInt(version) || version != 1) return jp.fail();
        } else if (key == "programs") {
            if (programsSeen) return jp.fail();
            programsSeen = true;
            jp.SkipWs();
            if (!jp.Consume('[')) return false;
            jp.SkipWs();
            if (jp.ConsumeOpt(']')) { /* empty list */ } else {
                for (;;) {
                    ProgramConfig cfg;
                    LoadProgramObject(jp, cfg);
                    if (!jp.ok) return false;
                    // Legacy slot programs carry slot_id >= 1; dynamic
                    // per-program packages carry slot_id 0 + a "clsid".
                    if (cfg.slot_id > 0 || !cfg.clsid.empty()) out.push_back(std::move(cfg));
                    jp.SkipWs();
                    if (jp.ConsumeOpt(',')) { jp.SkipWs(); continue; }
                    if (!jp.Consume(']')) return false;
                    break;
                }
            }
        } else {
            if (!jp.SkipValue()) return false;
        }

        jp.SkipWs();
        if (jp.ConsumeOpt(',')) continue;
        return jp.Consume('}') && (version == 1 && programsSeen ? true : jp.fail());
    }
}

bool ParseConfigText(const char* data, size_t len, std::vector<ProgramConfig>& out, int* failOffset) {
    JsonParser jp{data, data + len};
    bool result = ParseConfigTextImpl(data, len, out, jp);
    jp.SkipWs();
    if (jp.p != jp.end) result = jp.fail();
    if (failOffset) {
        *failOffset = (result || !jp.failPos) ? -1 : static_cast<int>(jp.failPos - data);
    }
    return result;
}

// Lock must be held exclusively.
void ReloadIfNeededLocked() {
    const std::wstring& path = ConfigPath();
    g_cache.status.pathResolved = !path.empty();
    if (path.empty()) {
        g_cache.programs.clear();
        g_cache.status.fileFound = false;
        g_cache.status.readOk = false;
        g_cache.status.parseOk = false;
        return;
    }

    WIN32_FILE_ATTRIBUTE_DATA attrs = {};
    if (!GetFileAttributesExW(path.c_str(), GetFileExInfoStandard, &attrs)) {
        // Missing/unreadable file: hide everything, retry next call.
        g_cache.stampValid = false;
        g_cache.loadFailed = false;
        g_cache.programs.clear();
        g_cache.status.fileFound = false;
        g_cache.status.readOk = false;
        g_cache.status.parseOk = false;
        return;
    }
    g_cache.status.fileFound = true;

    const bool sameStamp = g_cache.stampValid &&
        attrs.ftLastWriteTime.dwLowDateTime == g_cache.stamp.dwLowDateTime &&
        attrs.ftLastWriteTime.dwHighDateTime == g_cache.stamp.dwHighDateTime;
    // A parse failure keeps the stamp so we do not re-parse on every lookup;
    // the next writer (Go backend) rewrites the file atomically, changing the
    // stamp and triggering a reload.
    if (sameStamp) return;

    g_cache.stamp = attrs.ftLastWriteTime;
    g_cache.stampValid = true;

    std::vector<char> bytes;
    std::vector<ProgramConfig> parsed;
    int failOffset = -1;
    const bool readOk = ReadFileBytes(path, bytes);
    if (!readOk) g_cache.stampValid = false; // Retry transient I/O errors.
    const bool parseOk = readOk && !bytes.empty() && ParseConfigText(bytes.data(), bytes.size(), parsed, &failOffset);
    g_cache.status.readOk = readOk;
    g_cache.status.parseOk = parseOk;
    g_cache.status.parseErrorOffset = parseOk ? -1 : failOffset;
    if (parseOk) {
        g_cache.programs = std::move(parsed);
        g_cache.loadFailed = false;
    } else {
        // Broken config: hide all commands (doc §6.3 — must not crash Explorer).
        g_cache.programs.clear();
        g_cache.loadFailed = true;
    }
}

}  // namespace

LoadStatus LastLoadStatus() {
    AcquireSRWLockShared(&g_cache.lock);
    const LoadStatus status = g_cache.status;
    ReleaseSRWLockShared(&g_cache.lock);
    return status;
}

std::wstring ConfigFilePath() {
    return ConfigPath();
}

bool FindSlot(int slot_id, ProgramConfig& out) {
    if (slot_id <= 0) return false;
    AcquireSRWLockExclusive(&g_cache.lock);
    ReloadIfNeededLocked();
    bool found = false;
    for (const ProgramConfig& cfg : g_cache.programs) {
        if (cfg.slot_id == slot_id) {
            out = cfg;
            found = true;
            break;
        }
    }
    ReleaseSRWLockExclusive(&g_cache.lock);
    return found;
}

void InvalidateCache() {
    AcquireSRWLockExclusive(&g_cache.lock);
    g_cache.stampValid = false;
    ReleaseSRWLockExclusive(&g_cache.lock);
}

bool FindByClsid(const wchar_t* clsid, ProgramConfig& out) {
    if (!clsid) return false;
    AcquireSRWLockExclusive(&g_cache.lock);
    ReloadIfNeededLocked();
    bool found = false;
    for (const ProgramConfig& cfg : g_cache.programs) {
        if (_wcsicmp(cfg.clsid.c_str(), clsid) == 0) {
            out = cfg;
            found = true;
            break;
        }
    }
    ReleaseSRWLockExclusive(&g_cache.lock);
    return found;
}

}  // namespace config_manager
