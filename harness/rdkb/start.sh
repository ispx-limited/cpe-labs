#!/bin/bash
# Boots the RDK-B image under QEMU and points its TR-069 client and USP
# agent at an ACS. The firmware is RDK-B's own; everything here only
# drives its console, the way an installer would on a bench unit.
set -euo pipefail

STATE=/var/lib/rdkb
RUN=/run/rdkb
LOG=/var/log/rdkb
mkdir -p "$STATE" "$RUN" "$LOG"
export RDKB_CONSOLE="$RUN/console.sock"

HOME_UID=1000

log() { echo "rdkb-harness: $*"; }
dev() { rdkctl run "$1" "${2:-60}"; }

# A disk of its own per state directory, layered over the image: a
# restart with the same volume is the same device, a fresh volume is a
# factory-new one.
DISK="$STATE/disk.qcow2"
if [ ! -f "$DISK" ]; then
    qemu-img create -q -f qcow2 -F qcow2 -b /opt/rdkb/rdkb.qcow2 "$DISK" "${DISK_SIZE:-4G}"
fi

# eth0 is the LAN (bridged into brlan0) and eth1 the WAN. RDK-B takes
# its base MAC from eth0.
LAN_MAC="${MAC:-52:54:00:12:34:56}"
WAN_MAC=$(python3 -c 'import sys; m=int(sys.argv[1].replace(":",""),16)+1; print(":".join("%02x"%((m>>s)&255) for s in range(40,-1,-8)))' "$LAN_MAC")
SERIAL="${SERIAL:-SN$(echo "$LAN_MAC" | tr -d : | tr a-f A-F)}"

# The LAN is QEMU user networking, unless HOME_DEVICE=1: then it is a
# real Ethernet segment, a tap in this container, with one device on it
# that takes a lease from the gateway the way a phone does. Anything run
# with `home` is that device: its traffic leaves by the tap, through the
# gateway's LAN port, and is routed, filtered and translated by the
# firmware. Only NET_ADMIN and /dev/net/tun are needed, given to this
# container.
LAN_NETDEV=(-netdev user,id=lan,net=10.0.3.0/24)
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
WAN_NETDEV=(-netdev user,id=wan)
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

# There is no KVM for an Arm guest on an x86 host, so the CPU is
# emulated, and a boot takes a few minutes.
qemu-system-aarch64 -M virt -cpu cortex-a57 -smp "${CPUS:-4}" -m "${MEMORY:-2048}" \
    -bios /opt/rdkb/u-boot.bin \
    -display none -monitor none -nodefaults \
    -chardev "socket,id=con,path=$RDKB_CONSOLE,server=on,wait=off,logfile=$LOG/console.log" \
    -serial chardev:con \
    -drive "if=virtio,file=$DISK,format=qcow2" \
    "${LAN_NETDEV[@]}" -device "virtio-net-pci,netdev=lan,mac=$LAN_MAC,romfile=" \
    "${WAN_NETDEV[@]}" -device "virtio-net-pci,netdev=wan,mac=$WAN_MAC,romfile=" &
QEMU=$!
trap 'kill $QEMU 2>/dev/null; wait $QEMU' TERM INT

until [ -f "$LOG/console.log" ]; do sleep 0.2; done
tail -n +1 -F "$LOG/console.log" &

log "waiting for the console"
# Any key during U-Boot's countdown stops the boot at its prompt, so the
# console is left alone until Linux has logged in on it.
timeout "${BOOT_TIMEOUT:-600}" sh -c "until grep -q 'login: root' '$LOG/console.log'; do sleep 2; done"
rdkctl wait 120
# Kernel audit lines on the console would land in command output.
dev "dmesg -n 1" >/dev/null
# Components keep starting after the shell is up; the data model is
# ready when the USP agent can read it.
until dev "obuspa -c get Device.DeviceInfo.SoftwareVersion | grep -q '=> .'" 20 >/dev/null 2>&1; do sleep 3; done

# RDK-B's platform layer reads the serial number and model name from
# the devicetree, and QEMU's virtual board has no serial number. A copy
# of the devicetree with both set is mounted over it at every boot,
# before the data model starts, so the identity survives a reboot from
# the ACS.
MODEL="${MODEL_NAME:-RDK-B}"
dev "cat > /usr/bin/cpe-labs-identity <<'ID'
#!/bin/sh
mountpoint -q /sys/firmware/devicetree/base && exit 0
rm -rf /run/cpe-labs-dt && mkdir -p /run/cpe-labs-dt
cp -a /sys/firmware/devicetree/base/. /run/cpe-labs-dt/ 2>/dev/null
printf '%s\0' \"\$(cat /nvram/cpe-labs-serial)\" > /run/cpe-labs-dt/serial-number
printf '%s\0' \"\$(cat /nvram/cpe-labs-model)\" > /run/cpe-labs-dt/model
mount --bind /run/cpe-labs-dt /sys/firmware/devicetree/base
ID
chmod +x /usr/bin/cpe-labs-identity
cat > /etc/systemd/system/cpe-labs-identity.service <<'UNIT'
[Unit]
Description=cpe-labs device identity
DefaultDependencies=no
Before=CcspPandMSsp.service usp-pa.service CcspTr069PaSsp.service
[Service]
Type=oneshot
ExecStart=/usr/bin/cpe-labs-identity
[Install]
WantedBy=multi-user.target
UNIT
systemctl enable cpe-labs-identity.service" >/dev/null
if ! dev "[ \"\$(cat /nvram/cpe-labs-serial 2>/dev/null)\" = '$SERIAL' ] && [ \"\$(cat /nvram/cpe-labs-model 2>/dev/null)\" = '$MODEL' ] && mountpoint -q /sys/firmware/devicetree/base" >/dev/null 2>&1; then
    dev "printf '%s' '$SERIAL' > /nvram/cpe-labs-serial; printf '%s' '$MODEL' > /nvram/cpe-labs-model; umount /sys/firmware/devicetree/base 2>/dev/null; /usr/bin/cpe-labs-identity && systemctl restart CcspPandMSsp" 120 >/dev/null
    until dev "obuspa -c get Device.DeviceInfo.SerialNumber | grep -q '=> $SERIAL'" 20 >/dev/null 2>&1; do sleep 3; done
