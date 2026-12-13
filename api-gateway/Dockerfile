FROM golang:1.22-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY . .

ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/api-gateway ./cmd

FROM alpine:3.20

WORKDIR /app
COPY --from=build /out/api-gateway /app/api-gateway

ENV PORT=8080
ENV STORING_URL=http://file-storing-service:8081
ENV ANALYSIS_URL=http://file-analysis-service:8082

EXPOSE 8080
ENTRYPOINT ["/app/api-gateway"]
