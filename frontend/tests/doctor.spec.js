import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import DoctorScreen from '../src/lib/doctor/DoctorScreen.svelte';

// Shapes match the Go doctor package's JSON (desktop/internal/doctor).
const REPORT = {
  rows: [
    { name: 'subfinder', status: 'ok', version: '2.6.0', path: '/usr/bin/subfinder', optional: false, guidance: 'go install', affects: ['subs'] },
    { name: 'whatweb', status: 'missing', version: '', path: '', optional: false, guidance: 'sudo apt install whatweb', affects: ['tech', 'headers'] },
  ],
  missing: 1,
};

afterEach(cleanup);

describe('Doctor', () => {
  test('missing tool shows affected stages', async () => {
    const api = { report: vi.fn(async () => REPORT), recheck: vi.fn() };
    render(DoctorScreen, { api });
    const row = await waitFor(() => {
      const el = document.querySelector('[data-tool="whatweb"]');
      expect(el).toBeTruthy();
      return el;
    });
    expect(within(row).getByText(/missing/i)).toBeTruthy();
    expect(within(row).getByText('tech')).toBeTruthy();
    expect(within(row).getByText('headers')).toBeTruthy();
    expect(within(row).getByText('sudo apt install whatweb')).toBeTruthy();
    expect(screen.getByText(/1 tool missing/i)).toBeTruthy();
    const ok = document.querySelector('[data-tool="subfinder"]');
    expect(within(ok).getByText('2.6.0')).toBeTruthy();
  });

  test('needs_path renders amber with the dir, missing tool has Install, no Install for ok', async () => {
    const rows = [
      { name: 'nuclei', status: 'needs_path', version: '3', path: '/home/u/go/bin/nuclei', optional: false, guidance: 'Installed at /home/u/go/bin — add it to PATH', affects: ['vuln'] },
      REPORT.rows[0],
      REPORT.rows[1],
    ];
    const api = {
      report: vi.fn(async () => ({ rows, missing: 2 })),
      recheck: vi.fn(async () => ({ rows: [], missing: 0 })),
      install: vi.fn(async () => ({ rows: [], missing: 0 })),
      installAllCore: vi.fn(async () => ({ rows: [], missing: 0 })),
    };
    render(DoctorScreen, { api });
    const np = await waitFor(() => document.querySelector('[data-tool="nuclei"]') ?? expect.fail('no row'));
    expect(np.getAttribute('data-status')).toBe('needs_path');
    expect(within(np).getByText(/needs path/i)).toBeTruthy();
    expect(np.textContent).toContain('/home/u/go/bin');
    expect(within(np).queryByRole('button', { name: /install/i })).toBeNull();
    expect(within(document.querySelector('[data-tool="subfinder"]')).queryByRole('button')).toBeNull();
    await fireEvent.click(within(document.querySelector('[data-tool="whatweb"]')).getByRole('button', { name: /install/i }));
    await waitFor(() => expect(api.install).toHaveBeenCalledWith('whatweb'));
    await waitFor(() => expect(screen.getByText(/all tools present/i)).toBeTruthy());
  });

  test('install all core calls the service; a failure is shown and the report refreshed', async () => {
    const api = {
      report: vi.fn(async () => REPORT),
      recheck: vi.fn(async () => REPORT),
      install: vi.fn(),
      installAllCore: vi.fn(async () => { throw { cause: { message: 'sudo: no tty' } }; }),
    };
    render(DoctorScreen, { api });
    await waitFor(() => expect(document.querySelector('[data-tool="whatweb"]')).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: /install all core/i }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('sudo: no tty'));
    expect(api.installAllCore).toHaveBeenCalledTimes(1);
    expect(api.recheck).toHaveBeenCalledTimes(1);
  });

  // Windows rows carry an action: a download page, or nothing to offer.
  test('a download row says Download, a row with no method has no button', async () => {
    const base = { version: '', path: '', optional: false, guidance: '', affects: [], status: 'missing' };
    const rows = [{ ...base, name: 'whatweb', action: 'download' }, { ...base, name: 'smbclient', action: 'none' }];
    const api = {
      report: vi.fn(async () => ({ rows, missing: 2 })),
      recheck: vi.fn(),
      install: vi.fn(async () => ({ rows, missing: 2 })),
      installAllCore: vi.fn(),
    };
    render(DoctorScreen, { api });
    const row = await waitFor(() => document.querySelector('[data-tool="whatweb"]') ?? expect.fail('no row'));
    expect(within(document.querySelector('[data-tool="smbclient"]')).queryByRole('button')).toBeNull();
    // Nothing here can be installed in bulk.
    expect(screen.queryByRole('button', { name: /install all core/i })).toBeNull();
    await fireEvent.click(within(row).getByRole('button', { name: 'Download' }));
    await waitFor(() => expect(api.install).toHaveBeenCalledWith('whatweb'));
  });

  test('tool output is sanitized before display', async () => {
    const rows = [{ name: 'x', status: 'error', version: '1.0\u001b[31m.0\u200b', path: '/bin/\u202ex', optional: false, guidance: 'do\u200b it\u0000', affects: [] }];
    render(DoctorScreen, { api: { report: vi.fn(async () => ({ rows, missing: 0 })), recheck: vi.fn() } });
    const row = await waitFor(() => document.querySelector('[data-tool="x"]') ?? expect.fail('no row'));
    expect(row.textContent).toContain('1.0.0');
    expect(row.textContent).toContain('do it');
    expect(row.textContent).not.toMatch(/[\u200b\u202e\u0000\u001b]/);
    expect(row.querySelector('.path').getAttribute('title')).toBe('/bin/x');
  });

  test('recheck refreshes', async () => {
    const fixed = { rows: [{ ...REPORT.rows[1], status: 'ok', version: '0.5.5', path: '/usr/bin/whatweb' }], missing: 0 };
    const api = { report: vi.fn(async () => REPORT), recheck: vi.fn(async () => fixed) };
    render(DoctorScreen, { api });
    await waitFor(() => expect(document.querySelector('[data-tool="whatweb"]')).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: /re-check/i }));
    await waitFor(() => expect(screen.getByText('0.5.5')).toBeTruthy());
    expect(api.recheck).toHaveBeenCalledTimes(1);
    expect(document.querySelector('[data-tool="subfinder"]')).toBeNull();
    expect(screen.getByText(/all tools present/i)).toBeTruthy();
  });

  test('a failed check shows the error and can be retried', async () => {
    const api = {
      report: vi.fn(async () => { throw { cause: { message: 'engine not found' } }; }),
      recheck: vi.fn(async () => REPORT),
    };
    render(DoctorScreen, { api });
    await waitFor(() => expect(screen.getByText(/engine not found/)).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: /re-check/i }));
    await waitFor(() => expect(document.querySelector('[data-tool="whatweb"]')).toBeTruthy());
    expect(screen.queryByText(/engine not found/)).toBeNull();
  });
});

