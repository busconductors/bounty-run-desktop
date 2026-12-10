import { afterEach, describe, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { system } from '../src/lib/theme.svelte.js';
import AppearanceHost from './fixtures/AppearanceHost.svelte';

const seen = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent).app;
const mount = (app = {}, errors = {}) =>
  render(AppearanceHost, { initial: { app: { density: 'comfortable', pdfTheme: 'light', theme: 'dark', ...app } }, errors });

afterEach(() => {
  cleanup();
  system.dark = true;
});

describe('AppearancePanel', () => {
  test('edits flow into the draft', async () => {
    mount();
    await fireEvent.click(screen.getByRole('radio', { name: 'Compact' }));
    await fireEvent.click(within(screen.getByRole('radiogroup', { name: 'Report PDF theme' })).getByRole('radio', { name: 'Dark' }));
    await fireEvent.click(within(screen.getByRole('radiogroup', { name: 'App theme' })).getByRole('radio', { name: 'Light' }));
    expect(seen()).toEqual({ density: 'compact', pdfTheme: 'dark', theme: 'light' });
  });

  test('app theme offers System, Dark and Light in that order, reflecting the draft', () => {
    mount({ theme: 'light' });
    const group = within(screen.getByRole('radiogroup', { name: 'App theme' }));
    expect(group.getAllByRole('radio').map((r) => r.textContent.trim())).toEqual(['System', 'Dark', 'Light']);
    expect(group.getByRole('radio', { name: 'Light' }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByText('Report PDF theme')).toBeTruthy();
    expect(screen.queryByText('Default PDF theme')).toBeNull();
  });

  test('picking System lands in the draft and shows the live resolution', async () => {
    mount();
    expect(screen.queryByText(/Following system/)).toBeNull();
    system.dark = false;
    await fireEvent.click(within(screen.getByRole('radiogroup', { name: 'App theme' })).getByRole('radio', { name: 'System' }));
    expect(seen().theme).toBe('system');
    expect(screen.getByText('Following system: Light')).toBeTruthy();
  });

  test('the system hint tracks the OS preference', async () => {
    mount({ theme: 'system' });
    expect(screen.getByText('Following system: Dark')).toBeTruthy();
    system.dark = false;
    expect(await screen.findByText('Following system: Light')).toBeTruthy();
  });

  test('no system hint for dark or light', () => {
    mount({ theme: 'light' });
    expect(screen.queryByText(/Following system/)).toBeNull();
  });

  test('reflects the draft and shows errors and the theme note', () => {
    mount({ density: 'compact' }, { 'app.density': 'bad density', 'app.pdfTheme': 'bad theme', 'app.theme': 'bad app theme' });
    expect(screen.getByRole('radio', { name: 'Compact' }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByText('bad density')).toBeTruthy();
    expect(screen.getByText('bad theme')).toBeTruthy();
    expect(screen.getByText('bad app theme')).toBeTruthy();
    expect(screen.queryByText(/dark-only/i)).toBeNull();
    expect(screen.getByText(/reduced motion follows the OS/i)).toBeTruthy();
  });
});
