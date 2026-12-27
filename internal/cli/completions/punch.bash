# Completions of punch for bash 4.2 or later.

_punch() {
	local current=${COMP_WORDS[COMP_CWORD]} line
	COMPREPLY=()
	while IFS= read -r line; do
		line=${line%%$'\t'*} # bash cannot show descriptions
		if [[ $line == "$current"* ]]; then
			COMPREPLY+=("$line")
		fi
	done < <(
		unset -f command_not_found_handle # it may print to stdout
		command punch __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null
	)
}

complete -F _punch punch
