# Runs as root: applies one firewall rule, protected by a delayed revert
# that is already running, detached, before the rule takes effect. Losing
# the terminal, the SSH session, or breakthrough itself therefore never
# stops the revert; only the "keep" file does.
#
# $1 state directory (created here, root-owned)   $2 keep file
# $3 seconds until the revert                     $4 backend
# $5 command adding the rule                      $6 command deleting it
# $7 command checking for the rule (iptables)     $8 guard_revert.sh's text
# $9 seconds the outcome stays readable afterwards
state=$1 keep=$2 seconds=$3 backend=$4 add=$5 delete=$6 check=$7 revert=$8 linger=$9
PATH=$PATH:/usr/local/sbin:/usr/sbin:/sbin
export PATH

fail() { echo "breakthrough: $1 - the rule was not applied" >&2; exit 1; }

if [ "$backend" != ufw ] && sh -c "$check" 2>/dev/null; then
	echo "This exact rule already exists, nothing was changed."
	exit 0
fi

# From here on, removing the state directory is what calls the revert off.
umask 022
mkdir "$state" || fail "cannot create $state"
if [ "$backend" = ufw ] && ! (umask 077; ufw show added >"$state/before"); then
	rm -rf "$state"
	fail "cannot read the current rules"
fi

# A transient systemd unit survives even a logind that kills everything a
# closed session started; setsid is the fallback without systemd.
systemd-run --quiet --collect sh -c "$revert" breakthrough-firewall-revert \
	"$state" "$keep" "$seconds" "$backend" "$delete" "$check" "$linger" </dev/null >/dev/null 2>&1 ||
	setsid sh -c "$revert" breakthrough-firewall-revert \
		"$state" "$keep" "$seconds" "$backend" "$delete" "$check" "$linger" </dev/null >/dev/null 2>&1 &

tries=0
until [ -s "$state/status" ]; do
	tries=$((tries + 1))
	if [ "$tries" -gt 50 ]; then
		rm -rf "$state"
		fail "the automatic revert did not start"
	fi
	sleep 0.1
done

echo "This rule reverts itself after $seconds seconds unless you keep it."
if ! sh -c "$add"; then
	rm -rf "$state"
	exit 1
fi
if [ "$backend" = ufw ]; then
	(umask 077; ufw show added >"$state/after.new" && mv "$state/after.new" "$state/after")
	if cmp -s "$state/before" "$state/after"; then
		echo "This exact rule already exists, nothing was changed."
		rm -rf "$state"
	fi
fi
