import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import ConsentBar from '../src/lib/ai/ConsentBar.svelte';

const info = (over = {}) => ({
  allowed: false, enabled: true, sendBodies: false, unredacted: false, bodiesAllowed: false,
  provider: 'venice', notice: 'Private mode', ...over,
});
const toggle = () => screen.getByRole('switch', { name: 'Allow AI on this run' });
const mount = (value, setConsent = vi.fn()) => {
  const api = { consent: vi.fn(async () => value), setConsent };
  render(ConsentBar, { dir: '/o/a/1', api });
  return api;
};

afterEach(cleanup);

describe('ConsentBar', () => {
  test('is off by default and records the choice for this run', async () => {
    const api = mount(info(), vi.fn(async () => info({ allowed: true })));
    await screen.findByText('Nothing from this run is sent.');
    expect(toggle().getAttribute('aria-checked')).toBe('false');
    await fireEvent.click(toggle());
    expect(api.setConsent).toHaveBeenCalledWith('/o/a/1', true);
    expect(await screen.findByText('Metadata only. Private mode')).toBeTruthy();
    expect(toggle().getAttribute('aria-checked')).toBe('true');
  });

  test('is disabled while AI is off', async () => {
    mount(info({ enabled: false }));
    expect(await screen.findByText('Turn AI on in Settings first.')).toBeTruthy();
    expect(toggle().disabled).toBe(true);
  });

  test('says when bodies are included', async () => {
    mount(info({ allowed: true, sendBodies: true, bodiesAllowed: true }));
    expect(await screen.findByText('Request and response bodies may be sent. Private mode')).toBeTruthy();
  });

  test('says why an unredacted run never sends bodies', async () => {
    mount(info({ allowed: true, sendBodies: true, unredacted: true }));
    expect(await screen.findByText('Metadata only: this run kept unredacted evidence. Private mode')).toBeTruthy();
  });

  test('a failed save leaves the toggle off and shows why', async () => {
    mount(info(), vi.fn(async () => Promise.reject(new Error('read-only disk'))));
    await screen.findByText('Nothing from this run is sent.');
    await fireEvent.click(toggle());
    expect(await screen.findByText('read-only disk')).toBeTruthy();
    expect(toggle().getAttribute('aria-checked')).toBe('false');
  });

  test('renders nothing without a run', () => {
    render(ConsentBar, { dir: '', api: {} });
    expect(screen.queryByRole('switch')).toBeNull();
  });
});
