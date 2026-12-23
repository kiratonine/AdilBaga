# Новогодняя корзина: план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Заменить демо-корзину на новогоднюю из 12 позиций для Анвара, Dina и Dana.

**Architecture:** Меняются только позиции и отбор сетей внутри `dashboardSQL`; формат `/api/dashboard` прежний. Сайт выбирает заголовок по slug позиций, поэтому порядок выкладки сайта и API не важен.

**Tech Stack:** Go, PostgreSQL 17, Next.js, i18next, Vitest.

**Spec:** `docs/superpowers/specs/2026-12-23-new-year-basket-design.md`

## Global Constraints

- Сети корзины: `ANVAR`, `DINA`, `DANA`. `FIX_PRICE` исключается только из `baskets`: `summary`, `priceSpreads`, `locations` не меняются.
- Формат ответа прежний: `categorySlug`, `categoryName`, `productId`, `name`, `price`; `price` — цена всей строки (цена единицы × количество, округление до тенге, половина вверх), `total` — сумма строк.
- Без миграций, изменений сбора цен и новых категорий.
- Тексты: «Новогодняя корзина» / «Продукты к новогоднему столу. Самые дешёвые в каждой сети, в указанном количестве». Казахские тексты — черновик.
- Репозиторий публичный: город-источник цен Анвара не упоминать.
- Коммиты заканчиваются строкой `Co-Authored-By: Claude Code <noreply@anthropic.com>`.
- Локальные проверки запускать из Git Bash, нужен Docker.

## Review Focus

1. Овощ или курица без признака «на вес» у сети → позиция «нет в сети». Проверяется прогоном SQL на проде до выкладки (Task 3).
2. Дешёвый товар с похожим названием (лимонграсс, гриль, черри, спред, чесночный багет) не должен попадать в корзину (Task 1).
3. Упаковка яиц не на 1 и не на 10 (6, 15, 30) не участвует и не пересчитывается неверно (Task 1).
4. Вес товара не равен 1000 г (`basisGrams`) → цена приводится к килограмму (Task 1).
5. Казахская версия показывает казахские подписи, а не русские из API (Task 2).

---

### Task 1: Позиции корзины в API

**Files:**
- Modify: `backend-go/internal/postgres/dashboard.go` (`slots`, `candidates`, `baskets`)
- Modify: `backend-go/internal/postgres/dashboard_integration_test.go`
- Modify: `backend-go/tests/integration/catalog_test.go` (сабтесты «dashboard SQL aggregates», «hides a store…», «demo basket slot filters»)
- Modify: `backend-go/tests/integration/category_visibility_parity_test.go:102-118`
- Modify: `backend-go/tests/integration/testdata/reference/TestHTTPParity.json`, `TestLocalCategoryVisibilityParity.json`
- Modify: `contracts/openapi.yaml` (описание `/api/dashboard`), `docs/production/API_V1_CONTRACT.md` (раздел «Dashboard and analytical baskets»)

**Interfaces:**
- Produces: позиции в таком порядке, slug и подпись (их использует Task 2):

