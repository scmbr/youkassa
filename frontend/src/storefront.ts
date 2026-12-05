import type {Store} from './stores';

export const escape = (text: string) => text.replace(/[&<>"']/g, char => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[char]!));

export function shopUrl(id: string, demo: boolean, view?: 'embed' | 'site') {
  const params = new URLSearchParams({store: id});
  if (!demo) params.set('mode', 'api');
  if (view) params.set(view, '1');
  return `/?${params}`;
}

export function logo(store: Store) {
  if (!store.logo_url) return '';
  try {
    const url = new URL(store.logo_url, location.origin);
    if (url.protocol === 'https:' || url.origin === location.origin) {
      return `<img src="${escape(url.href)}" alt="" referrerpolicy="no-referrer">`;
    }
  } catch { /* Invalid logo addresses leave the store name visible. */ }
  return '';
}

export function storeHeader(store: Store, demo: boolean, site = false) {
  const otherStore = store.store_id === 'gifts-demo' ? 'craft-demo' : 'gifts-demo';
  const view = site ? 'site' : undefined;
  return `<header class="site-head">
    <a class="store-brand" href="${escape(shopUrl(store.store_id, demo, view))}">${logo(store)}${escape(store.name)}</a>
    <a href="${escape(shopUrl(otherStore, demo, view))}">Другая витрина ↗</a>
  </header>`;
}

export function storeIntro(store: Store) {
  const headline = store.store_id === 'gifts-demo' ? 'Хороший подарок<br>начинается с разговора.'
    : store.store_id === 'craft-demo' ? 'Создайте что-то<br>своими руками.' : escape(store.name);
  return `<section class="intro"><div><h1>${headline}</h1><p>${escape(store.description)}</p></div>
    <div class="gift-art" aria-hidden="true"><div class="ribbon"></div><span>для тебя</span><i>✳</i></div></section>`;
}

export function renderDemoSite(root: HTMLElement, store: Store, demo: boolean) {
  root.innerHTML = `${storeHeader(store, demo, true)}<main>${storeIntro(store)}
    <iframe class="embedded-widget" src="${escape(shopUrl(store.store_id, demo, 'embed'))}"
      title="Помощник магазина ${escape(store.name)}"></iframe></main>`;
}
