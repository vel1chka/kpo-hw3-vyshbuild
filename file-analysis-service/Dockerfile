FROM golang:1.22-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY . .

ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/file-analysis-service ./cmd

FROM alpine:3.20

WORKDIR /app
COPY --from=build /out/file-analysis-service /app/file-analysis-service

ENV PORT=8082
ENV DATA_DIR=/data/analysis
ENV STORING_URL=http://file-storing-service:8081

EXPOSE 8082
ENTRYPOINT ["/app/file-analysis-service"]
