import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import Inspector from '../src/lib/monitor/Inspector.svelte';
import { applyEvent, createRunState } from '../src/lib/monitor/store.svelte.js';

afterEach(cleanup);

const DIR = '/out/ex.com/20250101-000000';
const answer = {
  cause: 'nuclei is not installed',
  evidence_lines: ['nuclei not found\u001b[31m'],
  fix_steps: ['Install nuclei from Doctor'],
  settings_hint: 'paths.toolDirs',
};
const stage = (id, status) => ({ id, name: id, status });
const mount = (over = {}) => {
  const explain = vi.fn(async () => answer);
  const props = {
    run: createRunState(), dir: DIR, phase: 'ok', explain,
    stages: [stage('subs', 'ok'), stage('vuln', 'skipped'), stage('tls', 'failed')],
    ...over,
  };
  return { explain: props.explain, view: render(Inspector, props), props };
};
const button = (name) => screen.queryByRole('button', { name });

describe('Inspector explain', () => {
  test('offers failed, skipped and capped stages, and the empty run', () => {
    const run = createRunState();
    applyEvent(run, { type: 'log', level: 'warn', msg: 'stage subs output events capped at 16 bytes; further tool output omitted' });
    mount({ run });
    for (const name of ['Explain vuln', 'Explain tls', 'Explain subs', 'Explain run']) expect(button(name)).toBeTruthy();
  });

  test('a live run offers its stages but not the run', () => {
    mount({ phase: 'live' });
    expect(button('Explain vuln')).toBeTruthy();
    expect(button('Explain subs')).toBeNull();
    expect(button('Explain run')).toBeNull();
  });

  test('a run with findings and clean stages offers nothing', () => {
    const run = createRunState();
    applyEvent(run, { type: 'finding', severity: 'low', template: 't', host: 'h', url: 'u', summary: 's' });
    mount({ run, stages: [stage('subs', 'ok')] });
    expect(screen.queryByRole('button', { name: /explain/i })).toBeNull();
  });

  test('shows the labelled, sanitized answer', async () => {
    const { explain } = mount();
    await fireEvent.click(button('Explain vuln'));
    expect(explain).toHaveBeenCalledWith(DIR, 'vuln');
    expect(await screen.findByText('nuclei is not installed')).toBeTruthy();
    expect(screen.getByText(/AI suggestion/)).toBeTruthy();
    expect(screen.getByText(/operator data only/i)).toBeTruthy();
    expect(screen.getByText('nuclei not found')).toBeTruthy();
    expect(screen.getByText('Install nuclei from Doctor')).toBeTruthy();
    expect(screen.getByText('paths.toolDirs')).toBeTruthy();
  });

  test('the run button asks about no stage', async () => {
    const { explain } = mount();
    await fireEvent.click(button('Explain run'));
    expect(explain).toHaveBeenCalledWith(DIR, '');
  });

  test('a refusal is shown', async () => {
    mount({ explain: vi.fn(async () => { throw new Error('ai: AI is not allowed on this run'); }) });
    await fireEvent.click(button('Explain vuln'));
    expect((await screen.findByRole('alert')).textContent).toContain('not allowed on this run');
  });

  test('an answer for another run is dropped', async () => {
    let done;
    const { view, props } = mount({ explain: vi.fn(() => new Promise((resolve) => (done = resolve))) });
    await fireEvent.click(button('Explain vuln'));
    await view.rerender({ ...props, dir: '/out/ex.com/20250202-000000' });
    done(answer);
    await Promise.resolve();
    await Promise.resolve();
    expect(screen.queryByText('nuclei is not installed')).toBeNull();
  });
});