| # | categorySlug | categoryName | кол-во | категория | include (`~*`) | exclude (`~*`) | ед. |
|---|---|---|---|---|---|---|---|
| 1 | basket-chicken | Курица тушкой, 2 кг | 2 | meat | `^(куры\|курица\|тушка\|мясо кур: тушка\|мяс/пр тушка)` | `гриль\|бульон\|[0-9] ?кг\|табака\|филе\|суп\|рагу\|копч\|запеч\|марин\|утк\|утин\|индей\|перепел` | кг |
| 2 | basket-potato | Картофель, 2 кг | 2 | vegetables | `^картофель` | `пюре\|батат\|мини` | кг |
| 3 | basket-beet | Свёкла, 1 кг | 1 | vegetables | `^св[её]кла` | `нарез\|вар[её]н\|корей` | кг |
| 4 | basket-eggs | Яйца, 20 шт | 20 | eggs | `^яйц` | `перепел` | шт |
| 5 | basket-cucumber | Огурцы, 1 кг | 1 | vegetables | `^(овощи )?огур(ец\|цы)` | `сол[её]н\|марин` | кг |
| 6 | basket-tomato | Помидоры, 1 кг | 1 | vegetables | `^(овощи )?помидор` | `черри\|вялен\|марин` | кг |
| 7 | basket-mandarin | Мандарины, 2 кг | 2 | vegetables | `^мандарин` | `вялен\|сушен` | кг |
| 8 | basket-apple | Яблоки, 1 кг | 1 | vegetables | `^яблок` | `вялен\|сушен` | кг |
| 9 | basket-lemon | Лимон, 0,5 кг | 0.5 | vegetables | `^лимоны?($\| )` | `вялен\|сушен` | кг |
| 10 | basket-smetana | Сметана 200 г, 2 шт | 2 | dairy, `weightGrams` 180–200 | `^сметана` | `продукт` | уп. |
| 11 | basket-butter | Сливочное масло 180 г | 1 | dairy, `weightGrams`=180, `fatPercent`≥72.5 | `масло` | `спред\|растит` | уп. |
| 12 | basket-baguette | Багет, 2 шт | 2 | bread | `багет` | `чеснок\|чесночн\|сыр\|мини\|сендвич\|начин\|[0-9] ?шт\|луков\|ветчин` | уп. |

Правила единиц:
- **кг:** только предложения с `offer_price_basis."soldByWeight"` (join по `offerId` и `snapshotId`); строка = `price*1000/basisGrams*кол-во`, считать в `numeric`, затем `round`.
- **шт (яйца):** размер упаковки = `packageCount`, если 1 или 10; если `packageCount` нет и имя подходит под `/10([^0-9]|$)|десяток` — 10; иначе товар не участвует. Строка = `price*20/размер`.
- **уп.:** только предложения не «на вес»; строка = `price*кол-во`.
- Нечисловой атрибут не должен ронять запрос (сохранить проверку `jsonb_typeof(...)='number'`).
- Выбор в сети: минимальная цена строки, при равенстве `id COLLATE "C"`.

- [ ] **Step 1: Переписать сабтест «demo basket slot filters» под новые позиции**

Имя: `new year basket slot filters`. Все предложения — `dina`, для каждой строки своя `raw_products` (`snapshotId` = `fixture-internal-v1`); у «на вес» `rawPayload` = `{"price_type":"weight","pricePerUnitMultiplier":<basis>}`, иначе `{}`. Добавить недостающие категории (`meat`, `vegetables`, `eggs`, `dairy`, `bread`) и убрать всё в `t.Cleanup` (offers → raw_products → canonical_products → categories).

| id | name | категория | attributes | price | на вес (basis) | в корзине |
|---|---|---|---|---|---|---|
| ny-chicken | Куры Тест | meat | {} | 1401 | 1000 | 2802 |
| ny-grill | Куры-гриль | meat | {} | 100 | 1000 | нет |
| ny-potato | Картофель | vegetables | {} | 300 | 1000 | 600 |
| ny-potato-piece | Картофель мытый | vegetables | {} | 10 | — | нет |
| ny-beet | Свёкла | vegetables | {} | 330 | 1000 | 330 |
| ny-eggs10 | Яйцо С1/10 | eggs | {} | 689 | — | 1378 |
| ny-eggs6 | Яйцо С1/6 | eggs | {} | 100 | — | нет |
| ny-egg1 | Яйцо куриное С1 | eggs | {"packageCount":1} | 73 | — | нет (1460) |
| ny-eggs30 | Яйцо С1 | eggs | {"packageCount":30} | 100 | — | нет |
| ny-cucumber | Овощи Огурцы тепличные вес | vegetables | {} | 900 | 1000 | 900 |
| ny-tomato | Помидоры розовые | vegetables | {} | 825 | 1000 | 825 |
| ny-cherry | Помидор черри | vegetables | {} | 10 | 1000 | нет |
| ny-mandarin | Мандарин Тест | vegetables | {} | 999 | 1000 | 1998 |
| ny-apple | Яблоки | vegetables | {} | 440 | 500 | 880 |
| ny-lemon | Лимон | vegetables | {} | 1151 | 1000 | 576 |
| ny-lemongrass | Лимонграсс | vegetables | {} | 10 | 1000 | нет |
| ny-smetana | Сметана Тест | dairy | {"weightGrams":200} | 381 | — | 762 |
| ny-butter | Масло сливочное | dairy | {"weightGrams":180,"fatPercent":72.5} | 944 | — | 944 |
| ny-spread | Масло-спред | dairy | {"weightGrams":180,"fatPercent":60} | 100 | — | нет |
| ny-bad | Сметана Битая | dairy | {"weightGrams":"abc"} | 1 | — | нет |
| ny-baguette | Багет французский | bread | {} | 145 | — | 290 |
| ny-garlic | Багет чесночный | bread | {} | 10 | — | нет |

