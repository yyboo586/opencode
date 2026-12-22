# 第一阶段：编译
FROM golang:1.20 AS builder
WORKDIR /app
COPY . .
RUN go build -o server main.go

# 第二阶段：运行
FROM alpine:latest
COPY --from=builder /app/server /server
CMD ["/server"]
