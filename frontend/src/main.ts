import './style.css';
import {demoStore,fetchStore,type Store} from './stores';
import {escape,logo,renderDemoSite,storeHeader,storeIntro} from './storefront';
import {ApiError,createApi,demo,type Cart,type Checkout} from './api';
const params=new URLSearchParams(location.search), id=params.get('store')||'gifts-demo';
const root=document.querySelector<HTMLDivElement>('#app')!;
const embed=params.get('embed')==='1';
const site=!embed&&params.get('site')==='1';
const moneyFormat=new Intl.NumberFormat('ru-RU',{style:'currency',currency:'RUB',minimumFractionDigits:0,maximumFractionDigits:2});
const money=(n:number)=>moneyFormat.format(n/100);

async function start(){
 if (!/^[a-z0-9][a-z0-9_-]{0,62}$/i.test(id)) throw new Error('Витрина не найдена. Проверьте адрес подключения.');
 const fixture=demoStore(id);
 const needsConfig=!demo&&(embed||site||!fixture);
 if(needsConfig)root.innerHTML='<main class="widget-entry"><p role="status">Загружаем настройки магазина…</p></main>';
 const store=needsConfig?await fetchStore(id):fixture;
 if(!store)throw new Error('Витрина не найдена. Проверьте адрес подключения.');
 document.documentElement.style.setProperty('--accent',store.accent_color);
 if(site)renderDemoSite(root,store,demo);
 else mountWidget(store);
}

document.documentElement.classList.toggle('embedded',embed);
void start().catch(error=>{
 const message=error instanceof Error&&error.name==='Error'?error.message:'Не удалось загрузить настройки магазина. Обновите страницу.';
 root.innerHTML=`<main class="widget-entry"><p role="alert">${escape(message)}</p><button class="secondary" id="reload">Обновить страницу</button></main>`;
 document.querySelector('#reload')?.addEventListener('click',()=>location.reload());
});

