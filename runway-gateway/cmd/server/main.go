// Command server 是 M1 独立网关的入口（标准库 net/http）。
//
// 配置全部走环境变量，凭据永不写进代码与日志：
//
//	RUNWAY_GATEWAY_ADDR        监听地址，默认 127.0.0.1:8081
//	RUNWAY_GATEWAY_API_KEY     网关自发 Key（下游鉴权用，空=不鉴权，仅本地测试）
//	RUNWAY_ACCESS_TOKEN        Runway 网站 Bearer JWT（加密配置注入，示例里只放占位符）
//	RUNWAY_TEAM_ID             JWT id claim 的 team id
//	RUNWAY_ADAPTER             fake（默认，测试用）| unverified（M0 完成前的占位）| web（真实 Seedance 2.5，M0 已闭环）
//
// 注意：M0 动态抓包已于 2026-12-05 闭环（Seedance 2.5 文生）；web 适配器
// 只支持 seedance-2-5，其他模型一律明确拒绝，不猜接口。
package main

import (
	"log"
	"net/http"
	"os"

	"runway-gateway/internal/adapter"
	"runway-gateway/internal/handler"
	"runway-gateway/internal/store"
)

func main() {
	var a adapter.Adapter
	switch os.Getenv("RUNWAY_ADAPTER") {
	case "unverified", "":
		a = adapter.NewUnverifiedAdapter()
	case "fake":
		a = &adapter.FakeAdapter{}
	case "web":
		a = adapter.NewWebAdapter(nil, "")
	default:
		log.Fatalf("unknown RUNWAY_ADAPTER %q (want fake|unverified|web)", os.Getenv("RUNWAY_ADAPTER"))
	}
	srv := &handler.Server{
		Adapter: a,
		Session: adapter.Session{
			AccessToken: os.Getenv("RUNWAY_ACCESS_TOKEN"),
			TeamID:      os.Getenv("RUNWAY_TEAM_ID"),
		},
		Store:  store.New(),
		APIKey: os.Getenv("RUNWAY_GATEWAY_API_KEY"),
	}
	addr := os.Getenv("RUNWAY_GATEWAY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	log.Printf("runway-gateway listening on %s adapter=%s", addr, os.Getenv("RUNWAY_ADAPTER"))
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatal(err)
	}
}
