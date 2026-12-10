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
