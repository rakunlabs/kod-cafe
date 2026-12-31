FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=v0.0.0
RUN CGO_ENABLED=0 go build -trimpath -o /kod-cafe \
    -ldflags "-s -w -X github.com/rakunlabs/kod-cafe/internal/config.Version=$VERSION" ./cmd/kod-cafe

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /kod-cafe /usr/local/bin/
USER nobody
WORKDIR /tmp
EXPOSE 8080
ENTRYPOINT ["kod-cafe"]
