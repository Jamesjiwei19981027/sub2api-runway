# Runway Seedance 接入 sub2api —— 完整实施指南（陛下自己动手版）

> 写给陛下本人，按这份做，不用再等臣派工。
> 全部结论都已实测，不是推测。凡是写“已实测”的，都有 HAR / curl / 一次真实生成为证；
> 写“未实测”的，不要当成已验证的账去用。
> **本文不含任何 token / 密码值。** token 只填进服务器的环境变量，不要写进任何文件、不要发给别人。

## 0. 一句话结论

网关已经能用新账号的订阅 credits 出片了（M3 一次成功）。
陛下服务器上已经部署了 sub2api，现在只差两步：
**① 把本文的代码弄到服务器上；② 按 §5 或 §6 二选一接线、跑通一次验证。**
最快的是 §5 独立网关（半小时级，不动已部署的 sub2api）；
最完整的是 §6 fork 嵌入（sub2api 原生形态，要重新构建、替换二进制）。

---

## 1. 已验证的事实（先对账，再动手）

| 项目 | 已实测的值 |
|---|---|
| 账号（新，唯一可用） | m18673454515_1@163.com，用户名 ghhfnfnt，工作区 bcbc · Personal · Max |
| team id | **74836771**（asTeamId 与 x-runway-workspace 一致） |
| 旧账号 | 564231853@qq.com（bfnf）已变 Free、0 credits，**作废，绝不再用**，旧 team id 74773480 与旧 token 绝不再用 |
| 套餐 | max-9.5k-monthly，每月总额 9,500 credits |
| 余额 | 2026-12-05 21:48 测试生成后 **6,086 credits**（测试前 6,236，扣 150） |
| credits 重置日 | **2027-01-05 07:50:33Z**（账单页 Jan 5 为准） |
| Bearer JWT | 有效期 30 天，本枚签发 2026-12-05 17:10，**2027-01-04 17:10 过期**，无刷新，过期只能人工重导 |
| 模型（唯一已验证） | **Seedance 2.5**，文生，5 秒、720p、16:9，**150 credits（30 credits/秒）** |
| M3 真实联调 | 2026-12-05 21:45–21:48 一次成功：创建 21:45:14 → succeeded 21:48:04（约 170 秒），成品 HEAD 200、video/mp4、约 2.4 MB，重复查询不重复扣费 |
| 鉴权 | `Authorization: Bearer <JWT>`，**无 Cookie**；JWT 的 `id` 即 team id，`aud: "app-session"` |

**不要再走的路（已证实走不通）：**
- sub2api 插件路走不通：宿主只处理 `openai.oauth.outbound_transport.v1`，声明其他能力不产生新路由，必须 fork 改源码。
- new-api 的 Runway 插件走 Dev API，网站订阅 credits 与 Dev credits 完全分开、永不互通，用不了这 6,086。
- useapi.net 能反代订阅，但陛下已明确不用。

---

## 2. 代码在哪（不用重写，照单搬）

全部代码都在臣的这台机器上，目录 `~/workspace/runway-sub2api/`：

### 2.1 独立网关（§5 用，全套，可独立运行）

```
runway-gateway/
  go.mod                    # module runway-gateway，Go 1.27.4
  cmd/server/main.go        # 入口：只读环境变量，见 §5.2
  internal/adapter/adapter.go   # Adapter 接口 + 计费口径
  internal/adapter/web.go       # ★ 真实 Seedance Adapter（434 行，核心）
  internal/adapter/web_test.go
  internal/handler/handler.go   # HTTP 层：/v1/text_to_video 等
  internal/handler/handler_test.go
  internal/store/store.go       # 任务绑定 + 首次 succeeded 才扣费
  internal/store/store_test.go
```

### 2.2 fork 嵌入（§6 用，基于 sub2api commit eb413d9）

`sub2api-fork/` 里相对上游改动的文件（`git status` 实核）：

新增文件（直接拷过去即可）：
```
backend/internal/handler/runway.go          # RunwayTasks 路由处理 + 计费 claim
backend/internal/service/runway.go          # 平台/账号/端点能力/计费/ForwardRunway
backend/internal/service/runway_billing.go  # 计费族
backend/internal/service/runway_web.go      # ★ 真实 WebRunwayAdapter（372 行）
backend/internal/service/runway_web_test.go
backend/internal/service/runway_test.go
backend/internal/service/runway_billing_test.go
```

