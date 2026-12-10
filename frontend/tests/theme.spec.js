import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { flushSync } from 'svelte';
import { applyTheme, clearPreviewTheme, resolveTheme, setPreviewTheme, startTheme, system, THEME_STORAGE_KEY } from '../src/lib/theme.svelte.js';
import { applySaved, loadSettings, resetSettingsStore } from '../src/lib/settings/store.svelte.js';

const saved = (theme) => ({ schema: 1, app: { density: 'comfortable', pdfTheme: 'light', theme } });
const attr = () => document.documentElement.dataset.theme;

let stop = () => {};
beforeEach(() => {
  resetSettingsStore();
  system.dark = true;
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
  test('anything unknown is dark, whatever the system says', () => {
    for (const v of [undefined, null, '', 'purple', 'LIGHT', 3]) {
      expect(resolveTheme(v)).toBe('dark');
      expect(resolveTheme(v, false)).toBe('dark');
    }
  });
  test('matrix: setting x system preference', () => {
    const rows = [
      ['system', true, 'dark'], ['system', false, 'light'],
      ['dark', true, 'dark'], ['dark', false, 'dark'],
      ['light', true, 'light'], ['light', false, 'light'],
    ];
    for (const [setting, sysDark, want] of rows) expect(resolveTheme(setting, sysDark)).toBe(want);
  });
  test('system with no detection result is dark', () => {
    expect(resolveTheme('system')).toBe('dark');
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
  test('leaves the pre-paint theme and its mirror alone until settings load', () => {
    document.documentElement.dataset.theme = 'light';
    localStorage.setItem(THEME_STORAGE_KEY, 'light');
    stop = startTheme({ api: fakeApi(), matchMedia: fakeMedia(true).matchMedia });
    flushSync();
    expect(attr()).toBe('light');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    applySaved(saved('light'));
    flushSync();
    expect(attr()).toBe('light');
  });
  test('a failed settings load falls back to dark', async () => {
    document.documentElement.dataset.theme = 'light';
    stop = startTheme({ api: fakeApi(), matchMedia: fakeMedia(true).matchMedia });
    await loadSettings({ get: () => Promise.reject(new Error('boom')) });
    flushSync();
    expect(attr()).toBe('dark');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
  });
  test('follows saved settings live', () => {
    stop = startTheme({ api: fakeApi(), matchMedia: fakeMedia(true).matchMedia });
    applySaved(saved('light'));
    flushSync();
    expect(attr()).toBe('light');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    applySaved(saved('dark'));
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('an unknown saved value resolves to dark', () => {
    stop = startTheme({ api: fakeApi(), matchMedia: fakeMedia(true).matchMedia });
    applySaved(saved('purple'));
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('stopping detaches it', () => {
    stop = startTheme({ api: fakeApi(), matchMedia: fakeMedia(true).matchMedia });
    applySaved(saved('dark'));
    flushSync();
    stop();
    applySaved(saved('light'));
    flushSync();
    expect(attr()).toBe('dark');
  });
});

describe('preview theme', () => {
  const start = (api = fakeApi()) => {
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    return api;
  };
  afterEach(() => clearPreviewTheme());

  test('overrides the saved theme and clearing reverts to it', () => {
    start();
    applySaved(saved('dark'));
    flushSync();
    setPreviewTheme('light');
    flushSync();
    expect(attr()).toBe('light');
    clearPreviewTheme();
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('a system preview follows system.dark', () => {
    start();
    applySaved(saved('dark'));
    setPreviewTheme('system');
    system.dark = false;
    flushSync();
    expect(attr()).toBe('light');
    system.dark = true;
    flushSync();
    expect(attr()).toBe('dark');
  });
  test('does not change the localStorage mirror', () => {
    start();
    applySaved(saved('dark'));
    flushSync();
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
    setPreviewTheme('light');
    flushSync();
    expect(attr()).toBe('light');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
  });
  test('paints the native window background', () => {
    const api = start();
    applySaved(saved('dark'));
    flushSync();
    setPreviewTheme('light');
    flushSync();
    expect(api.setWindowTheme).toHaveBeenLastCalledWith('light');
    clearPreviewTheme();
    flushSync();
    expect(api.setWindowTheme).toHaveBeenLastCalledWith('dark');
  });
  test('applies nothing before settings load', () => {
    document.documentElement.dataset.theme = 'dark';
    const api = start();
    setPreviewTheme('light');
    flushSync();
    expect(attr()).toBe('dark');
    expect(api.setWindowTheme).not.toHaveBeenCalled();
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();
  });
});

// A fake bridge and a fake matchMedia, both observable.
function fakeApi({ dark = true, fail = false, syncThrow = false } = {}) {
  let handler = null;
  const api = {
    systemDark: vi.fn(() => {
      if (syncThrow) throw new Error('no bridge');
      return fail ? Promise.reject(new Error('boom')) : Promise.resolve(dark);
    }),
    setWindowTheme: vi.fn(() => Promise.resolve()),
    unsubscribe: vi.fn(() => { handler = null; }),
    onSystemTheme: vi.fn((cb) => {
      handler = cb;
      return api.unsubscribe;
    }),
    emit: (d) => handler?.(d),
    hasHandler: () => handler !== null,
  };
  return api;
}
function fakeMedia(matches) {
  const mq = {
    matches,
    listeners: new Set(),
    addEventListener: vi.fn((_, fn) => mq.listeners.add(fn)),
    removeEventListener: vi.fn((_, fn) => mq.listeners.delete(fn)),
    set(v) {
      mq.matches = v;
      for (const fn of [...mq.listeners]) fn({ matches: v });
    },
  };
  const matchMedia = vi.fn(() => mq);
  return { mq, matchMedia };
}
const settle = async () => {
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
};

describe('system theme source', () => {
  test('uses the bridge answer at start', async () => {
    const api = fakeApi({ dark: false });
    const { matchMedia, mq } = fakeMedia(true);
    stop = startTheme({ api, matchMedia });
    applySaved(saved('system'));
    await settle();
    expect(system.dark).toBe(false);
    expect(attr()).toBe('light');
    expect(matchMedia).not.toHaveBeenCalled();
    expect(mq.listeners.size).toBe(0);
  });

  test('bridge reporting dark resolves system to dark', async () => {
    stop = startTheme({ api: fakeApi({ dark: true }), matchMedia: fakeMedia(false).matchMedia });
    applySaved(saved('system'));
    await settle();
    expect(attr()).toBe('dark');
  });

  for (const mode of ['rejects', 'throws']) {
    test(`falls back to matchMedia when the bridge ${mode}`, async () => {
      const api = fakeApi(mode === 'rejects' ? { fail: true } : { syncThrow: true });
      const { matchMedia, mq } = fakeMedia(false);
      stop = startTheme({ api, matchMedia });
      applySaved(saved('system'));
      await settle();
      expect(matchMedia).toHaveBeenCalledWith('(prefers-color-scheme: dark)');
      expect(system.dark).toBe(false);
      expect(attr()).toBe('light');
      mq.set(true);
      flushSync();
      expect(attr()).toBe('dark');
    });
  }

  test('both sources failing resolves to dark', async () => {
    const api = fakeApi({ fail: true });
    for (const matchMedia of [undefined, () => { throw new Error('no mq'); }]) {
      system.dark = false;
      stop = startTheme({ api, matchMedia });
      applySaved(saved('system'));
      await settle();
      expect(system.dark).toBe(true);
      expect(attr()).toBe('dark');
      stop();
      resetSettingsStore();
    }
  });

  test('switches live on app:system-theme only when the setting is system', async () => {
    const api = fakeApi({ dark: true });
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    applySaved(saved('system'));
    await settle();
    expect(attr()).toBe('dark');
    api.emit(false);
    flushSync();
    expect(attr()).toBe('light');
    api.emit(true);
    flushSync();
    expect(attr()).toBe('dark');

    applySaved(saved('light'));
    flushSync();
    api.emit(true);
    flushSync();
    expect(attr()).toBe('light');
    applySaved(saved('dark'));
    flushSync();
    api.emit(false);
    flushSync();
    expect(attr()).toBe('dark');
  });

  test('an event that lands before the first answer wins', async () => {
    const api = fakeApi({ dark: true });
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    api.emit(false);
    await settle();
    expect(system.dark).toBe(false);
  });

  test('stop removes the bridge and matchMedia listeners', async () => {
    const api = fakeApi({ fail: true });
    const { mq, matchMedia } = fakeMedia(true);
    stop = startTheme({ api, matchMedia });
    await settle();
    expect(api.hasHandler()).toBe(true);
    expect(mq.listeners.size).toBe(1);
    stop();
    expect(api.unsubscribe).toHaveBeenCalledTimes(1);
    expect(mq.removeEventListener).toHaveBeenCalledTimes(1);
    expect(mq.listeners.size).toBe(0);
    expect(api.hasHandler()).toBe(false);
  });

  test('a late bridge answer after stop changes nothing', async () => {
    let resolve;
    const api = { ...fakeApi(), systemDark: () => new Promise((r) => (resolve = r)) };
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    stop();
    resolve(false);
    await settle();
    expect(system.dark).toBe(true);
  });
});

describe('native window background', () => {
  test('is told the resolved theme once settings load, and again only when it changes', async () => {
    const api = fakeApi({ dark: false });
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    flushSync();
    expect(api.setWindowTheme).not.toHaveBeenCalled();
    applySaved(saved('system'));
    await settle();
    expect(api.setWindowTheme).toHaveBeenLastCalledWith('light');
    const n = api.setWindowTheme.mock.calls.length;
    applySaved(saved('light'));
    flushSync();
    expect(api.setWindowTheme).toHaveBeenCalledTimes(n);
    api.emit(true);
    flushSync();
    expect(api.setWindowTheme).toHaveBeenCalledTimes(n);
    applySaved(saved('dark'));
    flushSync();
    expect(api.setWindowTheme).toHaveBeenLastCalledWith('dark');
  });

  test('follows an OS change when the setting is system', async () => {
    const api = fakeApi({ dark: true });
    stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
    applySaved(saved('system'));
    await settle();
    api.emit(false);
    flushSync();
    expect(api.setWindowTheme).toHaveBeenLastCalledWith('light');
  });

  test('rejections and throws are swallowed', async () => {
    for (const setWindowTheme of [vi.fn(() => Promise.reject(new Error('x'))), vi.fn(() => { throw new Error('y'); })]) {
      const api = { ...fakeApi(), setWindowTheme };
      stop = startTheme({ api, matchMedia: fakeMedia(true).matchMedia });
      applySaved(saved('light'));
      await settle();
      expect(attr()).toBe('light');
      expect(setWindowTheme).toHaveBeenCalledWith('light');
      stop();
      resetSettingsStore();
    }
  });
});
