package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"soberu/internal/shop"
	"time"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func main() {
	if e := shop.LoadEnv(".env"); e != nil {
		log.Fatal(e)
	}
	var advisor shop.Advisor = &shop.LLM{URL: os.Getenv("LLM_BASE_URL"), Key: os.Getenv("LLM_API_KEY"), Model: os.Getenv("LLM_MODEL")}
	if os.Getenv("LLM_MODE") == "demo" {
		advisor = shop.DemoAdvisor{}
		log.Print("LLM DEMO STUB ENABLED")
	}
	providers := map[string]shop.Provider{"gifts-demo": &shop.MCP{URL: env("YOOKASSA_MCP_URL", "https://mcp.yookassa.ru"), Token: os.Getenv("YOOKASSA_MCP_TOKEN")}, "craft-demo": &shop.MCP{URL: env("CRAFT_MCP_URL", "https://mcp.yookassa.ru"), Token: os.Getenv("CRAFT_MCP_TOKEN")}}
	app, e := shop.New(env("STATE_PATH", "data/state.json"), shop.LoadCatalog(env("CATALOG_PATH", "catalog.json")), providers, advisor)
	if e != nil {
		log.Fatal(e)
	}
	server := &http.Server{Addr: env("APP_ADDR", ":8080"), Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := server.Shutdown(shutdown); e != nil {
			log.Print(e)
		}
	}()
	log.Printf("API listening on %s", server.Addr)
	if e = server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
