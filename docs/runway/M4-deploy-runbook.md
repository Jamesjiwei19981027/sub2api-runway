# M4 部署 Runbook — sub2api fork（含 Runway 嵌入）部署到 Contabo 美国 VPS

> **状态：未实机验证。** 本文件全部内容来自对 fork 源码与官方文档的核对，**没有在任何真实服务器上执行过**，没有买过服务器、没有部署过生产。每一步都标明来源：[已核对源码/文档] 或 [未实机验证]。凡标「未实机验证」的步骤，首次执行时须逐条核对输出再继续。
>
> - fork 工作副本：`~/workspace/runway-sub2api/sub2api-fork`，commit `eb413d9`（2026-12-04）
> - 方案文件：`~/workspace/sub2api-runway-embed-plan.md`
> - 目标：Contabo 美国 Cloud VPS 4（4核 / 8G / 100GB，西雅图优先），PostgreSQL + Redis + Nginx 反代
> - 适用前提：M2（fork 改源码）已完成且 `go test ./...` 通过；M3 联调通过。**M2 未完成前不要部署。**

---

## 0. 前置条件核对清单（已核对源码/文档）

| 项目 | 要求 | 来源 |
|---|---|---|
| Go | **1.27.4**（`backend/go.mod` 第一行 `go 1.27.4`；Dockerfile 用 `golang:1.27.4-alpine`） | [已核对源码/文档] |
| Node.js | **24**（Dockerfile 用 `node:24-alpine`；`frontend/package.json` 依赖 `@types/node ^20.10.5`） | [已核对源码/文档] |
| pnpm | **9**（Dockerfile：`corepack prepare pnpm@9 --activate`） | [已核对源码/文档] |
| PostgreSQL | **15+**（README 徽章与部署要求）；Compose 实际用 `postgres:18-alpine` | [已核对源码/文档] |
| Redis | **7+**（README 徽章与部署要求）；Compose 实际用 `redis:8-alpine` | [已核对源码/文档] |
| Docker（备选部署路） | Docker 20.10+、Docker Compose v2+ | [已核对源码/文档] |
| 操作系统 | Linux amd64 或 arm64（README 部署要求） | [已核对源码/文档] |
| 应用端口 | **8080**（`SERVER_PORT` 默认 8080；Dockerfile `EXPOSE 8080`） | [已核对源码/文档] |
| 数据库端口 | 5432（仅内网，**不要**映射到公网） | [已核对源码/文档] |
| Redis 端口 | 6379（仅内网，**不要**映射到公网） | [已核对源码/文档] |
| 健康检查 | `GET /health`（Dockerfile HEALTHCHECK 与 Compose healthcheck 均用它） | [已核对源码] |
| 前端构建产物 | `frontend/` 构建输出到 `backend/internal/web/dist/`，后端以 `-tags embed` 编进二进制 | [已核对源码/文档] |

### ⚠️ 核对时发现的三处不一致（已核对源码/文档）

1. **README 源码编译一节写 Go 1.21+ / Node.js 18+，已过时。** 以 `go.mod`（1.27.4）与 Dockerfile（Go 1.27.4 / Node 24）为准，低版本 Go 会直接拒绝编译。
2. **根 `Makefile` 的 `build-backend` 不带 `-tags embed`，编出的二进制不含前端 UI。** 必须用 Dockerfile / README 源码编译节的命令（带 `-tags embed`），否则管理后台打不开。
3. **不要用 `deploy/install.sh` 一键安装。** 它从上游 GitHub Releases 下载预编译二进制，装的是官方原版、不是本项目 fork（含 Runway 改动）。fork 必须走源码编译或自建镜像。

### 本机工具链核查结果（2026-12-04 实测）

- 本机原来：`go` 未安装、`pnpm` 未安装、`docker` 未安装、`psql`/`redis-cli` 未安装；Node.js `v24.22.1` 已有。
- 用户级 Go **已验证可用**：从 `https://go.dev/dl/go1.27.4.linux-amd64.tar.gz` 下载解压到 `~/go-install/go`，`go version` 输出 `go version go1.27.4 linux/amd64`。未改任何系统文件，VPS 上用同样方法安装（见 §2）。
- `corepack` 在本机 Node 安装中不可用（`command not found`），故 pnpm 未在本机验证；VPS 上优先用 `corepack`，失败则用 `npm install -g pnpm@9`（见 §2）。

