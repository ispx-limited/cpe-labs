# dsm at this revision never publishes DUStateChange! (its handler is not
# registered), ignores the UUID an install names, leaves an installed
# unit stopped and refuses to uninstall one that runs; it never answers
# Update() and takes ExecutionEnvRef as a name where TR-181 gives a
# path. The patches make it behave as TR-181 describes for each, so an
# ACS sees an install complete as it does on other execution
# environments.
FILESEXTRAPATHS:prepend := "${THISDIR}/files:"
SRC_URI += "file://0001-dsm-publish-DUStateChange-and-start-installed-units.patch \
            file://0002-dsm-update-and-execution-environment-path.patch"
