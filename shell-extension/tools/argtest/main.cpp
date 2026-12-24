// ArgTest — pure-function checks for the argument template engine.
// Exit code 0 = all assertions passed.

#include "arg_template.h"

#include <stdio.h>

#include <string>
#include <vector>

namespace {

int failures = 0;

void Check(const char* name, const std::wstring& got, const std::wstring& want) {
    if (got == want) {
        wprintf(L"ok: %hs\n", name);
    } else {
        ++failures;
        wprintf(L"FAIL: %hs\n  got  = %s\n  want = %s\n", name, got.c_str(), want.c_str());
    }
}

}  // namespace

int wmain() {
    using namespace arg_template;
    const std::vector<std::wstring> two = {LR"(D:\a b\x.txt)", LR"(D:\c\y.md)"};
    const std::vector<std::wstring> one = {LR"(D:\a b\x.txt)"};
    const std::wstring folder = LR"(D:\demo)";

    Check("empty template appends all", BuildParameters(L"", two, folder), LR"("D:\a b\x.txt" "D:\c\y.md")");
    Check("file takes first", BuildParameters(L"{file}", two, folder), LR"("D:\a b\x.txt")");
    Check("quoted placeholder stays a single argument", BuildParameters(L"\"{file}\"", one, folder),
          LR"("D:\a b\x.txt")");
    Check("drive root is not drive-relative", ParentDirectory(LR"(D:\x.txt)"), LR"(D:\)");
    Check("trailing slash is escaped", BuildParameters(L"{folder}", {}, LR"(D:\)"), LR"("D:\\")");
    Check("files joins all", BuildParameters(L"{files}", two, folder), LR"("D:\a b\x.txt" "D:\c\y.md")");
    const std::vector<std::wstring> many(20, LR"(D:\a b\x.txt)");
    std::wstring expected;
    for (const auto& path : many) {
        if (!expected.empty()) expected += L' ';
        expected += Quote(path);
    }
    Check("all forwards more than 16 paths", BuildParameters(L"{files}", many, folder), expected);
    Check("selection alias", BuildParameters(L"{selection}", two, folder), LR"("D:\a b\x.txt" "D:\c\y.md")");
    Check("folder quoted", BuildParameters(L"/K cd /d {folder}", {}, folder), LR"(/K cd /d "D:\demo")");
    Check("filename only", BuildParameters(L"{filename}", one, folder), L"x.txt");
    Check("directory of first", BuildParameters(L"-d {directory}", one, folder), LR"(-d "D:\a b")");
    // Unknown tokens read as plain args → UsesTemplate=false → paths append.
    Check("unknown token appends", BuildParameters(L"-x {weird}", one, folder), LR"(-x {weird} "D:\a b\x.txt")");
    Check("mixed template", BuildParameters(L"{file} --workdir {directory}", one, folder),
          LR"("D:\a b\x.txt" --workdir "D:\a b")");
    Check("no-template args append", BuildParameters(L"--verbose", one, folder), LR"(--verbose "D:\a b\x.txt")");
    Check("unclosed brace kept", BuildParameters(L"{file", one, folder), LR"({file "D:\a b\x.txt")");
    Check("empty selection empty file", BuildParameters(L"({file})", {}, folder), L"()");
    Check("UsesTemplate positive", std::wstring(UsesTemplate(L"open {file}") ? L"y" : L"n"), L"y");
    Check("UsesTemplate negative", std::wstring(UsesTemplate(L"plain args") ? L"y" : L"n"), L"n");
    Check("ParentDirectory", ParentDirectory(LR"(D:\x\y\z.txt)"), LR"(D:\x\y)");
    Check("FileNameOnly", FileNameOnly(LR"(D:\x\y\z.txt)"), L"z.txt");

    if (failures) {
        wprintf(L"ARGTEST FAIL (%d)\n", failures);
        return 1;
    }
    wprintf(L"ARGTEST PASS\n");
    return 0;
}