---

## 1. 服务器选型与开服后第一步检查清单

### 1.1 选型（已核对方案文件；购买本身未执行）

- **机型**：Contabo Cloud VPS 4，4核 / 8G / 100GB。
- **地域**：美国西海岸 **西雅图（Seattle）优先**；其次美中 St. Louis、美东 Carlstadt。
- **系统**：Ubuntu 24.04 LTS（首选；Debian 12 亦可，命令见 §2 备注）。
- **计费**：先月付，不锁长期；8G 内存跑 PG + Redis + sub2api 单机够用。
- **注意**：现有 Contabo EU 服务器在跑别的项目，**不要**复用，只能买新机。

### 1.2 开服后第一步检查清单（逐项打勾再往下走） [未实机验证]

—— 以下命令在 VPS 上执行，均为首次登录后的标准检查：

```bash
# 1. 确认系统与架构
lsb_release -a; uname -m # 期望：Ubuntu 24.04，x86_64
free -h; df -h /; nproc # 期望：约 8G 内存、100G 磁盘、4 核

# 2. 确认公网 IP 与地域（应为美国西海岸 IP）
curl -s https://ipinfo.io/json

# 3. 系统更新（会重启服务，首次开服时做）
sudo apt update && sudo apt upgrade -y

# 4. 创建部署用户（不要长期用 root 跑应用）
sudo adduser sub2api
sudo usermod -aG sudo sub2api

# 5. 防火墙：只放 22 / 80 / 443；5432 / 6379 / 8080 一律不对外放
sudo ufw allow 22/tcp
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw enable
sudo ufw status numbered
# 若 Contabo 控制台另有防火墙/安全组，同样只放 22/80/443

# 6. 时区：应用默认 TZ=Asia/Shanghai（见 deploy/.env.example），
# 建议与业务方保持一致；若改 TZ，PostgreSQL 与 sub2api 要同步改
timedatectl
```

---

## 2. 工具链安装（Go 1.27.4 + Node 24 + pnpm 9） [未实机验证]

—— 命令写法已按官方安装方式核对，但未在 VPS 上跑过。

**不要用 `apt install golang`**：Ubuntu/Debian 仓库的 Go 版本低于 1.27.4，`go.mod` 会拒绝编译。用官方 tarball：

```bash
# Go 1.27.4（官方 tarball，用户级安装，不动系统包）
cd /tmp
curl -fsSL -o go1.27.4.linux-amd64.tar.gz https://go.dev/dl/go1.27.4.linux-amd64.tar.gz
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf go1.27.4.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' | sudo tee /etc/profile.d/go.sh
source /etc/profile.d/go.sh

# 验证（期望输出 go version go1.27.4 linux/amd64）
go version
go env GOPROXY GOSUMDB # 默认 direct；国内网络不佳时再考虑 goproxy.cn
```

```bash
# Node.js 24（NodeSource 官方源；或用 nvm 装 24，二选一）
curl -fsSL https://deb.nodesource.com/setup_24.x | sudo -E bash -
sudo apt install -y nodejs
node --version # 期望 v24.x
npm --version

# pnpm 9（与 Dockerfile 一致：corepack 方式优先）
corepack enable
corepack prepare pnpm@9 --activate
pnpm --version # 期望 9.x
# 若 corepack 不可用，改用：npm install -g pnpm@9
```

```bash
# 构建依赖
sudo apt install -y git ca-certificates tzdata build-essential curl wget
```

---

## 3. PostgreSQL + Redis 安装与配置

本 runbook 采用 **宿主机直接安装**（与 `deploy/sub2api.service` 的 `After=postgresql.service redis.service` 对应）。若改走 Docker Compose，见 §3.4。

### 3.1 PostgreSQL 18（宿主机安装） [未实机验证]

```bash
# 用 PostgreSQL 官方 APT 源（Ubuntu 24.04 自带源版本可能低于 18，按官方源装）
sudo apt install -y postgresql-common ca-certificates
sudo /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh # 按提示选 yes
sudo apt update
sudo apt install -y postgresql-18

# 启动并设开机自启
sudo systemctl enable --now postgresql
sudo systemctl status postgresql --no-pager

# 建库建用户（密码用占位符，真实值部署时现生成，见 M4-preflight-checklist）
sudo -u postgres psql -c "CREATE USER <POSTGRES_USER> WITH PASSWORD '<POSTGRES_PASSWORD>';"
sudo -u postgres psql -c "CREATE DATABASE <POSTGRES_DB> OWNER <POSTGRES_USER>;"
sudo -u postgres psql -c "ALTER DATABASE <POSTGRES_DB> OWNER TO <POSTGRES_USER>;"
```

