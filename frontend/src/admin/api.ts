export type Store = {
  store_id: string;
  name: string;
  logo_url: string;
  accent_color: string;
  greeting: string;
  description: string;
  payment_connected?: boolean;
};

export type Product = {
  sku: string;
  title: string;
  unit_price_minor: number;
  stock: number;
};

export type Order = {
  checkout_id: string;
  status: string;
  amount_minor: number;
  currency: string;
  created_at?: string;
};

export class AdminApi {
  constructor(private readonly token: string) {}

  private async request<T>(path = '', method = 'GET', body?: unknown): Promise<T> {
    const headers: Record<string, string> = { Authorization: `Bearer ${this.token}` };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const response = await fetch(`/api/v1/admin/stores${path}`, {
      method,
      headers,
      cache: 'no-store',
      redirect: 'error',
      body: body === undefined ? undefined : JSON.stringify(body),
    });

    if (response.status === 401 || response.status === 403) throw new AccessError();
    if (response.status === 409) throw new Error('Магазин с таким ID уже существует.');
    if (response.status === 400 || response.status === 422) {
      throw new Error('Сервер отклонил данные. Проверьте поля и попробуйте ещё раз.');
    }
    if (!response.ok) throw new Error('Запрос не выполнен. Проверьте подключение и повторите попытку.');
    if (response.status === 204) return undefined as T;
    return response.json();
  }

  async list() {
    const result = await this.request<Store[] | { stores: Store[] }>();
    return Array.isArray(result) ? result : result.stores;
  }

  async orders(storeId: string) {
    const data = await this.request<{ orders: Order[] }>(`/${encodeURIComponent(storeId)}/orders`);
    return data.orders;
  }

  create(store: Store) {
    return this.request<Store>('', 'POST', store);
  }

  saveCatalog(storeId: string, products: Product[]) {
    return this.request<void>(`/${encodeURIComponent(storeId)}/catalog`, 'PUT', { products });
  }

  connectPayment(storeId: string, token: string) {
    return this.request<void>(`/${encodeURIComponent(storeId)}/payment-connection`, 'PUT', { token });
  }
}

export class AccessError extends Error {
  constructor() {
    super('Ключ владельца не принят. Проверьте ключ и войдите снова.');
  }
}

export function parseCatalog(text: string): Product[] {
  let payload: unknown;
  try {
    payload = JSON.parse(text);
  } catch {
    throw new Error('Не удалось прочитать JSON. Проверьте синтаксис файла.');
  }

  const products = Array.isArray(payload)
    ? payload
    : payload !== null && typeof payload === 'object' && 'products' in payload
      ? payload.products
      : undefined;

  if (!Array.isArray(products) || !products.length) {
    throw new Error('Укажите массив с одним или несколькими товарами.');
  }

  const seen = new Set<string>();
  return products.map((p, index) => {
    const item = index + 1;
    if (!p || typeof p.sku !== 'string' || typeof p.title !== 'string'
      || !p.sku.trim() || !p.title.trim()
      || !Number.isSafeInteger(p.unit_price_minor) || p.unit_price_minor <= 0
      || !Number.isSafeInteger(p.stock) || p.stock < 0) {
      throw new Error(`Проверьте товар №${item}. Нужны SKU, название, цена в копейках и остаток.`);
    }
    const sku = p.sku.trim();
    if (seen.has(sku)) throw new Error(`Повторяющийся SKU в товаре №${item}.`);
    seen.add(sku);
    return { sku, title: p.title.trim(), unit_price_minor: p.unit_price_minor, stock: p.stock };
  });
}
