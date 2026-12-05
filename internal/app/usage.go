package app

import (
	"fmt"
	"io"
)

func usage(out io.Writer) {
	_, _ = fmt.Fprint(out, `sdk - developer tool version manager

Usage:
  sdk remote <tool> [--refresh] [--pre]
                                       List official remote versions
  sdk available <tool> [--refresh] [--pre]
                                       Alias of remote
  sdk install <tool> [version] [--path <directory>] [--default|--no-default] [--pre]
                                       Install a release. 21, 1.26 and 22 select the newest match
  sdk update [tool] [--check] [--pre] [--default|--no-default] [--prune]
                                       Update managed tools, or only check available updates
  sdk list [tool] [--json]             List registered versions
  sdk current [tool] [--json]          Print current versions, optionally for one tool
  sdk default <tool> <version>         Set the global default version
  sdk use <tool> <version>             Compatibility alias for default
  sdk uninstall <tool> <version>       Uninstall a version and clear it if it is default
  sdk uninstall rustup                 Remove rustup and all Rust toolchains
  sdk prune [--yes]                    Remove managed versions that are not default or project-pinned
  sdk exec [--global] -- <command> [args...]
                                       Run a command with the project SDK environment
  sdk env [--project] [--powershell|--fish]
                                       Print shell environment; project versions override defaults
  sdk prompt                           Print active tool versions on one line
  sdk doctor [--json]                  Diagnose installations, current links, and environment
  sdk clean                            Remove incomplete SDK tool downloads
  sdk path <tool>                      Print the current tool directory
  sdk which <tool>                     Print the current tool executable path
  sdk project init                     Create .sdk-version from current defaults
  sdk project set <tool> <version>     Set a version in .sdk-version in the current directory
  sdk project local set <tool> <version>
                                       Set a version in .sdk-version.local
  sdk project local unset <tool>       Remove a tool from .sdk-version.local
  sdk project local remove             Remove .sdk-version.local in the current directory
  sdk project env [list]               Show environment variables in .sdk-version
  sdk project env set <name> <value>   Set a project environment variable
  sdk project env unset <name>         Remove a project environment variable
  sdk project install                  Install versions pinned by the merged project files
  sdk project status [--json]          Check pinned versions and their installations
  sdk project unset <tool>             Remove a tool version from .sdk-version in the current directory
  sdk project remove                   Remove the nearest .sdk-version file
  sdk project list                     Show the merged project versions
  sdk project import [--replace]       Import versions from SDKMAN, nvm, Go, Gradle, or Maven files
  sdk project lock                     Pin official checksums in the current directory
  sdk setup <bash|zsh|fish|powershell> Add sdk initialization to the shell profile
  sdk completion <bash|zsh|fish|powershell>
                                       Print a shell completion script
  sdk mcp serve                        Run the MCP server over stdio
  sdk rustup <args...>                 Run rustup with automatic installation
  sdk selfupdate [version]             Update sdk from a GitHub Release
  sdk version                          Print the sdk version

Supported tools: java, nodejs, maven, mvnd, gradle, rust, go
Java vendors: -tem, -zulu, -corretto, -graal, -liberica, -ms, -semeru
State location: $SDK_HOME (or ~/.sdk)
Download mirrors: $SDK_HOME/config.json
`)
}
