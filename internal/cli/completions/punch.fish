# Completions of punch for fish.

function __punch_complete
    command -q punch; or return
    set -l words (commandline -opc)
    set -e words[1]
    set -l current (commandline -ct)
    command punch __complete $words "$current" 2>/dev/null
end

complete -c punch -f -a '(__punch_complete)'
