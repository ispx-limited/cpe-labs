# Chipset harness: a simulated gateway whose Wi-Fi is read through its
# chipset's command line tools. cpe-sim simulates the home, and
# chipset-tools answers as wl and acs_cli2 (Broadcom) or iw and hostapd_cli
# (Qualcomm on ath11k) from the same home. Build from the repository root:
#
#   docker build -f harness/chipset/Dockerfile -t chipset-harness .
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/ ./cmd/cpe-sim ./cmd/chipset-tools

# Alpine and not distroless: the gateway's interfaces are made with ip,
# and an agent run here expects a gateway's shell tools to be about.
FROM alpine:3.22
RUN apk add --no-cache iproute2
COPY --from=build /out/cpe-sim /out/chipset-tools /usr/local/bin/
COPY profiles/example-wifi-analytics/ /profile/
COPY harness/chipset/start.sh /start.sh
ENV CHIPSET=broadcom-wl
ENTRYPOINT ["/start.sh"]
