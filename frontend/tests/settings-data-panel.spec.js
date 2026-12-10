import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import DataHost from './fixtures/DataHost.svelte';
import LaunchForm from '../src/lib/launch/LaunchForm.svelte';
import { buildRequest, createForm } from '../src/lib/launch/model.svelte.js';
import { consumeRefreshFlag, resetSessionSeed, seedSessionForm, sessionForm } from '../src/lib/launch/session.svelte.js';
import { resetSettingsStore, settings } from '../src/lib/settings/store.svelte.js';

const seen = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent).data;
function mount(api = {}, flag = false) {
  return render(DataHost, {
    initial: { data: { refreshIPIntelNextRun: flag } },
    settingsApiProp: { info: () => Promise.resolve({ outputsRoot: '/home/u/outputs' }), openOutputs: vi.fn(() => Promise.resolve()), ...api },
  });
}

afterEach(cleanup);

describe('DataPanel', () => {
  test('shows the root and opens it', async () => {
    const openOutputs = vi.fn(() => Promise.resolve());
    mount({ openOutputs });
    expect(await screen.findByText('/home/u/outputs')).toBeTruthy();
    expect(screen.getByText(/Set \$BOUNTY_OUTPUTS/)).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Open folder' }));
    expect(openOutputs).toHaveBeenCalledTimes(1);
  });

  test('open failure is shown inline', async () => {
    mount({ openOutputs: () => Promise.reject(new Error('no handler')) });
    await fireEvent.click(screen.getByRole('button', { name: 'Open folder' }));
    expect(await screen.findByText('no handler')).toBeTruthy();
  });

  test('checkbox edits the draft', async () => {
    mount();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Refresh IP-intel feeds on the next run' }));
    expect(seen().refreshIPIntelNextRun).toBe(true);
  });
});

describe('one-shot IP-intel refresh', () => {
  beforeEach(() => {
    resetSessionSeed();
    resetSettingsStore();
    sessionForm.refreshIPIntel = false;
    sessionForm.target = '';
    sessionForm.enabled = [];
  });

  const load = (flag) => {
    settings.value = { launch: {}, data: { refreshIPIntelNextRun: flag } };
    settings.loaded = true;
  };

  test('seeding pre-checks the form when the flag is on', () => {
    seedSessionForm({}, { refreshIPIntelNextRun: true });
    expect(sessionForm.refreshIPIntel).toBe(true);
    expect(buildRequest(sessionForm).options.RefreshIPIntel).toBe(true);
  });

  test('seeding leaves it off when the flag is off', () => {
    seedSessionForm({}, { refreshIPIntelNextRun: false });
    expect(sessionForm.refreshIPIntel).toBe(false);
    expect(buildRequest(createForm()).options.RefreshIPIntel).toBe(false);
  });

  test('a successful start clears the flag and unchecks the form', async () => {
    load(true);
    sessionForm.refreshIPIntel = true;
    const api = { clearRefreshIPIntel: vi.fn(() => Promise.resolve()) };
    await consumeRefreshFlag({ options: { RefreshIPIntel: true } }, api);
    expect(api.clearRefreshIPIntel).toHaveBeenCalledTimes(1);
    expect(sessionForm.refreshIPIntel).toBe(false);
    expect(settings.value.data.refreshIPIntelNextRun).toBe(false);
  });

  test('a request without the refresh, or a setting that is off, does not clear', async () => {
    const api = { clearRefreshIPIntel: vi.fn(() => Promise.resolve()) };
    load(true);
    await consumeRefreshFlag({ options: { RefreshIPIntel: false } }, api);
    load(false);
    await consumeRefreshFlag({ options: { RefreshIPIntel: true } }, api);
    expect(api.clearRefreshIPIntel).not.toHaveBeenCalled();
  });

  test('a failure to clear is swallowed', async () => {
    load(true);
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const api = { clearRefreshIPIntel: vi.fn(() => Promise.reject(new Error('disk'))) };
    await expect(consumeRefreshFlag({ options: { RefreshIPIntel: true } }, api)).resolves.toBeUndefined();
  });
});

describe('LaunchForm start hook', () => {
  const STAGES = [{ id: 'subs', num: 1, title: 'SUBS', tier: 'passive', caps: [], opt_in: false }];
  const fake = (start) => ({
    stages: async () => STAGES,
    modifiers: async () => [],
    presets: async () => [{ id: 'quick', stages: ['subs'] }, { id: 'standard', stages: ['subs'] }, { id: 'deep', stages: ['subs'] }],
    doctor: async () => ({ tools: [], missing_by_stage: {} }),
    version: async () => ({ engine_version: '1', events_schema: 1 }),
    preview: async (req) => ({ target: req.options.Target, argv: ['x', ...(req.options.RefreshIPIntel ? ['--refresh-ipintel'] : [])], env_names: [], warnings: [], scope: { default: true, allow: [], deny: [] }, run_dir: '/o' }),
    start,
  });
  async function go(api, onstarted) {
    const form = createForm();
    form.refreshIPIntel = true;
    render(LaunchForm, { api, form, onstarted });
    await fireEvent.input(await screen.findByLabelText('Target'), { target: { value: 'example.com' } });
    const btn = await screen.findByRole('button', { name: /launch scan/i });
    await waitFor(() => expect(btn.disabled).toBe(false));
    expect(await screen.findByText(/--refresh-ipintel/)).toBeTruthy();
    await fireEvent.click(btn);
  }

  test('success reports the request that was started', async () => {
    const onstarted = vi.fn();
    await go(fake(async () => ({ id: 'a', dir: '/d' })), onstarted);
    await waitFor(() => expect(onstarted).toHaveBeenCalledTimes(1));
    expect(onstarted.mock.calls[0][0].options.RefreshIPIntel).toBe(true);
  });

  test('failure does not report a start', async () => {
    const onstarted = vi.fn();
    const api = fake(vi.fn(async () => { throw new Error('boom'); }));
    await go(api, onstarted);
    await waitFor(() => expect(api.start).toHaveBeenCalled());
    await screen.findByText(/boom/);
    expect(onstarted).not.toHaveBeenCalled();
  });
});
