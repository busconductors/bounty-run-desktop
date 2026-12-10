import { afterEach, describe, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import AppearanceHost from './fixtures/AppearanceHost.svelte';

const seen = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent).app;
const mount = (app = {}, errors = {}) =>
  render(AppearanceHost, { initial: { app: { density: 'comfortable', pdfTheme: 'light', ...app } }, errors });

afterEach(cleanup);

describe('AppearancePanel', () => {
  test('edits flow into the draft', async () => {
    mount();
    await fireEvent.click(screen.getByRole('radio', { name: 'Compact' }));
    await fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    expect(seen()).toEqual({ density: 'compact', pdfTheme: 'dark' });
  });

  test('reflects the draft and shows errors and the theme note', () => {
    mount({ density: 'compact' }, { 'app.density': 'bad density', 'app.pdfTheme': 'bad theme' });
    expect(screen.getByRole('radio', { name: 'Compact' }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByText('bad density')).toBeTruthy();
    expect(screen.getByText('bad theme')).toBeTruthy();
    expect(screen.getByText(/dark-only/i)).toBeTruthy();
  });
});
