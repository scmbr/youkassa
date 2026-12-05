package shop

import "testing"

func TestStoreLogoAcceptsOnlyLocalPathsAndHTTPS(t *testing.T) {
	store := Store{ID: "merchant", Name: "Merchant", AccentColor: "#0055ff"}
	for _, url := range []string{"", "/shop.svg", "https://example.test/shop.svg"} {
		store.LogoURL = url
		if !validStore(store) {
			t.Errorf("valid logo rejected: %q", url)
		}
	}
	for _, url := range []string{"//example.test/shop.svg", "http://example.test/shop.svg", "javascript:/x", "data:/x", "https:/x", "https://user@example.test/x"} {
		store.LogoURL = url
		if validStore(store) {
			t.Errorf("unsafe logo accepted: %q", url)
		}
	}
}
