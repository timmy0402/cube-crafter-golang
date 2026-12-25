# syntax=docker/dockerfile:1

# Build stage: the bot and migrate, statically linked (no cgo). cmd/migratedata
# is left out: it's a one-time tool, and the SQL Server driver stays out of the
# image.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/cubecrafter ./cmd \
 && go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# Runtime stage: distroless static has CA certificates and zone files, no shell,
# and runs as nonroot (uid 65532). In production both binaries read their
# settings from AWS Secrets Manager (CONFIG_SECRET_ID and the AWS_* variables).
# Without CONFIG_SECRET_ID they read config.yaml from the working directory, so
# a container run by hand can have it mounted into /config. A volume mounted
# there hides whatever the folder held, which is why the binaries live in
# /usr/local/bin.
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/ /usr/local/bin/
WORKDIR /config
ENTRYPOINT ["/usr/local/bin/cubecrafter"]
