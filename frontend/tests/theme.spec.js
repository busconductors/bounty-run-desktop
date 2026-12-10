import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { flushSync } from 'svelte';
import { applyTheme, resolveTheme, startTheme, THEME_STORAGE_KEY } from '../src/lib/theme.svelte.js';
import { applySaved, resetSettingsStore } from '../src/lib/settings/store.svelte.js';

const saved = (theme) => ({ schema: 1, app: { density: 'comfortable', pdfTheme: 'light', theme } });
const attr = () => document.documentElement.dataset.theme;

let stop = () => {};
beforeEach(() => {
  resetSettingsStore();
  delete document.documentElement.dataset.theme;
  localStorage.clear();
});
afterEach(() => {
  stop();
  stop = () => {};
  vi.restoreAllMocks();
});

describe('resolveTheme', () => {
  test('passes dark and light through', () => {
    expect(resolveTheme('dark')).toBe('dark');
    expect(resolveTheme('light')).toBe('light');
  });
  test('anything else is dark', () => {
    for (const v of [undefined, null, '', 'purple', 'system', 'LIGHT', 3]) expect(resolveTheme(v)).toBe('dark');
  });
});

describe('applyTheme', () => {
  test('always writes the attribute, including dark', () => {
    applyTheme('dark');
    expect(attr()).toBe('dark');
    applyTheme('light');
    expect(attr()).toBe('light');
  });
  test('mirrors the resolved value to localStorage', () => {
    applyTheme('light');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    expect(THEME_STORAGE_KEY).toBe('br.theme.resolved');
  });
  test('a throwing localStorage does not stop the attribute being written', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(() => applyTheme('light')).not.toThrow();
    expect(attr()).toBe('light');
  });
});

describe('startTheme', () => {
  test('defaults to dark before settings load', () => {
    stop = startTheme();
    flushSync();
    expect(attr()).toBe('dark');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
  });
  test('follows saved settings live', () => {
    stop = startTheme();
    applySaved(saved('light'));
    flushSync();
    expect(attr()).toBe('light');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    applySaved(saved('dark'));
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('an unknown saved value resolves to dark', () => {
    stop = startTheme();
    applySaved(saved('purple'));
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('stopping detaches it', () => {
    stop = startTheme();
    flushSync();
    stop();
    applySaved(saved('light'));
    flushSync();
    expect(attr()).toBe('dark');
  });
});