**性能参数**（`deploy/.env.example` 给出的 8G 内存档，已核对源码；写入 `/etc/postgresql/18/main/postgresql.conf` 后 `systemctl reload postgresql`）：

| 参数 | 8G 档取值 | 说明 |
|---|---|---|
| `max_connections` | 1024 | Compose 模板值；sub2api 自身 `DATABASE_MAX_OPEN_CONNS` 默认 256 |
| `shared_buffers` | 1GB | [已核对源码/文档] |
| `effective_cache_size` | 4GB | [已核对源码/文档] |
| `maintenance_work_mem` | 128MB | [已核对源码/文档] |

**安全要点**：`pg_hba.conf` 只允许本地连接（`host ... 127.0.0.1/32 scram-sha-256`），不要放 `0.0.0.0/0`；5432 不进防火墙放行列表。

### 3.2 Redis 8（宿主机安装） [未实机验证]

```bash
sudo apt install -y redis-server
# Ubuntu 24.04 自带 Redis 版本以 apt 实际提供为准；若低于 7，
# 改用 Docker 跑 redis:8-alpine（见 §3.4），不要降级凑合
redis-server --version

# 配置 /etc/redis/redis.conf（与 deploy/docker-compose.yml 的启动参数对齐）
# bind 127.0.0.1::1
# protected-mode yes
# port 6379
# requirepass <REDIS_PASSWORD>
# appendonly yes
# appendfsync everysec
# save 60 1
# maxclients 50000
sudo systemctl enable --now redis-server
redis-cli -a '<REDIS_PASSWORD>' ping # 期望 PONG
```

**安全要点**：只绑 `127.0.0.1`，设 `requirepass`，6379 不进防火墙；AOF 开启（`appendonly yes`）是任务绑定（Runway `runway:<task_id>`，24 小时）不丢的关键。

### 3.3 连通性验证

```bash
# PostgreSQL
PGPASSWORD='<POSTGRES_PASSWORD>' psql -h 127.0.0.1 -U <POSTGRES_USER> -d <POSTGRES_DB> -c 'SELECT version();'
# Redis
redis-cli -a '<REDIS_PASSWORD>' info server | grep redis_version
```

### 3.4 备选：Docker Compose 一键栈 [已核对源码，未实机验证]

若宿主机安装遇阻，可改用官方 Compose 栈（`deploy/docker-compose.yml` + `deploy/.env.example`），它自带 `postgres:18-alpine` 与 `redis:8-alpine`，并有健康检查与 `depends_on: service_healthy`：

```bash
mkdir -p ~/sub2api-deploy && cd ~/sub2api-deploy
cp ~/workspace/runway-sub2api/sub2api-fork/deploy/docker-compose.yml.
cp ~/workspace/runway-sub2api/sub2api-fork/deploy/.env.example.env
chmod 600.env
# 编辑.env：填 POSTGRES_PASSWORD、REDIS_PASSWORD、ADMIN_EMAIL、
# ADMIN_PASSWORD、JWT_SECRET、TOTP_ENCRYPTION_KEY（用 openssl rand -hex 32 生成）
docker compose up -d
docker compose logs -f sub2api
```

注意：Compose 默认用官方镜像 `weishaw/sub2api:latest`，**不是 fork**。用 fork 部署时须先自建镜像（`docker build` 用仓库根 `Dockerfile`），再把 `docker-compose.yml` 里 `image:` 改成本地镜像名。

---

## 4. Fork 构建命令 [已核对源码/文档，未实机验证]

—— 命令逐字取自 README 源码编译节、根 Makefile、后端 Makefile 与 Dockerfile。