改动过的文件（有 diff，必须合进去，不能只拷新增文件）：
```
backend/internal/domain/constants.go        # PlatformRunway = "runway"
backend/internal/domain/platforms.go        # platformList 加 Runway 一条
backend/internal/domain/platforms_test.go
backend/internal/handler/endpoint.go
backend/internal/handler/grok_media.go      # 复用 handleGrokMedia 调度链
backend/internal/server/routes/gateway.go   # 路由已注册，见 §6.4
backend/internal/service/account.go         # AccountTypeSession 判定
backend/internal/service/composite_platform_test.go
backend/internal/service/domain_constants.go
backend/internal/service/grok_media.go
backend/internal/service/openai_gateway_usage.go  # 去重键统一为 runway:<id>
backend/internal/service/video_billing.go   # 计费族 runway-seedance-2-5 等
backend/internal/service/video_billing_resolution.go
```

**怎么把代码弄到服务器（任选一种）：**
```bash
# 法子 A（推荐）：整目录打包传过去
cd ~/workspace/runway-sub2api
tar czf runway-code.tar.gz runway-gateway sub2api-fork M0-seedance-har-analysis.md M1-M3-progress.md NEW-ACCOUNT-STARTUP.md
scp runway-code.tar.gz <用户>@<服务器IP>:~/
# 服务器上：tar xzf runway-code.tar.gz

# 法子 B：只传 fork 的改动（在 fork 目录里）
cd ~/workspace/runway-sub2api/sub2api-fork
git diff > /tmp/runway.patch
git status --short   # 把 ?? 的新增文件也一起打包，patch 里没有它们
```

**先核对版本：** fork 基于 sub2api commit `eb413d9`（2026-12-04 主干）。
陛下服务器上已部署的 sub2api 如果是更新的版本，先 `git log --oneline -1` 对一下，
版本差太多时不要硬合，先把 `git diff` 逐文件看一遍有没有冲突，再动手。

---

## 3. 关键接口实核（Adapter 就是按这份写的，不要改口径）

Host：`https://api.runwayml.com`。鉴权：`Authorization: Bearer <JWT>`，无 Cookie。

### 3.1 请求头（每次请求都带这些，不要多带、不要少带）

```
Authorization: Bearer <JWT>
Origin: https://app.runwayml.com
Referer: https://app.runwayml.com/
User-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36
Accept: application/json
Content-Type: application/json   # 有 body 时
x-runway-workspace: 74836771
x-runway-source-application: web
x-runway-client-id: <一个 UUID，实例内复用，代码里现生成>
x-runway-vs-session-id: <一个 UUID，实例内复用，代码里现生成>
```

**不要带** `x-runway-source-application-version`：旧 buildHash 已过期，代码里已去掉。

### 3.2 创建任务（只建任务，不轮询）

```
1) POST /v1/sessions
   请求体：{"asTeamId": "74836771", "taskIds": []}
   响应：{"session": {"id": "<sessionId>"}}        ← 嵌套形态，先取这个，再回退平铺 id

2) POST /v1/sessions/{sessionId}/assetGroup
   请求体：无
   响应：{"assetGroup": {"id": "<assetGroupId>"}}  ← 同样先取嵌套，再回退 assetGroupId / id

3) POST /v1/tasks
   请求体：
   {
     "taskType": "seedance_2_5",
     "options": {
       "name": "Seedance 2_5 - <提示词>",
       "textPrompt": "<提示词>",
       "duration": 5,
       "aspectRatio": "16:9",
       "resolution": "720p",
       "generateAudio": true,
       "output_format": "mov",
       "exploreMode": false,
       "creationSource": "tool-mode",
       "assetGroupId": "<上一步的值>"
     },
     "asTeamId": "74836771",
     "sessionId": "<第 1 步的值>"
   }
   响应：{"task": {"id": "<taskId>", "status": "PENDING", "options": {...}, "artifacts": [], ...}}
```

**注意：** 真实上游响应全部是嵌套形态（`{"session":…}` / `{"assetGroup":…}` / `{"task":…}`）。
初版 mock 用的平铺形态是错的，按平铺写第一次真实创建就会取不到 id 而失败。
两处 Adapter 现在都是“先取嵌套、再回退平铺”，不要改回平铺。

### 3.3 轮询与成品

