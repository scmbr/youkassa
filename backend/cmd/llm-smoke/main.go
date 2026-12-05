package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"soberu/internal/shop"
	"strings"
)

// This smoke uses the same Advisor and server-side validation as the Go API.
// It prints no request headers, environment values or provider response bodies.
func main() {
	if err := shop.LoadEnv(".env"); err != nil {
		log.Fatal("cannot load local configuration")
	}
	advisor := &shop.LLM{URL: os.Getenv("LLM_BASE_URL"), Key: os.Getenv("LLM_API_KEY"), Model: os.Getenv("LLM_MODEL")}
	app, err := shop.New("", shop.LoadCatalog("catalog.json"), nil, advisor)
	if err != nil {
		log.Fatal("cannot initialize API")
	}
	req := httptest.NewRequest("POST", "/api/v1/stores/gifts-demo/messages", strings.NewReader(`{"text":"Собери подарок коллеге до 2500 рублей. Предпочитает чай. Предложи товары из каталога, бюджет уже указан."}`))
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, req)
	if recorder.Code != 200 {
		log.Fatalf("live Advisor/API smoke failed: HTTP %d; no provider body logged", recorder.Code)
	}
	var response struct {
		Kind string     `json:"kind"`
		Cart *shop.Cart `json:"cart"`
	}
	if err = json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		log.Fatal("invalid API response")
	}
	if response.Kind != "proposal" || response.Cart == nil || response.Cart.Total <= 0 || response.Cart.Total > 250000 {
		log.Fatal("live Advisor did not produce an acceptable proposal")
	}
	fmt.Printf("Advisor/API OK: kind=%s total_minor=%d currency=%s items=%d\n", response.Kind, response.Cart.Total, response.Cart.Currency, len(response.Cart.Items))
	for _, item := range response.Cart.Items {
		fmt.Printf("sku=%s quantity=%d unit_price_minor=%d\n", item.SKU, item.Quantity, item.Price)
	}
}
