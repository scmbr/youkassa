import { test, expect } from '@playwright/test';
for (const mobile of [false,true]) {
 test(mobile?'mobile checkout':'desktop checkout',async ({page})=>{
  await page.setViewportSize(mobile?{width:390,height:844}:{width:1440,height:1000});
  await page.goto('http://localhost:5173');
  await page.getByRole('button',{name:'Помогите с идеей'}).click();
  await expect(page.getByText('На какую сумму подбираем?',{exact:false})).toBeVisible();
  await page.getByLabel('Сообщение помощнику').fill('2500');
  await page.getByRole('button',{name:'Отправить сообщение'}).click();
  if(mobile)await page.getByRole('button',{name:/Корзина ·/}).click();
  await expect(page.getByText('Набор чая',{exact:true})).toBeVisible();
  await page.getByRole('button',{name:'Увеличить Открытка'}).click();
  await page.getByRole('checkbox').check();
  await page.getByRole('button',{name:'Подтвердить и получить ссылку'}).click();
  await expect(page.getByRole('link',{name:'Открыть демооплату'})).toBeVisible();
  await page.reload();
  if(mobile)await page.getByRole('button',{name:/Корзина ·/}).click();
  await page.getByRole('button',{name:'Проверить оплату',exact:true}).click();
  await expect(page.getByRole('heading',{name:'Оплачено',exact:true})).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBeTruthy();
  await page.screenshot({path:mobile?'test-results/mobile.png':'test-results/desktop.png',fullPage:true});
 });
}
 test('changed cart and unknown checkout',async({page})=>{
 await page.goto('http://localhost:5173');await page.getByRole('button',{name:'Коллеге до 2 500 ₽'}).click();
 await page.locator('summary').click();await page.locator('#scenario').selectOption('changed');await page.getByRole('checkbox').check();await page.getByRole('button',{name:'Подтвердить и получить ссылку'}).click();
 await expect(page.getByText('Кофейный набор',{exact:true})).toBeVisible();await expect(page.getByRole('checkbox')).not.toBeChecked();
 await page.locator('summary').click();await page.locator('#scenario').selectOption('unknown');await page.getByRole('checkbox').check();await page.getByRole('button',{name:'Подтвердить и получить ссылку'}).click();
 await expect(page.getByRole('heading',{name:'Результат пока не подтверждён'})).toBeVisible();await expect(page.getByRole('link',{name:'Открыть демооплату'})).toHaveCount(0);
 await page.reload();await expect(page.getByRole('button',{name:'Подтвердить и получить ссылку'})).toHaveCount(0);await expect(page.getByRole('button',{name:'Проверить оплату',exact:true})).toBeVisible();
 });

