#!/bin/bash
# Boots the OpenWrt image under QEMU and points it at an ACS. Everything
# here drives the device's console, the way an installer would on a
# bench unit; the firmware is what the Dockerfile built.
set -euo pipefail

STATE=/var/lib/openwrt
RUN=/run/openwrt
LOG=/var/log/openwrt
mkdir -p "$STATE" "$RUN" "$LOG"
export OPENWRT_CONSOLE="$RUN/console.sock"

log() { echo "openwrt-harness: $*"; }
dev() { owrtctl run "$1" "${2:-60}"; }

# OpenWrt's resolver does not forward a name without a dot (dnsmasq's
# domainneeded), and a Docker service name has none, so such a name is
# given to the device as the address it has here.
addr() {
    case "$1" in
        *.*) echo "$1" ;;
        *) python3 -c 'import socket,sys; print(socket.getaddrinfo(sys.argv[1], None, socket.AF_INET)[0][4][0])' "$1" ;;
    esac
}

# A disk of its own per state directory: a restart with the same volume
# is the same device, a fresh volume is a factory-new one. The root
# filesystem is 1 GiB, about 900 MiB of it free for apps.
DISK="$STATE/disk.img"
if [ ! -f "$DISK" ]; then
    cp --sparse=always /opt/openwrt/openwrt.img "$DISK"
fi

LAN_MAC="${MAC:-52:54:00:12:34:56}"
WAN_MAC=$(python3 -c 'import sys; m=int(sys.argv[1].replace(":",""),16)+1; print(":".join("%02x"%((m>>s)&255) for s in range(40,-1,-8)))' "$LAN_MAC")

ACCEL=(-accel kvm -cpu host)
if [ ! -w /dev/kvm ]; then
    log "/dev/kvm not available, falling back to software emulation (slow)"
    ACCEL=(-accel tcg)
fi

# eth0 is the LAN and eth1 the WAN. The WAN reaches the container's own
# network through QEMU user networking, so the ACS and broker are
# addressed exactly as from any other container. The LAN is an empty
# hub: on user networking QEMU's own DHCP server answered on the LAN, and
# apps bridged onto br-lan took its lease (a gateway with no DNS) instead
# of the gateway's.
qemu-system-x86_64 "${ACCEL[@]}" -M q35 -smp "${CPUS:-2}" -m "${MEMORY:-2048}" \
    -display none -monitor none -nodefaults \
    -chardev "socket,id=con,path=$OPENWRT_CONSOLE,server=on,wait=off,logfile=$LOG/console.log" \
    -serial chardev:con \
    -drive "file=$DISK,id=d0,if=none,format=raw" -device ide-hd,drive=d0,bus=ide.0 \
    -netdev hubport,id=lan,hubid=0 -device "e1000,netdev=lan,mac=$LAN_MAC" \
    -netdev user,id=wan,net=10.0.1.0/24,dhcpstart=10.0.1.10 -device "e1000,netdev=wan,mac=$WAN_MAC" &
QEMU=$!
trap 'kill $QEMU 2>/dev/null; wait $QEMU' TERM INT

until [ -f "$LOG/console.log" ]; do sleep 0.2; done
tail -n +1 -F "$LOG/console.log" &

log "waiting for the console"
owrtctl wait "${BOOT_TIMEOUT:-300}"
until dev "ubus list bbfdm >/dev/null" 10 >/dev/null 2>&1; do sleep 2; done

# Identity. A board's factory data fills /etc/board-db, which the data
# model reads for DeviceInfo; here it comes from the LAN MAC, as prplOS
# derives it (52:54:00:aa:00:01 reports OUI 525400 and serial
# SN525400AA0001).
MACHEX=$(echo "$LAN_MAC" | tr -d ':' | tr 'a-f' 'A-F')
OUI=${MACHEX:0:6}
SERIAL="SN$MACHEX"
dev "mkdir -p /etc/board-db/config" >/dev/null
# The TR-069 client will not start a session without a SoftwareVersion,
# which iopsys boards take from their firmware bank data.
VERSION=$(dev ". /etc/openwrt_release && echo \$DISTRIB_RELEASE" | tr -d '\r' | tail -1)
owrtctl put /etc/board-db/config/device <<EOF
config deviceinfo 'deviceinfo'
	option ManufacturerOUI '$OUI'
	option SerialNumber '$SERIAL'
	option Manufacturer '${MANUFACTURER:-OpenWrt}'
	option ModelName '${MODEL_NAME:-x86-64}'
	option ProductClass '${MODEL_NAME:-x86-64}'
	option SoftwareVersion '$VERSION'
EOF
dev "/etc/init.d/sysmngr restart" >/dev/null

# swmodd keeps apps under /apps, a partition of its own on iopsys
# boards; here it is a directory on the root filesystem. The crun
# service, which pulls and starts what swmodd installs, registers for
# swmodd's changes only when swmodd's state file exists as it starts,
# so it is restarted once swmodd has written one.
dev "mkdir -p /apps && /etc/init.d/swmodd restart" >/dev/null
until dev "[ -f /apps/oci/ocicontainer ]" 10 >/dev/null 2>&1; do sleep 2; done
dev "/etc/init.d/crun restart" 120 >/dev/null