Проверки: id позиций первой корзины (DINA) равны `ny-chicken, ny-potato, ny-beet, ny-eggs10, ny-cucumber, ny-tomato, ny-mandarin, ny-apple, ny-lemon, ny-smetana, ny-butter, ny-baguette`; `Total == 12285`.

- [ ] **Step 2: Обновить остальные ожидания**

- «dashboard SQL aggregates»: `len(d.Baskets) == 2` (DINA, DANA), оба `Total == 0`, в каждой 12 позиций с slug и подписями из таблицы, у пустых `ProductID` и `Name` равны nil; `Summary.Stores == 3`, locations 2. Проверку совпадения «Молоко Альфа» удалить.
- «hides a store…»: до добавления предложения 2 корзины и `Summary.Stores == 3`; после — 3 корзины, `Baskets[2].StoreCode == "ANVAR"`, `Stores == 4`, locations 5.
- `category_visibility_parity_test.go`: 2 корзины, по 12 позиций, `Items[0].CategorySlug == "basket-chicken"`, `Items[11].CategoryName == "Багет, 2 шт"`.
- `dashboard_integration_test.go`: `len == 2`, 12 slug из таблицы.
- Два reference-файла: в ответах `/api/dashboard` убрать корзину `FIX_PRICE`, позиции заменить на 12 пустых (`null`), `total` 0. Править скриптом, менять только `baskets`.

- [ ] **Step 3: Убедиться, что тесты падают**

Run: `node scripts/ci/run-db-integration.mjs`
Expected: FAIL в `TestDeterministicCatalog` («store-specific basket prices» или новые проверки).

- [ ] **Step 4: Изменить `dashboardSQL`**

`slots` получает колонки количества, include, exclude и единицы (`kg`/`egg`/`pack`); фильтр сети `s.code::text<>'FIX_PRICE'` только в CTE `baskets`. Комментарий над запросом: коротко, что корзина сезонная.

- [ ] **Step 5: Прогнать проверки**

Run: `node scripts/ci/run-db-integration.mjs && node scripts/ci/run-checks.mjs go && node scripts/ci/run-ephemeral-staging.mjs`
Expected: PASS, пять parity-тестов не пропущены.

- [ ] **Step 6: Обновить описание контракта**

В `contracts/openapi.yaml` и `API_V1_CONTRACT.md`: 12 позиций, три сети, `price` — цена строки с учётом количества.
Run: `node scripts/ci/run-checks.mjs contracts` → PASS.

- [ ] **Step 7: Commit** — `feat(dashboard): New Year basket for Anvar, Dina and Dana`

---

### Task 2: Заголовок, колонки и подписи на сайте

**Files:**
- Modify: `frontend/src/components/dashboard/Baskets.tsx`
- Modify: `frontend/src/i18n/ru.json`, `frontend/src/i18n/kk.json`
- Test: `frontend/src/views/DashboardPage.test.tsx`

**Interfaces:**
- Consumes: slug позиций из Task 1. Признак новогодней корзины: в любой корзине есть позиция `basket-chicken`.
- Ключи: `dashboard.basketNewYear`, `dashboard.basketNewYearHint`, `data.category.basket-*` (12 штук в обоих файлах; `ru` — как `categoryName` из Task 1).