test('API mode: contract fixtures, session headers, conflict and verified response',async({page})=>{
 const cart={cart_id:'cart_api_fixture',version:1,currency:'RUB',total_minor:245000,items:[{sku:'tea-set',title:'Набор чая',quantity:1,unit_price_minor:225000},{sku:'card',title:'Открытка',quantity:1,unit_price_minor:20000}]};
 const changed={...cart,version:3,total_minor:230000,items:[{sku:'coffee-set',title:'Кофейный набор',quantity:1,unit_price_minor:230000}]};
 const checkout={checkout_id:'checkout_api_fixture',status:'unknown',checkout_url:null,amount_minor:230000,currency:'RUB'};
 let confirms=0,checks=0,messages=0;
 await page.route('**/api/v1/stores/gifts-demo/**',async route=>{
  const req=route.request(),path=new URL(req.url()).pathname;
  if(path.endsWith('/messages')){
   expect(req.method()).toBe('POST');expect(req.postDataJSON()).toEqual({text:messages?'Ещё вопрос':'Собери подарок коллеге до 2 500 рублей'});
   expect(req.headers()['x-session-id']).toBe(messages?'sess_api_fixture':undefined);
   messages++;
   await route.fulfill({json:{session_id:'sess_api_fixture',kind:messages===1?'proposal':'clarification',reply:'Ответ контрактной HTTP-фикстуры',cart:messages===1?cart:null}});return;
  }
  expect(req.headers()['x-session-id']).toBe('sess_api_fixture');
  if(req.method()==='PUT'){
   expect(path).toBe('/api/v1/stores/gifts-demo/carts/cart_api_fixture');
   expect(req.postDataJSON()).toEqual({version:1,items:[{sku:'tea-set',quantity:1},{sku:'card',quantity:2}]});
   await route.fulfill({json:{...cart,version:2,total_minor:265000,items:cart.items.map(i=>({...i,quantity:i.sku==='card'?2:1}))}});return;
  }
  if(path.endsWith('/confirm')){
   confirms++;expect(req.method()).toBe('POST');expect(req.postDataJSON()).toEqual({version:confirms===1?2:3});
   await route.fulfill(confirms===1?{status:409,json:{error:{code:'cart_changed',message:'Корзина изменилась (HTTP-фикстура).'},cart:changed}}:{status:202,json:checkout});return;
  }
  expect(req.method()).toBe('GET');expect(path).toBe('/api/v1/stores/gifts-demo/checkouts/checkout_api_fixture');checks++;
  await route.fulfill({json:{...checkout,status:checks===1?'pending':'paid',checkout_url:checks===1?'https://example.test/checkout/fixture':null}});
 });
 await page.goto('http://localhost:5173/?mode=api&store=gifts-demo');
 await expect(page.getByText('Режим API',{exact:true})).toBeVisible();await expect(page.locator('.demo-panel')).toHaveCount(0);
 await page.getByRole('button',{name:'Коллеге до 2 500 ₽'}).click();
 await page.getByLabel('Сообщение помощнику').fill('Ещё вопрос');await page.getByRole('button',{name:'Отправить сообщение'}).click();
 await expect(page.getByText('Набор чая',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Увеличить Открытка'}).click();await page.getByRole('checkbox').check();await page.getByRole('button',{name:'Подтвердить и получить ссылку'}).click();
 await expect(page.getByText('Кофейный набор',{exact:true})).toBeVisible();await expect(page.getByRole('checkbox')).not.toBeChecked();
 await page.getByRole('checkbox').check();await page.getByRole('button',{name:'Подтвердить и получить ссылку'}).click();
 await expect(page.getByRole('heading',{name:'Результат пока не подтверждён'})).toBeVisible();await expect(page.getByRole('button',{name:'Подтвердить и получить ссылку'})).toHaveCount(0);
 await page.reload();await page.getByRole('button',{name:'Проверить оплату',exact:true}).click();
 const link=page.getByRole('link',{name:'Перейти к оплате',exact:true});await expect(link).toHaveAttribute('href','https://example.test/checkout/fixture');await expect(link).toHaveAttribute('target','_blank');
 await expect(page.getByRole('heading',{name:'Оплачено',exact:true})).toHaveCount(0);
 await page.getByRole('button',{name:'Проверить оплату',exact:true}).click();await expect(page.getByRole('heading',{name:'Оплачено',exact:true})).toBeVisible();
 expect(confirms).toBe(2);expect(checks).toBe(2);expect(messages).toBe(2);
});

test('API mode: unavailable server never falls back to demo',async({page})=>{
 await page.goto('http://localhost:5173');await page.getByRole('button',{name:'Коллеге до 2 500 ₽'}).click();await expect(page.getByText('Набор чая',{exact:true})).toBeVisible();
 await page.route('**/api/v1/**',route=>route.abort('connectionrefused'));
 await page.goto('http://localhost:5173/?mode=api&store=gifts-demo');
 await expect(page.getByText('Набор чая',{exact:true})).toHaveCount(0);
 await page.getByRole('button',{name:'Коллеге до 2 500 ₽'}).click();
 await expect(page.getByRole('alert')).toContainText('API недоступен');await expect(page.locator('.demo-panel')).toHaveCount(0);await expect(page.getByRole('heading',{name:'Оплачено',exact:true})).toHaveCount(0);
 await page.getByRole('link',{name:'Другая витрина ↗'}).click();await expect(page).toHaveURL(/store=craft-demo&mode=api/);await expect(page.getByText('Режим API',{exact:true})).toBeVisible();
});

test('storefront switches between two embedded demo widgets', async ({page}) => {
 await page.goto('http://localhost:5173/?site=1&store=gifts-demo');
 await expect(page.getByRole('heading', {name: /Хороший подарок/})).toBeVisible();
 let widget = page.frameLocator('iframe');
 await expect(widget.getByText('Помощник Тёплый повод')).toBeVisible();
 await expect(widget.locator('.site-head')).toHaveCount(0);
 await widget.getByRole('button', {name: 'Коллеге до 2 500 ₽'}).click();
 await expect(widget.getByText('Набор чая', {exact: true})).toBeVisible();

 await page.getByRole('link', {name: 'Другая витрина ↗'}).click();
 await expect(page.getByRole('heading', {name: /своими руками/})).toBeVisible();
 widget = page.frameLocator('iframe');
 await expect(widget.getByText('Помощник Тихая мастерская')).toBeVisible();
 await widget.getByRole('button', {name: 'До 2 500 ₽'}).click();
 await expect(widget.getByText('Набор для лепки', {exact: true})).toBeVisible();
 await expect(widget.getByText('Набор чая', {exact: true})).toHaveCount(0);
});

test('embed loads a newly registered store and handles merchant metadata as text', async ({page}) => {
 const name = '<img src=x> Новая витрина';
 await page.route('**/api/v1/stores/new-store/config', route => route.fulfill({json: {
  store_id: 'new-store', name, logo_url: 'javascript:alert(1)', accent_color: '#0044D6',
  greeting: '<b>Подберём подарок</b>', description: 'Магазин тестовых товаров',
 }}));
 await page.route('**/api/v1/stores/new-store/messages', route => route.fulfill({json: {
  session_id: 'new_store_session', kind: 'clarification', reply: 'Уточните бюджет', cart: null,
 }}));
 await page.goto('http://localhost:5173/?mode=api&embed=1&store=new-store');
 await expect(page.getByText(`Помощник ${name}`)).toBeVisible();
 await expect(page.getByText('<b>Подберём подарок</b>')).toBeVisible();
 await expect(page.locator('.widget img')).toHaveCount(0);
 await expect(page.locator('.demo-panel')).toHaveCount(0);
 expect(await page.locator('html').evaluate(node => node.style.getPropertyValue('--accent'))).toBe('#0044D6');
 await page.getByRole('button', {name: 'Помогите с идеей'}).click();
 await expect(page.getByText('Уточните бюджет')).toBeVisible();
});
