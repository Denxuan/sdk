package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Denxuan/sdk/internal/store"
)

const (
	setupStart   = "# >>> sdk initialize >>>"
	setupEnd     = "# <<< sdk initialize <<<"
	bashInitFile = "init.bash"
	psInitFile   = "init.ps1"
	zshInitFile  = "init.zsh"
)

func setupShell(stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: sdk setup <bash|zsh|fish|powershell>")
	}
	shell := args[0]
	switch {
	case runtime.GOOS == "windows" && shell != "powershell":
		return errors.New("sdk setup supports Bash, Zsh, and fish on macOS/Linux and PowerShell on Windows")
	case runtime.GOOS != "windows" && shell != "bash" && shell != "zsh" && shell != "fish":
		return errors.New("sdk setup supports Bash, Zsh, and fish on macOS/Linux and PowerShell on Windows")
	}
	binary, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find sdk executable: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}
	sdkHome, err := filepath.Abs(stateStore.Home)
	if err != nil {
		return fmt.Errorf("resolve SDK home: %w", err)
	}
	if shell == "powershell" {
		return setupPowerShell(sdkHome, home, binary, out)
	}
	if shell == "fish" {
		return setupFish(sdkHome, home, binary, out)
	}
	configName, initName := "."+shell+"rc", shellInitFile(shell)
	initPath := filepath.Join(sdkHome, initName)
	if err := writeShellInitScript(initPath, shell, binary); err != nil {
		return err
	}
	configPath := filepath.Join(home, configName)
	if err := addShellInitialization(configPath, sdkHome, shell); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Created sdk shell script at %s\n", initPath)
	_, _ = fmt.Fprintf(out, "Added sdk initialization to %s\n", configPath)
	_, _ = fmt.Fprintf(out, "Run: source %s\n", configPath)
	return nil
}

func shellInitFile(shell string) string {
	if shell == "bash" {
		return bashInitFile
	}
	if shell == "powershell" {
		return psInitFile
	}
	return zshInitFile
}

func writeShellInitScript(path, shell, binary string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create SDK home: %w", err)
	}
	script := zshScript(binary)
	switch shell {
	case "bash":
		script = bashScript(binary)
	case "powershell":
		script = powershellScript(binary)
	case "fish":
		script = fishScript(binary)
	}
	if err := os.WriteFile(path, []byte(script), 0644); err != nil {
		return fmt.Errorf("write %s initialization script: %w", shell, err)
	}
	return nil
}

func addShellInitialization(configPath, sdkHome, shell string) error {
	contents, err := os.ReadFile(configPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s configuration: %w", shell, err)
	}
	block := zshInitialization(sdkHome)
	switch shell {
	case "bash":
		block = bashInitialization(sdkHome)
	case "powershell":
		block = powershellInitialization(sdkHome)
	case "fish":
		block = fishInitialization(sdkHome)
	}
	updated := replaceInitializationBlock(string(contents), block)
	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	if err := os.WriteFile(configPath, []byte(updated), 0644); err != nil {
		return fmt.Errorf("write %s configuration: %w", shell, err)
	}
	return nil
}

func setupPowerShell(sdkHome, home, binary string, out io.Writer) error {
	initPath := filepath.Join(sdkHome, psInitFile)
	if err := writeShellInitScript(initPath, "powershell", binary); err != nil {
		return err
	}
	profiles := []string{
		filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"),
		filepath.Join(home, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"),
	}
	for _, profile := range profiles {
		if err := addShellInitialization(profile, sdkHome, "powershell"); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Added sdk initialization to %s\n", profile)
	}
	_, _ = fmt.Fprintf(out, "Created sdk shell script at %s\n", initPath)
	_, _ = fmt.Fprintln(out, "Restart PowerShell to apply the environment.")
	return nil
}

func zshInitialization(sdkHome string) string {
	return fmt.Sprintf(`%s
export SDK_HOME=%q
if [ -r "$SDK_HOME/%s" ]; then
  source "$SDK_HOME/%s"
fi
%s
`, setupStart, sdkHome, zshInitFile, zshInitFile, setupEnd)
}

func setupFish(sdkHome, home, binary string, out io.Writer) error {
	initPath := filepath.Join(sdkHome, "init.fish")
	if err := writeShellInitScript(initPath, "fish", binary); err != nil {
		return err
	}
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		configDir = filepath.Join(home, ".config")
	}
	configPath := filepath.Join(configDir, "fish", "config.fish")
	if err := addShellInitialization(configPath, sdkHome, "fish"); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Created sdk shell script at %s\n", initPath)
	_, _ = fmt.Fprintf(out, "Added sdk initialization to %s\n", configPath)
	_, _ = fmt.Fprintln(out, "Open a new fish shell to apply the environment.")
	return nil
}

func fishInitialization(sdkHome string) string {
	return fmt.Sprintf("%s\nset -gx SDK_HOME %s\nsource %s\n%s\n",
		setupStart, fishQuote(sdkHome), fishQuote(filepath.Join(sdkHome, "init.fish")), setupEnd)
}

func zshScript(binary string) string {
	return fmt.Sprintf(`typeset -U path

_sdk_executable() {
  local bin
  bin=$(whence -p sdk 2>/dev/null || true)
  if [[ -n $bin ]]; then
    print -r -- "$bin"
  else
    print -r -- %q
  fi
}

_sdk_refresh_environment() {
  eval "$("$(_sdk_executable)" env --project)"
}

autoload -Uz add-zsh-hook
add-zsh-hook -d chpwd _sdk_refresh_environment 2>/dev/null
add-zsh-hook chpwd _sdk_refresh_environment

sdk() {
  "$(_sdk_executable)" "$@"
  local sdk_exit=$?

  case "$1" in
    default|use|install|update|uninstall|prune|exec)
      if [ "$sdk_exit" -eq 0 ]; then
        _sdk_refresh_environment
      fi
      ;;
    project)
      case "$2" in
        set|unset|remove|install|env|import|lock|local)
          if [ "$sdk_exit" -eq 0 ]; then
            _sdk_refresh_environment
          fi
          ;;
      esac
      ;;
  esac

  return "$sdk_exit"
}

_sdk_refresh_environment
`, binary)
}

