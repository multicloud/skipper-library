# The builder runs on the build host and cross-compiles: no emulation for arm64.
FROM --platform=$BUILDPLATFORM golang:1.26.5@sha256:705e964a93a2fd2e75c7d59bb7d781b57e30f12293ffde5175c69229e18fb678 AS build
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-mod=readonly
WORKDIR /src
COPY go.mod ./
COPY *.go index.html ./
RUN go build -trimpath -ldflags "-s -w" -o /out/lookout .

FROM scratch

LABEL org.opencontainers.image.source="https://github.com/multicloud/skipper-library" \
      org.opencontainers.image.licenses="Apache-2.0"

# The prober checks https URLs, so the image needs the public CA certificates.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/lookout /lookout
USER 10001:10001
EXPOSE 8000
ENTRYPOINT ["/lookout"]
CMD ["web"]
