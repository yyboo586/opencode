# log-server-mvp 运行镜像（资源限制压测用）
# 二进制在宿主构建（CGO_ENABLED=0 静态，go.mod replace 指向宿主相对路径，容器内无法构建），
# Dockerfile 只打包。--network=host 运行以直连宿主 127.0.0.1 的 redis/opengauss。
FROM alpine:latest
COPY bin/log-server-mvp /usr/local/bin/log-server-mvp
ENTRYPOINT ["/usr/local/bin/log-server-mvp"]
