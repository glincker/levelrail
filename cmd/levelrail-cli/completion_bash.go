package main

import (
	"fmt"
	"strings"
)

// Walks cliCommandTree for the verb at the cursor, falling back to globalFlags.
func bashCompletionScript(prog string) string {
	ident := sanitizeIdent(prog)
	var b strings.Builder

	fmt.Fprintf(&b, "# bash completion for %[1]s\n# Install: %[1]s completion install --shell bash\n", prog)
	fmt.Fprintf(&b, "# or:      source <(%[1]s completion bash)\n", prog)
	fmt.Fprintf(&b, "# or:      %[1]s completion bash | sudo tee /etc/bash_completion.d/%[1]s > /dev/null\n\n", prog)

	b.WriteString(renderChildrenFunc(fmt.Sprintf("_%s_children", ident)))
	b.WriteString("\n")
	b.WriteString(renderFlagsFunc(fmt.Sprintf("_%s_flags", ident)))
	b.WriteString("\n")

	fmt.Fprintf(&b, `_%[1]s_complete() {
  local cur words cword path i w children opts names
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  words=("${COMP_WORDS[@]}")
  cword=$COMP_CWORD
  path=""
  i=1
  while [ "$i" -lt "$cword" ]; do
    w="${words[$i]}"
    case "$w" in
      -*) ;;
      *)
        children="$(_%[1]s_children "$path")"
        case " $children " in
          *" $w "*) path="${path:+$path }$w" ;;
        esac
        ;;
    esac
    i=$((i + 1))
  done
  names="$(%[3]s __complete "${COMP_WORDS[@]:1:$cword}" 2>/dev/null)"
  if [ -n "$names" ]; then
    COMPREPLY=( $(compgen -W "$names" -- "$cur") )
    return 0
  fi
  children="$(_%[1]s_children "$path")"
  case "$cur" in
    -*) children="$(_%[1]s_flags "$path")" ;;
  esac
  opts="$children %[2]s"
  COMPREPLY=( $(compgen -W "$opts" -- "$cur") )
  return 0
}
complete -F _%[1]s_complete %[3]s
`, ident, strings.Join(globalFlags, " "), prog)

	return b.String()
}
