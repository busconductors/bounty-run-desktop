import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import SubmissionDrawer from '../src/lib/runs/SubmissionDrawer.svelte';
import FindingsScreen from '../src/lib/runs/FindingsScreen.svelte';

const FP = 'a'.repeat(12);
const draft = {
  title: '<img src=x> CORS', summary: 'Sum', cvss_vector: 'CVSS:3.1/AV:N', severity_rationale: 'Why',
  steps: ['one', 'two'], impact: 'Imp', remediation: 'Fix', references: ['https://ex.org/a'],
  fingerprint: FP, bodiesSent: false, cached: false, model: 'm1', provider: 'venice',
};
const makeApi = (over = {}) => ({
  draft: vi.fn(async () => draft),
  exportMarkdown: vi.fn(async () => '/o/a/1/ai/submission.md'),
  markSubmitted: vi.fn(async () => {}),
  ...over,
});

afterEach(cleanup);

describe('SubmissionDrawer', () => {
  test('shows the draft as a labelled AI suggestion, as text', async () => {
    const api = makeApi();
    render(SubmissionDrawer, { dir: '/o/a/1', fp: FP, api });
    expect(await screen.findByText('<img src=x> CORS')).toBeTruthy();
    expect(document.querySelector('img')).toBeNull();
    expect(screen.getByText('AI suggestion')).toBeTruthy();
    expect(screen.getByText('two')).toBeTruthy();
    expect(screen.getByText('Metadata only was sent.')).toBeTruthy();
    expect(api.draft).toHaveBeenCalledWith('/o/a/1', FP, false, false);
  });

  test('changes no status until Mark submitted is clicked', async () => {
    const api = makeApi();
    render(SubmissionDrawer, { dir: '/o/a/1', fp: FP, api });
    await screen.findByText('Sum');
    await fireEvent.click(screen.getByRole('button', { name: 'Export Markdown' }));
    expect(await screen.findByText('Saved to /o/a/1/ai/submission.md')).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Redraft' }));
    await waitFor(() => expect(api.draft).toHaveBeenLastCalledWith('/o/a/1', FP, false, true));
    expect(api.markSubmitted).not.toHaveBeenCalled();
    await fireEvent.click(await screen.findByRole('button', { name: 'Mark submitted' }));
    expect(api.markSubmitted).toHaveBeenCalledWith('/o/a/1', FP);
    expect(await screen.findByText('Marked submitted in the tracker.')).toBeTruthy();
  });

  test('says why a draft failed', async () => {
    const api = makeApi({ draft: vi.fn(async () => Promise.reject(new Error('ai: AI is not allowed on this run'))) });
    render(SubmissionDrawer, { dir: '/o/a/1', fp: FP, api });
    expect(await screen.findByText('ai: AI is not allowed on this run')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Mark submitted' })).toBeNull();
  });
});

const result = {
  findings: [
    { severity: 'high', template: 't-a', name: 'Alpha', url: 'https://a.com/x', host: 'a.com', fingerprint: FP, evidencePath: '/o/e' },
    { severity: 'low', template: 't-b', name: 'Beta', url: 'https://a.com/y', host: 'a.com' },
  ],
  indexAvailable: true, pending: false, missing: false,
};
const row = (seq) => document.querySelector(`[data-finding="${seq}"]`);

describe('FindingsScreen submissions', () => {
  test('offers a draft only for a row with evidence', async () => {
    const submissions = makeApi();
    render(FindingsScreen, { dir: '/o/a/1', api: { get: async () => result }, submissions });
    await waitFor(() => expect(row(2)).toBeTruthy());
    await fireEvent.click(row(2));
    expect(screen.queryByRole('button', { name: 'Draft submission' })).toBeNull();
    await fireEvent.click(row(1));
    expect(submissions.draft).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Use critical model' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Draft submission' }));
    expect(submissions.draft).toHaveBeenCalledWith('/o/a/1', FP, true, false);
    await fireEvent.click(await screen.findByRole('button', { name: 'Close' }));
    expect(screen.queryByText('AI suggestion')).toBeNull();
  });
});

describe('FindingsScreen drawer', () => {
  test('closes when another finding is selected, so it cannot be marked by mistake', async () => {
    render(FindingsScreen, { dir: '/o/a/1', api: { get: async () => result }, submissions: makeApi() });
    await waitFor(() => expect(row(2)).toBeTruthy());
    await fireEvent.click(row(1));
    await fireEvent.click(screen.getByRole('button', { name: 'Draft submission' }));
    await screen.findByRole('button', { name: 'Mark submitted' });
    await fireEvent.click(row(2));
    expect(screen.queryByRole('button', { name: 'Mark submitted' })).toBeNull();
  });
});
