package app

import (
	"fmt"
	"io"
	"strings"
)

func completion(args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: sdk completion <bash|zsh|fish|powershell>")
	}
	script, ok := completionScripts[args[0]]
	if !ok {
		return fmt.Errorf("usage: sdk completion <bash|zsh|fish|powershell>")
	}
	_, _ = io.WriteString(out, script)
	if !strings.HasSuffix(script, "\n") {
		_, _ = io.WriteString(out, "\n")
	}
	return nil
}

var completionScripts = map[string]string{
	"bash": `#!/usr/bin/env bash
_sdk_complete() {
  local commands="remote available install update list current default use uninstall env doctor clean path which project setup mcp rustup selfupdate version exec completion prune prompt help"
  local tools="java nodejs maven mvnd gradle rust go"
  local words=("${COMP_WORDS[@]:1}")
  if [[ ${#words[@]} -le 1 ]]; then
    COMPREPLY=($(compgen -W "$commands" -- "${words[0]}"))
    return
  fi
  case "${words[0]}" in
    install|update|list|current|default|use|uninstall|remote|available|path|which)
      COMPREPLY=($(compgen -W "$tools" -- "${words[1]}"))
      ;;
    project)
      COMPREPLY=($(compgen -W "init set unset env remove list install status import lock local" -- "${words[1]}"))
      ;;
    setup|completion)
      COMPREPLY=($(compgen -W "bash zsh fish powershell" -- "${words[1]}"))
      ;;
  esac
}
complete -F _sdk_complete sdk
`,
	"zsh": `#compdef sdk
_sdk() {
  local commands=(remote available install update list current default use uninstall env doctor clean path which project setup mcp rustup selfupdate version exec completion prune prompt help)
  local tools=(java nodejs maven mvnd gradle rust go)
  if (( CURRENT == 2 )); then
    _describe command commands
    return
  fi
  case "${words[2]}" in
    install|update|list|current|default|use|uninstall|remote|available|path|which)
      _describe tool tools
      ;;
    project)
      local sub=(init set unset env remove list install status import lock local)
      _describe project sub
      ;;
    setup|completion)
      local shells=(bash zsh fish powershell)
      _describe shell shells
      ;;
  esac
}
compdef _sdk sdk
`,
	"fish": `complete -c sdk -n '__fish_use_subcommand' -a 'remote available install update list current default use uninstall env doctor clean path which project setup mcp rustup selfupdate version exec completion prune prompt help'
complete -c sdk -n '__fish_seen_subcommand_from install update list current default use uninstall remote available path which' -a 'java nodejs maven mvnd gradle rust go'
complete -c sdk -n '__fish_seen_subcommand_from project' -a 'init set unset env remove list install status import lock local'
complete -c sdk -n '__fish_seen_subcommand_from setup completion' -a 'bash zsh fish powershell'
`,
	"powershell": `Register-ArgumentCompleter -Native -CommandName sdk -ScriptBlock {
  param($wordToComplete, $commandAst, $cursorPosition)
  $commands = @('remote','available','install','update','list','current','default','use','uninstall','env','doctor','clean','path','which','project','setup','mcp','rustup','selfupdate','version','exec','completion','prune','prompt','help')
  $tools = @('java','nodejs','maven','mvnd','gradle','rust','go')
  $words = @($commandAst.CommandElements | ForEach-Object { $_.ToString() })
  $candidates = $commands
  if ($words.Count -ge 2) {
    switch ($words[1]) {
      { $_ -in @('install','update','list','current','default','use','uninstall','remote','available','path','which') } { $candidates = $tools }
      'project' { $candidates = @('init','set','unset','env','remove','list','install','status','import','lock','local') }
      { $_ -in @('setup','completion') } { $candidates = @('bash','zsh','fish','powershell') }
    }
  }
  $candidates | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object { [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_) }
}
`,
}
