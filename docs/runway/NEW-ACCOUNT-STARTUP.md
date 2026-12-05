# 新账号启动单（2026-12-05，team id 已落定）

账号：m18673454515_1@163.com（ghhfnfnt，工作区 bcbc · Personal · Max）
- team id：**74836771**（新 HAR 实测，asTeamId 与 x-runway-workspace 一致）
- 套餐：max-9.5k-monthly，到期账单页写 2027-01-05、profile 写 2027-01-06，两处差一天待核
- 余额：2026-12-05 20:49 为 6,236 credits（陛下自己生成所致，17:12 为 9,500）
- 旧账号 564231853@qq.com（team id 74773480）已作废，旧 token 绝不再用

## 独立网关：启动（web 模式，真实 Seedance 2.5）

只差一样东西：**新账号的 Bearer JWT**。拿到后填进环境变量，不要写进任何文件。
（JWT 有效期 30 天、无刷新；拿到后先看它的 exp claim，过期日记下来，到期前重导。）

```bash
cd ~/workspace/runway-sub2api/runway-gateway
export RUNWAY_ADAPTER=web
export RUNWAY_TEAM_ID=74836771
export RUNWAY_ACCESS_TOKEN='<新账号的 Bearer JWT，填这里，不要提交到任何文件>'
export RUNWAY_GATEWAY_API_KEY='<自己定一个网关 Key，下游调用时用>'
export RUNWAY_GATEWAY_ADDR=127.0.0.1:8081
go run ./cmd/server
```

## 第一步验证：只查余额，不花 credits

```bash
curl localhost:8081/v1/credits -H "Authorization: Bearer <上面定的网关 Key>"
```

应回剩余 credits（2026-12-05 20:49 为 6,236，之后陛下再生成会变）。
若回 401/403：先看 token 是否过期（exp），再看 team id 是否 74836771；**不要自动重试**。

## 第二步：一次最小真实生成（须陛下先点头，150 credits）

只跑一次，Seedance 2.5、5 秒、720p、16:9，150 credits：

```bash
curl -X POST localhost:8081/v1/text_to_video \
  -H "Authorization: Bearer <网关 Key>" -H "Content-Type: application/json" \
  -d '{"model":"seedance-2-5","prompt_text":"海浪轻轻拍打沙滩","duration":5,"ratio":"16:9","resolution":"720p"}'
```

随后每隔 ≥15 秒查一次任务状态，直到 succeeded，成片在 artifacts[0].url：

```bash
curl localhost:8081/v1/tasks/<返回的 id> -H "Authorization: Bearer <网关 Key>"
```

## fork 嵌入：还差一个接线点（未落地）

`sub2api-fork/backend/internal/service/runway_web.go` 只提供了注入接口，
启动代码里还没有调用它的位置。落地时在启动代码里加一行：

```go
service.SetRunwayAdapter(service.NewWebRunwayAdapter())
```

未注入时默认仍为 Unverified（fail-closed），不会悄悄走真实接口。
不要发明新的配置键或环境变量名。

## 提醒

- 自建反代属 Runway 条款红线外：封号则订阅与 credits 俱失且不退款，封后不得另注册；
  节流（并发 ≤1、创建间隔 ≥30 秒、轮询 ≥15 秒、401/403 零重试）只能压低触发概率。
- token 只从环境变量注入，绝不进代码、文档、日志、记忆；30 天到期前人工重导。
