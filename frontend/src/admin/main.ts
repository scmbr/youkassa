import './style.css';
import { AccessError, AdminApi, parseCatalog, type Order, type Store } from './api';

function element<T extends HTMLElement>(id: string): T {
  return document.getElementById(id) as T;
}

const accessForm = element<HTMLFormElement>('access-form');
const accessToken = element<HTMLInputElement>('access-token');
const leave = element<HTMLButtonElement>('leave');
const workspace = element('workspace');
const select = element<HTMLSelectElement>('store-select');
const storeForm = element<HTMLFormElement>('store-form');
const createDetails = element<HTMLDetailsElement>('create-details');
const catalogSection = element('catalog-section');
const catalogForm = element<HTMLFormElement>('catalog-form');
const catalogFile = element<HTMLInputElement>('catalog-file');
const catalogData = element<HTMLTextAreaElement>('catalog-data');
const paymentSection = element('payment-section');
const paymentForm = element<HTMLFormElement>('payment-form');
const paymentToken = element<HTMLInputElement>('payment-token');
const ordersSection = element('orders-section');
const ordersStatus = element('orders-status');
const ordersList = element('orders-list');
const loadOrders = element<HTMLButtonElement>('load-orders');
const install = element('install');
const installCode = element<HTMLTextAreaElement>('embed-code');
const openPreview = element<HTMLAnchorElement>('open-preview');
const notice = element('notice');

let api: AdminApi | undefined;
let stores: Store[] = [];
let busy = false;

function inform(message: string, tone = '') {
  notice.textContent = message;
  notice.className = `notice ${tone}`;
  notice.hidden = !message;
}

function renderSelection() {
  clearOrders();
  const store = stores.find((value) => value.store_id === select.value);
  for (const section of [catalogSection, paymentSection, ordersSection, install]) section.hidden = !store;
  if (!store) return;

  const url = new URL('/', location.origin);
  url.search = new URLSearchParams({ mode: 'api', embed: '1', store: store.store_id }).toString();
  openPreview.href = url.href;
  installCode.value = `<iframe src="${url.href.replaceAll('&', '&amp;')}" title="Подбор товаров sоберу" width="100%" height="640" style="border:0" loading="lazy"></iframe>`;

  element('preview-name').textContent = store.name;
  element('preview-greeting').textContent = store.greeting || 'Расскажите, что хотите подобрать.';
  const accent = /^#[0-9a-f]{6}$/i.test(store.accent_color) ? store.accent_color : '#0055ff';
  const rgb = [1, 3, 5].map((offset) => {
    const channel = Number.parseInt(accent.slice(offset, offset + 2), 16) / 255;
    return channel <= .04045 ? channel / 12.92 : ((channel + .055) / 1.055) ** 2.4;
  });
  const luminance = .2126 * rgb[0] + .7152 * rgb[1] + .0722 * rgb[2];
  element('preview').style.setProperty('--store-accent', accent);
  element('preview').style.setProperty('--store-accent-text', luminance > .179 ? '#000' : '#fff');

  element('payment-status').textContent = store.payment_connected
    ? 'ЮKassa подключена. Укажите новый токен, чтобы заменить подключение.'
    : 'Вставьте токен MCP из личного кабинета ЮKassa этого магазина.';
}

function clearOrders() {
  ordersList.replaceChildren();
  ordersStatus.textContent = 'Загрузите заказы выбранного магазина.';
  ordersStatus.hidden = false;
  loadOrders.textContent = 'Загрузить заказы';
}

function renderStores(selected = '') {
  select.replaceChildren(new Option(stores.length ? 'Выберите магазин' : 'Добавьте первый магазин', ''));
  for (const store of stores) select.add(new Option(store.name, store.store_id));
  select.value = stores.some((store) => store.store_id === selected) ? selected : stores[0]?.store_id ?? '';
  renderSelection();
}

function logout() {
  api = undefined;
  stores = [];
  renderStores();
  accessForm.hidden = false;
  accessToken.value = '';
  paymentToken.value = '';
  catalogData.value = '';
  workspace.hidden = true;
  leave.hidden = true;
}

async function action(work: () => Promise<void>, afterUnlock?: () => void) {
  if (busy) return;

  busy = true;
  const controls = Array.from(document.querySelectorAll<HTMLButtonElement | HTMLSelectElement>('button, select'))
    .filter((control) => !control.disabled);
  for (const control of controls) control.disabled = true;
  inform('');

  try {
    await work();
  } catch (error) {
    if (error instanceof AccessError) logout();
    inform(error instanceof Error ? error.message : 'Не удалось сохранить данные.', 'error');
  } finally {
    for (const control of controls) control.disabled = false;
    busy = false;
    afterUnlock?.();
  }
}

