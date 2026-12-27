# The detached half of guard_apply.sh: waits, then puts the rules back the
# way they were, unless told to keep them or called off (no more state
# directory). Reports into $state/status, one word:
# armed, kept, reverted, gone (somebody else already removed the rule), or
# failed.
state=$1 keep=$2 seconds=$3 backend=$4 delete=$5 check=$6 linger=$7
PATH=$PATH:/usr/local/sbin:/usr/sbin:/sbin
export PATH

report() { echo "$1" >"$state/status.new" && mv "$state/status.new" "$state/status"; }
# Leaves breakthrough enough time to read the outcome.
finish() { report "$1"; sleep "$linger"; rm -rf "$state"; exit 0; }

umask 022
report armed
waited=0
while [ "$waited" -lt "$seconds" ]; do
	[ -d "$state" ] || exit 0
	[ -e "$keep" ] && finish kept
	sleep 1
	waited=$((waited + 1))
done
[ -d "$state" ] || exit 0
[ -e "$keep" ] && finish kept

if [ "$backend" != ufw ]; then
	sh -c "$check" || finish gone
	sh -c "$delete" && finish reverted
	finish failed
fi

# ufw doesn't add a rule that only differs from an existing one in its
# action: it replaces that one ("allow 22/tcp" becomes "deny 22/tcp").
# Just deleting the new rule would then lose the old one for good, so the
# comparison of "before" and "after" decides what has to come back.
umask 077
if [ ! -e "$state/after" ] && ! ufw show added >"$state/after"; then
	umask 022
	finish failed
fi
rules() { grep '^ufw ' "$1"; }
rules "$state/before" >"$state/old"
rules "$state/after" >"$state/new"
grep -vxF -f "$state/old" "$state/new" >"$state/added"
grep -vxF -f "$state/new" "$state/old" >"$state/lost"

still_there() { ufw show added >"$state/now" && grep -qxF -f "$state/added" "$state/now"; }
if [ ! -s "$state/added" ] || ! still_there; then
	umask 022
	finish gone
fi
# Bringing the old rule back replaces the new one in turn, right in its old
# position; deleting is then a no-op. ufw prints these lines itself, quoted
# for a shell.
while IFS= read -r rule; do
	sh -c "$rule" </dev/null
done <"$state/lost"
still_there && sh -c "$delete" </dev/null
umask 022
if still_there; then finish failed; fi
grep -vxF -f "$state/now" "$state/lost" | grep -q . && finish failed
finish reverted
