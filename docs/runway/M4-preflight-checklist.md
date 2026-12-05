# M4 部署前检查表（Preflight Checklist）

> **用途**：在 Contabo VPS 上执行 M4 部署 runbook 之前，逐项确认。全部打勾才能动手；任何一项为「否」，先解决再部署。
>
> 对应 runbook：`~/workspace/runway-sub2api/M4-deploy-runbook.md`
> fork：`~/workspace/runway-sub2api/sub2api-fork`，commit `eb413d9`（M2 完成后以新 commit 为准）

---

## A. 前置里程碑

| # | 检查项 | 状态 |
|---|---|---|
| A1 | M0 抓包 PoC 已通过（Runway 内部接口可用 session cookie 复现） | ☐ 是 / ☐ 否 |
| A2 | M1 独立网关已跑通（文生、图生各一次，credits 能花出去） | ☐ 是 / ☐ 否 |
| A3 | M2 fork 改源码完成，`go test ./...` 通过，commit 已记录：________ | ☐ 是 / ☐ 否 |
| A4 | M3 联调通过（经 sub2api 下游 Key：创建 → 轮询 → 下载，计费与任务隔离核对无误） | ☐ 是 / ☐ 否 |
| A5 | 陛下已点头执行 M4 部署（花钱买服务器须请旨） | ☐ 是 / ☐ 否 |

**A1–A5 任一为「否」→ 停止，不要部署。**

---

## B. 服务器与域名

| # | 检查项 | 状态 |
|---|---|---|
| B1 | Contabo 新购 Cloud VPS 4（4核 / 8G / 100GB），美国西雅图优先 | ☐ 是 / ☐ 否 |
| B2 | 系统为 Ubuntu 24.04 LTS（或 Debian 12），架构 x86_64 | ☐ 是 / ☐ 否 |
| B3 | 已用 root/初始账号 SSH 登录，`free -h` / `df -h /` / `nproc` 与选型相符 | ☐ 是 / ☐ 否 |
| B4 | 部署用户 `sub2api` 已创建，不再长期用 root 跑应用 | ☐ 是 / ☐ 否 |
| B5 | 域名已注册并解析到 VPS 公网 IP：域名 ________，`dig +short <DOMAIN>` 返回 VPS IP | ☐ 是 / ☐ 否 |
| B6 | 证书签发前置条件满足（域名解析已生效，80 端口可达） | ☐ 是 / ☐ 否 |

---

## C. 端口放行

| # | 检查项 | 状态 |
|---|---|---|
| C1 | 防火墙（ufw / Contabo 安全组）已放行：22 / 80 / 443 | ☐ 是 / ☐ 否 |
| C2 | **5432（PostgreSQL）未对外放行**，仅本机可连 | ☐ 是 / ☐ 否 |
| C3 | **6379（Redis）未对外放行**，仅本机可连 | ☐ 是 / ☐ 否 |
| C4 | **8080（sub2api）不直接对外放行**，只走 Nginx 443 反代（临时验证后即关闭） | ☐ 是 / ☐ 否 |

---

## D. 凭据占位符（只填占位符名，不在此表写真实值）

> 真实密码/密钥部署时现生成（`openssl rand -hex 32`），只写进 VPS 上的 `/etc/sub2api/sub2api.env`（`chmod 600`）与 `.env`，**绝不写进本表、聊天记录或仓库**。

| # | 凭据 | 生成方式 | 状态 |
|---|---|---|---|
| D1 | `<POSTGRES_PASSWORD>`：PostgreSQL 用户 `<POSTGRES_USER>` 的密码 | 部署时现生成 | ☐ 已备好 / ☐ 待生成 |
| D2 | `<REDIS_PASSWORD>`：Redis `requirepass` | 部署时现生成 | ☐ 已备好 / ☐ 待生成 |
| D3 | `<JWT_SECRET>`：JWT 签名密钥（必须固定，否则重启后会话失效） | `openssl rand -hex 32` | ☐ 已备好 / ☐ 待生成 |
| D4 | `<TOTP_ENCRYPTION_KEY>`：2FA 加密密钥（必须固定，否则 2FA 失效） | `openssl rand -hex 32` | ☐ 已备好 / ☐ 待生成 |
| D5 | `<ADMIN_EMAIL>` / `<ADMIN_PASSWORD>`：管理员账号 | 部署时现生成 | ☐ 已备好 / ☐ 待生成 |
| D6 | Runway 账号凭据（`access_token`、`workspace_id`、`team_id`）已确认可用且未过期 | M0/M1 交付物 | ☐ 是 / ☐ 否 |
| D7 | 确认本表与 runbook 中**没有任何真实密码、cookie、API Key、token** | 人工复核 | ☐ 是 / ☐ 否 |