Казахские черновики по порядку позиций: «Тұтас тауық, 2 кг», «Картоп, 2 кг», «Қызылша, 1 кг», «Жұмыртқа, 20 дана», «Қияр, 1 кг», «Қызанақ, 1 кг», «Мандарин, 2 кг», «Алма, 1 кг», «Лимон, 0,5 кг», «Қаймақ 200 г, 2 дана», «Сары май 180 г», «Багет, 2 дана». Заголовок «Жаңа жылдық себет», пояснение «Жаңа жылдық дастарханға арналған азық-түлік. Әр желідегі ең арзаны, көрсетілген мөлшерде».

- [ ] **Step 1: Написать тесты** (существующие тесты с демо-моком не менять — они проверяют прежний вид)

```tsx
const newYear = {
  ...dashboardMock,
  baskets: dashboardMock.baskets.slice(0, 3).map((b) => ({
    ...b,
    items: b.items.map((i, n) => (n === 0 ? { ...i, categorySlug: 'basket-chicken', categoryName: 'Курица тушкой, 2 кг' } : i)),
  })),
}

it('titles the seasonal basket by its slots', async () => {
  vi.spyOn(catalogApi, 'getDashboard').mockResolvedValue(newYear)
  renderPage(<DashboardPage />, '/ru/dashboard')
  expect(await screen.findByRole('heading', { name: 'Новогодняя корзина' })).toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: 'Демо-корзина' })).not.toBeInTheDocument()
})

it('translates the seasonal basket to Kazakh', async () => {
  vi.spyOn(catalogApi, 'getDashboard').mockResolvedValue(newYear)
  renderPage(<DashboardPage />, '/kk/dashboard')
  expect(await screen.findByRole('heading', { name: 'Жаңа жылдық себет' })).toBeInTheDocument()
  expect(screen.getAllByText('Тұтас тауық, 2 кг')).toHaveLength(3)
})
```

- [ ] **Step 2: Run** `pnpm --dir frontend test DashboardPage` → 2 новых теста FAIL.
- [ ] **Step 3: Реализовать** в `Baskets.tsx`: выбор ключей заголовка и пояснения по признаку; `xl:grid-cols-3`, когда корзин три, иначе `xl:grid-cols-4`; добавить переводы.
- [ ] **Step 4: Run** `node scripts/ci/run-checks.mjs frontend` → PASS.
- [ ] **Step 5: Commit** — `feat(frontend): show the New Year basket`

---

### Task 3: PR и выкладка

Каждое действие в проде — только после отдельного «да» пользователя; SSH-команды вводит пользователь.

- [ ] **Step 1:** Прогнать локальный CI (память `local-ci-before-push`), открыть PR, дождаться зелёного CI (9/9). Мержит пользователь.
- [ ] **Step 2: Пробный прогон на проде, только чтение.** Выгрузить новый `dashboardSQL` из смерженного кода в файл с `SELECT ... -> 'baskets'`; пользователь копирует его на VPS и выполняет в одноразовом контейнере `postgres:17-alpine` с `--env-file /etc/adilbaga/api.env` в транзакции `READ ONLY` (имя переменной с адресом базы проверить по `backend-go/README.md`).
  Ожидается: 3 корзины, ни одной позиции с `"price": null`. Если позиция пустая или товар явно не тот — остановиться, поправить правило через Task 1.
- [ ] **Step 3:** Build-only прогон `deploy-production.yml`, проверка артефакта на ноутбуке, скрипт ручного переключения по образцу `C:\Users\ADMIN\aktau-releases\api-04df8ad\cutover.py`; порядок — в `deploy/README.md` и памяти `search-release-state`.
- [ ] **Step 4:** Пользователь запускает переключение. Проверить `https://api.aktau.market/api/dashboard` (3 корзины по 12 позиций) и страницу аналитики в `ru` и `kk`.
- [ ] **Step 5:** Обновить «Current release» в `deploy/README.md` отдельным PR.
