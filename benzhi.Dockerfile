# 官方 Go 镜像，自带完整工具链（evaluation 用单阶段，保留 go 命令）
FROM golang:1.22

# github.com/mattn/go-sqlite3 使用 cgo，需要 C 工具链
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# 先复制依赖文件并下载依赖（利用缓存，保证容器内离线可编译）
COPY go.mod go.sum ./
RUN go mod download

# 复制所有项目文件（含 web/ 静态管理页）
COPY . .

# 预编译一次，把编译缓存留在镜像里（不影响源码，模型仍可自由修改）
RUN go build ./...

# 容器启动后进入 shell，方便操作
CMD ["bash"]
