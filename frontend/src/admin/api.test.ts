import { describe, expect, it } from 'vitest';
import { parseCatalog } from './api';

const tea = { sku: 'tea', title: 'Набор чая', unit_price_minor: 125000, stock: 0 };

describe('catalog import', () => {
  it('accepts a product array and the API object format', () => {
    expect(parseCatalog(JSON.stringify([tea]))).toEqual([tea]);
    expect(parseCatalog(JSON.stringify({ products: [tea] }))).toEqual([tea]);
  });

  it('rejects fractional and unsafe minor-unit prices', () => {
    for (const price of [0, -1, 0.1, Number.MAX_SAFE_INTEGER + 1]) {
      expect(() => parseCatalog(JSON.stringify([{ ...tea, unit_price_minor: price }]))).toThrow('товар №1');
    }
  });

  it('rejects repeated SKUs even when imported with surrounding whitespace', () => {
    expect(() => parseCatalog(JSON.stringify([tea, { ...tea, sku: ' tea ' }]))).toThrow('Повторяющийся SKU');
  });
});
