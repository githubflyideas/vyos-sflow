# Official container image for vyos-sflow.
#
# Build stage: compile the fully static binary exactly as the release CI
# does (static libstdc++, external link mode), so the runtime stage can be
# scratch — the binary needs no libc, shells or tools beside it.
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Empty means: read the VERSION file copied in below, the single
# source of truth. The image workflow passes the same value
# explicitly; a plain `docker build .` needs no argument.
ARG VERSION=
ARG COMMIT=unknown
# GOAMD64=v1: baseline x86-64 only, same as the release CI, so the
# image also runs on baseline CPUs (small VyOS boxes, KVM guests).
ENV CGO_ENABLED=1 GOAMD64=v1 GOFLAGS=-buildvcs=false
RUN mkdir -p /out \
 && version="${VERSION:-$(cat VERSION)}" \
 && static_dir="$(mktemp -d)" \
 && ln -s "$(g++ -print-file-name=libstdc++.a)" "$static_dir/libstdc++.a" \
 && CGO_LDFLAGS="-L$static_dir" go build -trimpath -tags netgo,osusergo \
      -ldflags "-s -w -X main.version=${version} -X main.commit=${COMMIT} -linkmode=external -extldflags '-static -Wl,--wrap=getentropy'" \
      -o /out/vyos-sflow ./cmd/vyos-sflow \
 && mkdir -p /out/data /out/tmp

# Runtime stage: just the binary, an empty data directory and a temp
# directory, owned by the unprivileged numeric user the collector runs as.
FROM scratch
COPY --from=build /out/vyos-sflow /vyos-sflow
COPY --from=build --chown=65534:65534 /out/data /data
COPY --from=build --chown=65534:65534 /out/tmp /tmp
USER 65534:65534
VOLUME /data
EXPOSE 8066/tcp 6343/udp
ENTRYPOINT ["/vyos-sflow", "serve", "-addr", "0.0.0.0:8066", "-data", "/data", "-listen", "0.0.0.0:6343"]
