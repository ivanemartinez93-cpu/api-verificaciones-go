FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/api ./cmd/api

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
USER 65532:65532
COPY --from=build /out/api /usr/local/bin/verification-api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/verification-api"]
