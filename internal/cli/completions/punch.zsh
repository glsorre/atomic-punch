#compdef punch
# Completions of punch for zsh.

local line output
local -a candidates
# The handler may print to stdout. An interactive zsh allows no comment within $().
output=$(
	unfunction command_not_found_handler 2>/dev/null
	command punch __complete "${(@)words[2,CURRENT]}" 2>/dev/null
)
for line in "${(@f)output}"; do
	[[ -n $line ]] || continue
	# _describe wants a colon before the description, and removes backslashes.
	line=${line//\\/\\\\}
	candidates+=("${line/$'\t'/:}")
done
(( $#candidates )) && _describe -t punch 'punch' candidates
