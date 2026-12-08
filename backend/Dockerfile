# 后端：多阶段构建，最终镜像只含二进制
FROM golang:1.23-alpine AS build
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/sw-server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache tzdata ca-certificates && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime
WORKDIR /app
COPY --from=build /out/sw-server /app/sw-server
EXPOSE 8080
ENTRYPOINT ["/app/sw-server"]
