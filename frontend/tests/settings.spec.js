import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import EditPanel from './fixtures/EditPanel.svelte';
import SettingsScreen from '../src/lib/settings/SettingsScreen.svelte';
import { prefs, resetSettingsStore, settings } from '../src/lib/settings/store.svelte.js';

const SAVED = {
  schema: 1,
  launch: { Preset: 'standard', Intensity: 'intrusive', Proxy: '' },
  app: { density: 'comfortable', pdfTheme: 'light', theme: 'dark' },
  paths: { toolDirs: [] },
  data: { refreshIPIntelNextRun: false },
};
const fresh = () => JSON.parse(JSON.stringify(SAVED));

beforeEach(resetSettingsStore);
afterEach(cleanup);

const button = (name) => screen.getByRole('button', { name });
// A stand-in panel: edits the draft and shows the field errors it receives.
async function mountLoaded(api) {
  const view = render(SettingsScreen, { api, panels: { launch: EditPanel } });
  await waitFor(() => expect(settings.loaded).toBe(true));
  await screen.findByRole('navigation', { name: 'Settings sections' });
  return view;
}

describe('Settings screen shell', () => {
  test('renders the four sections in order and the note', async () => {
    await mountLoaded({ get: vi.fn(async () => fresh()) });
    const items = screen.getByRole('navigation', { name: 'Settings sections' }).querySelectorAll('button');
    expect([...items].map((b) => b.textContent.trim())).toEqual(['Launch defaults', 'Appearance', 'Tools & engine', 'Data']);
    expect(screen.getByRole('heading', { name: 'Launch defaults' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Data' }));
    expect(screen.getByRole('heading', { name: 'Data' })).toBeTruthy();
    expect(screen.getByText('Settings pre-fill the next Launch form. Running scans are never changed.')).toBeTruthy();
  });

  test('Save and Discard are disabled while the draft equals the saved value', async () => {
    await mountLoaded({ get: vi.fn(async () => fresh()) });
    expect(button('Save').disabled).toBe(true);
    expect(button('Discard changes').disabled).toBe(true);
  });

  test('save success calls api.save with the edited draft and shows Saved', async () => {
    const api = { get: vi.fn(async () => fresh()), save: vi.fn(async (v) => v) };
    await mountLoaded(api);
    await fireEvent.input(screen.getByLabelText('Proxy'), { target: { value: 'http://127.0.0.1:8080' } });
    expect(button('Save').disabled).toBe(false);
    await fireEvent.click(button('Save'));
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1));
    expect(api.save.mock.calls[0][0].launch.Proxy).toBe('http://127.0.0.1:8080');
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Saved'));
    expect(settings.value.launch.Proxy).toBe('http://127.0.0.1:8080');
    expect(button('Save').disabled).toBe(true);
  });

  test('validation error shows the message and hands fields to the panel', async () => {
    const cause = { kind: 'validation', message: 'launch.Proxy: must not contain credentials', fields: { 'launch.Proxy': 'no credentials' } };
    const api = { get: vi.fn(async () => fresh()), save: vi.fn(async () => { throw Object.assign(new Error('RuntimeError'), { cause }); }) };
    await mountLoaded(api);
    await fireEvent.input(screen.getByLabelText('Proxy'), { target: { value: 'http://u:p@h:1' } });
    await fireEvent.click(button('Save'));
    expect((await screen.findByRole('alert')).textContent).toContain('must not contain credentials');
    expect(screen.getByTestId('proxy-error').textContent).toBe('no credentials');
    expect(button('Save').disabled).toBe(false);
  });

  test('discard reverts the draft', async () => {
    await mountLoaded({ get: vi.fn(async () => fresh()) });
    await fireEvent.input(screen.getByLabelText('Proxy'), { target: { value: 'x' } });
    await fireEvent.click(button('Discard changes'));
    expect(screen.getByLabelText('Proxy').value).toBe('');
    expect(button('Save').disabled).toBe(true);
  });

  test('restore defaults needs two clicks and applies the result', async () => {
    const defaults = fresh();
    defaults.app.density = 'compact';
    const api = { get: vi.fn(async () => fresh()), reset: vi.fn(async () => defaults) };
    await mountLoaded(api);
    await fireEvent.click(button('Restore defaults'));
    expect(api.reset).not.toHaveBeenCalled();
    await fireEvent.click(button('Click again to confirm'));
    await waitFor(() => expect(api.reset).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(prefs().density).toBe('compact'));
    expect(screen.getByRole('status').textContent).toMatch(/restored/i);
  });

  test('load failure shows the error and prefs fall back to defaults', async () => {
    const api = { get: vi.fn(async () => { throw Object.assign(new Error('boom'), { cause: { kind: 'error', message: 'cannot read settings' } }); }) };
    render(SettingsScreen, { api });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('cannot read settings');
    expect(settings.value).toBeNull();
    expect(prefs()).toEqual({ density: 'comfortable', pdfTheme: 'light', theme: 'dark' });
    expect(screen.getByRole('heading', { name: 'Launch defaults' })).toBeTruthy();
    expect(button('Save').disabled).toBe(true);
  });
});

describe('app.theme round-trip', () => {
  const appTheme = () => screen.getByRole('radiogroup', { name: 'App theme' });
  const pick = (name) => fireEvent.click(within(appTheme()).getByRole('radio', { name }));
  const checked = (name) => within(appTheme()).getByRole('radio', { name }).getAttribute('aria-checked');
  async function openAppearance(api) {
    await mountLoaded(api);
    await fireEvent.click(screen.getByRole('button', { name: 'Appearance' }));
  }

  test('defaults to dark and Save sends the chosen theme', async () => {
    const api = { get: vi.fn(async () => fresh()), save: vi.fn(async (v) => v) };
    await openAppearance(api);
    expect(checked('Dark')).toBe('true');
    await pick('Light');
    await fireEvent.click(button('Save'));
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1));
    expect(api.save.mock.calls[0][0].app.theme).toBe('light');
    await waitFor(() => expect(prefs().theme).toBe('light'));
  });

  test('Save sends system and keeps it', async () => {
    const api = { get: vi.fn(async () => fresh()), save: vi.fn(async (v) => v) };
    await openAppearance(api);
    await pick('System');
    await fireEvent.click(button('Save'));
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1));
    expect(api.save.mock.calls[0][0].app.theme).toBe('system');
    await waitFor(() => expect(prefs().theme).toBe('system'));
    expect(checked('System')).toBe('true');
  });

  test('Discard reverts the theme choice', async () => {
    await openAppearance({ get: vi.fn(async () => fresh()) });
    await pick('Light');
    expect(checked('Light')).toBe('true');
    await fireEvent.click(button('Discard changes'));
    expect(checked('Dark')).toBe('true');
    expect(button('Save').disabled).toBe(true);
  });

  test('Restore defaults applies the dark default', async () => {
    const light = fresh();
    light.app.theme = 'light';
    const api = { get: vi.fn(async () => light), reset: vi.fn(async () => fresh()) };
    await openAppearance(api);
    expect(checked('Light')).toBe('true');
    await fireEvent.click(button('Restore defaults'));
    await fireEvent.click(button('Click again to confirm'));
    await waitFor(() => expect(prefs().theme).toBe('dark'));
    expect(checked('Dark')).toBe('true');
  });
});
