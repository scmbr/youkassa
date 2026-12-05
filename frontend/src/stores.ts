export const stores = {
  'gifts-demo': {store_id:'gifts-demo',name:'Тёплый повод',logo_url:'/gift.svg',accent_color:'#0055FF',greeting:'Кому подбираем подарок? Расскажите о человеке и бюджете.',description:'Небольшие подарки. Большое внимание.',items:[{sku:'tea-set',title:'Набор чая',quantity:1,unit_price_minor:225000},{sku:'card',title:'Открытка',quantity:1,unit_price_minor:20000}]},
  'craft-demo': {store_id:'craft-demo',name:'Тихая мастерская',logo_url:'/craft.svg',accent_color:'#303B65',greeting:'Что хотите создать? Расскажите об увлечении и бюджете.',description:'Всё для времени, проведённого с собой.',items:[{sku:'clay-kit',title:'Набор для лепки',quantity:1,unit_price_minor:180000},{sku:'tools',title:'Стеки для лепки',quantity:1,unit_price_minor:40000}]}
} as const;
export type Store = {
  store_id: string;
  name: string;
  logo_url: string;
  accent_color: string;
  greeting: string;
  description: string;
  items: readonly {sku: string; title: string; quantity: number; unit_price_minor: number}[];
};

export function demoStore(id: string): Store | undefined {
  return Object.prototype.hasOwnProperty.call(stores, id) ? stores[id as keyof typeof stores] : undefined;
}

export async function fetchStore(id: string): Promise<Store> {
  const response = await fetch(`/api/v1/stores/${encodeURIComponent(id)}/config`, {headers: {Accept: 'application/json'}});
  if (response.status === 404) throw new Error('Витрина не найдена. Проверьте адрес подключения.');
  if (!response.ok) throw new Error('Не удалось загрузить настройки магазина. Обновите страницу.');
  const config = await response.json();
  if (config?.store_id !== id || typeof config.name !== 'string' || !config.name.trim()) {
    throw new Error('Сервер вернул неполные настройки магазина.');
  }
  const field = (value: unknown) => typeof value === 'string' ? value : '';
  return {
    store_id: id,
    name: config.name,
    logo_url: field(config.logo_url),
    accent_color: /^#[0-9a-f]{6}$/i.test(field(config.accent_color)) ? config.accent_color : '#0055FF',
    greeting: field(config.greeting) || 'Что вы ищете? Расскажите о пожеланиях и бюджете.',
    description: field(config.description),
    items: [],
  };
}
