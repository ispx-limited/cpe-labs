# RDK's credential store (rdkconfig) is a stub outside the platforms that
# provide secure storage, so SaveConfigFile and GetConfigFile always
# fail, and the TR-069 client cannot keep the ACS password it is given.
# This backend keeps credentials as files in /nvram/.keys instead.
FILESEXTRAPATHS:prepend := "${THISDIR}/files:"
SRC_URI += "file://rdkconfig.c"

do_configure:prepend() {
    cp ${WORKDIR}/rdkconfig.c ${S}/RdkConfigApi/src/rdkconfig.c
}

# SaveConfigFile is the same binary under a second name.
do_install:append() {
    ln -sf GetConfigFile ${D}${bindir}/SaveConfigFile
}
