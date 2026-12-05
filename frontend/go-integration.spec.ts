import {test, expect, type Page} from '@playwright/test';

// Every /api request reaches the actual Go server through Vite. Only its MCP
// provider and LLM are fixtures; these tests do not prove a live YooKassa payment.
const fixture = process.env.SOBERU_MCP_FIXTURE_URL!;
const api = '/api/v1/stores/gifts-demo';

test.beforeEach(async ({request}) => {
  expect((await request.post(`${fixture}/control`, {data:{reset:true}})).ok()).toBeTruthy();
});

async function proposal(page: Page) {
  await page.goto('/?mode=api&store=gifts-demo');
  const response = page.waitForResponse(r => r.url().endsWith('/messages'));
  await page.getByRole('button', {name:'Коллеге до 2 500 ₽'}).click();
  const payload = await (await response).json();
  await expect(page.getByText('Набор чая', {exact:true})).toBeVisible();
  return payload;
}

async function confirm(page: Page) {
  await page.getByRole('checkbox').check();
  const response = page.waitForResponse(r => r.url().endsWith('/confirm'));
  await page.getByRole('button', {name:'Подтвердить и получить ссылку'}).click();
  return response;
}

test('real Go API: clarification, editable cart, payment link and verified status (local MCP fixture)', async ({page, context, request}) => {
  await page.goto('/?mode=api&store=gifts-demo');
  await page.getByRole('button', {name:'Помогите с идеей'}).click();
  await expect(page.getByText('[ДЕМО: заглушка LLM] Какой бюджет в рублях?', {exact:true})).toBeVisible();
  await page.getByLabel('Сообщение помощнику').fill('До 2500 рублей');
  await page.getByRole('button', {name:'Отправить сообщение'}).click();
  await expect(page.getByText('Набор чая', {exact:true})).toBeVisible();
  let update = page.waitForResponse(r => r.request().method() === 'PUT');
  await page.getByRole('button', {name:'Увеличить Открытка'}).click();
  expect((await (await update).json()).total_minor).toBe(265000);
  update = page.waitForResponse(r => r.request().method() === 'PUT');
  await page.getByRole('button', {name:'Уменьшить Открытка'}).click();
  expect((await (await update).json()).total_minor).toBe(245000);
  const created = await confirm(page);
  expect(created.status()).toBe(200);
  const checkout = await created.json();
  expect(checkout.status).toBe('pending');
  expect(checkout.amount_minor).toBe(245000);
  await expect(page.getByRole('heading', {name:'Оплачено', exact:true})).toHaveCount(0);
  // The fake checkout is explicitly labelled, with no external network request.
  await context.route('https://example.test/local-payment-fixture', route => route.fulfill({
    contentType:'text/html; charset=utf-8', body:'<!doctype html><html lang="ru"><meta charset="utf-8"><h1>Локальная MCP-фикстура. Реальной оплаты нет.</h1></html>',
  }));
  const opened = context.waitForEvent('page');
  await page.getByRole('link', {name:'Перейти к оплате', exact:true}).click();
  const paymentPage = await opened;
  await expect(paymentPage.getByRole('heading')).toContainText('Реальной оплаты нет');
  await paymentPage.close();
  await page.reload();
  // A succeeded provider response with the wrong currency must stay unknown.
  await request.post(`${fixture}/control`, {data:{status:'succeeded', mismatch:true}});
  await page.getByRole('button', {name:'Проверить оплату', exact:true}).click();
  await expect(page.getByRole('heading', {name:'Результат пока не подтверждён'})).toBeVisible();
  await expect(page.getByRole('heading', {name:'Оплачено', exact:true})).toHaveCount(0);
  await request.post(`${fixture}/control`, {data:{mismatch:false}});
  const checked = page.waitForResponse(r => r.url().includes('/checkouts/'));
  await page.getByRole('button', {name:'Проверить оплату', exact:true}).click();
  const paid = await (await checked).json();
  expect(paid.checkout_id).toBe(checkout.checkout_id);
  expect(paid.status).toBe('paid');
  expect(paid.amount_minor).toBe(245000);
  await expect(page.getByRole('heading', {name:'Оплачено', exact:true})).toBeVisible();
  const stats = await (await request.get(`${fixture}/stats`)).json();
  expect(stats.creates).toBe(1); expect(stats.gets).toBe(2); expect(stats.toolsListed).toBeGreaterThan(0);
});

