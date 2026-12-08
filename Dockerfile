FROM --platform=$BUILDPLATFORM node:24-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui ./
RUN mkdir -p ../internal/web/dist && npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS go
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=ui /src/internal/web/dist/app ./internal/web/dist/app
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /nitka ./cmd/nitka

FROM alpine:3.23
RUN apk add --no-cache git openssh-client ca-certificates tzdata \
	&& adduser -D -u 1000 -h /var/lib/nitka nitka \
	&& mkdir -p /var/lib/nitka/data /var/lib/nitka/backups \
	&& chown -R nitka:nitka /var/lib/nitka
COPY --from=go /nitka /usr/local/bin/nitka
USER nitka
WORKDIR /var/lib/nitka
ENV NITKA_DATA=/var/lib/nitka/data \
	NITKA_BACKUP_DIR=/var/lib/nitka/backups \
	NITKA_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["nitka"]
CMD ["serve"]
