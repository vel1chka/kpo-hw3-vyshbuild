FROM golang:1.22-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY . .

ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/file-storing-service ./cmd

FROM alpine:3.20

WORKDIR /app
COPY --from=build /out/file-storing-service /app/file-storing-service

ENV PORT=8081
ENV DATA_DIR=/data/store

EXPOSE 8081
ENTRYPOINT ["/app/file-storing-service"]
