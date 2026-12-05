import { expect, test } from '@playwright/test';

test('a seller creates a store, imports its catalog and opens its branded widget', async ({ page, context, request }) => {
  const id = `shop-${Date.now()}`;
  const name = 'Демо · Третья витрина';
  const products = [{ sku: 'demo-card', title: 'Открытка', unit_price_minor: 50000, stock: 5 }];

  await page.goto('/admin.html');
  await page.getByLabel('Ключ владельца').fill('local-cabinet-fixture');
  await page.getByRole('button', { name: 'Войти' }).click();
  const idInput = page.getByLabel('Публичный ID');
  await expect(page.getByText('Добавить магазин')).toBeVisible();
  if (!(await idInput.isVisible())) await page.getByText('Добавить магазин').click();
  await page.getByLabel('Название', { exact: true }).fill(name);
  await idInput.fill(id);
  const created = page.waitForResponse(r => r.url().endsWith('/admin/stores') && r.request().method() === 'POST');
  await page.getByRole('button', { name: 'Создать магазин' }).click();
  expect((await created).status()).toBe(201);
  await expect(page.getByLabel('Выбрать магазин')).toHaveValue(id);

  await page.getByLabel('Товары в JSON').fill(JSON.stringify(products));
  const saved = page.waitForResponse(r => r.url().endsWith(`/stores/${id}/catalog`) && r.request().method() === 'PUT');
  await page.getByRole('button', { name: 'Сохранить каталог' }).click();
  expect((await saved).status()).toBe(204);

  await page.getByLabel('Токен MCP').fill('local-integration-fixture');
  const connected = page.waitForResponse(r => r.url().endsWith(`/stores/${id}/payment-connection`) && r.request().method() === 'PUT');
  await page.getByRole('button', { name: 'Подключить ЮKassa' }).click();
  expect((await connected).status()).toBe(204);

  const config = await request.get(`/api/v1/stores/${id}/config`);
  expect(config.ok()).toBeTruthy();
  expect(await config.json()).toMatchObject({ store_id: id, name, products });
  expect(await config.text()).not.toContain('local-integration-fixture');

  const embedCode = page.getByLabel('Код виджета');
  await expect(embedCode).toHaveValue(new RegExp(`embed=1&amp;store=${id}`));
  const popup = context.waitForEvent('page');
  await page.getByRole('link', { name: 'Открыть виджет' }).click();
  const widget = await popup;
  await expect(widget).toHaveURL(new RegExp(`embed=1&store=${id}`));
  await expect(widget.getByRole("region", { name: "Помощник по подбору" }).getByText("Помощник " + name, { exact: true })).toBeVisible();

  await widget.getByLabel('Сообщение помощнику').fill('До 1000 рублей');
  await widget.getByRole('button', { name: 'Отправить сообщение' }).click();
  await expect(widget.getByText('Открытка', { exact: true })).toBeVisible();
  await widget.getByRole('checkbox').check();
  await widget.getByRole('button', { name: 'Подтвердить и получить ссылку' }).click();
  await expect(widget.getByRole('link', { name: 'Перейти к оплате' })).toBeVisible();
  const fixture = process.env.SOBERU_MCP_FIXTURE_URL;
  expect((await request.post(fixture + '/control', { data: { status: 'succeeded' } })).ok()).toBeTruthy();
  await widget.getByRole('button', { name: 'Проверить оплату' }).click();
  await expect(widget.getByRole('heading', { name: 'Оплачено', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Загрузить заказы' }).click();
  await expect(page.getByText('Оплачено', { exact: true })).toBeVisible();
});
