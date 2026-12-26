package main

import (
	"fmt"
	"strings"
)

// Uses the compsys words/CURRENT state directly, not the _arguments helpers.
func zshCompletionScript(prog string) string {
	ident := sanitizeIdent(prog)
	var b strings.Builder

	fmt.Fprintf(&b, "#compdef %[1]s\n# zsh completion for %[1]s\n# Install: source <(%[1]s completion zsh)\n", prog)
	fmt.Fprintf(&b, "# or place the output in a file named _%[1]s somewhere on $fpath\n\n", prog)

	b.WriteString(renderChildrenFunc(fmt.Sprintf("_%s_children", ident)))
	b.WriteString("\n")
	b.WriteString(renderFlagsFunc(fmt.Sprintf("_%s_flags", ident)))
	b.WriteString("\n")

	fmt.Fprintf(&b, `_%[1]s() {
  local path w children
  local -a opts
  path=""
  local i
  for (( i = 2; i < CURRENT; i++ )); do
    w="${words[i]}"
    case "$w" in
      -*) ;;
      *)
        children="$(_%[1]s_children "$path")"
        case " $children " in
          *" $w "*) path="${path:+$path }$w" ;;
        esac
        ;;
    esac
  done
  local -a names
  names=("${(@f)$(%[3]s __complete "${(@)words[2,CURRENT]}" 2>/dev/null)}")
  if [ -n "${names[1]}" ]; then
    compadd -- $names
    return
  fi
  children="$(_%[1]s_children "$path")"
  case "${words[CURRENT]}" in
    -*) children="$(_%[1]s_flags "$path")" ;;
  esac
  opts=(${=children} %[2]s)
  _describe 'command' opts
}

# autoloaded from $fpath: run now; sourced: register, loading compinit if needed
if [ "${funcstack[1]}" = "_%[3]s" ]; then
  _%[1]s "$@"
else
  (( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }
  compdef _%[1]s %[3]s
fi
`, ident, strings.Join(globalFlags, " "), prog)

	return b.String()
}
