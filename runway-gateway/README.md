# Runway 网站订阅独立网关（M1）

自建类 new-api 网关的独立服务形态，与 sub2api fork 内的嵌入形态共用同一
Adapter 接口与计费口径（见 `../sub2api-fork/backend/internal/service/runway.go`）。

## 状态（2026-12-05）

- 协议层、任务绑定、计费声明、任务隔离已实现并通过测试（`go test ./...`）。
- M0 动态抓包已于 2026-12-05 闭环（Seedance 2.5 文生，见 `../M0-seedance-har-analysis.md`）。
- Transport A（真实网站接口）已实现：`WebAdapter`（`RUNWAY_ADAPTER=web`），
  只支持 Seedance 2.5 文生；其他模型一律明确拒绝，不猜接口；删除端点
  HAR 未确认，`DeleteTask` 明确返回未支持错误。
- Transport B（Playwright）只有设计（见 `../M0-reverse-engineering.md` §9），未实现。
- **未做任何真实生成，未花任何 credits。**真实接线与联调（M3）待定夺。

## 跑起来（fake 模式，联调用）

```bash
cd runway-gateway
RUNWAY_ADAPTER=fake RUNWAY_GATEWAY_API_KEY=test-key RUNWAY_GATEWAY_ADDR=127.0.0.1:8081 go run ./cmd/server
```

```bash
curl -X POST localhost:8081/v1/text_to_video \
  -H "Authorization: Bearer test-key" -H "Content-Type: application/json" \
  -d '{"model":"gen4_turbo","prompt_text":"海浪拍打沙滩","duration":5,"ratio":"9:16"}'
curl localhost:8081/v1/tasks/fake-task-1 -H "Authorization: Bearer test-key"
curl localhost:8081/v1/credits -H "Authorization: Bearer test-key"
```

## 接口

| 方法与路径 | 说明 |
|---|---|
| `POST /v1/text_to_video` | 文生视频，`{model, prompt_text, duration, ratio}` |
| `POST /v1/image_to_video` | 图生视频，另加 `image`（URL 或 data URL） |
| `GET /v1/tasks/:id` | 查询状态；首次 succeeded 才扣费，返回 `credits_charged` |
| `DELETE /v1/tasks/:id` | 取消任务 |
| `GET /v1/credits` | 余额查询（经 Adapter） |
| `GET /health` | 健康检查 |

## 计费与隔离

- 创建不扣费；首次查询到 `succeeded` 且有成片 URL 才扣费，重复查询不重复扣。
- 费率：Gen-4.5 12 credits/秒、Gen-4 Turbo 5 credits/秒；
  Seedance 2.5：720p 30 credits/秒（M0 HAR 实测，5 秒 = 150 credits，两次
  真实生成扣费一致）、1080p 68 credits/秒（仅网站 UI 报价，1080p/10 秒
  680 credits，未以真实生成验证，不得当作已核实的账）；空分辨率按 720p 计。
  计价口径见 `internal/adapter.CreditsForResolution`。
- 任务只属于创建它的调用方（下游 Key 的哈希），他人查询返回 404，不开放任务列表。
- 合规节流（`WebAdapter`）：同一实例并发 ≤1；两次创建间隔 ≥30 秒；
  任何错误 0 次重试（401/403 立即返回）；HTTP 超时 30 秒。

## 配置（环境变量）

| 变量 | 说明 |
|---|---|
| `RUNWAY_GATEWAY_ADDR` | 监听地址，默认 `127.0.0.1:8081` |
| `RUNWAY_GATEWAY_API_KEY` | 网关自发 Key（下游鉴权用）；空=不鉴权，仅本地测试 |
| `RUNWAY_ACCESS_TOKEN` | Runway 网站 Bearer JWT（加密配置注入；示例里只放占位符，永不写进代码/日志） |
| `RUNWAY_TEAM_ID` | JWT `id` claim 的 team id |
| `RUNWAY_ADAPTER` | `fake`（默认，测试用）\| `unverified`（M0 完成前的占位）\| `web`（真实 Seedance 2.5，M0 已闭环） |

`web` 模式还须配好 `RUNWAY_ACCESS_TOKEN`（网站 Bearer JWT，30 天有效、
过期只能人工重导）与 `RUNWAY_TEAM_ID`（JWT `id` claim）；凭据只从环境变量/
配置注入，绝不写进代码、文档与日志。

## 测试

```bash
cd runway-gateway && go test ./... -count=1
```
