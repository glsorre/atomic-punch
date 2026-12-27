#!/bin/sh
# Tries out every punch command, but not the full-screen view, with live Upstreams, in
# the image that examples/container builds. It tests the released punch, and changes the
# Packages of the user that runs it:
#
#   docker run --rm -v "$PWD/scripts:/scripts:ro" example sh /scripts/try-commands.sh
#
# Its parts do not depend on each other. Name some of them, "packages", "node" or
# "self", to try out only those, such as each in a container of its own.
set -eu

wanted_list=$HOME/.punch/punch.toml
output=$(mktemp)
trap 'rm -f "$output"' EXIT
trap 'exit 1' HUP INT TERM

fail() {
	echo "try-commands.sh: $1" >&2
	exit 1
}

# run runs a command, and keeps what it prints for expect and refuse.
run() {
	echo "\$ $*"
	if "$@" >"$output" 2>&1; then
		cat "$output"
	else
		status=$?
		cat "$output"
		fail "$* failed with exit status $status"
	fi
}

# expect wants a line of the last output to match the basic regular expression $1.
expect() {
	grep -q -e "$1" "$output" || fail "the last command printed no match for: $1"
}

expect_no() {
	if grep -q -e "$1" "$output"; then fail "the last command printed a match for: $1"; fi
}

# follow has the Wanted List give the installed Package $1 the Track $2. It is how
# an old version, which is installed as an exact one, gets something to upgrade to.
follow() {
	sed -i "s/^$1 = .*/$1 = \"$2\"/" "$wanted_list"
	grep -q "^$1 = \"$2\"\$" "$wanted_list" || fail "$1 is not on the Wanted List"
}

# expect_listed_version wants the last output to have a line that starts with $2 and
# then the version of the Package $1 that punch lists.
expect_listed_version() {
	version=$(punch list | awk -v name="$1" '$1 == name { print $2 }')
	[ -n "$version" ] || fail "$1 is not installed"
	awk -v want="$2$version" 'index($0 " ", want " ") == 1 { found = 1 } END { exit !found }' "$output" ||
		fail "the last command printed no $2$version"
}

expect_no_command() {
	hash -r # the shell may remember where it was
	if command -v "$1" >/dev/null; then fail "there still is a command $1"; fi
}

try_packages() {
	echo "== remove and install"
	run punch remove jq
	expect "^Removed jq$"
	expect_no_command jq
	if grep -q "^jq = " "$wanted_list"; then fail "jq is still on the Wanted List"; fi
	run punch install jq
	expect "^Installed jq "
	run sh -c 'echo "{\"a\": [1, 2]}" | jq -c .a'
	expect "^\[1,2\]$"

	echo "== search"
	run punch search zox
	expect "^zoxide "
	expect_no "^ripgrep "

	echo "== upgrade, rollback, and an upgrade that skips the version rolled back from"
	run punch install fd@10.3.0
	run fd --version
	expect "^fd 10\.3\.0$"
	run punch upgrade fd
	expect "up to date" # an exact version never moves
	follow fd latest
	run punch outdated
	expect "^fd  *10\.3\.0  *[0-9]"
	run punch info fd
	expect "^Installed:  *10\.3\.0$"
	expect "^Upgrade:  *to [0-9]"
	run sh -c 'punch outdated --json | jq -r ".[] | .name + \" \" + .version"'
	expect "^fd 10\.3\.0$"
	run sh -c 'punch info fd --json | jq .isOutdated'
	expect "^true$"
	run sh -c 'punch list --json | jq -r ".[] | .name + \" \" + .track"'
	expect "^fd latest$"
	run sh -c 'punch search zox --json | jq -r ".[].name"'
	expect "^zoxide$"
	run punch upgrade
	expect "^Upgraded fd from 10\.3\.0 to "
	run fd --version
	expect_listed_version fd "fd "
	run punch rollback fd
	expect " to 10\.3\.0$"
	run fd --version
	expect "^fd 10\.3\.0$"
	run punch upgrade fd
	expect "stays at 10\.3\.0"

	echo "== sync, with and without --prune"
	run punch install jq@1.7.1
	follow jq latest
	run punch install bat
	sed -i "/^bat = /d" "$wanted_list"
	echo 'zoxide = "latest"' >>"$wanted_list" # [packages] is its last table
	run punch sync
	expect "^Installed zoxide "
	expect "^Upgraded jq from 1\.7\.1 to "
	expect "^fd stays at 10\.3\.0"
	expect "^bat .* is not on the Wanted List"
	run jq --version
	expect_listed_version jq "jq-"
	run zoxide --version
	expect_listed_version zoxide "zoxide "
	run bat --version
	run punch sync --prune
	expect "^Removed bat$"
	expect_no_command bat
}

try_node() {
	echo "== npm install -g, then another major version of Node"
	run punch install node@22.12.0
	run npm install -g --no-fund --no-audit cowsay
	run cowsay before
	follow node 24
	run punch upgrade node
	expect "^Upgraded node from 22\.12\.0 to 24\."
	run node --version
	expect_listed_version node "v"
	run cowsay after the upgrade
	expect "after the upgrade"
	run npm ls -g
	expect "cowsay@"
	run punch rollback node
	run node --version
	expect "^v22\.12\.0$"
	run cowsay after the rollback
	expect "after the rollback"
}

try_self() {
	echo "== punch upgrades itself"
	run punch install punch@0.3.0
	run punch --version
	expect "^punch 0\.3\.0$"
	follow punch latest
	run punch upgrade punch
	expect "^Upgraded punch from 0\.3\.0 to "
	run punch --version
	expect_listed_version punch "punch "
	expect_no "^punch 0\.3\.0$"
	run punch rollback punch
	run punch --version
	expect "^punch 0\.3\.0$"
	run punch install punch
	run punch --version
	expect_listed_version punch "punch "
	expect_no "^punch 0\.3\.0$"
	run punch list
}

echo "== $(uname -sm), $(ldd --version | head -n 1)"

echo "== install.sh and sync, from when the image was built"
run punch list
for name in jq node punch ripgrep; do expect "^$name "; done

[ $# -gt 0 ] || set -- packages node self
for part in "$@"; do
	case "$part" in
	packages | node | self) "try_$part" ;;
	*) fail "there is no part $part" ;;
	esac
done

echo "== All of this works: $*"