```bash
# 1. 拉 fork（只读副本在本地，VPS 上重新 clone 自己的 fork 仓库）
# 不要直接在 VPS 上 clone 上游 Wei-Shaw/sub2api——那是没有 Runway 改动的原版
git clone <FORK_REPO_URL> sub2api-fork
cd sub2api-fork
git rev-parse HEAD # 核对与本地副本一致：eb413d9（M2 完成后会是新 commit，以 M2 交付为准）

# 2. 构建前端（产物进 backend/internal/web/dist/）
cd frontend
pnpm install --frozen-lockfile
pnpm run build
# 构建脚本实际是：check:i18n && vue-tsc -b && vite build
ls../backend/internal/web/dist/index.html # 确认产物存在

# 3. 构建后端（必须带 -tags embed，否则前端 UI 不会被编进二进制）
cd../backend
VERSION="$(./scripts/resolve-version.sh)"
CGO_ENABLED=0 go build \
-tags embed \
-ldflags="-s -w -X main.Version=${VERSION}" \
-trimpath \
-o sub2api./cmd/server
./sub2api --help # 若无 --help，至少确认./sub2api 能启动并监听（见 §5 验证）

# 4. 单元测试（M2 门禁，部署前必须已通过）
go test ./...
```

**禁止事项**：构建全程不要改 fork 代码；构建产物 `sub2api` 二进制不要提交进仓库；`go.sum` 不要手改。

---

## 5. 配置与 systemd 服务

### 5.1 配置文件 [已核对源码]

复制模板后编辑（模板：`deploy/config.example.yaml`，关键段已在 README 源码编译节列出）：

```bash
sudo mkdir -p /opt/sub2api
sudo cp <构建产物 sub2api> /opt/sub2api/sub2api
sudo cp deploy/config.example.yaml /opt/sub2api/config.yaml
sudo chown -R sub2api:sub2api /opt/sub2api
sudo chmod 600 /opt/sub2api/config.yaml
```

`config.yaml` 必填项（占位符，真实值部署时填）：

```yaml
server:
host: "0.0.0.0"
port: 8080
mode: "release"
database:
host: "127.0.0.1"
port: 5432
user: "<POSTGRES_USER>"
password: "<POSTGRES_PASSWORD>"
dbname: "<POSTGRES_DB>"
redis:
host: "127.0.0.1"
port: 6379
username: ""
password: "<REDIS_PASSWORD>"
jwt:
secret: "<JWT_SECRET>"
expire_hour: 24
```

或用环境变量注入（与 Compose 的变量名一致）：`DATABASE_HOST`、`DATABASE_PASSWORD`、`REDIS_PASSWORD`、`JWT_SECRET`、`ADMIN_EMAIL`、`ADMIN_PASSWORD`、`AUTO_SETUP=true`（首次自动建管理员账号）。**JWT_SECRET 与 TOTP_ENCRYPTION_KEY 必须固定**，否则重启后登录会话 / 2FA 全部失效（Compose 文件内有明确警告）。

### 5.2 systemd 服务示例 [已核对源码，未实机验证]

以仓库 `deploy/sub2api.service` 为底本，补上数据库/Redis 环境变量（原文件只给了 `GIN_MODE`/`SERVER_HOST`/`SERVER_PORT` 三项，不够用）：

```ini
[Unit]
Description=Sub2API - AI API Gateway Platform (Runway fork)
Documentation=https://github.com/Wei-Shaw/sub2api
After=network.target postgresql.service redis-server.service
Wants=postgresql.service redis-server.service

[Service]
Type=simple
User=sub2api
Group=sub2api
WorkingDirectory=/opt/sub2api
ExecStart=/opt/sub2api/sub2api
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
SyslogIdentifier=sub2api

# Security hardening（照抄仓库模板）
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/opt/sub2api

# Server configuration
Environment=GIN_MODE=release
Environment=SERVER_HOST=0.0.0.0
Environment=SERVER_PORT=8080

# Database / Redis / secrets（真实值用 EnvironmentFile 更稳妥，见下）
Environment=DATABASE_HOST=127.0.0.1
Environment=DATABASE_PORT=5432
Environment=DATABASE_USER=<POSTGRES_USER>
Environment=DATABASE_DBNAME=<POSTGRES_DB>
Environment=REDIS_HOST=127.0.0.1
Environment=REDIS_PORT=6379
Environment=REDIS_DB=0

[Install]
WantedBy=multi-user.target
```

**推荐做法**：密码类变量不要写进 unit 文件，改用 `EnvironmentFile=/etc/sub2api/sub2api.env`（`chmod 600`，属主 `sub2api`），unit 里只加一行 `EnvironmentFile=/etc/sub2api/sub2api.env`。`sub2api.env` 内容：

