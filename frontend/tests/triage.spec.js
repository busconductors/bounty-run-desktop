import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import FindingsScreen from '../src/lib/runs/FindingsScreen.svelte';

const A = 'a'.repeat(12);
const B = 'b'.repeat(12);
const result = {
  findings: [
    { severity: 'critical', template: 't-a', name: 'Alpha', url: 'https://a.com/x', host: 'a.com', fingerprint: A },
    { severity: 'low', template: 't-b', name: 'Beta', url: 'https://a.com/y', host: 'a.com', fingerprint: B },
    { severity: 'info', template: 't-c', name: 'Gamma', url: 'https://a.com/z', host: 'a.com' },
  ],
  indexAvailable: true, pending: false, missing: false,
};
const entry = (priority, extra = {}) => ({
  priority, bountyClass: 'cors', rationale: `why ${priority}`, nextSteps: ['step one', 'step two'], suggestedStatus: 'triaged', ...extra,
});
const triaged = (fpScored) => ({
  fpScored, skipped: 1, note: '',
  entries: {
    [A]: entry(20, fpScored ? { likelyTruePositive: 0.1, fpReason: 'echoed input' } : {}),
    [B]: entry(90, fpScored ? { likelyTruePositive: 0.9 } : {}),
  },
});
const makeApi = (fpScored = true) => ({ run: vi.fn(async () => triaged(fpScored)), accept: vi.fn(async () => {}) });

const rows = () => [...document.querySelectorAll('[data-finding]')];
const row = (seq) => document.querySelector(`[data-finding="${seq}"]`);

async function open(triage) {
  render(FindingsScreen, { dir: '/o/a/1', api: { get: async () => result }, triage });
  await waitFor(() => expect(rows()).toHaveLength(3));
}
async function run(triage) {
  await open(triage);
  await fireEvent.click(screen.getByRole('button', { name: 'AI triage' }));
  await waitFor(() => expect(row(2).textContent).toContain('90'));
}

afterEach(cleanup);

describe('triage', () => {
  test('runs only when asked', async () => {
    const triage = makeApi();
    await open(triage);
    expect(triage.run).not.toHaveBeenCalled();
    expect(screen.queryByRole('columnheader', { name: /ai/i })).toBeNull();
  });

  test('badges priority, sorts by it and dims a likely false positive without hiding it', async () => {
    const triage = makeApi();
    await run(triage);
    expect(triage.run).toHaveBeenCalledWith('/o/a/1');
    expect(row(1).classList.contains('likely-fp')).toBe(true);
    expect(row(2).classList.contains('likely-fp')).toBe(false);
    await fireEvent.click(screen.getByRole('columnheader', { name: /ai/i }));
    expect(rows().map((r) => r.dataset.finding)).toEqual(['2', '1', '3']);
    // The severity is the scanner's.
    expect(row(1).textContent.toLowerCase()).toContain('crit');
  });

  test('shows the suggestion and writes notes only on accept', async () => {
    const triage = makeApi();
    await run(triage);
    await fireEvent.click(row(1));
    expect(screen.getByText('AI suggestion')).toBeTruthy();
    expect(screen.getByText('why 20')).toBeTruthy();
    expect(screen.getByText('step two')).toBeTruthy();
    expect(screen.getByText('Likely true positive: 10% (echoed input)')).toBeTruthy();
    expect(triage.accept).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Accept into tracker notes' }));
    expect(triage.accept).toHaveBeenCalledWith('/o/a/1', A);
    expect(await screen.findByText('Added to the tracker notes.')).toBeTruthy();
    await fireEvent.click(row(2));
    expect(screen.queryByText('Added to the tracker notes.')).toBeNull();
  });

  test('without evidence consent there is no FP score and nothing is dimmed', async () => {
    await run(makeApi(false));
    expect(document.querySelector('.likely-fp')).toBeNull();
    await fireEvent.click(row(1));
    expect(screen.getByText('FP scoring needs evidence consent.')).toBeTruthy();
  });

  test('says why triage failed', async () => {
    await open({ run: async () => Promise.reject(new Error('ai: AI is not allowed on this run')), accept: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'AI triage' }));
    expect(await screen.findByText('ai: AI is not allowed on this run')).toBeTruthy();
  });
});

describe('triage without stored evidence', () => {
  test('says there was nothing to score, not that consent is missing', async () => {
    const answer = triaged(true);
    delete answer.entries[B].likelyTruePositive;
    await run({ run: async () => answer, accept: vi.fn() });
    await fireEvent.click(row(2));
    expect(screen.getByText('No stored evidence to score.')).toBeTruthy();
  });
});
