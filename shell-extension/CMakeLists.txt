cmake_minimum_required(VERSION 3.24)
project(ContextXShellExtension LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

# Static CRT: the DLL loads inside Explorer's dllhost surrogate and must not
# depend on a redistributable being installed there.
set(CMAKE_MSVC_RUNTIME_LIBRARY "MultiThreaded$<$<CONFIG:Debug>:Debug>")

add_library(ContextMenu SHARED
    src/dllmain.cpp
    src/dll_exports.cpp
    src/command_handler.cpp
    src/class_factory.cpp
    src/arg_template.cpp
    src/config_manager.cpp
    src/shellex_proxy.cpp
    src/legacy_menu.cpp
    src/shell_item_helper.cpp
    src/subcommands.cpp
    src/ContextMenu.def
)
target_include_directories(ContextMenu PRIVATE include)
target_compile_definitions(ContextMenu PRIVATE UNICODE _UNICODE WIN32_LEAN_AND_MEAN NOMINMAX)
target_compile_options(ContextMenu PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(ContextMenu PRIVATE ole32 shlwapi shell32 user32 uuid)
set_target_properties(ContextMenu PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
    LIBRARY_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)

add_executable(TestCommand WIN32
    tools/testcommand/main.cpp
)

add_executable(ContextXMenuWorker WIN32 tools/menuworker/main.cpp src/legacy_menu.cpp)
target_include_directories(ContextXMenuWorker PRIVATE include)
target_compile_definitions(ContextXMenuWorker PRIVATE UNICODE _UNICODE WIN32_LEAN_AND_MEAN NOMINMAX)
target_compile_options(ContextXMenuWorker PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(ContextXMenuWorker PRIVATE ole32 shell32 user32 uuid)
set_target_properties(ContextXMenuWorker PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)
target_compile_definitions(TestCommand PRIVATE UNICODE _UNICODE)
target_compile_options(TestCommand PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(TestCommand PRIVATE user32 shell32)
set_target_properties(TestCommand PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)

add_executable(ContextXDllSmoke
    tools/dllsmoke/main.cpp
)
target_include_directories(ContextXDllSmoke PRIVATE ${CMAKE_CURRENT_SOURCE_DIR})
target_compile_definitions(ContextXDllSmoke PRIVATE UNICODE _UNICODE)
target_compile_options(ContextXDllSmoke PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(ContextXDllSmoke PRIVATE ole32 shlwapi shell32)
set_target_properties(ContextXDllSmoke PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)

# Standalone config-loader diagnostic (no COM): reports per-slot config and
# stage-by-stage load status for the shell.json snapshot.
add_executable(ContextXConfigTest
    tools/configtest/main.cpp
    src/config_manager.cpp
)
target_include_directories(ContextXConfigTest PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/include)
target_compile_definitions(ContextXConfigTest PRIVATE UNICODE _UNICODE)
target_compile_options(ContextXConfigTest PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(ContextXConfigTest PRIVATE shell32 ole32)
set_target_properties(ContextXConfigTest PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)

# Pure-function checks for the argument template engine.
add_executable(ArgTest
    tools/argtest/main.cpp
    src/arg_template.cpp
)
target_include_directories(ArgTest PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/include)
target_compile_definitions(ArgTest PRIVATE UNICODE _UNICODE)
target_compile_options(ArgTest PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(ArgTest PRIVATE shell32)
set_target_properties(ArgTest PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)

# Enumerates a shellex handler's items (live COM instantiation) as JSON.
add_executable(MenuEnum
    tools/menuenum/main.cpp
    src/legacy_menu.cpp
)
target_include_directories(MenuEnum PRIVATE include)
target_compile_definitions(MenuEnum PRIVATE UNICODE _UNICODE)
target_compile_options(MenuEnum PRIVATE /W4 /permissive- /utf-8)
target_link_libraries(MenuEnum PRIVATE ole32 shell32 user32 uuid)
set_target_properties(MenuEnum PROPERTIES
    RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin/$<CONFIG>"
)