```bash
DATABASE_PASSWORD=<POSTGRES_PASSWORD>
REDIS_PASSWORD=<REDIS_PASSWORD>
JWT_SECRET=<JWT_SECRET>
TOTP_ENCRYPTION_KEY=<TOTP_ENCRYPTION_KEY>
ADMIN_EMAIL=<ADMIN_EMAIL>
ADMIN_PASSWORD=<ADMIN_PASSWORD>
AUTO_SETUP=true
```

```bash
# 生效
sudo cp deploy/sub2api.service /etc/systemd/system/sub2api.service
sudo systemctl daemon-reload
sudo systemctl enable --now sub2api
sudo systemctl status sub2api --no-pager
sudo journalctl -u sub2api -f # 看启动日志，确认无数据库/Redis 连接报错
```

### 5.3 启动后验证 [未实机验证]

```bash
curl -s http://127.0.0.1:8080/health # 期望 200
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/ # 前端页面 200
# 浏览器打开 http://<VPS_IP>:8080（临时验证用），用 ADMIN_EMAIL 登录管理后台
# 确认：Runway 平台已出现在平台列表；Gen-4.5 / Gen-4 Turbo 模型映射存在（M2 交付物）
# 验证通过后立即关掉 8080 的公网直访，只走 Nginx 443（见 §6）
```

---

## 6. Nginx 反代配置示例 [已核对源码/文档，未实机验证]

—— 基线取自 `deploy/EDGE_SECURITY.md` 的 Nginx baseline 与 README 的反代说明。

### 6.1 安装与证书

```bash
sudo apt install -y nginx certbot python3-certbot-nginx
sudo systemctl enable --now nginx
# 域名已解析到 VPS IP 后再签证书（域名见 M4-preflight-checklist）
sudo certbot --nginx -d <DOMAIN>
```

### 6.2 关键要求（缺一不可）

- **`underscores_in_headers on;` 必须写在 `http` 块**（README 原话）：Nginx 默认丢弃含下划线的请求头（如 `session_id`），会破坏多账号粘性会话路由。
- **流式响应不能被缓冲/压缩**：`proxy_buffering off;`，gzip 类型表里**不要**出现 `text/event-stream`，不要用 `gzip_types *`。
- **长超时**：视频任务轮询是长连接，`proxy_read_timeout 1800s;`（30 分钟）。
- **大请求体**：`client_max_body_size 256m;`（与 `GATEWAY_MAX_BODY_SIZE` 默认 256MB 对齐；图生视频首帧上传需要）。
- **可信代理**：`server.trusted_proxies` 只填 `127.0.0.1/32` 与 `::1/128`（本机 Nginx 直连场景）；不要信任上游传来的 `X-Forwarded-For` 原值。

### 6.3 配置示例 `/etc/nginx/sites-available/sub2api`

```nginx
# http 块（/etc/nginx/nginx.conf 内）必须加：
# underscores_in_headers on;
# limit_conn_zone $binary_remote_addr zone=sub2api_conn:20m;
# limit_req_zone $binary_remote_addr zone=sub2api_auth:20m rate=5r/s;
# limit_req_zone $binary_remote_addr zone=sub2api_api:40m rate=30r/s;

map $http_upgrade $connection_upgrade {
default upgrade;
'' close;
}

server {
listen 80;
server_name <DOMAIN>;
return 301 https://$host$request_uri; # 全站强制 HTTPS
}

server {
listen 443 ssl http2;
server_name <DOMAIN>;

ssl_certificate /etc/letsencrypt/live/<DOMAIN>/fullchain.pem;
ssl_certificate_key /etc/letsencrypt/live/<DOMAIN>/privkey.pem;

client_header_timeout 10s;
client_max_body_size 256m;
large_client_header_buffers 4 16k;
limit_conn sub2api_conn 40;

# 流式响应不走 gzip（SSE 会被缓冲到结束）
gzip on;
gzip_types text/plain text/css application/json application/javascript application/xml image/svg+xml;

location ~ ^/(auth|api/auth)/ {
limit_req zone=sub2api_auth burst=10 nodelay;
proxy_pass http://127.0.0.1:8080;
proxy_http_version 1.1;
proxy_set_header Host $host;
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-For $remote_addr;
proxy_set_header X-Forwarded-Proto $scheme;
}

location / {
limit_req zone=sub2api_api burst=60 nodelay;
proxy_http_version 1.1;
proxy_set_header Host $host;
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-For $remote_addr;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_set_header Upgrade $http_upgrade;
proxy_set_header Connection $connection_upgrade;
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 1800s;
proxy_send_timeout 1800s;
proxy_pass http://127.0.0.1:8080;
}
}
```