```
GET /v1/tasks/{taskId}?asTeamId=74836771
状态流转：PENDING → RUNNING → SUCCEEDED（约 165–170 秒）
         失败是 FAILED，取消是 CANCELED（网站是单 L，注意不是 CANCELLED）
成功后：{"task": {"status": "SUCCEEDED", "artifacts": [{"url": "<成品 URL>", ...}]}}
成品：artifacts[0].url，mp4，带 _jwt 短期签名参数，须现取现用、不可硬编码；
      元数据实测：1280×720、5 秒、hasAudio true、codec h264。
```

### 3.4 余额与计价

```
GET /v1/profile/features?asTeamId=74836771
余额 = features.permitted.numPlanCredits - features.used.numPlanCredits
实测：9500 - 3264 = 6236（测试生成后 6086）

POST /v1/billing/estimate_feature_cost_credits
请求体：{"feature": "seedance_2_5", "count": 1, "asTeamId": "74836771",
         "taskOptions": {"duration": 5, "resolution": "720p",
                         "aspectRatio": "16:9", "generateAudio": true}}
响应：{"cost": 150, "unit": "credit", ...}
```

| 模型 / 分辨率 | 费率 | 状态 |
|---|---|---|
| Seedance 2.5、720p | **30 credits/秒**（5 秒 = 150） | 已实测 |
| Seedance 2.5、1080p | 68 credits/秒（10 秒 = 680） | 仅网站 UI 报价，**未实测** |
| Gen-4.5 / Gen-4 | 12 credits/秒 | 未实核，Adapter 会拒绝 |
| Gen-4 Turbo | 5 credits/秒 | 未实核，Adapter 会拒绝 |

### 3.5 合规节流（两处 Adapter 同规，照抄不要放宽）

- 同一实例并发 ≤1（全方法共用一把锁）；两次创建间隔 ≥30 秒（CreateTask 内按需等待）；
- 任何错误 **0 次重试**，尤其 401/403 立即返回；HTTP 超时 30 秒；
- 轮询间隔 ≥15 秒（网站自己是 1.3 秒一次，网关照抄会放大风控面）；
- 错误信息只含状态码与方法路径，**绝不回显 token 与上游响应体**；
- 图生（image_to_video）与删除：M0 未确认结构，Adapter 明确返回“不支持”，不要猜字段去试。

---

## 4. 凭据怎么放（只走环境变量 / 账号凭据，不进文件）

| 凭据 | 值 / 来源 | 放哪 |
|---|---|---|
| Bearer JWT（新账号） | 陛下从浏览器 DevTools 里导出的那枚，签发 2026-12-05 17:10，**2027-01-04 17:10 过期** | 独立网关：环境变量 `RUNWAY_ACCESS_TOKEN`；fork：账号凭据键 `access_token` |
| team id | **74836771** | 独立网关：`RUNWAY_TEAM_ID`；fork：账号凭据键 `team_id`（另有 `workspace_id` 兜底） |
| 网关自发 Key | 陛下自己定一个，下游调用时用 | 独立网关：`RUNWAY_GATEWAY_API_KEY` |

**红线：** token 不要写进任何代码、文档、日志、git 提交、备份说明；不要用旧账号的 token；
token 过期（2027-01-04）后只能人工重导——在已登录页按 F12 → Network → 点一条
api.runwayml.com 请求 → Request Headers 里的 Authorization，复制新值重填环境变量/账号凭据，
再重启服务。不要等到 credits 重置日（2027-01-05）才发现 token 已过期一天。

---

## 5. 路 A：独立网关（推荐先跑通，不动已部署的 sub2api）

### 5.1 服务器上构建

```bash
cd ~/runway-gateway
go version        # 期望 go 1.27.4；低版本会拒绝编译，不要用 apt 的旧 Go
go vet ./...
go test ./... -count=1   # 期望 12 个测试全过，退出码 0
go build ./...           # 退出码 0 即通过
```

### 5.2 启动（systemd 示例，token 只在 EnvironmentFile 里）

```bash
# /etc/runway-gateway/gateway.env（chmod 600，属主为运行用户）
RUNWAY_ADAPTER=web
RUNWAY_TEAM_ID=74836771
RUNWAY_ACCESS_TOKEN=<新账号 Bearer JWT>
RUNWAY_GATEWAY_API_KEY=<陛下自己定的网关 Key>
RUNWAY_GATEWAY_ADDR=127.0.0.1:8081
```

```bash
# /etc/systemd/system/runway-gateway.service
[Unit]
Description=Runway Seedance Gateway
After=network.target
[Service]
Type=simple
WorkingDirectory=/opt/runway-gateway
ExecStart=/opt/runway-gateway/runway-gateway
EnvironmentFile=/etc/runway-gateway/gateway.env
Restart=always
RestartSec=5
[Install]
WantedBy=multi-user.target
```