accessForm.addEventListener('submit', (event) => {
  event.preventDefault();
  void action(async () => {
    const pending = new AdminApi(accessToken.value.trim());
    stores = await pending.list();
    api = pending;
    accessToken.value = '';
    accessForm.hidden = true;
    leave.hidden = false;
    workspace.hidden = false;
    createDetails.open = stores.length === 0;
    renderStores();
    if (!stores.length) inform('Добавьте магазин, чтобы загрузить каталог.');
  }, () => {
    if (api) (stores.length ? select : storeForm.querySelector('input'))?.focus();
  });
});

leave.addEventListener('click', () => {
  logout();
  inform('');
  accessToken.focus();
});
select.addEventListener('change', () => {
  catalogData.value = '';
  paymentToken.value = '';
  inform('');
  renderSelection();
});

storeForm.addEventListener('submit', (event) => {
  event.preventDefault();
  const client = api;
  if (!client) return;
  const fields = new FormData(storeForm);
  const field = (name: string) => String(fields.get(name) ?? '').trim();
  void action(async () => {
    const store = await client.create({
      store_id: field('store_id'),
      name: field('name'),
      description: field('description'),
      greeting: field('greeting'),
      logo_url: field('logo_url'),
      accent_color: field('accent_color'),
    });
    stores.push(store);
    storeForm.reset();
    createDetails.open = false;
    catalogData.value = '';
    paymentToken.value = '';
    renderStores(store.store_id);
    inform('Магазин создан. Теперь можно импортировать каталог.', 'success');
  });
});

element('catalog-example').addEventListener('click', () => {
  catalogData.value = JSON.stringify({ products: [
    { sku: 'tea', title: 'Набор чая', unit_price_minor: 125000, stock: 10 },
    { sku: 'card', title: 'Открытка', unit_price_minor: 20000, stock: 42 },
  ] }, null, 2);
});

catalogFile.addEventListener('change', () => {
  const file = catalogFile.files?.[0];
  const storeId = select.value;
  catalogFile.value = '';
  if (!file) return;
  void action(async () => {
    if (file.size > 1_000_000) throw new Error('Выберите JSON-файл размером до 1 МБ.');
    const products = parseCatalog((await file.text()).replace(/^\uFEFF/, ''));
    if (select.value !== storeId) return;
    catalogData.value = JSON.stringify({ products }, null, 2);
    inform(`Товаров в файле: ${products.length}. Нажмите «Сохранить каталог», чтобы загрузить их.`);
  });
});

catalogForm.addEventListener('submit', (event) => {
  event.preventDefault();
  const client = api;
  const storeId = select.value;
  if (!client || !storeId) return;
  void action(async () => {
    const products = parseCatalog(catalogData.value);
    await client.saveCatalog(storeId, products);
    inform(`Каталог сохранён. Загружено товаров: ${products.length}.`, 'success');
  });
});

paymentForm.addEventListener('submit', (event) => {
  event.preventDefault();
  const client = api;
  const store = stores.find((value) => value.store_id === select.value);
  if (!client || !store) return;
  void action(async () => {
    await client.connectPayment(store.store_id, paymentToken.value.trim());
    paymentToken.value = '';
    store.payment_connected = true;
    renderSelection();
    inform('ЮKassa подключена.', 'success');
  });
});

const orderStatuses: Record<string, string> = {
  paid: 'Оплачено',
  pending: 'Ожидает оплаты',
  creating: 'Создаётся',
  unknown: 'Уточняется',
  canceled: 'Отменён',
  failed: 'Ошибка',
};

function renderOrder(order: Order) {
  const row = document.createElement('li');
  const id = document.createElement('span');
  id.className = 'order-id';
  id.textContent = order.checkout_id;

  const money = document.createElement('strong');
  money.textContent = /^[A-Z]{3}$/.test(order.currency)
    ? new Intl.NumberFormat('ru', { style: 'currency', currency: order.currency }).format(order.amount_minor / 100)
    : String(order.amount_minor / 100);

  const status = document.createElement('span');
  status.className = order.status === 'paid' ? 'order-status paid' : 'order-status';
  status.textContent = Object.hasOwn(orderStatuses, order.status) ? orderStatuses[order.status] : 'Уточняется';
  row.append(money, status, id);

  if (order.created_at) {
    const date = new Date(order.created_at);
    if (!Number.isNaN(date.valueOf())) {
      const time = document.createElement('time');
      time.dateTime = order.created_at;
      time.textContent = new Intl.DateTimeFormat('ru', { dateStyle: 'medium', timeStyle: 'short' }).format(date);
      row.append(time);
    }
  }

  return row;
}

loadOrders.addEventListener('click', () => {
  const client = api;
  const storeId = select.value;
  if (!client || !storeId) return;
  void action(async () => {
    const orders = await client.orders(storeId);
    ordersList.replaceChildren(...orders.map(renderOrder));
    ordersStatus.hidden = orders.length > 0;
    ordersStatus.textContent = 'Заказов пока нет.';
    loadOrders.textContent = 'Обновить заказы';
  });
});

element('copy-code').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(installCode.value);
    inform('Код скопирован.', 'success');
  } catch {
    installCode.focus();
    installCode.select();
    inform('Код выделен. Скопируйте его с клавиатуры.');
  }
});
