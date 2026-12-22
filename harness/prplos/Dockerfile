# prplOS harness: the prpl Foundation's x86-64 gateway image booted
# under QEMU. start.sh configures it over the serial console at boot,
# and replaces one plugin, packet-interception, with the same version
# patched (see packet-interception/).

# Pinned by version and digest: a moving release would change the
# device under test without the harness changing.
FROM debian:bookworm-slim AS firmware
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
ARG PRPLOS_VERSION=5.2.1
ARG PRPLOS_SHA256=145a987882477bf7df4c893bbb05b47cae3feb4f24c0d403ab4a667714adb747
RUN mkdir -p /img && \
    curl -fsSL -o /img/prplos.img \
      "https://gitlab.com/api/v4/projects/20776235/packages/generic/x86-64/${PRPLOS_VERSION}/prplos-x86-64-generic-squashfs-combined-efi.img" && \
    echo "${PRPLOS_SHA256}  /img/prplos.img" | sha256sum -c -

FROM alpine:3.20 AS packet-interception
COPY --from=firmware /img/prplos.img /img/prplos.img
COPY packet-interception/ /work/
RUN mkdir -p /out && sh /work/build.sh

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
        qemu-system-x86 qemu-utils gdisk parted iproute2 python3 ca-certificates curl \
        udhcpc iputils-ping \
    && rm -rf /var/lib/apt/lists/*

COPY --from=firmware /img/prplos.img /opt/prplos/prplos.img
COPY --from=packet-interception /out/ /usr/local/lib/prplos/packet-interception/

COPY prplctl start.sh home /usr/local/bin/
COPY home-lease /usr/local/lib/prplos/home-lease
RUN chmod +x /usr/local/bin/prplctl /usr/local/bin/start.sh /usr/local/bin/home /usr/local/lib/prplos/home-lease

VOLUME /var/lib/prplos
ENTRYPOINT ["/usr/local/bin/start.sh"]