```bash
# 构建出二进制再放过去（不要在服务器上 go run 跑生产）
cd ~/runway-gateway && go build -o runway-gateway ./cmd/server
sudo mkdir -p /opt/runway-gateway && sudo cp runway-gateway /opt/runway-gateway/
sudo systemctl daemon-reload && sudo systemctl enable --now runway-gateway
curl localhost:8081/health   # 期望 {"status":"ok",...}
```

入口逻辑在 `cmd/server/main.go`：`RUNWAY_ADAPTER=web` 才用真实 Adapter；
`fake` 是测试用，`unverified` 是占位（任何调用都明确失败），不要用错。

### 5.3 验证（按顺序，每一步都先看输出再往下走）

```bash
# 1. 只查余额，不花 credits（期望 6086，之后再生成会变）
curl localhost:8081/v1/credits -H "Authorization: Bearer <网关 Key>"
# {"credits": 6086}

# 2. 创建一次最小生成（150 credits，只跑一次验证，不要批量）
curl -X POST localhost:8081/v1/text_to_video \
  -H "Authorization: Bearer <网关 Key>" -H "Content-Type: application/json" \
  -d '{"model":"seedance-2-5","prompt_text":"海浪轻轻拍打沙滩","duration":5,"ratio":"16:9","resolution":"720p"}'
# 返回 {"id": "<taskId>", "status": "queued", ...}

# 3. 每隔 ≥15 秒查一次（不要 1 秒一次），直到 succeeded，约 3 分钟
curl localhost:8081/v1/tasks/<taskId> -H "Authorization: Bearer <网关 Key>"
# 首次 succeeded 时返回 credits_charged: 150 和 video_url；重复查 credits_charged: 0

# 4. 再查余额，应为 6086 - 150 = 5936
curl localhost:8081/v1/credits -H "Authorization: Bearer <网关 Key>"
```

对外接口（`internal/handler/handler.go`）：
`POST /v1/text_to_video`、`POST /v1/image_to_video`（图生目前 Adapter 明确拒绝）、
`GET /v1/tasks/:id`、`DELETE /v1/tasks/:id`（明确拒绝，未确认删除端点）、
`GET /v1/credits`、`GET /health`。
任务只属于创建它的下游 Key（存的是 Key 的哈希），他人查询返回 404，不开放任务列表。

### 5.4 挂到 Nginx 后面（与 sub2api 同机时）

独立网关只监听 `127.0.0.1:8081`，不要直接放公网。Nginx 上加一个 location
反代到 `127.0.0.1:8081` 即可，复用 sub2api 那套 HTTPS 证书与域名；
下游（new-api 或其他客户端）把 Runway 的 Base URL 指到这个反代地址，
模型填 `seedance-2-5`，Key 填陛下定的网关 Key。

---

## 6. 路 B：fork 嵌入 sub2api（完整形态，替换已部署的二进制）

### 6.1 先在服务器上构建 fork

```bash
cd ~/sub2api-fork
git rev-parse HEAD   # 先核对与本地副本一致：eb413d9（M2 完成后会是新 commit，以实际为准）
cd frontend && pnpm install --frozen-lockfile && pnpm run build
ls ../backend/internal/web/dist/index.html   # 确认前端产物存在
cd ../backend
go test ./internal/service/ -run 'TestRunway|TestWebRunway'   # 期望退出码 0
go test ./internal/handler/ -run 'TestRunway|TestGrokMedia|TestPrepareRunway'
go test ./internal/service/ -count=1   # 全量约 183 秒，期望 0 失败
# 构建后端：必须带 -tags embed，否则前端 UI 不会被编进二进制
VERSION="$(./scripts/resolve-version.sh)"
CGO_ENABLED=0 go build -tags embed \
  -ldflags="-s -w -X main.Version=${VERSION}" -trimpath \
  -o sub2api ./cmd/server
```

**不要用 `deploy/install.sh`：** 它从上游 Releases 下预编译二进制，装的是官方原版、
不是这个 fork，必须走上面这套源码构建。

### 6.2 唯一缺的一行接线（必须补，否则 fork 默认 fail-closed）

现状：`SetRunwayAdapter` 已定义（`backend/internal/service/runway.go:194`），
真实实现 `NewWebRunwayAdapter()` 已写好（`runway_web.go:74`），但启动代码里
**还没有任何地方调用它**，默认仍是 `UnverifiedRunwayAdapter`（任何调用都明确失败）。

