#!/bin/bash
# Boots prplOS under QEMU and points it at an ACS. The device is real
# firmware; everything here only drives its console, the way an
# installer would on a bench unit.
set -euo pipefail

HOME_UID=1000

STATE=/var/lib/prplos
RUN=/run/prplos
LOG=/var/log/prplos
mkdir -p "$STATE" "$RUN" "$LOG"
export PRPLOS_CONSOLE="$RUN/console.sock"

log() { echo "prplos-harness: $*"; }
dev() { prplctl run "$1" "${2:-60}"; }

# A disk of its own per state directory, grown so the overlay has room
# for container images. Built once: a restart with the same volume is
# the same device, a fresh volume is a factory-new one.
DISK="$STATE/disk.img"
if [ ! -f "$DISK" ]; then
    cp --sparse=always /opt/prplos/prplos.img "$DISK"
    truncate -s "${DISK_SIZE:-4G}" "$DISK"
    sgdisk -e "$DISK" >/dev/null
    parted -s "$DISK" resizepart 2 100%
fi

# prplOS takes its serial number and OUI from the LAN MAC
# (52:54:00:12:34:56 reports OUI 525400, serial SN525400123456), and
# its model from SMBIOS, so identity is set on the virtual hardware.
LAN_MAC="${MAC:-52:54:00:12:34:56}"
WAN_MAC=$(python3 -c 'import sys; m=int(sys.argv[1].replace(":",""),16)+1; print(":".join("%02x"%((m>>s)&255) for s in range(40,-1,-8)))' "$LAN_MAC")
SMBIOS=()
if [ -n "${MANUFACTURER:-}${MODEL_NAME:-}" ]; then
    SMBIOS=(-smbios "type=1,manufacturer=${MANUFACTURER:-prplOS},product=${MODEL_NAME:-prplOS}")
fi

ACCEL=(-accel kvm -cpu host)
if [ ! -w /dev/kvm ]; then
    log "/dev/kvm not available, falling back to software emulation (slow)"
    ACCEL=(-accel tcg)
fi

# eth0 is the LAN and eth1 the WAN on the x86 image. By default the WAN
# reaches the container's own network through QEMU user networking, so
# the ACS and broker are addressed exactly as from any other container.
#
# The LAN is QEMU user networking too, unless HOME_DEVICE=1: then it is
# a real Ethernet segment, a tap in this container, with one device on
# it that takes a lease from the gateway the way a phone does. Anything
# run with `home` is that device: its traffic leaves by the tap, through
# the gateway's LAN port, and is routed, filtered and translated by the
# firmware like any device in the home. Only NET_ADMIN and /dev/net/tun
# are needed, given to this container.
LAN_NETDEV=(-netdev user,id=lan,net=10.0.2.0/24)
if [ "${HOME_DEVICE:-}" = "1" ]; then
    if [ ! -c /dev/net/tun ] || ! ip tuntap add dev lantap mode tap 2>/dev/null; then
        log "HOME_DEVICE=1 needs --cap-add NET_ADMIN --device /dev/net/tun"
        exit 1
    fi
    HOME_MAC="${HOME_MAC:-02:00:00:00:00:10}"
    ip link set lantap address "$HOME_MAC"
    ip link set lantap up
    # The device is a user of this container, not a namespace: whatever
    # that user sends is routed by table 100, out of the tap. Root and
    # QEMU keep the container's own routes.
    ip rule add uidrange "$HOME_UID-$HOME_UID" lookup 100 priority 100
    ip rule add uidrange "$HOME_UID-$HOME_UID" unreachable priority 101
    LAN_NETDEV=(-netdev tap,id=lan,ifname=lantap,script=no,downscript=no)