if [ "${REGISTRY_INSECURE:-}" = "1" ]; then
    dev "touch /etc/swmodd/registry-insecure" >/dev/null
    log "registry TLS certificates are not verified"
fi

if [ -n "${ACS_URL:-}" ]; then
    ACS_HOST=$(python3 -c 'import sys, urllib.parse; print(urllib.parse.urlsplit(sys.argv[1]).hostname)' "$ACS_URL")
    ACS_URL="${ACS_URL/$ACS_HOST/$(addr "$ACS_HOST")}"
    dev "uci set cwmp.acs.url='$ACS_URL' && uci set cwmp.acs.userid='${ACS_USERNAME:-}' && uci set cwmp.acs.passwd='${ACS_PASSWORD:-}' && uci set cwmp.acs.periodic_inform_interval='${INFORM_INTERVAL:-60}' && uci set cwmp.acs.dhcp_discovery='disable' && uci set cwmp.cpe.enable='1' && uci commit cwmp && /etc/init.d/icwmpd restart" >/dev/null
    log "CWMP pointed at $ACS_URL"
else
    dev "uci set cwmp.cpe.enable='0' && uci commit cwmp && /etc/init.d/icwmpd stop" >/dev/null
fi

if [ -n "${USP_BROKER:-}" ]; then
    EID="${USP_ENDPOINT_ID:-os::$OUI-$SERIAL}"
    CONTROLLER="${USP_CONTROLLER_ID:-self::controller}"
    # The iopsys init script builds obuspa's database from these UCI
    # sections, the way an iopsys device is provisioned.
    owrtctl put /tmp/obuspa.uci <<EOF
set obuspa.localagent=localagent
set obuspa.localagent.EndpointID='$EID'
set obuspa.mqtt_1=mqtt
set obuspa.mqtt_1.BrokerAddress='$(addr "$USP_BROKER")'
set obuspa.mqtt_1.BrokerPort='${USP_BROKER_PORT:-1883}'
set obuspa.mqtt_1.ProtocolVersion='${USP_MQTT_VERSION:-3.1.1}'
set obuspa.mqtt_1.ClientID='$EID'
set obuspa.mqtt_1.Username='${USP_MQTT_USERNAME:-$EID}'
set obuspa.mqtt_1.Password='${USP_MQTT_PASSWORD:-}'
set obuspa.mtp_1=mtp
set obuspa.mtp_1.Protocol='MQTT'
set obuspa.mtp_1.mqtt='mqtt_1'
set obuspa.mtp_1.ResponseTopicConfigured='usp/v1/agent/$EID'
set obuspa.controller_1=controller
set obuspa.controller_1.EndpointID='$CONTROLLER'
set obuspa.controller_1.Protocol='MQTT'
set obuspa.controller_1.mqtt='mqtt_1'
set obuspa.controller_1.Topic='usp/v1/controller/$EID'
set obuspa.controller_1.assigned_role_name='full_access'
EOF
    dev "uci batch < /tmp/obuspa.uci && uci commit obuspa && rm /tmp/obuspa.uci && /etc/init.d/obuspa restart" 60 >/dev/null
    until dev "obuspa -c get Device.LocalAgent.EndpointID" 20 2>/dev/null | grep -q "=> $EID"; do sleep 3; done

    # The USP Broker's Controller socket, where an app registers its
    # data model as a USP Service: the path TR-369 recommends. The
    # iopsys UCI has no section for it, and setting it on the running
    # agent trips an assertion in obuspa, so it goes into the database
    # while the agent is stopped.
    if ! dev "obuspa -c get Device.UnixDomainSockets.UnixDomainSocket.1.Path" 20 2>/dev/null | grep -q broker_controller_path; then
        dev "/etc/init.d/obuspa stop" 60 >/dev/null
        dev "obuspa -c dbset Device.UnixDomainSockets.UnixDomainSocket.1.Alias cpe-1 && obuspa -c dbset Device.UnixDomainSockets.UnixDomainSocket.1.Mode Listen && obuspa -c dbset Device.UnixDomainSockets.UnixDomainSocket.1.Path /var/run/usp/broker_controller_path" 30 >/dev/null
        dev "mkdir -p /var/run/usp && /etc/init.d/obuspa start" 60 >/dev/null
    fi
    until dev "[ -S /var/run/usp/broker_controller_path ]" 10 >/dev/null 2>&1; do sleep 3; done
    log "USP agent $EID pointed at $USP_BROKER for $CONTROLLER"

    for _ in $(seq 1 60); do
        if dev "obuspa -c get Device.MQTT.Client.1.Status" 20 2>/dev/null | grep -q "=> Connected"; then
            dev "obuspa -c operate 'Device.LocalAgent.Controller.1.SendOnBoardRequest()'" 30 >/dev/null
            log "OnBoardRequest sent"
            break
        fi
        sleep 5
    done
fi

log "ready"
wait $QEMU
