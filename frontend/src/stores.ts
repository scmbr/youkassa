export const stores = {
  'gifts-demo': {store_id:'gifts-demo',name:'Тёплый повод',logo_url:'/gift.svg',accent_color:'#0055FF',greeting:'Кому подбираем подарок? Расскажите о человеке и бюджете.',description:'Небольшие подарки. Большое внимание.',items:[{sku:'tea-set',title:'Набор чая',quantity:1,unit_price_minor:225000},{sku:'card',title:'Открытка',quantity:1,unit_price_minor:20000}]},
  'craft-demo': {store_id:'craft-demo',name:'Тихая мастерская',logo_url:'/craft.svg',accent_color:'#303B65',greeting:'Что хотите создать? Расскажите об увлечении и бюджете.',description:'Всё для времени, проведённого с собой.',items:[{sku:'clay-kit',title:'Набор для лепки',quantity:1,unit_price_minor:180000},{sku:'tools',title:'Стеки для лепки',quantity:1,unit_price_minor:40000}]}
} as const;
export type Store = typeof stores[keyof typeof stores];