fi
# The WAN is QEMU user networking unless WAN_IFACE names an interface
# of this container: then the gateway's WAN port is put on that segment
# by a tap and a bridge, and the gateway takes its address from whatever
# serves it there, a BNG's DHCP for example, as a real gateway would.
# The interface's own address is removed. WAN_VLAN tags the gateway's
# traffic on the way out as an access node would, one VLAN (100) or a
# stack of them (100.7, outer first), all 802.1Q. Needs NET_ADMIN and
# /dev/net/tun, given to this container.
WAN_NETDEV=(-netdev user,id=wan,net=10.0.1.0/24,dhcpstart=10.0.1.10)
if [ -n "${WAN_IFACE:-}" ]; then
    # containerlab wires a node's links after the node has started.
    for _ in $(seq 1 30); do ip link show "$WAN_IFACE" >/dev/null 2>&1 && break; sleep 1; done
    if ! ip link show "$WAN_IFACE" >/dev/null 2>&1; then
        log "WAN_IFACE=$WAN_IFACE is not an interface of this container"
        exit 1
    fi
    if [ ! -c /dev/net/tun ] || ! ip tuntap add dev wantap mode tap 2>/dev/null; then
        log "WAN_IFACE needs --cap-add NET_ADMIN --device /dev/net/tun"
        exit 1
    fi
    ip addr flush dev "$WAN_IFACE"
    ip link set "$WAN_IFACE" up
    # Each tag adds 4 bytes to a full-size frame from the gateway, and a
    # frame too big for the link is dropped without a word: small packets
    # pass and downloads stall. The far end of the link needs the same.
    tags=$(echo "${WAN_VLAN:-}" | tr '.' ' ' | wc -w)
    if [ "$tags" -gt 0 ] && [ "$(cat "/sys/class/net/$WAN_IFACE/mtu")" -lt $((1500 + 4 * tags)) ]; then
        ip link set "$WAN_IFACE" mtu $((1500 + 4 * tags)) ||
            log "could not raise the MTU of $WAN_IFACE to $((1500 + 4 * tags)) for $tags VLAN tags"
    fi
    port="$WAN_IFACE"
    for vid in ${WAN_VLAN//./ }; do
        ip link add link "$port" name "$port.$vid" type vlan id "$vid"
        ip link set "$port.$vid" up
        port="$port.$vid"
    done
    ip link add wanbr type bridge
    ip link set "$port" master wanbr
    ip link set wantap master wanbr
    ip link set wantap up
    ip link set wanbr up
    WAN_NETDEV=(-netdev tap,id=wan,ifname=wantap,script=no,downscript=no)
    log "WAN on $port"
fi
qemu-system-x86_64 "${ACCEL[@]}" -M q35 -smp "${CPUS:-2}" -m "${MEMORY:-2048}" \
    -display none -monitor none -nodefaults \
    -chardev "socket,id=con,path=$PRPLOS_CONSOLE,server=on,wait=off,logfile=$LOG/console.log" \
    -serial chardev:con \
    "${SMBIOS[@]}" \
    -drive "file=$DISK,id=d0,if=none,format=raw" -device ide-hd,drive=d0,bus=ide.0 \
    "${LAN_NETDEV[@]}" -device "e1000,netdev=lan,mac=$LAN_MAC" \
    "${WAN_NETDEV[@]}" -device "e1000,netdev=wan,mac=$WAN_MAC" &
QEMU=$!
trap 'kill $QEMU 2>/dev/null; wait $QEMU' TERM INT

until [ -f "$LOG/console.log" ]; do sleep 0.2; done
tail -n +1 -F "$LOG/console.log" &

log "waiting for the console"
# Nothing is typed until Linux has its console up: on a loaded host GRUB's
# menu is still showing when the first probe arrives, and a key there
# drops GRUB to its command line, where the device never boots.
timeout "${BOOT_TIMEOUT:-300}" sh -c "until grep -q 'Please press Enter to activate this console' '$LOG/console.log'; do sleep 2; done"
prplctl wait "${BOOT_TIMEOUT:-300}"
# Services keep starting after the shell is up; the data model is
# ready when its management objects answer.
until dev "ubus-cli 'ManagementServer.EnableCWMP?' | grep -q EnableCWMP=" 10 >/dev/null 2>&1; do sleep 2; done

# Containers run unprivileged with one mapped uid and gid, and LXC
# 5.0.3 mounts their /dev/pts with gid=5, which that mapping cannot
# express, so every container fails to start. No ptys means no devpts
# mount. Apps that need a pty inside their container will not run here.
dev "sed -i -e 's/^lxc.pty.max = .*/lxc.pty.max = 0/' -e 's/^lxc.tty.max = .*/lxc.tty.max = 0/' /etc/amx/cthulhu-lxc/default.conf && /etc/init.d/cthulhu restart" 60 >/dev/null
# The software module manager reads its execution environments from
# Cthulhu, and can lose them when Cthulhu restarts under it: an install
# then fails with "Unknown Execution Environment". It is restarted after
# Cthulhu and the environment waited for.
dev "/etc/init.d/timingila restart" 60 >/dev/null
until dev "ubus call SoftwareModules.ExecEnv _get '{\"depth\":1}' | grep -q '\"Name\": \"generic\"'" 10 >/dev/null 2>&1; do sleep 2; done

# The device's resolver drops answers in private ranges (DNS rebinding
# protection), which is every address on a container network. The
# networks this container sits on are the lab, so they are excepted and
# the rest of the protection stays.
for net in $(ip -4 -o addr show scope global | awk '{print $4}'); do
    cidr=$(python3 -c 'import ipaddress,sys; print(ipaddress.ip_interface(sys.argv[1]).network)' "$net")
    dev "ubus-cli 'DNS.X_PRPLWARE-COM_RebindProtection.IPExceptions.+{Address=\"$cidr\"}'" >/dev/null
done

# PacketInterception hands an app the packets it asks for on a Unix
# socket it creates with its process umask, which only that process's
# user can connect to; an app in an unprivileged container runs as
# another user and could not connect at all. The plugin is replaced with
# the same version patched to give the socket the permissions in its
# Mode parameter. The root filesystem is an overlay, so this is done
# once per device.
PI=/usr/local/lib/prplos/packet-interception
if ! dev "md5sum /usr/lib/amx/packet-interception/packet-interception.so" 20 | grep -q "$(md5sum < $PI/packet-interception.so | cut -d' ' -f1)"; then
    prplctl putb /usr/lib/amx/packet-interception/packet-interception.so < $PI/packet-interception.so
    prplctl put /etc/amx/packet-interception/comm-config/comm-config.odl < $PI/comm-config.odl
    dev "/etc/init.d/packet-interception restart" 60 >/dev/null
    log "packet-interception patched: Socket.{i}.Mode"
fi

# The image puller only speaks HTTPS, so a lab registry has a
# certificate and, usually, a self-signed one. The setting is read-only
# in the data model and taken from the defaults at service start.
if [ "${REGISTRY_INSECURE:-}" = "1" ]; then
    dev "sed -i 's/parameter CertificateVerification = 1;/parameter CertificateVerification = 0;/' /etc/amx/rlyeh/rlyeh_defaults.odl && /etc/init.d/rlyeh restart" 60 >/dev/null
    log "registry TLS certificates are not verified"
fi

if [ -n "${ACS_URL:-}" ]; then
    # This build's TR-069 client never reads its own DNS answers (they
    # sit in the socket's receive queue until it times out), so a
    # plain-HTTP ACS is given to it by address. HTTPS keeps the name,
    # since the certificate is checked against it.
    CWMP_URL=$(python3 - "$ACS_URL" <<'PY'
import ipaddress, socket, sys, urllib.parse
u = urllib.parse.urlsplit(sys.argv[1])
host = u.hostname or ""
try:
    ipaddress.ip_address(host)
    print(sys.argv[1])
except ValueError:
    if u.scheme != "http":
        print(sys.argv[1])
    else:
        addr = socket.getaddrinfo(host, None, socket.AF_INET)[0][4][0]
        netloc = addr + (":%d" % u.port if u.port else "")
        print(urllib.parse.urlunsplit(u._replace(netloc=netloc)))
PY
)
    dev "ubus-cli 'ManagementServer.URL=\"$CWMP_URL\"'" >/dev/null
    dev "ubus-cli 'ManagementServer.Username=\"${ACS_USERNAME:-}\"'" >/dev/null
    dev "ubus-cli 'ManagementServer.Password=\"${ACS_PASSWORD:-}\"'" >/dev/null
    dev "ubus-cli 'ManagementServer.PeriodicInformInterval=${INFORM_INTERVAL:-60}'" >/dev/null
    dev "ubus-cli 'ManagementServer.PeriodicInformEnable=1'" >/dev/null
    dev "ubus-cli 'ManagementServer.EnableCWMP=1'" >/dev/null
    log "CWMP pointed at $CWMP_URL"
else
    dev "ubus-cli 'ManagementServer.EnableCWMP=0'" >/dev/null
fi

if [ -n "${USP_BROKER:-}" ]; then
    OUI=$(dev "ubus-cli 'DeviceInfo.ManufacturerOUI?'" | sed -n 's/.*="\(.*\)"/\1/p')
    SERIAL=$(dev "ubus-cli 'DeviceInfo.SerialNumber?'" | sed -n 's/.*="\(.*\)"/\1/p')
    EID="${USP_ENDPOINT_ID:-os::$OUI-$SERIAL}"
    CONTROLLER="${USP_CONTROLLER_ID:-self::controller}"
    # obuspa reads its reset file only into an empty database, so the
    # shipped file is rewritten and the database dropped. Its broker
    # sockets for USP Services stay; the STOMP test controller goes.
    dev "[ -f /etc/config/obuspa_param_reset.txt.orig ] || cp /etc/config/obuspa_param_reset.txt /etc/config/obuspa_param_reset.txt.orig" >/dev/null
    dev "grep -vE 'STOMP|^Device.LocalAgent.EndpointID|^Device.LocalAgent.MTP.1.Protocol|^Device.LocalAgent.Controller.1.MTP.1.Protocol|^Device.LocalAgent.Controller.1.EndpointID' /etc/config/obuspa_param_reset.txt.orig > /tmp/obuspa_rest.txt" >/dev/null
    prplctl put /tmp/obuspa_usp.txt <<EOF
Device.MQTT.Client.1.Alias "controller"
Device.MQTT.Client.1.Enable "true"
Device.MQTT.Client.1.BrokerAddress "$USP_BROKER"
Device.MQTT.Client.1.BrokerPort "${USP_BROKER_PORT:-1883}"
Device.MQTT.Client.1.ProtocolVersion "${USP_MQTT_VERSION:-3.1.1}"
Device.MQTT.Client.1.TransportProtocol "TCP/IP"
Device.MQTT.Client.1.ClientID ""
Device.MQTT.Client.1.KeepAliveTime "60"
Device.MQTT.Client.1.Username "${USP_MQTT_USERNAME:-$EID}"
Device.MQTT.Client.1.Password "${USP_MQTT_PASSWORD:-}"
EOF
    prplctl put /tmp/obuspa_tail.txt <<EOF
Device.LocalAgent.EndpointID "$EID"
Device.LocalAgent.MTP.1.Protocol "MQTT"
Device.LocalAgent.MTP.1.MQTT.Reference "Device.MQTT.Client.1"
Device.LocalAgent.MTP.1.MQTT.ResponseTopicConfigured "usp/v1/agent/$EID"
Device.LocalAgent.Controller.1.EndpointID "$CONTROLLER"
Device.LocalAgent.Controller.1.MTP.1.Protocol "MQTT"
Device.LocalAgent.Controller.1.MTP.1.MQTT.Reference "Device.MQTT.Client.1"
Device.LocalAgent.Controller.1.MTP.1.MQTT.Topic "usp/v1/controller/$EID"
Device.LocalAgent.Controller.1.BootParameter.1.Enable "true"
Device.LocalAgent.Controller.1.BootParameter.1.ParameterName "Device.LocalAgent.EndpointID"
Device.LocalAgent.Subscription.1.Alias "boot"
Device.LocalAgent.Subscription.1.Enable "true"
Device.LocalAgent.Subscription.1.ID "default-boot-event"
Device.LocalAgent.Subscription.1.Recipient "Device.LocalAgent.Controller.1"
Device.LocalAgent.Subscription.1.NotifType "Event"
Device.LocalAgent.Subscription.1.ReferenceList "Device.Boot!"
Device.LocalAgent.Subscription.1.NotifRetry "true"
Device.LocalAgent.Subscription.1.Persistent "true"
EOF
    dev "cat /tmp/obuspa_usp.txt /tmp/obuspa_rest.txt /tmp/obuspa_tail.txt > /etc/config/obuspa_param_reset.txt && rm /tmp/obuspa_*.txt" >/dev/null
    dev "/etc/init.d/obuspa stop; rm -f /etc/obuspa.db; /etc/init.d/obuspa start" 60 >/dev/null
    log "USP agent $EID pointed at $USP_BROKER for $CONTROLLER"
    # This agent holds its Boot! back after a restart (its
    # X_VANTIVA-COM_PreConnectTimeout defaults to ten minutes), so the
    # Controller is told about the device with an OnBoardRequest as
    # soon as the broker accepts it.
    # Sent twice: the first one at boot has been seen to vanish with the
    # broker connection reported up, and a device the Controller never
    # heard of stays invisible. A second OnBoardRequest for a device it
    # already knows changes nothing.
    for _ in $(seq 1 60); do
        if dev "obuspa -c get Device.MQTT.Client.1.Status" 20 2>/dev/null | grep -q "=> Connected"; then
            dev "obuspa -c operate 'Device.LocalAgent.Controller.1.SendOnBoardRequest()'" 30 >/dev/null
            sleep 20
            dev "obuspa -c operate 'Device.LocalAgent.Controller.1.SendOnBoardRequest()'" 30 >/dev/null
            log "OnBoardRequest sent"
            break
        fi
        sleep 5
    done
fi

if [ "${HOME_DEVICE:-}" = "1" ]; then
    # Renewed for as long as the container runs, as a real device would.
    # The DHCP options a gateway records about a device (TR-181
    # Device.Hosts.Host and the DHCPv4 server's Client.Option table)
    # come from what it sends. The default is an Android phone: Android
    # names itself and sends android-dhcp-<version> as its vendor class.
    # -V is always given: without it udhcpc sends its own "udhcp x.y",
    # and an empty value is how udhcpc is told to send none.
    udhcpc -i lantap -x "hostname:${HOME_NAME:-Pixel-8}" -V "${HOME_VENDOR_CLASS-android-dhcp-14}" -s /usr/local/lib/prplos/home-lease -b -t 30 -T 3 -A 5 -p /run/prplos/udhcpc.pid >/dev/null 2>&1
    for _ in $(seq 1 60); do
        addr=$(ip -4 -o addr show dev lantap | awk '{print $4}')
        [ -n "$addr" ] && break
        sleep 2
    done
    if [ -n "$addr" ]; then
        log "home device $HOME_MAC has $addr from the gateway"
    else
        log "home device $HOME_MAC got no lease from the gateway"
    fi
fi

log "ready"
wait $QEMU