---

## E. 备份

| # | 检查项 | 状态 |
|---|---|---|
| E1 | PostgreSQL 备份脚本已就绪（`pg_dump -F c`，每日，保留 7 天） | ☐ 是 / ☐ 否 |
| E2 | Redis 已开 AOF（`appendonly yes` + `appendfsync everysec`），并有每日 RDB 快照计划 | ☐ 是 / ☐ 否 |
| E3 | 备份目录 `/var/backups/sub2api` 已创建，异地（本地或对象存储）至少一份 | ☐ 是 / ☐ 否 |
| E4 | **升级/迁移前必须先做一次完整 pg_dump**，已写入执行流程 | ☐ 是 / ☐ 否 |
| E5 | 恢复演练计划已定（至少做一次 `pg_restore` + 旧二进制启动验证） | ☐ 是 / ☐ 否 |

---

## F. 回滚

| # | 检查项 | 状态 |
|---|---|---|
| F1 | 上一版二进制备份位置已定：`/var/backups/sub2api/sub2api-<旧commit>` | ☐ 是 / ☐ 否 |
| F2 | 上一版 `config.yaml` 备份位置已定：`/var/backups/sub2api/config-<日期>.yaml` | ☐ 是 / ☐ 否 |
| F3 | 回滚步骤已读过（runbook §7.2），回滚不删 PG 数据、不清空 Redis | ☐ 是 / ☐ 否 |
| F4 | Runway 平台可在管理后台一键禁用（异常时先停调度再回滚） | ☐ 是 / ☐ 否 |

---

## G. 部署执行确认（部署当天逐项打勾）

| # | 检查项 | 状态 |
|---|---|---|
| G1 | Go 1.27.4 已装：`go version` 输出 `go version go1.27.4 linux/amd64` | ☐ 是 / ☐ 否 |
| G2 | Node 24 + pnpm 9 已装：`node --version` 为 v24.x，`pnpm --version` 为 9.x | ☐ 是 / ☐ 否 |
| G3 | PostgreSQL 18 与 Redis 8 已起，`psql` 与 `redis-cli ping`（PONG）均通过 | ☐ 是 / ☐ 否 |
| G4 | 前端构建产物存在：`backend/internal/web/dist/index.html` | ☐ 是 / ☐ 否 |
| G5 | 后端构建带 `-tags embed`（漏了前端 UI 打不开） | ☐ 是 / ☐ 否 |
| G6 | `systemctl status sub2api` 为 active，`curl http://127.0.0.1:8080/health` 返回 200 | ☐ 是 / ☐ 否 |
| G7 | Nginx 配置通过 `nginx -t`，`underscores_in_headers on;` 已在 `http` 块 | ☐ 是 / ☐ 否 |
| G8 | `https://<DOMAIN>/health` 返回 200，证书有效 | ☐ 是 / ☐ 否 |
| G9 | 管理后台可登录，Runway 平台、Gen-4.5 / Gen-4 Turbo 模型映射、计费族均就位 | ☐ 是 / ☐ 否 |
| G10 | 生产环境复测一次完整流程：创建 → 轮询 → 下载 | ☐ 是 / ☐ 否 |
| G11 | 监控脚本已上线（/health 存活、磁盘、证书过期） | ☐ 是 / ☐ 否 |

---

## H. 风险再确认

| # | 检查项 | 状态 |
|---|---|---|
| H1 | 已知悉：Runway 条款禁自动化访问，自建订阅反代有封号风险，Max 账号被封则 6,906 credits 与订阅俱失 | ☐ 已知悉 |
| H2 | 已知悉：6,906 credits **2027-01-04 到期**，网关搭好前先用网站/MCP 花一部分 | ☐ 已知悉 |
| H3 | 已知悉：本 runbook 与检查表**未实机验证**，首次执行须逐条核对输出 | ☐ 已知悉 |
| H4 | 本次部署不涉及：删改现有 Contabo EU 服务器上的任何项目 | ☐ 确认 |

---

*检查人：________　日期：________　全部打勾后方可执行部署。*
