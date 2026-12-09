# Build environment for the RDK-B image: the reference compile host the
# RDK-B Arm layer documents (Debian 12), with repo. The build itself runs
# in a container from this image against a named volume, because a
# Yocto build needs its downloads and shared state to survive between
# runs: the first build compiles everything, later ones only what changed.
FROM debian:12

RUN apt-get update && apt-get install -y --no-install-recommends \
        gawk wget git diffstat unzip texinfo gcc build-essential chrpath socat cpio \
        python-is-python3 python3 python3-pip python3-pexpect xz-utils debianutils \
        iputils-ping python3-git python3-jinja2 python3-subunit zstd liblz4-tool lz4 \
        file locales libacl1 qemu-utils curl ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && localedef -i en_US -c -f UTF-8 -A /usr/share/locale/locale.alias en_US.UTF-8

RUN curl -fsSL https://storage.googleapis.com/git-repo-downloads/repo -o /usr/local/bin/repo \
    && chmod +x /usr/local/bin/repo

RUN useradd --create-home --home-dir /builder --shell /bin/bash builder \
    && mkdir /work && chown builder /work
USER builder
ENV LANG=en_US.UTF-8
WORKDIR /work

COPY manifest.xml build.sh /opt/rdkb/
COPY meta-cpe-labs /opt/rdkb/meta-cpe-labs
ENTRYPOINT ["/opt/rdkb/build.sh"]
