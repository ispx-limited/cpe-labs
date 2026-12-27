#!/bin/sh
# Brings up a simulated gateway and its chipset's tools, then runs the
# command given, if any: an agent that reads the tools.
set -eu

case "$CHIPSET" in
    broadcom-wl) tools="wl acs_cli2" ;;
    qualcomm-iw) tools="iw hostapd_cli" ;;
    *) echo "CHIPSET must be broadcom-wl or qualcomm-iw, not '$CHIPSET'" >&2; exit 2 ;;
esac

# The home. Bound to loopback: the control API has no authentication.
cpe-sim --standalone --profile="${PROFILE:-/profile/}" --control-addr=127.0.0.1:9100 \
    ${SEED:+--seed="$SEED"} --log-level="${LOG_LEVEL:-warn}" &

n=0
until names=$(chipset-tools interfaces --family="$CHIPSET" 2>/dev/null); do
    n=$((n + 1))
    if [ "$n" -gt 50 ]; then
        echo "the simulator did not start" >&2
        exit 1
    fi
    sleep 0.2
done

# An agent finds the radios by their interfaces, so the gateway has to
# have them: one dummy interface per network, on the LAN bridge as a
# gateway's are. A host with no bridge module still gets the interfaces.
ip link add br-lan type bridge 2>/dev/null && ip link set br-lan up || true
for name in $names; do
    ip link add "$name" type dummy
    ip link set "$name" master br-lan 2>/dev/null || true
    ip link set "$name" up
    # A dummy interface has no carrier to report, so its link reads as
    # unknown until it is told otherwise.
    ip link set dev "$name" state up 2>/dev/null || true
done

# Agents look for a tool in the usual directories and nowhere else.
for tool in $tools; do
    ln -sf /usr/local/bin/chipset-tools "/usr/sbin/$tool"
done

mkdir -p /var/log
chipset-tools serve --family="$CHIPSET" --log=/var/log/messages &

if [ "$#" -gt 0 ]; then
    exec "$@"
fi
wait