func bashInitialization(sdkHome string) string {
	return fmt.Sprintf(`%s
export SDK_HOME=%q
if [ -r "$SDK_HOME/%s" ]; then
  source "$SDK_HOME/%s"
fi
%s
`, setupStart, sdkHome, bashInitFile, bashInitFile, setupEnd)
}

func powershellInitialization(sdkHome string) string {
	return fmt.Sprintf("%s\n$env:SDK_HOME = %s\n. (Join-Path $env:SDK_HOME %s)\n%s\n",
		setupStart, powershellQuote(sdkHome), powershellQuote(psInitFile), setupEnd)
}

func bashScript(binary string) string {
	return fmt.Sprintf(`_sdk_executable() {
  local bin
  bin=$(type -P sdk 2>/dev/null || true)
  if [ -n "$bin" ]; then
    printf '%%s\n' "$bin"
  else
    printf '%%s\n' %q
  fi
}

_sdk_refresh_environment() {
  eval "$("$(_sdk_executable)" env --project)"
}

_sdk_check_directory() {
  if [[ "$PWD" != "${_SDK_LAST_PWD-}" ]]; then
    _SDK_LAST_PWD=$PWD
    _sdk_refresh_environment
  fi
}

case ";${PROMPT_COMMAND-};" in
  *";_sdk_check_directory;"*) ;;
  *) PROMPT_COMMAND="_sdk_check_directory${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
esac

sdk() {
  "$(_sdk_executable)" "$@"
  local sdk_exit=$?

  case "$1" in
    default|use|install|update|uninstall|prune|exec)
      if [ "$sdk_exit" -eq 0 ]; then
        _sdk_refresh_environment
      fi
      ;;
    project)
      case "$2" in
        set|unset|remove|install|env|import|lock|local)
          if [ "$sdk_exit" -eq 0 ]; then
            _sdk_refresh_environment
          fi
          ;;
      esac
      ;;
  esac

  return "$sdk_exit"
}

_SDK_LAST_PWD=$PWD
_sdk_refresh_environment
`, binary)
}

func powershellScript(binary string) string {
	return fmt.Sprintf(`function global:Get-SdkExecutable {
  $cmd = Get-Command sdk -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($cmd) { return $cmd.Source }
  return %s
}
function global:Update-SdkEnvironment {
  $output = & (Get-SdkExecutable) env --powershell --project
  if ($LASTEXITCODE -eq 0) {
    Invoke-Expression ($output -join [Environment]::NewLine)
  }
}

function global:sdk {
  $sdkArgs = @($args)
  & (Get-SdkExecutable) @sdkArgs
  $sdkExit = $LASTEXITCODE
  $refresh = $false
  if ($sdkArgs.Count -gt 0) {
    switch ($sdkArgs[0]) {
      { $_ -in @('default', 'use', 'install', 'update', 'uninstall', 'prune', 'exec') } { $refresh = $true }
      'project' {
        if ($sdkArgs.Count -gt 1 -and $sdkArgs[1] -in @('set', 'unset', 'remove', 'install', 'env', 'import', 'lock', 'local')) { $refresh = $true }
      }
    }
  }
  if ($sdkExit -eq 0 -and $refresh) { Update-SdkEnvironment }
  $global:LASTEXITCODE = $sdkExit
}

if (-not $global:__sdkPromptInstalled) {
  $global:__sdkOriginalPrompt = (Get-Command prompt -CommandType Function -ErrorAction SilentlyContinue).ScriptBlock
  function global:prompt {
    $currentLocation = (Get-Location).Path
    if ($global:__sdkLastLocation -ne $currentLocation) {
      $global:__sdkLastLocation = $currentLocation
      Update-SdkEnvironment
    }
    if ($global:__sdkOriginalPrompt) { & $global:__sdkOriginalPrompt }
    else { "PS $currentLocation> " }
  }
  $global:__sdkPromptInstalled = $true
}

$global:__sdkLastLocation = (Get-Location).Path
Update-SdkEnvironment
`, powershellQuote(binary))
}

func fishScript(binary string) string {
	return fmt.Sprintf(`function _sdk_executable
  set -l bin (command -s sdk 2>/dev/null)
  if test -n "$bin"
    echo $bin
  else
    echo %s
  end
end

function _sdk_refresh_environment --on-variable PWD
  set -l bin (_sdk_executable)
  $bin env --fish --project | source
end

function sdk
  set -l bin (_sdk_executable)
  $bin $argv
  set -l sdk_exit $status
  switch $argv[1]
    case default use install update uninstall prune exec
      if test $sdk_exit -eq 0
        _sdk_refresh_environment
      end
    case project
      switch $argv[2]
        case set unset remove install env import lock local
          if test $sdk_exit -eq 0
            _sdk_refresh_environment
          end
      end
  end
  return $sdk_exit
end

_sdk_refresh_environment
`, fishQuote(binary))
}

func replaceInitializationBlock(contents, block string) string {
	start := strings.Index(contents, setupStart)
	if start >= 0 {
		end := strings.Index(contents[start:], setupEnd)
		if end >= 0 {
			end += start + len(setupEnd)
			contents = contents[:start] + contents[end:]
		}
	}
	contents = strings.TrimRight(contents, "\n")
	if contents == "" {
		return block
	}
	return contents + "\n\n" + block
}
