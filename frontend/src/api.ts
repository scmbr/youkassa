import type {Store} from './stores';
export type Item={sku:string;title:string;quantity:number;unit_price_minor:number};
export type Cart={cart_id:string;version:number;currency:'RUB';total_minor:number;items:Item[]};
export type Checkout={checkout_id:string;status:'creating'|'pending'|'paid'|'canceled'|'unknown';checkout_url:string|null;amount_minor:number;currency:'RUB'};
export type Reply={session_id:string;kind:'proposal'|'clarification'|'no_match';reply:string;cart:Cart|null};
export class ApiError extends Error {constructor(public code:string,message:string,public cart?:Cart){super(message)}}
export const demo = new URLSearchParams(location.search).get('mode') !== 'api';
export const total=(items:Item[])=>items.reduce((n,i)=>n+i.quantity*i.unit_price_minor,0);
export function createApi(store:Store){
 const key=`soberu:demo:${store.store_id}`;
 type Data={session?:string;budget?:number;cart?:Cart;checkout?:Checkout;checkoutVersion?:number};
 let data:Data={};try{data=JSON.parse(sessionStorage.getItem(key)||'{}')}catch{/* Start clean if storage is corrupted. */}
 const save=()=>sessionStorage.setItem(key,JSON.stringify(data));
 const cart=(items:Item[]):Cart=>({cart_id:`cart_${store.store_id}`,version:(data.cart?.version||0)+1,currency:'RUB',total_minor:total(items),items});
 async function request<T>(path:string,method:string,body?:unknown,session?:string):Promise<T>{
  let res:Response;
  try {res=await fetch(`/api/v1/stores/${store.store_id}${path}`,{method,headers:{'Content-Type':'application/json',...(session?{'X-Session-ID':session}:{})},body:body===undefined?undefined:JSON.stringify(body)})}
  catch {throw new ApiError('network_error','API недоступен. Повторите запрос позже. Демоданные не используются.')}
  let json;
  try {json=await res.json()}
  catch {throw new ApiError('invalid_response','API не вернул ожидаемый JSON. Проверьте подключение к серверу. Демоданные не используются.')}
  if(!res.ok)throw new ApiError(json.error?.code||'request_failed',json.error?.message||'Не удалось выполнить запрос.',json.cart);return json;
 }
 return {
 async message(text:string,session?:string):Promise<Reply>{
  if(!demo)return request('/messages','POST',{text},session);
  data.session ||= crypto.randomUUID();const amount=text.replace(/(\d)\s+(?=\d{3})/g,'$1').match(/\d+/);if(amount)data.budget=Number(amount[0])*100;
  let kind:Reply['kind']='clarification',reply='На какую сумму подбираем? Например, до 2 500 рублей.',proposal:Cart|null=null;
  if(data.budget){const items=store.items.filter(i=>i.unit_price_minor<=data.budget!);if(/велосипед|ноутбук|телефон/i.test(text)||!items.length){kind='no_match';reply='Подходящего набора в этом демокаталоге нет. Попробуйте подарок от 200 рублей или измените пожелания.'}else{let sum=0;const selected=items.filter(i=>{if(sum+i.unit_price_minor>data.budget!)return false;sum+=i.unit_price_minor;return true});proposal=cart(selected.map(i=>({...i})));data.cart=proposal;kind='proposal';reply='Собрала небольшой знак внимания в вашем бюджете. Проверьте состав: количество можно изменить, лишнее — убрать.'}}
  save();return {session_id:data.session,kind,reply,cart:proposal};
 },
 async update(current:Cart,items:Item[],session:string):Promise<Cart>{
  if(!demo)return request(`/carts/${current.cart_id}`,'PUT',{version:current.version,items:items.map(({sku,quantity})=>({sku,quantity}))},session);
  if(current.version!==data.cart?.version)throw new ApiError('cart_changed','Корзина обновилась. Повторите изменение.',data.cart);
  data.cart=cart(items);save();return data.cart;
 },
 async confirm(current:Cart,session:string,scenario:string):Promise<Checkout>{
  if(!demo)return request(`/carts/${current.cart_id}/confirm`,'POST',{version:current.version},session);
  if(data.checkoutVersion===current.version&&data.checkout)return data.checkout;
  if(scenario==='changed'){const replacement:Item={sku:'coffee-set',title:'Кофейный набор',quantity:1,unit_price_minor:230000};data.cart=cart(data.budget!>=230000?[replacement]:[]);save();throw new ApiError('cart_changed','Чай закончился. Проверьте замену и подтвердите новую корзину.',data.cart)}
  data.checkout={checkout_id:crypto.randomUUID(),status:scenario==='unknown'?'unknown':scenario==='creating'?'creating':'pending',checkout_url:scenario==='unknown'||scenario==='creating'?null:`${location.origin}/?demo-checkout=1&store=${store.store_id}`,amount_minor:current.total_minor,currency:'RUB'};data.checkoutVersion=current.version;save();return data.checkout;
 },
 async check(checkout:Checkout,session:string,result:string):Promise<Checkout>{
  if(!demo)return request(`/checkouts/${checkout.checkout_id}`,'GET',undefined,session);
  if(!data.checkout)throw new ApiError('not_found','Попытка оплаты не найдена.');data.checkout={...data.checkout,status:result as Checkout['status'],checkout_url:result==='pending'?`${location.origin}/?demo-checkout=1&store=${store.store_id}`:null};save();return data.checkout;
 }
 };
}
