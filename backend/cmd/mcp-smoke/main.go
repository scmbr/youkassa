package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"soberu/internal/shop"
	"time"
)

func main() {
	create := flag.Bool("create-test-payment", false, "create one fixed RUB 1.00 payment, only with a test-store token")
	paymentID := flag.String("payment-id", "", "check an existing payment without creating another")
	flag.Parse()
	if e := shop.LoadEnv(".env"); e != nil {
		log.Fatal(e)
	}
	token := os.Getenv("YOOKASSA_MCP_TOKEN")
	if token == "" {
		log.Fatal("YOOKASSA_MCP_TOKEN is missing; live tools/list, create_payment and get_payment NOT checked")
	}
	endpoint := os.Getenv("YOOKASSA_MCP_URL")
	if endpoint == "" {
		endpoint = "https://mcp.yookassa.ru"
	}
	m := &shop.MCP{URL: endpoint, Token: token}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tools, e := m.Tools(ctx)
	if e != nil {
		log.Fatal(e)
	}
	b, e := json.MarshalIndent(tools, "", "  ")
	if e != nil {
		log.Fatal(e)
	}
	fmt.Println(string(b))
	if *create {
		if os.Getenv("YOOKASSA_TEST_STORE_CONFIRMED") != "true" {
			log.Fatal("set YOOKASSA_TEST_STORE_CONFIRMED=true only after verifying the token belongs to a test shop")
		}
		p, e := m.Create(ctx, 100, "fixed-smoke")
		if e != nil {
			if errors.Is(e, shop.ErrUnavailable) {
				log.Fatal("create_payment rejected before creation: ", e)
			}
			log.Fatal("create outcome may be unknown; do not rerun creation automatically: ", e)
		}
		fmt.Printf("created payment id=%s status=%s url=%s\n", p.ID, p.Status, p.URL)
		*paymentID = p.ID
	}
	if *paymentID != "" {
		p, e := m.Get(ctx, *paymentID)
		if e != nil {
			log.Fatal(e)
		}
		if p.ID != *paymentID {
			log.Fatal("payment ID mismatch")
		}
		fmt.Printf("get_payment id=%s status=%s amount=%s %s\n", p.ID, p.Status, p.Amount.Value, p.Amount.Currency)
	}
}
