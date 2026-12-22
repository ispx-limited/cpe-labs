# Without this the USP agent reads Device.SoftwareModules. from the bus
# but never hands InstallDU() or a deployment unit's Uninstall() to the
# software module manager (dsm), so an install from the ACS stays
# Requested. RDK's apps layer (meta-rdk-broadband-apps) sets the same.
TARGET_CFLAGS += " -DINCLUDE_LCM_DATAMODEL "

# RDK-B's parental control builds its firewall rules from these two
# tables (IP sites become drops on TCP 80/443 and UDP 443, services
# become port drops), and the agent's shipped config exposes only their
# Enable switches and entry counts, so nothing reaching the agent over
# USP, an ACS or an app, can add a row.
FILESEXTRAPATHS:prepend := "${THISDIR}/files:"
SRC_URI += " file://usp_dm_objs-parental-control.conf file://usp_dm_params-parental-control.conf"

do_install:append() {
    cat ${WORKDIR}/usp_dm_objs-parental-control.conf >> ${D}${sysconfdir}/usp-pa/usp_dm_objs.conf
    cat ${WORKDIR}/usp_dm_params-parental-control.conf >> ${D}${sysconfdir}/usp-pa/usp_dm_params.conf
}
