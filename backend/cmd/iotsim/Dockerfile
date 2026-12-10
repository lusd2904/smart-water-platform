# 物联网设备模拟器 iot-sim：多阶段构建，复用 backend Go 1.26 模块与依赖
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/sw-iotsim ./cmd/iotsim

FROM alpine:3.20
RUN apk add --no-cache tzdata ca-certificates && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime
WORKDIR /app
COPY --from=build /out/sw-iotsim /app/sw-iotsim
ENTRYPOINT ["/app/sw-iotsim"]
