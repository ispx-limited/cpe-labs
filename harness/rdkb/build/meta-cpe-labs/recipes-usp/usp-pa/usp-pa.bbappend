# Without this the USP agent reads Device.SoftwareModules. from the bus
# but never hands InstallDU() or a deployment unit's Uninstall() to the
# software module manager (dsm), so an install from the ACS stays
# Requested. RDK's apps layer (meta-rdk-broadband-apps) sets the same.
TARGET_CFLAGS += " -DINCLUDE_LCM_DATAMODEL "
