FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /radarr-imdb-lists

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /radarr-imdb-lists /radarr-imdb-lists
# Tuned for memory, not speed: collect often, on one core.
ENV GOGC=25 GOMAXPROCS=1 GOMEMLIMIT=16MiB
USER 65534:65534
EXPOSE 8000
HEALTHCHECK --interval=5m --timeout=5s --start-period=10s --start-interval=2s CMD ["/radarr-imdb-lists", "health"]
ENTRYPOINT ["/radarr-imdb-lists"]
