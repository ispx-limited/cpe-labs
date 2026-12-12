# prplOS harness: the prpl Foundation's x86-64 gateway image booted
# under QEMU. The firmware is unmodified; start.sh configures it over
# the serial console at boot.
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
        qemu-system-x86 qemu-utils gdisk parted iproute2 python3 ca-certificates curl \
        udhcpc iputils-ping \
    && rm -rf /var/lib/apt/lists/*

# Pinned by version and digest: a moving release would change the
# device under test without the harness changing.
ARG PRPLOS_VERSION=5.2.1
ARG PRPLOS_SHA256=145a987882477bf7df4c893bbb05b47cae3feb4f24c0d403ab4a667714adb747
RUN mkdir -p /opt/prplos && \
    curl -fsSL -o /opt/prplos/prplos.img \
      "https://gitlab.com/api/v4/projects/20776235/packages/generic/x86-64/${PRPLOS_VERSION}/prplos-x86-64-generic-squashfs-combined-efi.img" && \
    echo "${PRPLOS_SHA256}  /opt/prplos/prplos.img" | sha256sum -c -

COPY prplctl start.sh home /usr/local/bin/
COPY home-lease /usr/local/lib/prplos/home-lease
RUN chmod +x /usr/local/bin/prplctl /usr/local/bin/start.sh /usr/local/bin/home /usr/local/lib/prplos/home-lease

VOLUME /var/lib/prplos
ENTRYPOINT ["/usr/local/bin/start.sh"]