fi
OUI=$(dev "obuspa -c get Device.DeviceInfo.ManufacturerOUI" | sed -n 's/.*=> //p')
log "identity $OUI-$SERIAL, model $MODEL"

# The component that owns a parameter may still be starting, so a
# set is retried for a minute before the harness gives up.
setv() {
    for _ in $(seq 1 12); do
        dev "dmcli eRT setv $1 $2 '$3' | grep -q succeed" 30 >/dev/null && return 0
        sleep 5
    done
    log "setting $1 failed"; exit 1
}

if [ -n "${ACS_URL:-}" ]; then
    setv Device.ManagementServer.URL string "$ACS_URL"
    setv Device.ManagementServer.Username string "${ACS_USERNAME:-}"
    setv Device.ManagementServer.Password string "${ACS_PASSWORD:-}"
    setv Device.ManagementServer.PeriodicInformInterval uint "${INFORM_INTERVAL:-60}"
    setv Device.ManagementServer.PeriodicInformEnable bool true
    setv Device.ManagementServer.EnableCWMP bool true
    # The TR-069 client binds its ACS connection to erouter0, the WAN
    # interface on cable gateways. This board's WAN is the one the WAN
    # manager brought up.
    dev "w=\$(sysevent get current_wan_ifname); grep -q \"<OutboundInterface>\$w<\" /usr/ccsp/tr069pa/ccsp_tr069_pa_cfg.xml || { sed -i \"s#<OutboundInterface>[^<]*</OutboundInterface>#<OutboundInterface>\$w</OutboundInterface>#\" /usr/ccsp/tr069pa/ccsp_tr069_pa_cfg.xml && systemctl restart CcspTr069PaSsp; }" 60 >/dev/null
    log "CWMP pointed at $ACS_URL"
else
    setv Device.ManagementServer.EnableCWMP bool false
fi

if [ -n "${USP_BROKER:-}" ]; then
    EID="${USP_ENDPOINT_ID:-os::$OUI-$SERIAL}"
    CONTROLLER="${USP_CONTROLLER_ID:-self::controller}"
    # obuspa reads its reset file only into an empty database, so the
    # shipped one (a STOMP example) is replaced and the database
    # dropped. The Broker's two Unix domain sockets, where USP Services
    # register, are carried over from it.
    rdkctl put /etc/usp-pa/usp_factory_reset.conf <<EOF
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
Device.LocalAgent.EndpointID "$EID"
Device.LocalAgent.MTP.1.Alias "controller"
Device.LocalAgent.MTP.1.Enable "true"
Device.LocalAgent.MTP.1.Protocol "MQTT"
Device.LocalAgent.MTP.1.MQTT.Reference "Device.MQTT.Client.1"
Device.LocalAgent.MTP.1.MQTT.ResponseTopicConfigured "usp/v1/agent/$EID"
Device.LocalAgent.Controller.1.Alias "controller"
Device.LocalAgent.Controller.1.Enable "true"
Device.LocalAgent.Controller.1.EndpointID "$CONTROLLER"
Device.LocalAgent.Controller.1.AssignedRole "Device.LocalAgent.ControllerTrust.Role.1"
Device.LocalAgent.Controller.1.PeriodicNotifInterval "600"
Device.LocalAgent.Controller.1.MTP.1.Alias "controller"
Device.LocalAgent.Controller.1.MTP.1.Enable "true"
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
Device.UnixDomainSockets.UnixDomainSocket.1.Alias "cpe-1"
Device.UnixDomainSockets.UnixDomainSocket.1.Mode "Listen"
Device.UnixDomainSockets.UnixDomainSocket.1.Path "/var/run/usp/broker_controller_path"
Device.UnixDomainSockets.UnixDomainSocket.2.Alias "cpe-2"
Device.UnixDomainSockets.UnixDomainSocket.2.Mode "Listen"
Device.UnixDomainSockets.UnixDomainSocket.2.Path "/var/run/usp/broker_agent_path"
Device.LocalAgent.MTP.2.Alias "uds"
Device.LocalAgent.MTP.2.Enable "true"
Device.LocalAgent.MTP.2.Protocol "UDS"
Device.LocalAgent.MTP.2.UDS.UnixDomainSocketRef "Device.UnixDomainSockets.UnixDomainSocket.2"
EOF
    # RDK-B builds its firewall's site and service blocks from the
    # parental control tables, and the agent's shipped config exposes
    # only their Enable switches and entry counts, so nothing reaching
    # the agent over USP could add a row. The tables are added to the
    # config here, each line once: an image built with some of them
    # already has those.
    for f in objs params; do
        rdkctl put "/tmp/usp_dm_$f-parental-control.conf" < "/usr/local/lib/rdkb/usp_dm_$f-parental-control.conf"
        dev "while read -r line; do grep -qxF \"\$line\" /etc/usp-pa/usp_dm_$f.conf || echo \"\$line\" >> /etc/usp-pa/usp_dm_$f.conf; done < /tmp/usp_dm_$f-parental-control.conf" >/dev/null
    done
    dev "systemctl stop usp-pa; rm -f /nvram/usp-pa.db; systemctl start usp-pa" 60 >/dev/null
    log "USP agent $EID pointed at $USP_BROKER for $CONTROLLER"
    # A fresh database has none of the Controller's subscriptions, and a
    # Controller sets them up when an agent onboards, so the agent says
    # so once the broker has accepted it. Sent twice, as on the prplOS
    # harness: a first one sent as the connection comes up can be lost,
    # and a second for a device the Controller knows changes nothing.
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

