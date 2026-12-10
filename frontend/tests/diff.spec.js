import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import RunsTable from '../src/lib/runs/RunsTable.svelte';
import DiffView from '../src/lib/runs/DiffView.svelte';

afterEach(cleanup);

const run = (target, stamp, status = 'ok') => ({
  Info: { Dir: `/out/${target}/${stamp}`, Target: target, Started: `2025-11-0${stamp}T10:00:00Z` },
  Status: status,
  CurrentStage: '',
  Elapsed: 65e9,
  Sev: {},
});
const row = (dir) => document.querySelector(`[data-run="${dir}"]`);

describe('RunsTable compare mode', () => {
  const runs = [run('a.com', '1'), run('a.com', '2'), run('a.com', '3'), run('b.com', '4'), run('a.com', '5', 'running')];

  test('picks two runs of one target instead of opening them', async () => {
    const onopen = vi.fn();
    const oncompare = vi.fn();
    render(RunsTable, { runs, onopen, oncompare });
    await fireEvent.click(screen.getByRole('button', { name: 'Compare runs' }));
    await fireEvent.click(row('/out/a.com/2'));
    expect(row('/out/a.com/2').getAttribute('aria-selected')).toBe('true');
    // Another target and a running run cannot be picked.
    for (const dir of ['/out/b.com/4', '/out/a.com/5']) {
      expect(row(dir).getAttribute('aria-disabled')).toBe('true');
      await fireEvent.click(row(dir));
    }
    expect(oncompare).not.toHaveBeenCalled();
    await fireEvent.keyDown(row('/out/a.com/1'), { key: 'Enter' });
    expect(oncompare).toHaveBeenCalledWith(['/out/a.com/2', '/out/a.com/1']);
    expect(onopen).not.toHaveBeenCalled();
    // The mode ends with the second pick.
    await fireEvent.click(row('/out/a.com/3'));
    expect(onopen).toHaveBeenCalled();
  });

  test('a pick can be undone and the mode cancelled', async () => {
    const onopen = vi.fn();
    const oncompare = vi.fn();
    render(RunsTable, { runs, onopen, oncompare });
    await fireEvent.click(screen.getByRole('button', { name: 'Compare runs' }));
    await fireEvent.click(row('/out/a.com/1'));
    await fireEvent.click(row('/out/a.com/1'));
    expect(row('/out/b.com/4').getAttribute('aria-disabled')).toBe('false');
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel compare' }));
    await fireEvent.click(row('/out/a.com/1'));
    expect(onopen).toHaveBeenCalledTimes(1);
    expect(oncompare).not.toHaveBeenCalled();
  });

  test('without a compare handler there is no compare button', () => {
    render(RunsTable, { runs, onopen: () => {} });
    expect(screen.queryByRole('button', { name: 'Compare runs' })).toBeNull();
  });
});

const entry = (extra) => ({ fingerprint: 'aaaaaaaaaaaa', severity: 'high', template: 'cors', name: 'CORS', url: 'https://a.com/', host: 'a.com', ...extra });
const result = {
  target_a: 'a.com',
  target_b: 'a.com',
  new: [entry({ name: '<img src=x onerror=alert(1)>' })],
  resolved: [entry({ fingerprint: 'bbbbbbbbbbbb', name: 'Gone' })],
  persisting: [],
  severity_changed: [entry({ fingerprint: 'cccccccccccc', name: 'Moved', old_severity: 'low', new_severity: 'high' })],
};
const DIRS = ['/out/a.com/20250201-000000', '/out/a.com/20250101-000000'];

describe('DiffView', () => {
  test('shows every bucket as text, with no AI call', async () => {
    const api = { diff: vi.fn(async () => result), draftRetest: vi.fn() };
    render(DiffView, { dirs: DIRS, api, onclose: () => {} });
    await waitFor(() => expect(screen.getByRole('heading', { name: 'New (1)' })).toBeTruthy());
    expect(api.diff).toHaveBeenCalledWith(...DIRS);
    for (const name of ['Resolved (1)', 'Persisting (0)', 'Severity changed (1)']) {
      expect(screen.getByRole('heading', { name })).toBeTruthy();
    }
    expect(document.querySelector('img')).toBeNull();
    expect(document.body.textContent).toContain('<img src=x onerror=alert(1)>');
    expect(document.body.textContent).toContain('low → high');
    // Older first, whatever order they were picked in.
    expect(document.body.textContent).toMatch(/20250101-000000.*20250201-000000/);
    expect(api.draftRetest).not.toHaveBeenCalled();
  });

  test('surfaces a target mismatch and closes', async () => {
    const onclose = vi.fn();
    const api = { diff: vi.fn(async () => Promise.reject(new Error('engine diff: runs are for different targets (a.com vs b.com)'))) };
    render(DiffView, { dirs: DIRS, api, onclose });
    expect((await screen.findByRole('alert')).textContent).toMatch(/different targets/);
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onclose).toHaveBeenCalled();
  });
});

describe('DiffView retest letter', () => {
  const consent = () => ({
    consent: vi.fn(async () => ({ enabled: true, allowed: false })),
    setConsent: vi.fn(async () => ({ enabled: true, allowed: true })),
  });
  const letter = { markdown: '# Retest letter: a.com\n<img src=x>', path: '/out/a.com/20250201-000000/ai/retest.md' };

  test('drafts only on click, with consent offered for both runs', async () => {
    const api = { diff: vi.fn(async () => result), draftRetest: vi.fn(async () => letter) };
    const ai = consent();
    render(DiffView, { dirs: DIRS, api, consentApi: ai, onclose: () => {} });
    const button = await screen.findByRole('button', { name: 'Draft retest letter' });
    await waitFor(() => expect(screen.getAllByRole('switch')).toHaveLength(2));
    expect(ai.consent.mock.calls.map((c) => c[0]).sort()).toEqual([...DIRS].sort());
    expect(api.draftRetest).not.toHaveBeenCalled();
    await fireEvent.click(button);
    expect(api.draftRetest).toHaveBeenCalledWith(...DIRS);
    const status = await screen.findByRole('status');
    expect(status.textContent).toMatch(/AI suggestion/);
    expect(status.textContent).toContain(letter.path);
    expect(status.querySelector('pre').textContent).toContain('<img src=x>');
    expect(document.querySelector('img')).toBeNull();
  });

  test('a refusal is shown and the diff stays', async () => {
    const api = { diff: vi.fn(async () => result), draftRetest: vi.fn(async () => Promise.reject(new Error('run x: AI is not allowed on this run'))) };
    render(DiffView, { dirs: DIRS, api, consentApi: consent(), onclose: () => {} });
    await fireEvent.click(await screen.findByRole('button', { name: 'Draft retest letter' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/not allowed/);
    expect(screen.getByRole('heading', { name: 'New (1)' })).toBeTruthy();
  });
});