describe('Doctor on Windows', () => {
  const base = { version: '', path: '', optional: true, affects: ['svcenum'] };
  const unavailable = { ...base, name: 'smbclient', status: 'unavailable', action: 'none', guidance: 'Not available on Windows' };

  test('an unavailable tool is labelled, explained and not counted as missing', async () => {
    const api = { report: vi.fn(async () => ({ rows: [unavailable], missing: 0 })), recheck: vi.fn(), install: vi.fn() };
    render(DoctorScreen, { api });
    const row = await waitFor(() => document.querySelector('[data-tool="smbclient"]') ?? expect.fail('no row'));
    expect(row.querySelector('.status').textContent).toBe('Not on Windows');
    expect(within(row).queryByRole('button')).toBeNull();
    expect(screen.getByText(/all available tools present/i)).toBeTruthy();
    expect(screen.getByRole('note').textContent).toMatch(/1 tool is not available on Windows.*expected/i);
  });

  test('no note when every tool is available', async () => {
    const api = { report: vi.fn(async () => REPORT), recheck: vi.fn() };
    render(DoctorScreen, { api });
    await waitFor(() => expect(screen.getByText(/1 tool missing/i)).toBeTruthy());
    expect(screen.queryByRole('note')).toBeNull();
  });
});

describe('Doctor without Go', () => {
  test('a Go tool offers to install Go, and Install all core covers it', async () => {
    const rows = [{ name: 'subfinder', status: 'missing', version: '', path: '', optional: false, affects: ['subs'], action: 'install_go', guidance: 'Needs Go' }];
    const api = {
      report: vi.fn(async () => ({ rows, missing: 1 })),
      recheck: vi.fn(),
      install: vi.fn(async () => ({ rows, missing: 1 })),
      installAllCore: vi.fn(async () => ({ rows, missing: 1 })),
    };
    render(DoctorScreen, { api });
    const row = await waitFor(() => document.querySelector('[data-tool="subfinder"]') ?? expect.fail('no row'));
    expect(screen.getByRole('button', { name: /install all core/i })).toBeTruthy();
    await fireEvent.click(within(row).getByRole('button', { name: 'Install Go' }));
    await waitFor(() => expect(api.install).toHaveBeenCalledWith('subfinder'));
  });
});