# Containers. Dobby gives each one an address on dobby0 and adds its
# own iptables rules when it starts one, routed out of the interfaces
# its config names; the image names eth0, and this board's WAN is the
# one the WAN manager brought up. Utopia's firewall rebuilds every
# table from syscfg and sysevent whenever it restarts (a DHCP or WAN
# change is enough), which drops Dobby's rules and cuts the containers
# off, so the same rules are handed to the firewall through its own
# rule pools as well, and every rebuild keeps them. The pools are
# sysevent and gone at reboot, so a unit sets them at every boot.
#
# XDNS_ENABLE is a board property RDK-B broadband builds set: without it
# dnsmasq runs without the XDNS options and the ACS's
# Device.X_RDKCENTRAL-COM_XDNS settings, which send LAN DNS to a
# resolver such as a container's, have no effect.
rdkctl put /usr/bin/cpe-labs-containers <<'EOF'
#!/bin/sh
grep -q '^XDNS_ENABLE=true' /etc/device.properties || echo XDNS_ENABLE=true >> /etc/device.properties
[ "$(sysevent get cpe-labs-containers)" = done ] && exit 0
until w=$(sysevent get current_wan_ifname) && [ -n "$w" ]; do sleep 2; done
grep -q "\"$w\"" /etc/dobby.json || {
    sed -i "s#\"externalInterfaces\": *\[[^]]*\]#\"externalInterfaces\": [ \"$w\" ]#" /etc/dobby.json
    systemctl try-restart dobby.service
}
net=$(sed -n 's/.*"addressRange": *"\([0-9.]*\)".*/\1/p' /etc/dobby.json)/24
sysevent setunique NatFirewallRule " -A POSTROUTING -s $net -o \$WAN_IFNAME -j MASQUERADE" >/dev/null
sysevent setunique GeneralPurposeFirewallRule " -A FORWARD -i dobby0 -o \$WAN_IFNAME -j ACCEPT" >/dev/null
sysevent setunique GeneralPurposeFirewallRule " -A FORWARD -i \$WAN_IFNAME -o dobby0 -m state --state ESTABLISHED,RELATED -j ACCEPT" >/dev/null
sysevent set cpe-labs-containers done
sysevent set firewall-restart
EOF
rdkctl put /etc/systemd/system/cpe-labs-containers.service <<'EOF'
[Unit]
Description=cpe-labs container networking
After=CcspPandMSsp.service
[Service]
Type=oneshot
ExecStart=/usr/bin/cpe-labs-containers
[Install]
WantedBy=multi-user.target
EOF
dev "chmod +x /usr/bin/cpe-labs-containers; systemctl daemon-reload; systemctl enable cpe-labs-containers.service; systemctl start cpe-labs-containers.service" 120 >/dev/null
log "container networking out of $(dev 'sysevent get current_wan_ifname')"

if [ "${HOME_DEVICE:-}" = "1" ]; then
    # Renewed for as long as the container runs, as a real device would.
    # The default is an Android phone: Android names itself and sends
    # android-dhcp-<version> as its vendor class. -V is always given:
    # without it udhcpc sends its own "udhcp x.y", and an empty value is
    # how udhcpc is told to send none.
    udhcpc -i lantap -x "hostname:${HOME_NAME:-Pixel-8}" -V "${HOME_VENDOR_CLASS-android-dhcp-14}" -s /usr/local/lib/rdkb/home-lease -b -t 30 -T 3 -A 5 -p "$RUN/udhcpc.pid" >/dev/null 2>&1
    addr=""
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