test('real Go API: changed catalog returns 409 and requires new consent before creating payment', async ({page, request}) => {
  await proposal(page);
  await request.post(`${fixture}/control`, {data:{changed:true}});
  const conflict = await confirm(page);
  expect(conflict.status()).toBe(409);
  const payload = await conflict.json();
  expect(payload.error.code).toBe('cart_changed');
  expect(payload.cart.version).toBe(2);
  expect(payload.cart.total_minor).toBeLessThanOrEqual(250000);
  await expect(page.getByRole('checkbox')).not.toBeChecked();
  await expect(page.getByText('Кофейный набор', {exact:true})).toBeVisible();
  expect((await (await request.get(`${fixture}/stats`)).json()).creates).toBe(0);
  const created = await confirm(page);
  expect(created.status()).toBe(200);
  expect((await created.json()).amount_minor).toBe(payload.cart.total_minor);
  expect((await (await request.get(`${fixture}/stats`)).json()).creates).toBe(1);
});

test('real Go API: unknown creation remains one attempt after reload and repeated confirmation', async ({page, request}) => {
  const selected = await proposal(page);
  await request.post(`${fixture}/control`, {data:{scenario:'unknown'}});
  const response = await confirm(page);
  expect(response.status()).toBe(202);
  const checkout = await response.json();
  expect(checkout.status).toBe('unknown'); expect(checkout.checkout_url).toBeNull();
  await expect(page.getByRole('heading', {name:'Результат пока не подтверждён'})).toBeVisible();
  await page.reload();
  await expect(page.getByRole('button', {name:'Подтвердить и получить ссылку'})).toHaveCount(0);
  await expect(page.getByRole('link', {name:'Перейти к оплате', exact:true})).toHaveCount(0);
  const checked = page.waitForResponse(r => r.url().includes('/checkouts/'));
  await page.getByRole('button', {name:'Проверить оплату', exact:true}).click();
  const stillUnknown = await (await checked).json();
  expect(stillUnknown).toEqual(checkout);
  const repeated = await request.post(`${api}/carts/${selected.cart.cart_id}/confirm`, {
    headers:{'X-Session-ID':selected.session_id}, data:{version:selected.cart.version},
  });
  expect(repeated.status()).toBe(202); expect(await repeated.json()).toEqual(checkout);
  expect((await (await request.get(`${fixture}/stats`)).json()).creates).toBe(1);
});

test('real Go API: stale cart edit displays current version without applying stale changes', async ({page, request}) => {
  const selected = await proposal(page);
  const updated = await request.put(`${api}/carts/${selected.cart.cart_id}`, {
    headers:{'X-Session-ID':selected.session_id},
    data:{version:1,items:[{sku:'tea-set',quantity:1},{sku:'card',quantity:2}]},
  });
  expect(updated.status()).toBe(200);
  const conflict = page.waitForResponse(r => r.request().method() === 'PUT');
  await page.getByRole('button', {name:'Уменьшить Открытка'}).click();
  const response = await conflict;
  expect(response.status()).toBe(409);
  const payload = await response.json();
  expect(payload.cart.version).toBe(2);
  expect(payload.cart.items.find((i: {sku:string}) => i.sku === 'card').quantity).toBe(2);
  await expect(page.getByRole('alert')).toContainText('Корзина изменилась');
  await expect(page.getByRole('checkbox')).not.toBeChecked();
});
