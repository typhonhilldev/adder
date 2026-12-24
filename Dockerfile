# The image GoReleaser builds for each release: adder on the Go toolchain, so scans with typeCheck work too.
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa

ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/adder /usr/local/bin/adder

# Caches in /tmp, so the image also works as another user, such as with --user "$(id -u):$(id -g)".
ENV GOCACHE=/tmp/go/cache GOMODCACHE=/tmp/go/mod
WORKDIR /src
ENTRYPOINT ["adder"]
