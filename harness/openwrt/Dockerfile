# OpenWrt harness: OpenWrt 24.10 for x86-64 with the iopsys open-source
# TR-069 and TR-369 stack, built here and booted under QEMU.
#
# Stock OpenWrt has no USP Broker and no Device.SoftwareModules, so the
# build stage compiles them from the iopsys feed with the OpenWrt SDK
# and assembles an image with the Image Builder:
#   obuspa   the USP agent, also the USP Broker on its Unix domain sockets
#   swmodd   Device.SoftwareModules: pulls OCI images, runs them with crun
#   bbfdmd   the TR-181 data model both agents serve from
#   icwmp    the TR-069 client
# Every input is pinned: a moving release or feed would change the
# device under test without the harness changing.

FROM debian:bookworm AS build

RUN apt-get update && apt-get install -y --no-install-recommends \
        build-essential rsync file gawk python3 python3-setuptools git wget curl \
        ca-certificates unzip zstd xz-utils bzip2 libncurses-dev gettext time quilt jq patch \
    && rm -rf /var/lib/apt/lists/*
RUN useradd -m build
USER build
WORKDIR /home/build

ARG OPENWRT_VERSION=24.10.8
ARG OPENWRT_MIRROR=https://archive.openwrt.org/releases
ARG SDK_SHA256=ac4a0405d2eea821b06f93c14ba13ffa90ad0457648903df7dde02570027ab21
ARG IB_SHA256=1b0511a92126ed97550d91295459f8869962f9b7c31dd3d0c7cda75c75825741
ARG IOPSYS_FEED_COMMIT=df9cd368f2e4d3d1b83f85d1cf1ca51ab055a9ce

RUN base="$OPENWRT_MIRROR/$OPENWRT_VERSION/targets/x86/64" && \
    curl -fsSL -o sdk.tar.zst "$base/openwrt-sdk-$OPENWRT_VERSION-x86-64_gcc-13.3.0_musl.Linux-x86_64.tar.zst" && \
    echo "$SDK_SHA256  sdk.tar.zst" | sha256sum -c - && \
    curl -fsSL -o ib.tar.zst "$base/openwrt-imagebuilder-$OPENWRT_VERSION-x86-64.Linux-x86_64.tar.zst" && \
    echo "$IB_SHA256  ib.tar.zst" | sha256sum -c - && \
    mkdir sdk ib && \
    tar --zstd -xf sdk.tar.zst -C sdk --strip-components=1 && \
    tar --zstd -xf ib.tar.zst -C ib --strip-components=1 && \
    rm sdk.tar.zst ib.tar.zst

WORKDIR /home/build/sdk
RUN cp feeds.conf.default feeds.conf && \
    echo "src-git iopsys https://dev.iopsys.eu/feed/iopsys.git^$IOPSYS_FEED_COMMIT" >> feeds.conf && \
    ./scripts/feeds update -a >/dev/null && \
    ./scripts/feeds install -p iopsys swmodd obuspa icwmp bbfdm skopeo umoci \
        firewallmngr dhcpmngr dnsmngr hostmngr netmngr >/dev/null && \
    ./scripts/feeds install crun >/dev/null

# bbfdmd carries the vendor prefix the other packages build with; the
# option exists only when it is selected. obuspa refuses a libcurl
# without the OpenSSL backend at start, and OpenWrt's default is mbedTLS.
# swmodd installs its crun service only when crun is built in, and its
# runner starts each container under script(1), for a pty.
RUN printf '%s\n' \
        CONFIG_ALL=n CONFIG_ALL_KMODS=n CONFIG_ALL_NONSHARED=n CONFIG_SIGNED_PACKAGES=n \
        CONFIG_PACKAGE_bbfdmd=m CONFIG_PACKAGE_obuspa=m CONFIG_OBUSPA_MTP_ENABLE_MQTT=y \
        CONFIG_PACKAGE_swmodd=m CONFIG_SWMODD_REGISTRY_PULL_SUPPORT=y \
        CONFIG_PACKAGE_icwmp=m CONFIG_PACKAGE_crun=y CONFIG_PACKAGE_script-utils=m \
        CONFIG_PACKAGE_firewallmngr=m CONFIG_PACKAGE_dhcpmngr=m CONFIG_PACKAGE_dnsmngr=m \
        CONFIG_PACKAGE_hostmngr=m CONFIG_PACKAGE_netmngr=m "# CONFIG_FIREWALLMNGR_PORT_TRIGGER is not set" \
        CONFIG_LIBCURL_OPENSSL=y "# CONFIG_LIBCURL_MBEDTLS is not set" > .config && \
    make defconfig >/dev/null

# hostmngr's ARP probes named the bridge's MAC from before netifd set it,
# so every device on the LAN sent the gateway's traffic to a MAC nothing
# answered on. The patch reads the bridge's MAC when each probe is sent.
COPY --chown=build hostmngr-arp-source-mac.patch /home/build/sdk/feeds/iopsys/hostmngr/patches/100-arp-source-mac.patch
# Its Hosts.AccessControl.{i}.ScheduleRef looked schedules up where bbfdm
# no longer keeps them, so every set was dropped. The patch reads bbfdm's
# Schedules map.
COPY --chown=build hostmngr-schedule-ref.patch /home/build/sdk/feeds/iopsys/hostmngr/patches/101-schedule-ref.patch
# Its firewall script dropped the schedules of every row after the first
# that had one, so those devices were never blocked.
COPY --chown=build hostmngr-acl-schedules.patch /home/build/
RUN patch -d feeds/iopsys/hostmngr -p1 < /home/build/hostmngr-acl-schedules.patch
RUN for p in curl bbfdm obuspa icwmp crun skopeo umoci util-linux \
             firewallmngr dhcpmngr dnsmngr hostmngr netmngr; do \
        make -j"$(nproc)" "package/$p/compile" >/tmp/build-$p.log 2>&1 || { tail -50 /tmp/build-$p.log; exit 1; }; \
    done

# swmodd last, with the harness's change to its container runner: the
# USP Broker's sockets mounted into each container, a lab registry's
# self-signed certificate accepted on request, and the registry login
# kept out of the system log. Its legacy cgroups option mounts a
# cgroup v1 hierarchy over the kernel's cgroup v2, and OpenWrt's kernel
# has no v1 devices controller, so crun could not start a container;
# on cgroup v2 crun filters devices with eBPF.
#
# swmodd's uninstall read the unit's uuid and status from a uci context
# it had already freed, so every uninstall failed; the source patch in
# swmodd-uninstall.patch copies them first. OpenWrt applies a package's
# patches/ to its source at build.
COPY --chown=build swmodd-run.patch /home/build/
COPY --chown=build swmodd-uninstall.patch /home/build/sdk/feeds/iopsys/swmodd/patches/100-uninstall-use-after-free.patch
COPY --chown=build swmodd-run-stop.patch /home/build/
RUN patch -d feeds/iopsys/swmodd -p1 < /home/build/swmodd-run.patch && \
    patch -d feeds/iopsys/swmodd -p1 < /home/build/swmodd-run-stop.patch && \
    echo "# CONFIG_SWMODD_LEGACY_CGROUPS is not set" >> .config && make defconfig >/dev/null && \
    make -j"$(nproc)" package/swmodd/compile >/tmp/build-swmodd.log 2>&1 || { tail -50 /tmp/build-swmodd.log; exit 1; }

# Two tools the iopsys init scripts call that are not part of OpenWrt.
COPY --chown=build files /home/build/files

# Packages from the packages feed come from the SDK build at the pinned
# feed commit, never from the live repository: that repository moves,
# and its libcurl (built for mbedTLS, newer than the pinned one) would
# replace the OpenSSL build obuspa needs.
WORKDIR /home/build/ib
RUN sed -i -e '/openwrt_packages/d' -e "s#https://downloads.openwrt.org/releases#$OPENWRT_MIRROR#" repositories.conf && \
    mkdir -p packages/local && \
    find /home/build/sdk/bin/packages/x86_64 -name '*.ipk' -exec cp {} packages/local/ \; && \
    make image PROFILE=generic ROOTFS_PARTSIZE=1024 FILES=/home/build/files \
        PACKAGES="obuspa swmodd bbfdmd dm-service icwmp crun skopeo umoci script-utils ip-full rpcd kmod-veth ca-bundle \
            firewallmngr dhcpmngr dnsmngr hostmngr netmngr -firewall4 firewall iptables-zz-legacy ip6tables-zz-legacy \
            -odhcpd-ipv6only odhcpd" \
        >/tmp/image.log 2>&1 || { tail -50 /tmp/image.log; exit 1; }
# gzip reports the image's trailing padding as an error; the image is whole.
RUN zcat bin/targets/x86/64/openwrt-*-x86-64-generic-ext4-combined.img.gz > /home/build/openwrt.img; \
    test -s /home/build/openwrt.img

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
        qemu-system-x86 python3 ca-certificates \
        udhcpc iproute2 iputils-ping curl \
    && rm -rf /var/lib/apt/lists/*

COPY --from=build /home/build/openwrt.img /opt/openwrt/openwrt.img
COPY owrtctl start.sh home /usr/local/bin/
COPY home-lease /usr/local/lib/openwrt/home-lease
RUN chmod +x /usr/local/bin/owrtctl /usr/local/bin/start.sh /usr/local/bin/home /usr/local/lib/openwrt/home-lease

VOLUME /var/lib/openwrt
ENTRYPOINT ["/usr/local/bin/start.sh"]
