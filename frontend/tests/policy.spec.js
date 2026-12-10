import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import PolicyDialog from '../src/lib/launch/PolicyDialog.svelte';
import { applyChanges, createForm } from '../src/lib/launch/model.svelte.js';

const change = (field, label, before, after, raises = false, why = '') => ({ field, label, before, after, raises, why });
const CHANGES = [
  change('scopeDeny', 'Scope deny', [], ['blog.ex.com']),
  change('headers', 'Headers', [], ['X-Bug-Bounty: me']),
  change('rateLimit', 'Rate limit (req/s)', ['10'], ['5']),
  change('intensity', 'Intensity ceiling', ['active'], ['intrusive'], true, 'lets more intrusive stages run'),
  change('stages', 'Stages', ['subs', 'vuln'], ['subs']),
];

function setup() {
  const form = createForm();
  Object.assign(form, { target: 'ex.com', enabled: ['subs', 'vuln'], intensity: 'active', rateLimit: '10' });
  const api = {
    parsePolicy: vi.fn(async () => ({ changes: CHANGES, errors: [{ field: 'scopeDeny[1]', message: '"x/y": no path' }] })),
    preview: vi.fn(async (r) => ({ argv: ['bounty-run', r.options.Target, `--intensity=${r.options.Intensity}`], env_names: [] })),
  };
  const onclose = vi.fn();
  render(PolicyDialog, { api, form, onclose });
  return { form, api, onclose };
}

async function parse() {
  await fireEvent.input(screen.getByRole('textbox', { name: 'Program policy' }), { target: { value: 'the policy' } });
  await fireEvent.click(screen.getByRole('button', { name: 'Read policy' }));
  await screen.findByText('Intensity ceiling');
}

const box = (name) => screen.getByRole('checkbox', { name: `Apply ${name}` });

afterEach(cleanup);

describe('PolicyDialog', () => {
  test('diffs each field, highlights a raise and leaves it unticked', async () => {
    const { api, form } = setup();
    await parse();
    expect(api.parsePolicy.mock.calls[0][1]).toBe('the policy');
    expect(api.parsePolicy.mock.calls[0][0].options.Target).toBe('ex.com');
    const raised = document.querySelector('[data-change="intensity"]');
    expect(raised.classList.contains('raises')).toBe(true);
    expect(raised.textContent).toContain('lets more intrusive stages run');
    expect(box('Intensity ceiling').checked).toBe(false);
    expect(box('Scope deny').checked).toBe(true);
    expect(screen.getByText('scopeDeny[1]: "x/y": no path')).toBeTruthy();
    // The command previews exactly what is ticked.
    await waitFor(() => expect(document.querySelector('.argv').textContent).toContain('--intensity=active'));
    expect(form.rateLimit).toBe('10');
  });

  test('applies only what is ticked, and never launches', async () => {
    const { form, onclose } = setup();
    await parse();
    await fireEvent.click(box('Headers'));
    await fireEvent.click(screen.getByRole('button', { name: 'Apply to form' }));
    expect(form.scopeDeny).toBe('blog.ex.com');
    expect(form.rateLimit).toBe('5');
    expect(form.enabled).toEqual(['subs']);
    expect(form.preset).toBe('custom');
    expect(form.headers).toBe('');
    expect(form.intensity).toBe('active');
    expect(onclose).toHaveBeenCalled();
  });

  test('a raise applies once the user ticks it', async () => {
    const { form } = setup();
    await parse();
    await fireEvent.click(box('Intensity ceiling'));
    await waitFor(() => expect(document.querySelector('.argv').textContent).toContain('--intensity=intrusive'));
    await fireEvent.click(screen.getByRole('button', { name: 'Apply to form' }));
    expect(form.intensity).toBe('intrusive');
  });

  test('applyChanges maps every field', () => {
    const form = createForm();
    applyChanges(form, [change('program', 'Client', [''], ['Acme']), change('scopeAllow', 'Scope allow', [], ['a.com', '*.a.com'])]);
    expect([form.client, form.scopeAllow]).toEqual(['Acme', 'a.com\n*.a.com']);
  });
});