function mountWidget(store: Store){
const api=createApi(store),key=`soberu:widget:${id}:${demo?'demo':'api'}`;
const gift=id==='gifts-demo';
const suggestion=gift?'Собери подарок коллеге до 2 500 рублей':'Помогите подобрать товары до 2 500 рублей';
type State={session:string;cart:Cart|null;checkout:Checkout|null;messages:{role:string;text:string}[]};
let state:State={session:'',cart:null,checkout:null,messages:[]};try{const saved=JSON.parse(sessionStorage.getItem(key)||'null');if(saved&&Array.isArray(saved.messages))state=saved}catch{/* Corrupted state must not prevent starting a session. */}
let busy=false,notice='',review=false,mobileCart=false;
const persist=()=>{try{sessionStorage.setItem(key,JSON.stringify(state))}catch{notice='Браузер не сохраняет сессию. Не обновляйте страницу до завершения.'}};
const labels={creating:'Создаём платёж',pending:'Ожидаем оплату',paid:'Оплачено',canceled:'Платёж отменён',unknown:'Результат пока не подтверждён'};
if(params.has('demo-checkout')){root.innerHTML='<main class="checkout-demo"><span class="brand">sоберу</span><h1>Демонстрационная оплата</h1><p>Это локальная симуляция. Деньги не списываются, платёж в ЮKassa не создаётся.</p><p>Вернитесь во вкладку магазина и нажмите «Проверить оплату». Результат выбирается в демопанели.</p></main>'}else render();
function render(){
 const c=state.cart,p=state.checkout,locked=!!p;
 root.innerHTML=`${embed?'':storeHeader(store,demo)}<main>${embed?'':storeIntro(store)}
 <section class="widget" aria-label="Помощник по подбору"><header class="widget-head"><div><span class="brand">sоберу<span class="brand-dot">✳</span></span><span class="powered">${embed?logo(store):''}Помощник ${escape(store.name)}</span></div><span class="mode">${demo?'Демо · без списаний':'Режим API'}</span></header>
 <nav class="steps" aria-label="Этапы покупки"><span class="active">Подбор</span><span class="${c?'active':''}">Корзина</span><span class="${p?'active':''}">Оплата</span></nav>
 ${notice?`<p class="notice global-notice" role="alert">${escape(notice)}</p>`:''}<button class="mobile-toggle" id="toggle">${mobileCart?'Вернуться к разговору':`Корзина${c?` · ${money(c.total_minor)}`:''}`}</button>
 <div class="workspace ${mobileCart?'show-cart':''}"><section class="chat"><div class="messages" aria-live="polite"><div class="message assistant"><span class="avatar">s</span><div><b>Давайте соберём что-то особенное</b><p>${escape(store.greeting)}</p></div></div>${state.messages.map(m=>`<div class="message ${m.role==='user'?'user':'assistant'}"><div>${escape(m.text)}</div></div>`).join('')}</div>${!state.messages.length?`<div class="suggestions"><button data-prompt="${escape(suggestion)}">${gift?'Коллеге до 2 500 ₽':'До 2 500 ₽'}</button><button data-prompt="${gift?'Хочу подобрать подарок':'Помогите с идеей'}">Помогите с идеей</button></div>`:''}<form id="message-form"><label class="sr-only" for="message">Сообщение помощнику</label><textarea id="message" placeholder="${gift?'Для кого ищем подарок и какой бюджет?':'Что ищете и какой у вас бюджет?'}" rows="2" maxlength="2000" ${busy||locked?'disabled':''}></textarea><button aria-label="Отправить сообщение" ${busy||locked?'disabled':''}>↑</button></form><p class="chat-hint">${locked?'Подбор сохранён на время оплаты.':'Расскажите своими словами — начнём с самого важного.'}</p></section>
 <aside class="cart"><div class="cart-title"><h2>Ваш набор</h2><span>${c?`${c.items.reduce((s,i)=>s+i.quantity,0)} шт.`:'Пока пусто'}</span></div>${!c||!c.items.length?'<div class="empty"><span>▧</span><h3>Здесь появятся выбранные товары</h3><p>Напишите пару слов в чате.<br>Подберём товары и посчитаем итог.</p></div>':`<ul class="items">${c.items.map(i=>`<li><div class="product-icon" aria-hidden="true">${i.sku==='card'?'✉':'✳'}</div><div class="product"><b>${escape(i.title)}</b><span>${money(i.unit_price_minor)} / шт.</span><div class="quantity"><button data-qty="${escape(i.sku)}" data-delta="-1" aria-label="Уменьшить ${escape(i.title)}" ${busy||locked?'disabled':''}>−</button><span>${i.quantity}</span><button data-qty="${escape(i.sku)}" data-delta="1" aria-label="Увеличить ${escape(i.title)}" ${busy||locked||i.quantity>=99?'disabled':''}>+</button><button class="remove" data-remove="${escape(i.sku)}" ${busy||locked?'disabled':''}>Убрать</button></div></div></li>`).join('')}</ul><div class="total"><span>Итого</span><strong>${money(c.total_minor)}</strong></div><p class="muted">${p?'Сумма зафиксирована для этой оплаты.':'Проверим цену и наличие перед оплатой.'}</p>`}
 ${p?`<section class="payment ${p.status}" aria-live="polite"><h3>${labels[p.status]}</h3><p>${p.status==='paid'?(demo?'Демо: успешный результат симуляции. Живой проверки MCP не было.':'Сервер подтвердил платёж и сверил заказ.'):p.status==='unknown'?'Пока не удалось подтвердить результат. Не оплачивайте повторно — проверьте эту попытку позже.':p.status==='creating'?'Запрос обрабатывается. Новую попытку не создаём.':p.status==='canceled'?'Эта попытка завершена без оплаты.':'Откройте оплату, затем вернитесь и проверьте результат.'}</p>${p.status==='pending'&&p.checkout_url?`<a class="primary" href="${escape(safeUrl(p.checkout_url))}" target="_blank" rel="noopener noreferrer">${demo?'Открыть демооплату':'Перейти к оплате'}</a>`:''}<button id="check" class="secondary" ${busy?'disabled':''}>Проверить оплату</button>${p.status==='paid'||p.status==='canceled'?'<button id="restart" class="text-button">Начать новый подбор</button>':''}</section>`:c?.items.length?`<label class="consent"><input id="consent" type="checkbox" ${review?'checked':''} ${busy?'disabled':''}>Подтверждаю состав и сумму ${money(c.total_minor)}</label><button id="confirm" class="primary" ${!review||busy?'disabled':''}>${busy?'Проверяем…':'Подтвердить и получить ссылку'}</button>`:''}</aside></div>
 <footer class="widget-footer"><span>С вниманием к вашему выбору</span><span>Работает на sоберу</span></footer></section>
 ${demo?`<details class="demo-panel"><summary>Деморежим: локальные данные по контракту MVP</summary><p>API и MCP ЮKassa не вызываются. Все статусы, включая «Оплачено», симулируются.</p><label>При подтверждении <select id="scenario"><option value="pending">Обычная оплата</option><option value="changed">Изменение корзины (409)</option><option value="unknown">Неизвестный результат</option><option value="creating">Создание в процессе</option></select></label><label>При проверке <select id="result"><option value="paid">Успех (симуляция)</option><option value="unknown">Неизвестно</option><option value="pending">Ожидание</option><option value="canceled">Отмена</option><option value="creating">Создание</option></select></label></details>`:''}</main>`;
 bind();
}
function safeUrl(url:string){try{const u=new URL(url);return u.protocol==='https:'||(demo&&u.origin===location.origin)?u.href:'#'}catch{return '#'}}
async function run(action:()=>Promise<void>){if(busy)return;busy=true;notice='';render();try{await action()}catch(e){if(e instanceof ApiError&&e.cart){state.cart=e.cart;review=false;mobileCart=true}notice=e instanceof Error?e.message:'Не удалось выполнить запрос. Повторите позже.'}finally{busy=false;persist();render()}}
async function send(text:string){if(!text.trim()||state.checkout)return;await run(async()=>{state.messages.push({role:'user',text});const response=await api.message(text,state.session);state.session=response.session_id;state.messages.push({role:'assistant',text:response.reply});if(response.cart){state.cart=response.cart;review=false}})}
function bind(){
 document.querySelector('#message-form')?.addEventListener('submit',e=>{e.preventDefault();void send((document.querySelector('#message') as HTMLTextAreaElement).value)});
 document.querySelectorAll<HTMLButtonElement>('[data-prompt]').forEach(b=>b.onclick=()=>void send(b.dataset.prompt!));
 document.querySelector('#toggle')?.addEventListener('click',()=>{mobileCart=!mobileCart;render()});
 document.querySelectorAll<HTMLButtonElement>('[data-qty],[data-remove]').forEach(b=>b.onclick=()=>{if(!state.cart||state.checkout)return;const current=state.cart;const items=current.items.map(i=>({...i,quantity:i.sku===b.dataset.qty?i.quantity+Number(b.dataset.delta):i.quantity})).filter(i=>i.quantity>0&&i.sku!==b.dataset.remove);review=false;void run(async()=>{state.cart=await api.update(current,items,state.session)})});
 document.querySelector('#consent')?.addEventListener('change',e=>{review=(e.target as HTMLInputElement).checked;(document.querySelector('#confirm') as HTMLButtonElement).disabled=!review});
 document.querySelector('#confirm')?.addEventListener('click',()=>{const scenario=(document.querySelector('#scenario') as HTMLSelectElement)?.value||'pending';if(!review||!state.cart?.items.length||state.checkout)return;void run(async()=>{state.checkout=await api.confirm(state.cart!,state.session,scenario);review=false})});
 document.querySelector('#check')?.addEventListener('click',()=>{const result=(document.querySelector('#result') as HTMLSelectElement)?.value||'paid';void run(async()=>{const p=await api.check(state.checkout!,state.session,result);if(p.checkout_id!==state.checkout!.checkout_id||p.amount_minor!==state.checkout!.amount_minor||p.currency!=='RUB')throw new Error('Ответ не соответствует подтверждённому заказу. Результат не подтверждён.');state.checkout=p})});
 document.querySelector('#restart')?.addEventListener('click',()=>{
  try {sessionStorage.removeItem(`soberu:demo:${id}`);sessionStorage.removeItem(key)}catch{/* Some embedded environments restrict browser storage. */}
  state={session:'',cart:null,checkout:null,messages:[]};notice='';review=false;mobileCart=false;render();
  if(demo)location.reload();
 });
}
}
