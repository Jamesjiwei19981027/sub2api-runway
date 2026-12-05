# M1 真实接线 + M3 联调进度（2026-12-05，新账号）

账号：新账号（邮箱与用户名见主 agent 记忆，本文不记）。旧账号 564231853@qq.com
（bfnf · Personal · Free、0 credits）已作废，旧 team id 与旧 token 绝不再用。
新账号 Max，9,500 credits，2027-01-05 续订/重置。M1/M3 全部验证均为 httptest
模拟与本地测试，**0 次真实调用 api.runwayml.com，0 credits 花费**。

## M1：真实 Seedance Adapter 已实现（两处形态）

### 1. 独立网关 runway-gateway/internal/adapter/web.go（WebAdapter）

只支持 `seedance-2-5`，其他模型明确拒绝；CreateTask 只建任务不轮询；
GetTask 状态映射 PENDING→queued、RUNNING→running、SUCCEEDED→succeeded
（取 artifacts[0].url）、FAILED→failed、CANCELED→cancelled；DeleteTask 明确
返回未支持（HAR 未确认删除端点，不猜）；GetCredits 调 profile/features，
余额 = permitted − used。

### 2. fork backend/internal/service/runway_web.go（WebRunwayAdapter）

同款实现，接口为 RunwayWebAdapter；注入方式见该文件顶部：
启动代码在拿到真实 Runway 会话配置后调用
`service.SetRunwayAdapter(service.NewWebRunwayAdapter())`，未注入时默认仍为
UnverifiedRunwayAdapter（fail-closed）。fork 内无 Seedance 式接线点可仿，
未发明新配置键或环境变量名。

### 3. 上游流程（M0 HAR 实测口径）

POST /v1/sessions {asTeamId, taskIds:[]} → POST /v1/sessions/{id}/assetGroup
→ POST /v1/tasks（taskType seedance_2_5，options: name/textPrompt/duration/
aspectRatio/resolution/generateAudio=true/output_format=mov/exploreMode=false/
creationSource=tool-mode/assetGroupId，另加 asTeamId + sessionId）
→ GET /v1/tasks/{id}?asTeamId= 轮询。
鉴权：Authorization: Bearer <JWT>，无 Cookie；请求头另有 Origin/Referer
（app.runwayml.com）、Chrome UA、x-runway-workspace=team id、
x-runway-source-application=web；x-runway-client-id 与
x-runway-vs-session-id 各生成一个 UUID、实例内复用；不带
x-runway-source-application-version（旧 buildHash 已过期）。

### 4. 响应形态修正（M3 联调中发现的关键 bug，已修复）

真实上游响应全部是嵌套形态，两队初版 mock 用的平铺形态是错的：
POST /v1/sessions → {"session": {"id": ...}}；
POST /v1/sessions/{id}/assetGroup → {"assetGroup": {"id": ...}}；
POST /v1/tasks 与 GET /v1/tasks/{id} → {"task": {...}}。
两处 Adapter 现均先取嵌套字段、再回退平铺字段；两处 mock 已改为嵌套形态。
若按初版上线，第一次真实创建即会因取不到 id 而失败。

### 5. 合规节流（两处同规）

同一实例并发 ≤1（全方法共用一把锁）；创建间隔 ≥30 秒（CreateTask 内按需
等待，context 取消即返回）；任何错误 0 次重试（尤其 401/403）；HTTP 超时
30 秒；错误信息只含状态码与方法路径，不回显 token 与上游响应体。
轮询间隔由调用方控制，网关侧不代轮询；联调时轮询须 ≥15 秒。

### 6. 计费口径（已按 M0 实测修正）

Seedance 2.5：720p 按 **30 credits/秒**（5 秒 720p = 150，已实测）；
1080p 按 68 credits/秒（10 秒 680，**仅网站 UI 报价，未以真实生成验证**，
代码与文档均已注明）；空分辨率按 720p。
Gen-4.5 12/s、Turbo 5/s 不变。
创建不扣、首次 succeeded 才扣、重复查询不重复扣（网关内存 store /
fork Redis SetNX claim + usage_logs 去重）。

### 7. 计费缺口修复（fork）

- RunwayTaskKey 做幂等：已带 "runway:" 前缀的不再叠加。
- 去重键统一为 "runway:<id>"：handler/runway.go:58（prepareRunwayCompletionBilling）
  与 openai_gateway_usage.go 的 VideoCount>0 分支（Runway 任务走
  StableRunwayBillingRequestID，Grok 任务仍走 StableGrokVideoBillingRequestID）
  均已对齐；claim 与用量去重现用同一把键。
- 时长口径收敛：RunwayCreditsFor 接受 2–10 秒（与 ParseRunwayRequest 一致，
  缺省 5 秒）；美元计费的 Grok 缺省 8 秒/1–15 秒不动（注释说明那是 Grok 族的）。
- pending 缺失不扣费的 fail-closed 行为未改。

