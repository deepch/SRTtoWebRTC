FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -trimpath -ldflags "-s -w" -o /srttowebrtc .

FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /srttowebrtc /app/srttowebrtc
COPY config.json /app/config.json
# 8083: web UI and API. 9000/udp: SRT listener of the default config.json.
EXPOSE 8083 9000/udp
ENTRYPOINT ["/app/srttowebrtc"]
CMD ["-config", "/app/config.json"]
