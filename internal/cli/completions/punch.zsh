#compdef punch
# Completions of punch for zsh.

local line
local -a candidates
for line in "${(@f)$(command punch __complete "${(@)words[2,CURRENT]}" 2>/dev/null)}"; do
	[[ -n $line ]] || continue
	# _describe wants a colon before the description, and removes backslashes.
	line=${line//\\/\\\\}
	candidates+=("${line/$'\t'/:}")
done
(( $#candidates )) && _describe -t punch 'punch' candidates