**补法（任选一种，只做一种）：**

法子一（推荐，最小改动，写在 `backend/internal/service/runway_web.go` 末尾）：
```go
func init() {
    SetRunwayAdapter(NewWebRunwayAdapter())
}
```

法子二（写在 `backend/cmd/server/main.go` 的 `runMainServer()` 里，
`initializeApplication(buildInfo)` 成功之后、启动服务器之前）：
```go
service.SetRunwayAdapter(service.NewWebRunwayAdapter())
```
同时在 `main.go` 的 import 里加一行：
```go
"github.com/Wei-Shaw/sub2api/internal/service"
```

补完后重新按 §6.1 构建一次，再跑一遍 `go test ./internal/service/ -run 'TestRunway|TestWebRunway'`，
确认还是退出码 0。

### 6.3 替换已部署的 sub2api

```bash
# 先备份正在跑的二进制与配置（回滚用）
sudo systemctl stop sub2api
cp /opt/sub2api/sub2api /var/backups/sub2api/sub2api-before-runway
cp /opt/sub2api/config.yaml /var/backups/sub2api/config-before-runway.yaml
sudo cp ~/sub2api-fork/backend/sub2api /opt/sub2api/sub2api
sudo systemctl start sub2api
curl -s http://127.0.0.1:8080/health   # 期望 200
```

PostgreSQL 与 Redis 不用重装、不用改库：Runway 账号凭据存在
`Account.Credentials map[string]any` 里，不需数据库迁移；任务绑定走 Redis，
键是 `runway:<task_id>`，24 小时。

### 6.4 管理后台里建 Runway 账号（按顺序点）

1. 平台列表里确认已有 **Runway**（`platformList` 已加，见 §2.2）。
2. 新建账号：平台选 **Runway**，账号类型选 **session**（订阅会话型）。
3. 凭据三项（不要填错键名）：
   - `access_token` = 新账号 Bearer JWT
   - `team_id` = `74836771`
   - `workspace_id` = `74836771`（与 team id 同值，兜底用）
4. 账号端点能力勾选 **runway**（`OpenAIEndpointCapabilityRunway = "runway"`）。
5. 模型映射：下游模型名 `seedance-2-5` 映射到上游同名（`RunwayModelSeedance25`）。
   Gen-4.5 / Gen-4 Turbo / Gen-4 也已在代码里定义，但 Adapter 会明确拒绝，
   不要给它们建映射去试。
6. 分组：建一个平台为 **Runway**（或 composite）的分组，视频单价按计费族配：
   `runway-seedance-2-5`（720p 30 credits/秒；1080p 68/秒未实测，先不要配 1080p 的价）。
   前端里 Runway 的分组单价、账号能力勾选、模型映射界面**尚未做完**，
   若界面上找不到对应项，先在分组的 `video_model_prices` JSON 里直接配
   `"runway-seedance-2-5"` 这一族。

### 6.5 路由与调用方式（代码里已注册，不用再加路由）

`backend/internal/server/routes/gateway.go:403-406` 已注册：
```
POST   /v1/text_to_video
POST   /v1/image_to_video   # 图生目前 Adapter 明确拒绝
GET    /v1/tasks/:task_id
DELETE /v1/tasks/:task_id   # 明确拒绝，未确认删除端点
```
处理入口是 `backend/internal/handler/runway.go` 的 `RunwayTasks`，
复用 `handleGrokMedia` 的调度 / 任务绑定 / 计费声明链。
调用方须是 Runway 或 composite 分组的 Key，否则返回 403。

调用示例（与 §5.3 同口径，走 sub2api 的 8080 端口）：
```bash
# 创建（不扣费）
curl -X POST http://127.0.0.1:8080/v1/text_to_video \
  -H "Authorization: Bearer <sub2api 下游 Key>" -H "Content-Type: application/json" \
  -d '{"model":"seedance-2-5","prompt_text":"海浪轻轻拍打沙滩","duration":5,"ratio":"16:9","resolution":"720p"}'
# 查询（每隔 ≥15 秒一次；首次 succeeded 才扣费，返回 credits_charged）
curl http://127.0.0.1:8080/v1/tasks/<taskId> -H "Authorization: Bearer <sub2api 下游 Key>"
```

