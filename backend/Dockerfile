# One image for all Go programs. compose.yaml chooses which one to run.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /programs/ ./cmd/...

FROM alpine:3.25
COPY --from=build /programs/ /usr/local/bin/
USER nobody
