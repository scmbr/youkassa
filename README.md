# Soberu · Соберу

**ИИ-консультант для небольших интернет-магазинов.** Покупатель описывает задачу и бюджет, получает подборку из каталога, редактирует корзину и оплачивает подтверждённый заказ через ЮKassa.

`Go` · `TypeScript / Vite` · `MCP ЮKassa` · `Docker Compose`

> Проект для второго трека хакатона. Сейчас подготовлен каркас репозитория. Приложение и сквозной платёжный сценарий ещё предстоит реализовать.

## Как устроен проект

Один сервер обслуживает каталоги магазинов, управляет корзиной и проверяет результат оплаты. Языковая модель уточняет запрос и объясняет подбор. Сервер сопоставляет предложения модели с товарами каталога и рассчитывает сумму.

```mermaid
flowchart LR
    Buyer["Покупатель"] --> UI["Чат и корзина"]
    UI -->|"/api"| Go["Go API"]
    Go -->|"Подбор товаров"| Model["LLM"]
    Go -->|"Цены и наличие"| Catalog["Каталог магазина"]
    Go -->|"Создание и проверка платежа"| MCP["MCP ЮKassa"]
```

## От корзины до оплаты

```mermaid
sequenceDiagram
    actor B as Покупатель
    participant A as Soberu
    participant M as MCP ЮKassa
    B->>A: Подтверждает корзину и сумму
    A->>A: Проверяет цены и наличие
    alt Корзина изменилась
        A-->>B: Показывает изменения и просит подтвердить снова
    else Корзина актуальна
        A->>M: create_payment
        M-->>A: ID и ссылка
        A-->>B: Ссылка и статус ожидания
        B->>B: Оплачивает на странице ЮKassa
        B->>A: Проверяет оплату
        A->>M: get_payment
        M-->>A: Статус платежа
        A-->>B: Показывает результат после сверки ID, суммы и валюты
    end
```

## Структура

| Путь | Содержимое |
| --- | --- |
| `backend/` | Go API и интеграции с LLM и MCP |
| `frontend/` | Веб-интерфейс покупателя |
| [docs/todo.md](docs/todo.md) | Очередь разработки |
| [docs/decisions.md](docs/decisions.md) | Технические решения |
| [docs/case-plan.md](docs/case-plan.md) | Кейс хакатона, сценарии и критерии демо |
| [AGENTS.md](AGENTS.md) | Правила работы и соглашения Git |

## Локальная разработка

Создай локальные файлы окружения из шаблонов. Ключи MCP и LLM указываются только в `backend/.env`.

```powershell
Copy-Item backend/.env.example backend/.env
Copy-Item frontend/.env.example frontend/.env
docker compose config --quiet
```

После добавления Go-модуля с точкой входа `backend/cmd/app` и Vite-проекта с `frontend/package-lock.json` запусти окружение командой `docker compose up`. Интерфейс будет доступен на `http://localhost:5173`, API — на `http://localhost:8080`. Конфиг Vite должен проксировать `/api` на `API_PROXY_TARGET`.

## Соглашения Git

Ветки называем `type/short-description`, например `feat/cart-review` или `docs/demo-guide`. Коммиты пишем в формате `type(scope): summary`, например `fix(payment): verify currency`. Используем `feat`, `fix`, `docs`, `chore`, `refactor`, `test`, `ci` и `build`.

Автомёрдж настроим после интеграционных тестов.
