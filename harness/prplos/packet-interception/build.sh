#!/bin/sh
# Builds prpl's packet-interception plugin, at the version prplOS 5.2.1
# ships, with socket-mode.patch, for the firmware image in /img/prplos.img.
#
# prpl publishes no SDK for the release, only images. The plugin is
# compiled with musl for x86-64, like the image, against the headers of
# each library at the image's version, and linked against stand-ins named
# as the image's libraries: the image's own are stripped of what a linker
# reads, and the device loads them at run time.
set -eu

apk add -q build-base git yajl-dev linux-headers squashfs-tools sfdisk >/dev/null

A=https://gitlab.com/prpl-foundation/components/ambiorix/libraries
C=https://gitlab.com/prpl-foundation/components/core
mkdir -p /src && cd /src
clone() { git clone -q --depth 1 --branch "$3" "$1" "$2"; }
clone $C/plugins/packet-interception.git packet-interception v0.11.1
for l in libamxc:v2.7.1 libamxd:v6.11.2 libamxo:v5.7.1 libamxb:v4.17.2 libamxp:v2.12.1 \
         libamxj:v1.2.1 libamxm:v0.1.1 libamxs:v0.9.0; do
    clone $A/${l%%:*}.git deps/${l%%:*} ${l##*:}
done
for l in libsahtrace:v1.15.0 libfwrules:v2.13.1 libfwinterface:v1.9.0 libipat:v1.9.1 \
         libnetmodel:v1.5.19 libimtp:v2.7.1 libnetlink-utils:v0.4.0 libpacket-interception:v1.3.0; do
    clone $C/libraries/${l%%:*}.git deps/${l%%:*} ${l##*:}
done
patch -d packet-interception -p1 < /work/socket-mode.patch

# The root filesystem is the second partition of the image.
start=$(sfdisk -d /img/prplos.img 2>/dev/null | awk -F'[=,]' '/img2/{print $2}' | tr -d ' ')
size=$(sfdisk -d /img/prplos.img 2>/dev/null | awk -F'[=,]' '/img2/{print $4}' | tr -d ' ')
dd if=/img/prplos.img of=/tmp/root.sqfs bs=512 skip="$start" count="$size" status=none
unsquashfs -q -d /rootfs /tmp/root.sqfs usr/lib >/dev/null

mkdir -p /stubs && cd /stubs && : > e.c
for l in amxc amxd amxo amxb amxp amxm sahtrace fwrules fwinterface netlink-utils imtp netmodel packet-interception; do
    so=$(basename "$(readlink -f /rootfs/usr/lib/lib$l.so)" | sed -E 's/(\.so\.[0-9]+).*/\1/')
    gcc -shared -fPIC -o lib$l.so -Wl,-soname,"$so" e.c
done
gcc -shared -fPIC -nostdlib -o libc.so -Wl,-soname,libc.so e.c

I=""
for d in /src/deps/*; do I="$I -I$d/include"; done
cd /src/packet-interception
# libipat is linked in statically in the image's build.
# shellcheck disable=SC2086
gcc -std=gnu11 -fPIC -shared -O2 -D_GNU_SOURCE -DSAHTRACES_ENABLED -DSAHTRACES_LEVEL=500 -DME=\"pi\" \
    -Iinclude_priv -I/src/deps/libipat/include_priv $I \
    -Wl,-soname,packet-interception.so -o /out/packet-interception.so \
    $(find src -name '*.c') $(find /src/deps/libipat/src -name '*.c') \
    -nodefaultlibs -L/stubs -Wl,--no-as-needed -Wl,--allow-shlib-undefined \
    -lamxc -lamxd -lamxo -lamxb -lamxp -lamxm -lsahtrace -lfwrules -lfwinterface \
    -lnetlink-utils -limtp -lnetmodel -lpacket-interception -lc -lgcc
cp odl/comm-config/comm-config.odl /out/comm-config.odl
