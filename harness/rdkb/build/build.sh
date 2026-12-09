#!/bin/bash
# Builds the RDK-B image for the Arm virtual machine in /work, or with
# "export", writes the finished image to stdout as a Docker build
# context for harness/rdkb/Dockerfile to start from.
set -euo pipefail
cd /work

IMAGES=build-armefi64-rdk-broadband/tmp/deploy/images/armefi64-rdk-broadband

if [ "${1:-build}" = "export" ]; then
    out=$(mktemp -d)
    cp -L "$IMAGES/rdk-generic-broadband-image-armefi64-rdk-broadband.wic.qcow2" "$out/rdkb.qcow2"
    cp -L "$IMAGES/u-boot.bin" "$out/u-boot.bin"
    printf 'FROM scratch\nCOPY rdkb.qcow2 u-boot.bin /\n' > "$out/Dockerfile"
    tar -C "$out" -cf - Dockerfile rdkb.qcow2 u-boot.bin
    exit 0
fi

git config --global user.name builder
git config --global user.email builder@localhost
git config --global color.ui false

# Every layer at the revision this harness was tested with. RDK-B's own
# manifest follows rolling branches, so it changes the device under
# test from one day to the next.
if [ ! -f .synced ]; then
    [ -d .repo ] || repo init -q -u https://github.com/rdkcentral/rdkb-manifest -m rdkb-arm.xml -b main
    cp /opt/rdkb/manifest.xml .repo/manifests/cpe-labs.xml
    repo init -q -m cpe-labs.xml
    repo sync -q -j8 --no-clone-bundle
    touch .synced
fi

# The WiFi HAL interface at this revision of meta-cmf-broadband (4d884df)
# drops al_1905_mac, which the rdk-wifi-hal that meta-rdk-bsp-arm pins
# still uses. The commit before it has the field.
sed -i 's/4d884df8173831156dbbfb2848b881d21de1aac1/03014a274b6e753e3f09a49df32180d8e4a1b1ca/' \
    meta-cmf-broadband/recipes-ccsp/hal/rdk-wifi-halif.bbappend

# bitbake cuts each task off the network with a user namespace. Where
# the host restricts unprivileged user namespaces (Ubuntu 24.04's
# AppArmor default), unshare succeeds but the uid map cannot be written
# and every task fails, so the isolation is skipped.
sed -i 's/^    ret = libc.unshare(CLONE_NEWNET | CLONE_NEWUSER)$/    ret = -1/' \
    openembedded-core/bitbake/lib/bb/utils.py

# Launchpad has been returning 503 for this tarball. Debian's archive
# has the same file; bitbake still checks it against the recipe's sha256.
mkdir -p downloads
if [ ! -f downloads/ecryptfs-utils_106.orig.tar.gz.done ]; then
    curl -fsSL -o downloads/ecryptfs-utils_106.orig.tar.gz \
        http://snapshot.debian.org/archive/debian/20150801T000000Z/pool/main/e/ecryptfs-utils/ecryptfs-utils_106.orig.tar.gz
    touch downloads/ecryptfs-utils_106.orig.tar.gz.done
fi

# RDK-B's data model reports the manufacturer and OUI compiled into this
# header; the reference board's are a placeholder OUI, FFFFFF. The lab
# default is QEMU's OUI, the one the other emulated gateways report.
cat > meta-rdk-bsp-arm/meta-rdk-broadband/recipes-ccsp/ccsp/ccsp-common-library/ccsp_vendor.h <<VENDOR
#define CONFIG_VENDOR_NAME "${RDKB_MANUFACTURER:-RDK-B}"
#define CONFIG_VENDOR_ID "${RDKB_OUI:-525400}"
#define CONFIG_TI_GW_DESCRIPTION "RDK-B gateway (cpe-labs)"
VENDOR

set +u
# shellcheck disable=SC1091
source meta-rdk-bsp-arm/setup-environment >/dev/null
set -u

grep -q meta-cpe-labs conf/bblayers.conf || echo 'BBLAYERS += "/opt/rdkb/meta-cpe-labs"' >> conf/bblayers.conf

if ! grep -q cpe-labs conf/local.conf; then
    cat >> conf/local.conf <<CONF
# cpe-labs
INHERIT += "rm_work"
BB_NUMBER_THREADS = "${BB_NUMBER_THREADS:-12}"
PARALLEL_MAKE = "-j ${PARALLEL_MAKE:-16}"
BB_GENERATE_MIRROR_TARBALLS = "0"
BB_DISKMON_DIRS = "STOPTASKS,\${TMPDIR},5G,100K HALT,\${TMPDIR},3G,50K"
# The only Rust in the image: A/B updates for Arm boards, the EasyMesh
# agent and an example. Leaving them out drops the Rust, LLVM and clang
# toolchains from the build, which are most of its time and disk.
IMAGE_INSTALL:remove = "efi-image-manager ieee1905-em rust-hello-world"
DISTRO_FEATURES:remove = "with_alsap"
# For looking inside the device from its console.
IMAGE_INSTALL:append = " strace "
CONF
fi

bitbake rdk-generic-broadband-image
