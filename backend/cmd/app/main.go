package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"soberu/internal/shop"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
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
	providers := map[string]shop.Provider{}
	staticConnections := map[string]bool{}
	for _, config := range []struct{ store, endpoint, token string }{
		{"gifts-demo", "YOOKASSA_MCP_URL", "YOOKASSA_MCP_TOKEN"},
		{"craft-demo", "CRAFT_MCP_URL", "CRAFT_MCP_TOKEN"},
	} {
		if token := os.Getenv(config.token); token != "" {
			providers[config.store] = &shop.MCP{URL: env(config.endpoint, "https://mcp.yookassa.ru"), Token: token}
			staticConnections[config.store] = true
		}
	}
	catalog := shop.LoadCatalog(env("CATALOG_PATH", "catalog.json"))
	app, e := shop.New(env("STATE_PATH", "data/state.json"), catalog, providers, advisor)
	if e != nil {
		log.Fatal("Could not load checkout state:", e)
	}
	setup, release := context.WithTimeout(context.Background(), 20*time.Second)
	defer release()
	var database *shop.Postgres
	if url := os.Getenv("DATABASE_URL"); url != "" {
		db, err := sql.Open("pgx", url)
		if err != nil {
			log.Fatal("Invalid PostgreSQL connection configuration")
		}
		defer db.Close()
		database, err = shop.OpenPostgres(setup, db, os.Getenv("PAYMENT_ENCRYPTION_KEY"))
		if err != nil {
			log.Fatal("Could not initialize PostgreSQL storage")
		}
		products, err := catalog()
		if err != nil {
			log.Fatal("Could not load demo catalogs")
		}
		for _, store := range shop.DemoStores() {
			if err := database.Seed(setup, store, products[store.ID]); err != nil {
				log.Fatal("Could not seed demo stores")
			}
		}
	}
	if err := app.EnableOnboarding(setup, database, os.Getenv("ADMIN_TOKEN"),
		env("ONBOARDING_MCP_URL", "https://mcp.yookassa.ru"), staticConnections); err != nil {
		log.Fatal("Could not initialize checkout storage")
	}
	release()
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
