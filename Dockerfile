#   docker build -t paperboy .
#
# buildvcs stamps commit and date only when Git finds the repository, so .git
# stays in the build context (see .dockerignore) and the build stage installs
# the git binary; the alpine Go image does not ship one. The final image copies
# the binary and the licence of the embedded emoji font. Plugins are not part
# of the image: they come as a zip per
# platform from the plugins workflow and are unpacked into the instance's
# bin/ directory, which creates bin/plugins/ (ADR 0049, 0183).
FROM golang:1.27-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
# The workspace and the three module files are enough to fetch the dependencies
# before the source follows (ADR 0146).
COPY go.work ./
COPY sdk/go.mod sdk/go.sum ./sdk/
COPY server/go.mod server/go.sum ./server/
COPY plugins/go.mod plugins/go.sum ./plugins/
RUN go mod download
COPY . .
# The release tag reaches the binary only through VERSION: Go stamps a working
# tree build with a pseudo-version, never with the tag (ADR 0056).
ARG VERSION=
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X github.com/maehld/paperboy/server/internal/paperboy.version=${VERSION}" \
    -o /out/paperboy ./server/cmd/paperboy

FROM alpine:3.22
RUN apk add --no-cache tzdata && mkdir /instance && chown 65532:65532 /instance
ENV TZ=Europe/Berlin
WORKDIR /instance
COPY --from=build /out/ /usr/local/bin/
COPY --from=build /src/sdk/render/notoemoji-OFL.txt /usr/local/share/licenses/paperboy/notoemoji-OFL.txt
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/paperboy"]
