# shellcheck shell=bash disable=SC2154
# What provider.sh and second-factor.sh share: the calls of kcadm.sh. It is
# sourced, with KCADM, REALM and the directory `work` set by the script.

fail() {
	echo "$1" >&2
	exit 1
}

# hidden <text>: the text without the secrets; a script that has some says which.
hidden() {
	printf '%s\n' "$1"
}

# kc runs kcadm.sh and prints its output; on a failure without the secrets.
kc() {
	local out
	if ! out=$("$KCADM" "$@" --config "$work/kcadm.config" 2>"$work/errors"); then
		hidden "$out$(cat "$work/errors")" >&2
		return 1
	fi
	printf '%s\n' "$out"
}

# rows <path> <fields>: the entries as lines of comma-separated values.
rows() {
	kc get "$1" -r "$REALM" --fields "$2" --format csv --noquotes
}

# lookup <path> <name field> <name>: the id of the entry with that name.
lookup() {
	local list id name
	list=$(rows "$1" "id,$2")
	while IFS=, read -r id name; do
		if [ "$name" = "$3" ]; then
			printf '%s' "$id"
			return
		fi
	done <<<"$list"
}

# has <path> <field> <value>: an entry has that value.
has() {
	local list
	list=$(rows "$1" "$2")
	grep -qxF -- "$3" <<<"$list"
}

encoded() {
	printf '%s' "${1// /%20}"
}

# require <flow> <execution id> <requirement>: the execution keeps its place,
# which Keycloak would set to the first without its priority.
require() {
	local path list id priority place=""
	path="authentication/flows/$(encoded "$1")/executions"
	list=$(rows "$path" id,priority)
	while IFS=, read -r id priority; do
		[ "$id" != "$2" ] || place=$priority
	done <<<"$list"
	kc update "$path" -r "$REALM" -n -f - >/dev/null <<-END
		{"id": "$2", "requirement": "$3", "priority": ${place:-0}}
	END
}
