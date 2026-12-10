import { afterEach, describe, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import PanelHost from './fixtures/PanelHost.svelte';

const launch = (over = {}) => ({
  Preset: 'standard', Intensity: 'intrusive', Proxy: '', UserAgent: '', RateLimit: 0, Threads: 0, Timeout: 0,
  Wordlist: '', Resolvers: '', DNSRate: 0, MaxHosts: 0, NucleiSeverity: '', NucleiC: 0, NucleiTimeout: 0,
  MaxParamURLs: 0, Retries: null, EvidenceMaxBody: 0, NoTrack: false, PreparedBy: '', Team: '', ...over,
});

let seen;
function mount(over = {}, errors = {}) {
  const draft = { launch: launch(over) };
  seen = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent).launch;
  render(PanelHost, { initial: draft, errors });
}

afterEach(cleanup);

describe('LaunchDefaultsPanel', () => {
  test('edits flow into the draft', async () => {
    mount();
    await fireEvent.click(screen.getByRole('radio', { name: /deep/i }));
    await fireEvent.click(screen.getByRole('radio', { name: /active/i }));
    await fireEvent.input(screen.getByLabelText('Proxy'), { target: { value: 'http://127.0.0.1:8080' } });
    await fireEvent.input(screen.getByLabelText('Rate limit (req/s)'), { target: { value: '2.5' } });
    await fireEvent.input(screen.getByLabelText('Threads'), { target: { value: '12' } });
    await fireEvent.input(screen.getByLabelText('Team'), { target: { value: 'Red' } });
    await fireEvent.click(screen.getByLabelText('Severity high'));
    await fireEvent.click(screen.getByLabelText('Severity low'));
    await fireEvent.click(screen.getByLabelText('Track findings'));
    await fireEvent.click(screen.getByRole('button', { name: 'VPN profile' }));
    expect(seen()).toMatchObject({
      Preset: 'deep', Intensity: 'active', Proxy: 'http://127.0.0.1:8080', RateLimit: 2.5, Threads: 12, Team: 'Red',
      NucleiSeverity: 'low,high', NoTrack: true, DNSRate: 300,
    });
    expect(screen.getByLabelText('DNS rate').value).toBe('300');
  });

  test('default intensity is intrusive and each tier is explained', async () => {
    mount();
    expect(screen.getByRole('radio', { name: /intrusive/i }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByTestId('tier-note').textContent).toMatch(/intrusive/i);
    await fireEvent.click(screen.getByRole('radio', { name: /passive/i }));
    expect(screen.getByTestId('tier-note').textContent).toMatch(/passive/i);
  });

  test('retries: empty is null, 0 is a number', async () => {
    mount({ Retries: 3 });
    const input = screen.getByLabelText('Retries');
    expect(input.value).toBe('3');
    await fireEvent.input(input, { target: { value: '' } });
    expect(seen().Retries).toBeNull();
    await fireEvent.input(input, { target: { value: '0' } });
    expect(seen().Retries).toBe(0);
    expect(input.value).toBe('0');
  });

  test('numeric fields: empty is 0, junk is not stored', async () => {
    mount({ Threads: 5 });
    const input = screen.getByLabelText('Threads');
    await fireEvent.input(input, { target: { value: '' } });
    expect(seen().Threads).toBe(0);
    await fireEvent.input(input, { target: { value: 'abc' } });
    expect(seen().Threads).toBe(0);
    expect(screen.getByText(/Enter a whole number|Enter a number/)).toBeTruthy();
  });

  test('field errors render and the proxy hint is shown', () => {
    mount({}, { 'launch.Proxy': 'must not contain credentials', 'launch.Retries': 'must be between 0 and 100' });
    expect(screen.getByText('must not contain credentials')).toBeTruthy();
    expect(screen.getByText('must be between 0 and 100')).toBeTruthy();
    expect(screen.getByText(/No credentials/)).toBeTruthy();
  });
});
