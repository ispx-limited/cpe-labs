# RDK-B harness: an RDK-B 2026Q1 image for the Arm virtual machine,
# built by harness/rdkb/build and booted here under QEMU. It carries
# RDK-B's own TR-069 client, USP agent and TR-181 data model; start.sh
# configures them over the serial console at boot.
#
# The image is not downloaded: RDK Central publishes none. Build it
# first and export it as the image named by RDKB_IMAGE (see README.md).
ARG RDKB_IMAGE=rdkb-image
FROM ${RDKB_IMAGE} AS image

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
        qemu-system-arm qemu-utils iproute2 python3 \
        udhcpc iputils-ping curl ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=image /rdkb.qcow2 /u-boot.bin /opt/rdkb/
COPY rdkctl start.sh home /usr/local/bin/
COPY home-lease /usr/local/lib/rdkb/home-lease
COPY usp-pa/*.conf /usr/local/lib/rdkb/
RUN chmod +x /usr/local/bin/rdkctl /usr/local/bin/start.sh /usr/local/bin/home /usr/local/lib/rdkb/home-lease

VOLUME /var/lib/rdkb
ENTRYPOINT ["/usr/local/bin/start.sh"]