```bash
sudo ln -s /etc/nginx/sites-available/sub2api /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
curl -s -o /dev/null -w '%{http_code}\n' https://<DOMAIN>/health # 期望 200
```

---

## 7. 备份与回滚

### 7.1 备份（PostgreSQL + Redis） [未实机验证]

```bash
# PostgreSQL 每日逻辑备份（pg_dump 在官方 Docker 镜像内自带；宿主机安装则用系统 pg_dump）
sudo -u postgres pg_dump -U <POSTGRES_USER> -d <POSTGRES_DB> -F c \
-f /var/backups/sub2api/pg-$(date +%F).dump
# 保留 7 天滚动
find /var/backups/sub2api -name 'pg-*.dump' -mtime +7 -delete

# Redis：AOF 已开（appendonly yes），再加每日 RDB 快照
redis-cli -a '<REDIS_PASSWORD>' BGSAVE
# 备份 /var/lib/redis/dump.rdb 与 appendonlydir/ 到异地（scp 到本地或对象存储）
# 注意：Redis 里有 Runway 任务绑定（runway:<task_id>，24 小时），
# 丢 Redis 不丢账（账在 PG），但进行中的视频任务会查不到，需重建

# 应用配置与二进制
cp -a /opt/sub2api/config.yaml /var/backups/sub2api/config-$(date +%F).yaml
cp -a /opt/sub2api/sub2api /var/backups/sub2api/sub2api-$(git rev-parse --short HEAD)
```

建议用 cron 每天 03:00 跑备份脚本，备份文件异地至少一份；恢复演练至少做一次再算数。

### 7.2 回滚步骤

| 场景 | 回滚操作 |
|---|---|
| 新版二进制启动失败 | `systemctl stop sub2api`，把 `/var/backups/sub2api/sub2api-<旧commit>` 拷回 `/opt/sub2api/sub2api`，`systemctl start sub2api`，`curl /health` 验证 |
| 新版能启动但 Runway 任务异常 | 先停 Runway 平台调度（管理后台禁用 Runway 账号），再按上一行回滚二进制；不要删 Redis 任务键 |
| 数据库迁移出错 | sub2api 首次启动会自动建表/迁移；**升级前必须先做 §7.1 的 pg_dump**，回滚时 `pg_restore` 到备份点，再用旧二进制启动 |
| 配置改错 | 用 `/var/backups/sub2api/config-<日期>.yaml` 覆盖，`systemctl restart sub2api` |
| Nginx 改错 | `nginx -t` 不通过时不要 reload；用上一版 sites-available 文件恢复 |

**回滚红线**：任何回滚都不删除 PostgreSQL 数据、不清空 Redis（除非明确知道任务绑定已过期）；Runway session cookie 只存在账号凭据里，回滚不影响它，但不要把它写进任何备份说明以外的文件。

---

## 8. 监控与告警要点 [未实机验证]

—— 指标与命令均来自源码里的健康检查与 Compose 配置，告警阈值是建议值，未经生产验证。

| 检查项 | 方法 / 阈值 | 频率 |
|---|---|---|
| 应用存活 | `curl -f http://127.0.0.1:8080/health`，非 200 即告警 | 每 1 分钟 |
| systemd 状态 | `systemctl is-active sub2api postgresql redis-server` | 每 1 分钟 |
| 磁盘 | `/` 使用率 > 80% 告警；PG 与备份目录单独看 | 每 5 分钟 |
| 内存 | 可用内存 < 1G 告警（8G 机，PG 1G shared_buffers + 应用） | 每 5 分钟 |
| PG 连接数 | `SELECT count(*) FROM pg_stat_activity;` > 800 告警 | 每 5 分钟 |
| Redis 内存与命中 | `redis-cli info memory`、`info stats`（keyspace_hits） | 每 5 分钟 |
| Runway 任务积压 | Redis 中 `runway:*` 键数量异常增长、或 succeeded 长时间无新增 | 每 5 分钟 |
| 证书过期 | `certbot certificates`，< 15 天告警（certbot 会自动续，仍要盯） | 每日 |
| 日志错误 | `journalctl -u sub2api --since "1 hour ago" \| grep -i error` | 每小时 |
| 6,906 credits 到期 | **2027-01-04 到期**，与部署无关但要盯：网关搭好前先用网站/MCP 花一部分 | 每周人工核对 |

