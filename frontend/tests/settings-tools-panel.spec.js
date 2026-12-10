import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import ToolsHost from './fixtures/ToolsHost.svelte';

const INFO = {
  configPath: '/home/u/.config/bounty-run-desktop/settings.json',
  engineBin: '/opt/engine/bounty-run',
  engineError: '',
  appVersion: '1.2.3',
  suggestedToolDirs: ['/home/u/go/bin'],
};

const seen = () => JSON.parse(document.querySelector('[data-testid="draft"]').textContent).paths.toolDirs;
function mount({ dirs = [], errors = {}, info = INFO, onopendoctor } = {}) {
  return render(ToolsHost, {
    initial: { paths: { toolDirs: dirs } },
    errors,
    onopendoctor,
    settingsApiProp: { info: () => Promise.resolve(info) },
    launchApiProp: { version: () => Promise.resolve({ engine_version: '9.8.7', events_schema: 1 }) },
  });
}

afterEach(cleanup);

describe('ToolsPanel', () => {
  test('shows engine, versions and settings path', async () => {
    mount();
    expect(await screen.findByText('/opt/engine/bounty-run')).toBeTruthy();
    expect(await screen.findByText('9.8.7')).toBeTruthy();
    expect(screen.getByText('1.2.3')).toBeTruthy();
    expect(screen.getByText(INFO.configPath)).toBeTruthy();
  });

  test('shows the engine error instead of a path', async () => {
    mount({ info: { ...INFO, engineBin: '', engineError: 'bounty-run engine not found' } });
    expect(await screen.findByText('bounty-run engine not found')).toBeTruthy();
  });

  test('add, edit and remove directories edit the draft', async () => {
    mount({ dirs: ['/opt/a'] });
    await fireEvent.click(screen.getByRole('button', { name: 'Add directory' }));
    expect(seen()).toEqual(['/opt/a', '']);
    await fireEvent.input(screen.getByLabelText('Tool directory 2'), { target: { value: '/opt/b' } });
    expect(seen()).toEqual(['/opt/a', '/opt/b']);
    await fireEvent.click(screen.getByRole('button', { name: /Remove directory 1/ }));
    expect(seen()).toEqual(['/opt/b']);
  });

  test('quick-add chip appends the suggestion and disappears', async () => {
    mount();
    await fireEvent.click(await screen.findByRole('button', { name: 'Add /home/u/go/bin' }));
    expect(seen()).toEqual(['/home/u/go/bin']);
    expect(screen.queryByRole('button', { name: 'Add /home/u/go/bin' })).toBeNull();
  });

  test('renders the field error and the hint', () => {
    mount({ errors: { 'paths.toolDirs': 'must be an existing directory' } });
    expect(screen.getByText('must be an existing directory')).toBeTruthy();
    expect(screen.getByText(/Prepended to PATH/)).toBeTruthy();
  });

  test('Open Doctor calls back', async () => {
    const onopendoctor = vi.fn();
    mount({ onopendoctor });
    await fireEvent.click(screen.getByRole('button', { name: 'Open Doctor' }));
    expect(onopendoctor).toHaveBeenCalledTimes(1);
  });
});