## M3：联调验证结果（均由总协调亲自重跑，非子智能体口头结论）

| 检查 | 结果 |
|---|---|
| 网关 go vet ./... | 退出码 0 |
| 网关 go test ./... -count=1（12 个测试） | 退出码 0，全过 |
| 网关 go build ./... | 退出码 0 |
| 网关 go test -race（子智能体跑） | 退出码 0 |
| fork go vet ./internal/service/ ./internal/handler/ | 退出码 0 |
| fork go test ./internal/service/ -run 'TestRunway\|TestWebRunway' | 退出码 0 |
| fork go test ./internal/handler/ -run 'TestRunway\|TestGrokMedia\|TestPrepareRunway' | 退出码 0 |
| fork 全量 go test ./internal/service/ -count=1 | 退出码 0，183.434 秒，0 个失败 |
| 凭据 grep（网关代码，JWT/邮箱/token 值） | 无匹配 |

Go 工具链：go 1.27.4，装在 ~/go-toolchain/go/bin/go（本机原无 Go）。
测试中只用 "test-token" 占位符；无任何真实 token/密码/密钥进代码、文档、日志。

## M3 未完成：端到端真实联调（已停下，等请示）

按任务要求，真实生成一步已停下，未做，原因：

1. **新账号的 team id 与 Bearer JWT 尚未拿到**。旧账号的 team id 74773480
   与旧 token 绝不能复用。网关启动接线也未落地：
   独立网关需以 RUNWAY_ADAPTER=web + RUNWAY_ACCESS_TOKEN + RUNWAY_TEAM_ID
   启动；fork 需启动代码调用 SetRunwayAdapter(NewWebRunwayAdapter())。
2. **一次真实生成要花 150 credits**（Seedance 2.5、5 秒、720p），须用户
   明确确认后才可跑；联调只跑一次最小生成，不批量。
3. 待验证项：真实 token 的 curl 复现（GET /v1/profile/features）、
   1080p 68/s 的真实生成验证、图生 referenceImages 结构、删除端点。

## M3 真实联调已完成（2026-12-05 21:45 CST，新账号，一次成功）

用户 21:44 明确确认跑一次最小测试生成（150 credits，只跑一次）。
账号：新账号，team id 74836771。新 token 的 curl 复现已于 21:40 先通过
（GET /v1/profile/features HTTP 200，总额 9,500、已用 3,264、剩 6,236，
reset 2027-01-05T07:50:33Z）。token 只经环境变量注入网关，未进任何文件。

| 阶段 | 时间（CST） | 结果 |
|---|---|---|
| 网关启动（web 模式，127.0.0.1:8081） | 21:45 前 | go build + go vet 退出码 0，服务正常 |
| GET /v1/credits（生成前） | 21:45 | 6,236 credits，与 curl 复现一致 |
| POST /v1/text_to_video（Seedance 2.5、提示词“海浪轻轻拍打沙滩”、5 秒、16:9、720p） | 21:45:14 | 任务已创建，状态 queued，任务 id 749ac50d-ea57-4f59-80d5-8d27f434e934 |
| 轮询（每 20–30 秒一次，共 6 次） | 21:45:37–21:48:04 | queued → running（21:45:37）→ succeeded（21:48:04），全程约 170 秒 |
| 首次 succeeded 查询 | 21:48:04 | credits_charged: 150，artifacts[0] 成品 URL 已返回 |
| 成品验证（HEAD，不下载） | 21:48 后 | HTTP 200，video/mp4，2,557,638 字节（约 2.4 MB），host dnznrvs05pmza.cloudfront.net，路径 /seedance_2_5/cgt-20261205214517-snon1/…browser_preview….mp4 |
| 重复查询任务 | 21:48 后 | 状态仍 succeeded，credits_charged: 0，**无重复扣费** |
| GET /v1/credits（生成后） | 21:48 后 | **6,086 credits**（6,236 − 150），与上游实扣一致 |

结论：**M3 端到端真实联调一次成功**。全链路（创建 → 轮询 → 出片 → 扣费
→ 余额核对）全部打通，Seedance 2.5 720p 5 秒实扣 150 credits，与 M0 两次
网站实测一致；网关内部计费（首次 succeeded 才扣、重复查询不扣）与上游
余额变化一致。联调后网关已停机，本地端口已关闭，无残留进程。
待验证项仍剩：1080p 68/s 的真实生成验证、图生 referenceImages 结构、删除端点。

## 封号风险（重申）

自建网站订阅反代属 Runway 条款红线外（见 COMPLIANCE.md）：违约可立即无通知
停用且不退款，封后不得另注册。上述节流（并发 ≤1、创建间隔 ≥30 秒、
轮询 ≥15 秒、401/403 零重试、单账号自用）只能压低触发概率，不能降评级。
新账号 9,500 credits、2027-01-05 到期，全部押在网关上有全失风险。
