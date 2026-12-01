# 混凝土配合比设计服务 —— 纯标准库 Go 服务，多阶段构建。
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /mixserver ./cmd/mixserver

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 mix
ENV TZ=Asia/Shanghai
WORKDIR /app
COPY --from=build /mixserver /usr/local/bin/mixserver
USER mix
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/mixserver", "-addr", ":8080"]
