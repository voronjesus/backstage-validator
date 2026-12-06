# Local / ad-hoc build:  docker build -t backstage-validator .
# Release images are built by GoReleaser from Dockerfile.goreleaser.
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/backstage-validator .

# distroless/static ships CA certificates, which are needed to talk to Backstage over HTTPS.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/backstage-validator /usr/local/bin/backstage-validator
WORKDIR /work
ENTRYPOINT ["/usr/local/bin/backstage-validator"]
