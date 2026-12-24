#pragma once

#include <string>
#include <vector>

// Argument template engine (doc §7.1). Supported placeholders:
//   {file}      first selection, quoted
//   {files}     all selections, quoted, space-separated
//   {selection} alias of {files}
//   {folder}    current folder (background) or the single selected folder
//   {filename}  first selection's file name only, quoted
//   {directory} first selection's parent directory, quoted
// Unknown {tokens} are preserved verbatim. When the template references no
// known placeholder, the quoted selections are appended — so "--flag" style
// argument strings keep working without templates.
namespace arg_template {

bool UsesTemplate(const std::wstring& tmpl);

std::wstring Quote(const std::wstring& s);
std::wstring ParentDirectory(const std::wstring& path);
std::wstring FileNameOnly(const std::wstring& path);

// Builds the ShellExecuteEx lpParameters string.
std::wstring BuildParameters(const std::wstring& tmpl,
                             const std::vector<std::wstring>& paths,
                             const std::wstring& folder);

}  // namespace arg_template
