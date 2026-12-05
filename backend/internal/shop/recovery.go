package shop

import (
	"context"
	"encoding/json"
	"fmt"
)

func priceIncreased(before, after Cart) bool {
	for _, old := range before.Items {
		for _, current := range after.Items {
			if old.SKU == current.SKU && current.Price > old.Price {
				return true
			}
		}
	}
	return false
}
func sameComposition(a, b Cart) bool {
	if len(a.Items) != len(b.Items) {
		return false
	}
	quantities := map[string]int64{}
	for _, item := range a.Items {
		quantities[item.SKU] = item.Quantity
	}
	for _, item := range b.Items {
		if quantities[item.SKU] != item.Quantity {
			return false
		}
	}
	return true
}

// refreshCart asks the existing Advisor for a replacement while retaining the
// original budget and dialogue. Model-provided prices and new budgets are ignored.
// This prepares a proposal only; it never creates or confirms a payment.
func (s *Server) refreshCart(ctx context.Context, session *Session, products []Product) (Cart, string) {
	before := *session.Cart
	next, err := price(products, selections(&before))
	if err == nil && !priceIncreased(before, next) {
		return next, ""
	}
	fallback := next
	if err != nil || (session.Budget > 0 && next.Total > session.Budget) {
		fallback = Cart{Currency: "RUB", Items: []Item{}}
	}
	if session.Budget <= 0 {
		return fallback, "Цена или наличие изменились. Уточните бюджет в чате и подтвердите новую версию корзины."
	}
	oldJSON, _ := json.Marshal(before)
	history := append(append([]Turn{}, session.History...), Turn{"user", fmt.Sprintf("Цена или наличие выбранных товаров изменились. Предложи ДРУГОЙ подходящий состав из актуального каталога с учётом моих прежних предпочтений. Исходная корзина: %s. Сохранённый бюджет строго %d копеек RUB; увеличивать его нельзя. Верни proposal с заменой и объяснением либо no_match, если подходящей замены нет. Не выполняй оплату.", oldJSON, session.Budget)})
	proposal, advisorErr := s.advisor.Select(ctx, products, history, session.Budget)
	if advisorErr != nil {
		return fallback, "Цена или наличие изменились. Подбор замены временно недоступен. Проверьте корзину или уточните подбор в чате; требуется новое подтверждение."
	}
	if proposal.Kind == "no_match" {
		session.History = append(history, Turn{"assistant", proposal.Reply})
		if len(session.History) > 20 {
			session.History = session.History[len(session.History)-20:]
		}
		return fallback, "Цена или наличие изменились. Подходящей замены в рамках сохранённого бюджета не найдено. Проверьте обновлённую корзину или измените запрос в чате."
	}
	replacement, priceErr := price(products, proposal.Items)
	if proposal.Kind != "proposal" || priceErr != nil || len(replacement.Items) == 0 || replacement.Total > session.Budget || (proposal.Budget != 0 && proposal.Budget != session.Budget) || sameComposition(before, replacement) {
		return fallback, "Цена или наличие изменились. Не удалось получить допустимую замену в рамках сохранённого бюджета. Проверьте корзину или уточните подбор в чате."
	}
	session.History = append(history, Turn{"assistant", proposal.Reply})
	if len(session.History) > 20 {
		session.History = session.History[len(session.History)-20:]
	}
	return replacement, "Цена или наличие изменились. Предложена замена в рамках сохранённого бюджета. " + proposal.Reply + " Проверьте новую корзину и подтвердите её версию."
}
