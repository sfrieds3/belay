# belay fish completion.
#
# Install:
#   belay completion fish > ~/.config/fish/completions/belay.fish

# Flags go anywhere: the command is the first word that is neither a flag nor a
# flag's value, and -- ends both. Prints the command (deploy when there is
# none), the number of other arguments, and 1 after --.
function __belay_parse
    set -l words (commandline -opc)
    set -l cmd deploy
    set -l npos 0
    set -l literal 0
    set -l skip 0
    for w in $words[2..-1]
        if test $skip -eq 1
            set skip 0
            continue
        end
        if test $literal -eq 0
            if test "$w" = --
                set literal 1
                continue
            else if contains -- $w -C --dir --home -p --profile --local-config --color -w --with
                set skip 1
                continue
            else if string match -q -- '-*' $w
                continue
            end
        end
        if test $literal -eq 0 -a $cmd = deploy -a $npos -eq 0; and contains -- $w init add completion skill diff status doctor unlink render vars which
            set cmd $w
        else
            set npos (math $npos + 1)
        end
    end
    printf '%s\n' $cmd $npos $literal
end

# True when the line's command is one of the arguments.
function __belay_is
    set -l state (__belay_parse)
    contains -- $state[1] $argv
end

# True where a command name can go.
function __belay_needs_command
    set -l state (__belay_parse)
    test "$state" = 'deploy 0 0'
end

function __belay_add_npos
    set -l state (__belay_parse)
    echo $state[2]
end

function __belay_wants_names
    if __belay_is unlink doctor vars completion init skill which
        return 1
    end
    if __belay_is add
        test (__belay_add_npos) -ge 1
        return
    end
    return 0
end

# Keep in step with the command table in commands.go.
complete -c belay -s C -l dir -n 'not __belay_is completion init skill' -d 'repo root' -r -a '(__fish_complete_directories)'
complete -c belay -l home -n 'not __belay_is completion init skill' -d 'target home' -r -a '(__fish_complete_directories)'
complete -c belay -s w -l with -n '__belay_is deploy diff status render' -d 'add an optional group to the selection' -r -a '(belay --names 2>/dev/null; echo all)'
complete -c belay -s p -l profile -n 'not __belay_is completion skill' -d 'active profile' -r
complete -c belay -l local-config -n 'not __belay_is completion skill' -d 'local config file' -r -F
complete -c belay -l no-local -n 'not __belay_is completion init skill' -d 'skip the local config'
complete -c belay -l no-foreign -n '__belay_is doctor' -d 'hide foreign links'
complete -c belay -s n -l check -n '__belay_is deploy init add unlink' -d 'dry run: print the plan'
complete -c belay -l no-prune -n '__belay_is deploy diff status' -d 'do not remove stale links'
complete -c belay -l adopt -n '__belay_is deploy diff' -d 'adopt existing real files into the repo'
complete -c belay -l backup -n '__belay_is deploy diff' -d 'move conflicting link targets aside before linking'
complete -c belay -s q -l quiet -n '__belay_is deploy add diff status doctor unlink' -d 'only print changes and errors'
complete -c belay -l json -n '__belay_is deploy unlink render vars' -d 'print the result as JSON'
complete -c belay -l diff -n '__belay_is render' -d 'show a diff instead of the rendered file'
complete -c belay -l show -n '__belay_is deploy diff status render vars' -d 'show secrets and variable values'
complete -c belay -l names -n '__belay_is deploy unlink' -d 'print package and group names'
complete -c belay -l color -n 'not __belay_is completion init skill' -d 'color output' -r -a 'auto always never'
complete -c belay -l version -n 'not __belay_is completion init skill' -d 'print the version'
complete -c belay -s h -l help -d 'show help'

complete -c belay -f -n __belay_needs_command -a init -d 'record a dotfiles repo in the local config'
complete -c belay -f -n '__belay_is init' -a '(__fish_complete_directories)'
complete -c belay -f -n __belay_needs_command -a add -d 'move a file into a package and link it'
complete -c belay -f -n __belay_needs_command -a completion -d 'print a shell completion script'
complete -c belay -f -n __belay_needs_command -a skill -d 'install the bundled agent skill'
complete -c belay -l agents -n '__belay_is skill' -d 'install in .agents/skills'
complete -c belay -l claude -n '__belay_is skill' -d 'install in .claude/skills'
complete -c belay -l pi -n '__belay_is skill' -d 'install for Pi'
complete -c belay -l all -n '__belay_is skill' -d 'install in all three'
complete -c belay -l local -n '__belay_is skill' -d 'install in the current git repo'
complete -c belay -l overwrite -n '__belay_is skill' -d 'replace a skill that differs'
complete -c belay -f -n __belay_needs_command -a diff -d 'show plan changes as content diffs'
complete -c belay -f -n __belay_needs_command -a status -d 'inspect deployed links without changing files'
complete -c belay -f -n __belay_needs_command -a which -d 'report which package or config link places a path'
complete -c belay -f -n '__belay_is which' -a '(__fish_complete_path)'
complete -c belay -f -n __belay_needs_command -a doctor -d 'report layout problems without changing files'
complete -c belay -f -n __belay_needs_command -a unlink -d 'remove deployed package or group links'
complete -c belay -f -n __belay_needs_command -a render -d 'print rendered templates without writing'
complete -c belay -f -n __belay_needs_command -a vars -d 'list merged template variable sets'
complete -c belay -f -a 'zsh bash fish' -n '__belay_is completion'
complete -c belay -F -n '__belay_is add; and test (__belay_add_npos) -eq 0'

complete -c belay -f -a '(belay --names 2>/dev/null)' -n __belay_wants_names
complete -c belay -f -a '(belay unlink --names 2>/dev/null)' -n '__belay_is unlink'