简易实现：先用 cron + curl 脚本做存活与磁盘告警（失败发邮件/消息）；量上来后再接 Prometheus + Grafana（不在本次部署范围内）。

---

## 9. 常见故障排查

| 现象 | 可能原因 | 排查命令 / 处理 |
|---|---|---|
| `curl /health` 不通 | 服务未启动 / 端口被占 / 防火墙 | `systemctl status sub2api`；`journalctl -u sub2api -n 100`；`ss -tlnp \| grep 8080` |
| 启动报数据库连接失败 | PG 未起 / 密码错 / `pg_hba.conf` 拒绝 | `systemctl status postgresql`；`psql -h 127.0.0.1 -U <POSTGRES_USER> -d <POSTGRES_DB>` 手动连；看 `pg_hba.conf` |
| 启动报 Redis 连接失败 | Redis 未起 / `requirepass` 不一致 | `redis-cli -a '<REDIS_PASSWORD>' ping`；核对 `config.yaml` 与 `redis.conf` 的密码是否同一份 |
| 前端页面空白 / 404 | 构建时漏了 `-tags embed` | 重新按 §4 构建（必须带 `-tags embed`），确认 `backend/internal/web/dist/index.html` 存在 |
| 登录后会话一重启就失效 | `JWT_SECRET` 未固定，每次随机生成 | 在 `sub2api.env` 里固定 `JWT_SECRET`（`openssl rand -hex 32` 生成），重启 |
| 2FA 失效 | `TOTP_ENCRYPTION_KEY` 未固定 | 同上，固定 `TOTP_ENCRYPTION_KEY` |
| Codex 多账号粘性会话失效 | Nginx 丢了下划线请求头 | 检查 `nginx.conf` 的 `http` 块有无 `underscores_in_headers on;`，`nginx -t && reload` |
| 流式输出卡住 / 到结束才一次性返回 | Nginx 缓冲或 gzip 了 SSE | 检查 `proxy_buffering off;` 与 gzip 类型表（不能含 `text/event-stream`，不能用 `*`） |
| 视频任务长时间无响应 | 上游 Runway 慢 / 超时 | 先看 `proxy_read_timeout` 是否 1800s；再查应用日志与 Redis `runway:*` 任务键状态；不要无脑重启 |
| 磁盘突然满 | PG 日志 / 备份堆积 / 视频下载缓存 | `du -sh /var/lib/postgresql/* /var/backups/* /opt/sub2api/data/*`；清旧备份与日志 |
| 升级后旧数据查不到 | PGDATA 挂错卷（Docker 部署时） | Compose 模板已显式设 `PGDATA=/var/lib/postgresql/data`；宿主机部署不涉及此项 |

---

## 10. 部署顺序总览（执行时按此顺序打勾）

1. ☐ M2、M3 已完成（代码与联调有交付为准）
2. ☐ §1 开服检查（系统、防火墙、用户）
3. ☐ §2 工具链（Go 1.27.4、Node 24、pnpm 9，逐项 `go version` / `node --version` / `pnpm --version` 验证）
4. ☐ §3 PG + Redis 安装、调参与连通性验证
5. ☐ §4 fork 构建（前端 + 后端 `-tags embed`）与 `go test ./...`
6. ☐ §5 配置 + systemd 启动 + `/health` 验证
7. ☐ §6 Nginx + HTTPS + `underscores_in_headers` 验证
8. ☐ §7 备份脚本与一次恢复演练
9. ☐ §8 监控脚本上线
10. ☐ 管理后台登录，确认 Runway 平台、模型映射、计费族（Gen-4.5 12 credits/秒、Gen-4 Turbo 5 credits/秒）均已就位
11. ☐ 走一次完整流程：创建 → 轮询 → 下载（M3 已联调过的流程在生产环境复测一次）

---

*本文件由工部（部署）按 M4 任务产出；全部结论来自 fork commit `eb413d9` 的源码与文档核对，未在真实服务器上执行。首次部署时请按 M4-preflight-checklist.md 逐项确认后再动手。*
