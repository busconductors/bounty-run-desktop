import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import AIHost from './fixtures/AIHost.svelte';
import { resetSettingsStore, settings } from '../src/lib/settings/store.svelte.js';

const VENICE = 'deepseek-v4-1-flash-1017';
const NOTICE = 'Private mode - contractual no-retention, runs on partner GPUs';

const ai = () => ({
  enabled: false, provider: 'venice', model: { fast: VENICE, prose: VENICE, critical: VENICE },
  endpoint: '', sendBodies: false, runCapTokens: 200000,
});
const INFO = {
  venice: { provider: 'venice', source: 'none', keyRequired: true, notice: NOTICE, endpoint: 'https://api.venice.ai/api/v1', model: { fast: VENICE, prose: VENICE, critical: VENICE }, keyringError: '' },
  anthropic: { provider: 'anthropic', source: 'env', keyRequired: true, notice: '', endpoint: '', model: { fast: 'claude-haiku-5-5', prose: 'claude-sonnet-5-5', critical: 'claude-opus-5-5' }, keyringError: '' },
};

const draft = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent);
const fakeApi = (over = {}) => ({
  keyStatus: vi.fn(async (p) => INFO[p]),
  setKey: vi.fn(async (p) => ({ ...INFO[p], source: 'keyring' })),
  clearKey: vi.fn(async (p) => ({ ...INFO[p], source: 'none' })),
  test: vi.fn(async () => ({ provider: 'venice', model: VENICE, inputTokens: 9, outputTokens: 4 })),
  ...over,
});
function mount(over = {}, saved = ai()) {
  settings.value = { ai: saved };
  settings.loaded = true;
  const aiApi = fakeApi(over);
  render(AIHost, { initial: { ai: ai() }, aiApi });
  return aiApi;
}

beforeEach(resetSettingsStore);
afterEach(cleanup);

describe('AIPanel', () => {
  test('is off by default and shows the privacy notice and key status', async () => {
    mount();
    expect(screen.getByRole('switch', { name: 'Enable AI features' }).getAttribute('aria-checked')).toBe('false');
    expect(await screen.findByText(NOTICE)).toBeTruthy();
    expect(screen.getByText('Not set')).toBeTruthy();
  });

  test('a key goes to the keyring call only, never into the draft', async () => {
    const api = mount();
    await screen.findByText('Not set');
    const input = screen.getByLabelText('API key');
    expect(input.type).toBe('password');
    await fireEvent.input(input, { target: { value: 'sk-ui-secret' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Set key' }));
    expect(api.setKey).toHaveBeenCalledWith('venice', 'sk-ui-secret');
    expect(await screen.findByText('Set (OS keyring)')).toBeTruthy();
    expect(input.value).toBe('');
    expect(JSON.stringify(draft())).not.toContain('sk-ui-secret');
  });

  test('clear removes a stored key', async () => {
    const api = mount({ keyStatus: vi.fn(async () => ({ ...INFO.venice, source: 'keyring' })) });
    await screen.findByText('Set (OS keyring)');
    await fireEvent.click(screen.getByRole('button', { name: 'Clear key' }));
    expect(api.clearKey).toHaveBeenCalledWith('venice');
    expect(await screen.findByText('Not set')).toBeTruthy();
  });

  test('switching provider loads its default models and drops the endpoint', async () => {
    mount();
    await screen.findByText(NOTICE);
    await fireEvent.input(screen.getByLabelText('Endpoint'), { target: { value: 'https://old.example/v1' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Anthropic' }));
    expect(await screen.findByText('From ANTHROPIC_API_KEY')).toBeTruthy();
    expect(draft().ai).toMatchObject({ provider: 'anthropic', endpoint: '', model: INFO.anthropic.model });
    expect(screen.queryByText(NOTICE)).toBeNull();
  });

  test('test connection reports the result', async () => {
    mount();
    await screen.findByText(NOTICE);
    await fireEvent.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText(`Connected: ${VENICE} (9 in, 4 out tokens)`)).toBeTruthy();
  });

  test('test connection shows the failure', async () => {
    mount({ test: vi.fn(async () => Promise.reject({ cause: { message: 'HTTP 401' } })) });
    await screen.findByText(NOTICE);
    await fireEvent.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText('HTTP 401')).toBeTruthy();
  });

  test('test connection waits for unsaved changes to be saved', async () => {
    mount({}, { ...ai(), provider: 'ollama' });
    await screen.findByText(NOTICE);
    expect(screen.getByRole('button', { name: 'Test connection' }).disabled).toBe(true);
    expect(screen.getByText('Save first: the test uses the saved settings.')).toBeTruthy();
  });
});
