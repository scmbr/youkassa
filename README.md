# sоберу

**ИИ-консультант для небольших интернет-магазинов.** Покупатель описывает задачу и бюджет, получает подборку из каталога, редактирует корзину и оплачивает подтверждённый заказ через ЮKassa.

`Go` · `TypeScript / Vite` · `MCP ЮKassa` · `Docker Compose`

> Проект для второго трека хакатона. Сейчас подготовлен каркас репозитория. Приложение и сквозной платёжный сценарий ещё предстоит реализовать.

## Два интерфейса

| Интерфейс | Кто пользуется | Что можно сделать |
| --- | --- | --- |
| Виджет на сайте магазина | Покупатель | Описать задачу, выбрать товары, изменить корзину, подтвердить сумму и посмотреть статус оплаты |
| Кабинет sоберу | Владелец магазина | Настроить каталог, правила подбора и оформление, получить код установки и смотреть заказы своего магазина |

Своя айдентика sоберу используется в кабинете. Виджет показывает название, логотип, акцентный цвет и приветствие магазина. Тему по умолчанию составляют фон #FAF8F8, текст #0D0D0F и электрический синий #0055FF. На компьютере чат и корзина могут быть рядом, на телефоне корзина открывается внутри виджета отдельной панелью.

## Архитектура

```mermaid
%%{init: {"theme": "base", "themeVariables": {"background": "#FAF8F8", "primaryColor": "#D8E3FF", "primaryTextColor": "#0D0D0F", "primaryBorderColor": "#0055FF", "lineColor": "#303B65", "secondaryColor": "#E7E1FA", "tertiaryColor": "#F3F0F0", "actorBkg": "#D8E3FF", "actorBorder": "#0055FF", "actorTextColor": "#0D0D0F", "signalColor": "#303B65", "signalTextColor": "#0D0D0F", "labelBoxBkgColor": "#FFF3C4", "labelBoxBorderColor": "#946000", "noteBkgColor": "#DDF5E8", "noteBorderColor": "#087A49"}}}%%
flowchart LR
    Owner["Владелец"] --> Admin["Кабинет sоберу"]
    Buyer["Покупатель"] --> Store["Сайт магазина"]
    Store --> Widget["Виджет sоберу в iframe"]
    Admin -->|"Настройки и заказы своего магазина"| API["Go API sоберу"]
    Widget -->|"Диалог, корзина, подтверждение"| API
    API -->|"Каталог, тема и правила по магазину"| Data["Конфигурация и данные"]
    API -->|"Уточнение и подбор"| Model["LLM"]
    API -->|"Создание и проверка платежа"| MCP["MCP ЮKassa"]
```

## Подключение магазина

Целевой способ установки — скрипт sоберу на сайте магазина. Он добавляет кнопку открытия и загружает iframe с origin sоберу. В коде установки указывается публичный идентификатор магазина. Сервер сопоставляет его с конфигурацией, выдаёт отдельную покупательскую сессию и по ней выбирает каталог и платёжную конфигурацию. Идентификатор служит для выбора магазина. Доступ владельца к настройкам и заказам требует отдельной авторизации. Ключи MCP и LLM хранятся на сервере.

```mermaid
%%{init: {"theme": "base", "themeVariables": {"background": "#FAF8F8", "primaryColor": "#D8E3FF", "primaryTextColor": "#0D0D0F", "primaryBorderColor": "#0055FF", "lineColor": "#303B65", "secondaryColor": "#E7E1FA", "tertiaryColor": "#F3F0F0", "actorBkg": "#D8E3FF", "actorBorder": "#0055FF", "actorTextColor": "#0D0D0F", "signalColor": "#303B65", "signalTextColor": "#0D0D0F", "labelBoxBkgColor": "#FFF3C4", "labelBoxBorderColor": "#946000", "noteBkgColor": "#DDF5E8", "noteBorderColor": "#087A49"}}}%%
sequenceDiagram
    actor O as Владелец магазина
    participant A as Кабинет sоберу
    participant S as Сайт магазина
    participant W as Виджет sоберу
    participant G as Go API
    O->>A: Настраивает каталог, тему и домен
    A-->>O: Выдаёт код с публичным ID магазина
    O->>S: Добавляет скрипт
    S->>W: Загружает iframe при открытии чата
    W->>G: Запрашивает сессию и публичное оформление
    G-->>W: Возвращает тему и сессию магазина
```

Для хакатона используем две контролируемые демовитрины с одним виджетом и двумя конфигурациями. Настройку владельца можно показать через конфиг, а результат — в журнале демо. Установщик для произвольных сайтов и полноценный кабинет относятся к следующему этапу. Сквозную тестовую оплату показываем на основном магазине. Для подтверждения независимой оплаты второго магазина понадобится его тестовый токен.

## От корзины до оплаты

```mermaid
%%{init: {"theme": "base", "themeVariables": {"background": "#FAF8F8", "primaryColor": "#D8E3FF", "primaryTextColor": "#0D0D0F", "primaryBorderColor": "#0055FF", "lineColor": "#303B65", "secondaryColor": "#E7E1FA", "tertiaryColor": "#F3F0F0", "actorBkg": "#D8E3FF", "actorBorder": "#0055FF", "actorTextColor": "#0D0D0F", "signalColor": "#303B65", "signalTextColor": "#0D0D0F", "labelBoxBkgColor": "#FFF3C4", "labelBoxBorderColor": "#946000", "noteBkgColor": "#DDF5E8", "noteBorderColor": "#087A49"}}}%%
sequenceDiagram
    actor B as Покупатель
    participant A as sоберу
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
| `frontend/` | Виджет покупателя, демовитрины и интерфейс владельца |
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
