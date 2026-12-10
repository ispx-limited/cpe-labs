#!/bin/sh
# Packages an app manifest as a USP Service in the form RDK-B's software
# module manager (dsm) installs: a tar of an OCI bundle, config.json and
# rootfs at its top level, for 64-bit Arm. dsm fetches it over HTTP; it
# does not pull from a registry.
#
#   harness/rdkb/app-bundle.sh apps/oriel-home.yaml oriel-home.tar
#
# Run from the repository root. The binary is built in a Go container.
set -eu

manifest=${1:?usage: app-bundle.sh <manifest> <output.tar>}
out=${2:?usage: app-bundle.sh <manifest> <output.tar>}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root="$work/rootfs"
mkdir -p "$root/usr/local/bin" "$root/app" "$root/var/run/usp" "$root/proc" "$root/dev" "$root/tmp"

docker run --rm -v "$PWD:/src:ro" -v "$root/usr/local/bin:/out" -w /src \
    -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=arm64 \
    golang:1.25-alpine go build -trimpath -ldflags "-s -w" -o /out/usp-service ./cmd/usp-service
cp "$manifest" "$root/app/manifest.yaml"

# Dobby, which runs the bundle, takes the fields its own bundles carry
# and does not check for missing ones. The Broker's sockets are
# bind-mounted where the service looks for them. No realtime CPU limits:
# the board's kernel has no realtime group scheduling.
cat > "$work/config.json" <<'EOF'
{
  "ociVersion": "1.0.2-dobby",
  "platform": { "os": "linux", "arch": "arm64" },
  "process": {
    "terminal": false,
    "user": { "uid": 0, "gid": 0, "additionalGids": [] },
    "args": ["/usr/local/bin/usp-service"],
    "cwd": "/",
    "env": [
      "PATH=/usr/local/bin:/usr/bin:/bin",
      "USP_SERVICE_MANIFEST=/app/manifest.yaml",
      "USP_SERVICE_SOCKET=/var/run/usp/broker_controller_path"
    ],
    "capabilities": {
      "bounding": ["CAP_AUDIT_WRITE", "CAP_KILL"],
      "effective": ["CAP_AUDIT_WRITE", "CAP_KILL"],
      "inheritable": ["CAP_AUDIT_WRITE", "CAP_KILL"],
      "permitted": ["CAP_AUDIT_WRITE", "CAP_KILL"],
      "ambient": ["CAP_AUDIT_WRITE", "CAP_KILL"]
    },
    "rlimits": [
      { "type": "RLIMIT_NOFILE", "hard": 1024, "soft": 1024 },
      { "type": "RLIMIT_NPROC", "hard": 100, "soft": 100 }
    ],
    "noNewPrivileges": true
  },
  "root": { "path": "rootfs", "readonly": true },
  "hostname": "usp-service",
  "mounts": [
    { "destination": "/tmp", "type": "tmpfs", "source": "tmpfs", "options": ["nosuid", "noexec", "nodev", "nr_inodes=8k"] },
    { "destination": "/dev", "type": "tmpfs", "source": "tmpfs", "options": ["nosuid", "noexec", "strictatime", "mode=755"] },
    { "destination": "/var/run/usp", "type": "bind", "source": "/var/run/usp", "options": ["rbind", "nosuid", "nodev"] },
    { "destination": "/proc", "type": "proc", "source": "proc", "options": ["nosuid", "noexec", "nodev"] }
  ],
  "linux": {
    "devices": [],
    "resources": {
      "devices": [ { "allow": false, "access": "rwm" } ],
      "memory": { "limit": 67108864, "swap": 67108864 }
    },
    "namespaces": [ { "type": "pid" }, { "type": "ipc" }, { "type": "uts" }, { "type": "mount" } ],
    "maskedPaths": [ "/proc/kcore", "/proc/sched_debug", "/proc/timer_list", "/proc/timer_stats" ],
    "readonlyPaths": [ "/proc/sys", "/proc/sysrq-trigger", "/proc/irq", "/proc/bus" ]
  },
  "rdkPlugins": {}
}
EOF

tar --owner=0 --group=0 -C "$work" -cf "$out" config.json rootfs
echo "wrote $out"
