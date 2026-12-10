// Backend calls. Like window.js, this is the only place that reaches Go: bound
// service methods are called by fully qualified name (Wails v3 Call.ByName).
// internal/bridge/services/services_test.go checks every name below exists.
import { Call } from '@wailsio/runtime';
import { onEvent } from './window.js';

const PKG = 'github.com/busconductors/bounty-run-desktop/internal/bridge/services';

const call = (method, ...args) => Call.ByName(`${PKG}.${method}`, ...args);

// The Launch screen's backend: engine stages, presets, tools, preview, start.
export const launchApi = Object.freeze({
  stages: () => call('Launch.Stages'),
  modifiers: () => call('Launch.Modifiers'),
  presets: () => call('Launch.Presets'),
  doctor: () => call('Launch.Doctor'),
  version: () => call('Launch.Version'),
  preview: (request) => call('Launch.Preview', request),
  start: (request) => call('Launch.Start', request),
  parsePolicy: (request, text) => call('Launch.ParsePolicy', request, text),
});

export const runsApi = Object.freeze({
  list: () => call('Runs.ListRuns'),
  runId: (dir) => call('Runs.RunID', dir),
  attach: (dir) => call('Runs.Attach', dir),
  detach: (dir) => call('Runs.Detach', dir),
  skip: (dir, stage) => call('Runs.Skip', dir, stage),
  cancel: (dir) => call('Runs.Cancel', dir),
  hardKill: (dir) => call('Runs.HardKill', dir),
  engineLogTail: (dir, n) => call('Runs.EngineLogTail', dir, n),
  explain: (dir, stage) => call('Runs.Explain', dir, stage),
  diff: (dirA, dirB) => call('Runs.Diff', dirA, dirB),
  draftRetest: (dirA, dirB) => call('Runs.DraftRetest', dirA, dirB),
});

// The Doctor screen's backend: tool rows with status, guidance and affected stages.
export const doctorApi = Object.freeze({
  report: () => call('Doctor.Report'),
  recheck: () => call('Doctor.Recheck'),
  install: (name) => call('Doctor.Install', name),
  installAllCore: () => call('Doctor.InstallAllCore'),
});

// The Findings view's backend: a run's findings, with evidence links when the run has an index.
export const findingsApi = Object.freeze({
  get: (dir) => call('Findings.GetFindings', dir),
});

// The submission drawer's backend. Drafting and exporting never touch the
// tracker; markSubmitted is the one call here that does.
export const submissionsApi = Object.freeze({
  draft: (dir, fp, useCritical, redraft) => call('Findings.DraftSubmission', dir, fp, useCritical, redraft),
  exportMarkdown: (dir, fp) => call('Findings.ExportSubmission', dir, fp),
  markSubmitted: (dir, fp) => call('Tracker.SetStatus', dir, fp, 'submitted'),
});

// AI triage. run assesses the findings; accept is the one call that writes, to
// the finding's tracker notes.
export const triageApi = Object.freeze({
  run: (dir) => call('Findings.Triage', dir),
  accept: (dir, fp) => call('Findings.AcceptTriage', dir, fp),
});

// The report viewer's backend: which report files a run has, and opening a
// Markdown report in the OS default app. summary.html itself is served by the
// asset server under /reports/ (see lib/reports/ReportFrame.svelte).
export const reportsApi = Object.freeze({
  available: (dir) => call('Reports.Available', dir),
  openExternal: (dir, name) => call('Reports.OpenExternal', dir, name),
  exportPDF: (dir, theme) => call('Reports.ExportPDF', dir, theme),
  draftSummary: (dir, tone) => call('Reports.DraftSummary', dir, tone),
  fillNarratives: (dir) => call('Reports.FillNarratives', dir),
});

// The Settings screen's backend: persisted launch defaults and app preferences.
export const settingsApi = Object.freeze({
  get: () => call('Settings.Get'),
  defaults: () => call('Settings.Defaults'),
  save: (s) => call('Settings.Save', s),
  reset: () => call('Settings.Reset'),
  info: () => call('Settings.Info'),
  openOutputs: () => call('Settings.OpenOutputs'),
  clearRefreshIPIntel: () => call('Settings.ClearRefreshIPIntel'),
  systemDark: () => call('Settings.SystemDark'),
  setWindowTheme: (resolved) => call('Settings.SetWindowTheme', resolved),
});

// The AI panel and per-run consent. No call returns an API key.
export const aiApi = Object.freeze({
  keyStatus: (provider) => call('AI.KeyStatus', provider),
  setKey: (provider, key) => call('AI.SetKey', provider, key),
  clearKey: (provider) => call('AI.ClearKey', provider),
  test: () => call('AI.Test'),
  consent: (dir) => call('AI.Consent', dir),
  setConsent: (dir, allow) => call('AI.SetConsent', dir, allow),
});

// Calls back with true/false each time the OS theme changes (Go forwards the
// portal's ThemeChanged as app:system-theme {dark}). Returns the unsubscribe.
export const onSystemTheme = (callback) => onEvent('app:system-theme', (payload) => callback(Boolean(payload?.dark)));
