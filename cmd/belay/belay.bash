# belay bash completion.
#
# Install for the current session:
#   source <(belay completion bash)
# Or save it somewhere sourced from your bashrc:
#   belay completion bash > /etc/bash_completion.d/belay

_belay() {
  local cur prev names flags common cmd="" npos=0 literal="" i w
  cur=${COMP_WORDS[COMP_CWORD]}
  prev=${COMP_WORDS[COMP_CWORD-1]}

  # Flags go anywhere: the command is the first word that is neither a flag nor
  # a flag's value, and -- ends both. bash splits --flag=value at the =.
  for (( i = 1; i < COMP_CWORD; i++ )); do
    w=${COMP_WORDS[i]}
    if [[ -z $literal ]]; then
      case $w in
        --) literal=1; continue ;;
        -C|--dir|--home|-p|--profile|--local-config|--color|-w|--with)
          [[ ${COMP_WORDS[i+1]} == = ]] && (( i++ ))
          (( i++ )); continue ;;
        -*)
          [[ ${COMP_WORDS[i+1]} == = ]] && (( i += 2 ))
          continue ;;
      esac
    fi
    if [[ -z $literal && -z $cmd ]] && (( npos == 0 )) &&
      [[ " init add completion skill diff status doctor unlink render vars which " == *" $w "* ]]; then
      cmd=$w
    else
      (( npos++ ))
    fi
  done

  # Keep in step with the command table in commands.go.
  common="-C --dir --home -p --profile --local-config --no-local --color --version --help"
  case $cmd in
    "") flags="$common -w --with -n --check --no-prune --adopt --backup -q --quiet --json --names --show" ;;
    init) flags="-p --profile --local-config -n --check --help" ;;
    add) flags="$common -n --check -q --quiet" ;;
    completion) flags="--help" ;;
    skill) flags="--agents --claude --pi --all --local --overwrite --help" ;;
    diff) flags="$common -w --with --no-prune --adopt --backup -q --quiet --show" ;;
    status) flags="$common -w --with --no-prune -q --quiet --show" ;;
    which) flags="$common" ;;
    doctor) flags="$common -q --quiet --no-foreign" ;;
    unlink) flags="$common -n --check -q --quiet --json --names" ;;
    render) flags="$common -w --with --json --diff --show" ;;
    vars) flags="$common --json --show" ;;
  esac

  if [[ -z $literal ]]; then
    case $prev in
      -C|--dir|--home) COMPREPLY=($(compgen -d -- "$cur")); return ;;
      --local-config) COMPREPLY=($(compgen -f -- "$cur")); return ;;
      --color) COMPREPLY=($(compgen -W "auto always never" -- "$cur")); return ;;
      -w|--with) COMPREPLY=($(compgen -W "$(belay --names 2>/dev/null) all" -- "$cur")); return ;;
      -p|--profile) return ;;
    esac
    if [[ $cur == -* ]]; then
      COMPREPLY=($(compgen -W "$flags" -- "$cur"))
      return
    fi
  fi

  case $cmd in
    completion) COMPREPLY=($(compgen -W "zsh bash fish" -- "$cur")); return ;;
    init) COMPREPLY=($(compgen -d -- "$cur")); return ;;
    which)
      while IFS= read -r path; do COMPREPLY+=("$path"); done < <(compgen -f -- "$cur")
      return ;;
    doctor|vars|skill) return ;;
    add)
      if (( npos == 0 )); then
        COMPREPLY=($(compgen -f -- "$cur"))
        return
      fi
      names=$(belay --names 2>/dev/null) ;;
    unlink) names=$(belay unlink --names 2>/dev/null) ;;
    *) names=$(belay --names 2>/dev/null) ;;
  esac
  if [[ -z $cmd && -z $literal ]] && (( npos == 0 )); then
    names="init add completion skill diff status doctor unlink render vars which $names"
  fi
  COMPREPLY=($(compgen -W "$names" -- "$cur"))
}

complete -F _belay belay
