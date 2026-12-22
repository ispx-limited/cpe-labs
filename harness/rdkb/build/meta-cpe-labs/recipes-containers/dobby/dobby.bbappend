# Dobby kills a container half a second after asking it to stop, so an
# app never had time to undo what it had set on the gateway. The patch
# waits 30 seconds.
FILESEXTRAPATHS:prepend := "${THISDIR}/files:"
SRC_URI += "file://0001-dobby-stop-grace.patch"