计费口径（`runway.go` / `runway_billing.go`）：创建不扣，首次查询到 succeeded
且有 video_url 后才扣，按 `RunwayCreditsFor` 算（Seedance 2.5、720p、5 秒 = 150），
去重键统一为 `"runway:<id>"`（`RunwayTaskKey` 已做幂等，已带前缀的不再叠加），
重复查询不重复扣；任务绑定在 Redis 里 24 小时，查询只能访问同一用户、同一 Key、
同一分组创建的任务。

---

## 7. 验证清单（全部打勾才算做完）

- [ ] 路 A：`GET /v1/credits` 回 6086（或陛下再生成后的最新数）
- [ ] 路 A：一次 5 秒 720p 生成，创建 → 轮询 → succeeded → 成品 HEAD 200 → 扣 150
- [ ] 路 A：重复查同一任务，`credits_charged: 0`，余额不再变
- [ ] 路 B：`go test ./internal/service/ -count=1` 退出码 0
- [ ] 路 B：管理后台能看到 Runway 平台、session 账号、runway 能力、seedance-2-5 映射
- [ ] 路 B：走 sub2api 的 `/v1/text_to_video` 创建一次，轮询到 succeeded，扣费与 §6.5 一致
- [ ] token 过期日已记下：**2027-01-04 17:10**，到期前重导

---

## 8. 维护与风险（做完也要盯）

- **token 轮换：** 30 天一换，无自动刷新。到期前在浏览器里重导新 JWT，
  填进 `RUNWAY_ACCESS_TOKEN`（路 A）或账号 `access_token`（路 B），重启服务。
  401/403 出现时**不要自动重试**，先看 token 是否过期、team id 是否还是 74836771。
- **余额：** 6,086 credits，2027-01-05 重置为 9,500。按 5 秒 720p 算约 40 条；
  按 1080p 10 秒（680/条）算约 8 条。先用网站 / 官方 MCP 花一部分也行，
  别等网关搭好才花——但网关搭好前不要全押在网关上。
- **封号风险（重申）：** 自建网站订阅反代属 Runway 条款红线外，
  违约可立即无通知停用且不退款，封后不得另注册。节流（并发 ≤1、创建间隔 ≥30 秒、
  轮询 ≥15 秒、401/403 零重试、单账号自用）只能压低触发概率，不能降评级。
- **接口不稳定：** 内部接口无文档，前端一改就可能断；Turnstile 随时可拦；
  `x-runway-source-application-version`（buildHash）已过期，代码里已去掉，
  若上游开始强制校验新 buildHash，须重新抓包拿新值。
- **未做事项：** 1080p 真实生成验证、图生 `referenceImages` 结构、删除端点、
  前端 Runway 界面、多账号轮换——这四项都没做，不要当成已支持去用。

---

## 9. 出问题先看这张表

| 现象 | 先查什么 |
|---|---|
| `401 / 403` | token 是否过期（2027-01-04）、team id 是否 74836771、是不是用了旧账号的 token；不要重试 |
| 创建返回“not verified / 未验证” | 路 B 没补 §6.2 那一行接线，默认仍是 Unverified；路 A 检查 `RUNWAY_ADAPTER` 是否 `web` |
| 创建返回“only seedance-2-5 is supported” | 模型名写错了，只能用 `seedance-2-5`，Gen 系列目前明确拒绝 |
| 创建返回“image-to-video is not supported” | 图生还没做，不要传 image 字段 |
| 任务一直 queued / running 超 10 分钟 | 先查上游任务状态与 Redis `runway:*` 键，不要无脑重启；上游实测约 170 秒 |
| 余额查回 0 | 先确认登录的是不是新账号（m18673454515_1@163.com、team 74836771），旧账号就是 0 |
| 前端页面空白 / 404 | 构建时漏了 `-tags embed`，按 §6.1 重建 |
| 登录后会话一重启就失效 | `JWT_SECRET` / `TOTP_ENCRYPTION_KEY` 没固定，见 M4 runbook §5 |

更细的部署内容（PostgreSQL / Redis / Nginx / systemd / 备份回滚）见
`M4-deploy-runbook.md`，那份是按 Contabo 新机写的，陛下既然已经买了机、
已经部署了 sub2api，§1–§3、§5–§6 按已部署的实际情况对着改，不要照抄机型。

---

*依据：M0 HAR 实测（`M0-seedance-har-analysis.md`）、M1/M3 进度（`M1-M3-progress.md`）、
新账号启动单（`NEW-ACCOUNT-STARTUP.md`）、M4 runbook（`M4-deploy-runbook.md`），
全部以 2026-12-05 的实测为准。旧账号、新账号、token、余额等数字以 §1 为准。*
