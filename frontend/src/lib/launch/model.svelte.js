// Launch form state and the pure rules behind it. Values live in this
// in-memory object only: nothing here (proxy and headers included) is ever
// written to storage, cookies, the URL or logs.

// Tiers in ceiling order, as the engine reports them (introspect stages).
export const TIERS = Object.freeze(['passive', 'active', 'intrusive']);
// Tier marker shapes from the UI spec: passive / active / intrusive.
export const TIER_GLYPH = Object.freeze({ passive: '□', active: '◧', intrusive: '▨' });

// Mirrors engine.MinRateLimit / engine.MaxRateLimit (Go enforces them too).
export const RATE_MIN = 0.1;
export const RATE_MAX = 1000;

export const PRESET_LABELS = Object.freeze({ quick: 'Quick', standard: 'Standard', deep: 'Deep', custom: 'Custom' });
export const DEFAULT_PRESET = 'standard';

const DOMAIN = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/;

// Port of engine.NormalizeTarget: the domain, or null when it is not one.
export function normalizeTarget(input) {
  let t = String(input ?? '').trim().toLowerCase();
  const scheme = t.indexOf('://');
  if (scheme >= 0) t = t.slice(scheme + 3);
  t = t.split('/')[0].split(':')[0].replace(/\.+$/, '');
  return DOMAIN.test(t) ? t : null;
}

// True when every dotted part is a decimal octet 0-255 (no leading zeros,
// matching Python ipaddress). Used by classifyTarget for IPv4 and CIDR.
function isIPv4(s) {
  const parts = String(s).split('.');
  if (parts.length !== 4) return false;
  return parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255);
}

// Port of the engine's classify_target: an ip, a cidr, a domain, or invalid.
// IPv4 only — an IPv6 address or CIDR is invalid (matches the engine). The
// returned value is the trimmed, lowercased target the engine receives.
export function classifyTarget(input) {
  const t = String(input ?? '').trim().toLowerCase();
  if (isIPv4(t)) return { kind: 'ip', value: t };
  const slash = t.indexOf('/');
  if (slash >= 0) {
    const addr = t.slice(0, slash);
    const prefix = t.slice(slash + 1);
    if (isIPv4(addr) && /^(0|[1-9]\d?|3[0-2]|[12]\d)$/.test(prefix) && Number(prefix) <= 32) {
      return { kind: 'cidr', value: t };
    }
    // a scheme-stripped URL like example.com/path still classifies by host
  }
  const domain = normalizeTarget(input);
  // Fail closed, as the engine does: a "domain" that is really an IPv4 means a
  // malformed CIDR (10.0.0.5/33) or ip:port — reject it rather than scan a host
  // the user did not mean.
  if (domain && !isIPv4(domain)) return { kind: 'domain', value: domain };
  return { kind: 'invalid', value: '' };
}

export function withinCeiling(tier, ceiling) {
  return TIERS.indexOf(tier) <= TIERS.indexOf(ceiling);
}

// Trimmed, non-empty lines of a textarea.
export function lines(text) {
  return String(text ?? '')
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
}

// '' means no limit (0); otherwise a finite number in [RATE_MIN, RATE_MAX].
export function parseRate(text) {
  const s = String(text ?? '').trim();
  if (s === '') return { value: 0, error: '' };
  const n = /^\d+(\.\d+)?$/.test(s) ? Number(s) : NaN;
  if (!Number.isFinite(n) || n < RATE_MIN || n > RATE_MAX) {
    return { value: 0, error: `Rate limit must be between ${RATE_MIN} and ${RATE_MAX} requests per second.` };
  }
  return { value: n, error: '' };
}

// '' means engine default (0); otherwise a positive whole number.
export function parseCount(text, label) {
  const s = String(text ?? '').trim();
  if (s === '') return { value: 0, error: '' };
  const n = /^\d{1,7}$/.test(s) ? Number(s) : 0;
  return n > 0 ? { value: n, error: '' } : { value: 0, error: `${label} must be a positive whole number.` };
}

export const SEVERITIES = Object.freeze(['info', 'low', 'medium', 'high', 'critical']);

// CSV of nuclei severities with one toggled, in canonical order, deduped.
export function toggleSeverity(csv, severity, on) {
  const set = new Set(String(csv ?? '').split(',').map((s) => s.trim().toLowerCase()).filter(Boolean));
  if (on) set.add(severity);
  else set.delete(severity);
  return SEVERITIES.filter((s) => set.has(s)).join(',');
}

// '' means engine default (nil); otherwise a whole number 0..100 (0 is real).
export function parseRetries(text) {
  const s = String(text ?? '').trim();
  if (s === '') return { value: null, error: '' };
  const n = /^\d{1,3}$/.test(s) ? Number(s) : NaN;
  if (!Number.isInteger(n) || n > 100) return { value: null, error: 'Retries must be a whole number from 0 to 100.' };
  return { value: n, error: '' };
}

const numText = (n) => (n ? String(n) : '');

// The settings-backed form fields for a settings `launch` object. Missing
// keys (or no object at all) give the built-in defaults.
function settingsFields(d) {
  const l = d ?? {};
  return {
    preset: l.Preset || DEFAULT_PRESET,
    intensity: l.Intensity || 'intrusive',
    proxy: l.Proxy ?? '',
    userAgent: l.UserAgent ?? '',
    rateLimit: numText(l.RateLimit),
    threads: numText(l.Threads),
    timeout: numText(l.Timeout),
    wordlist: l.Wordlist ?? '',
    resolvers: l.Resolvers ?? '',
    dnsRate: numText(l.DNSRate),
    maxHosts: numText(l.MaxHosts),
    nucleiSeverity: l.NucleiSeverity ?? '',
    nucleiC: numText(l.NucleiC),
    nucleiTimeout: numText(l.NucleiTimeout),
    maxParamURLs: numText(l.MaxParamURLs),
    retries: l.Retries == null ? '' : String(l.Retries),
    evidenceMaxBody: numText(l.EvidenceMaxBody),
    noTrack: l.NoTrack === true,
    preparedBy: l.PreparedBy ?? '',
    team: l.Team ?? '',
  };
}

// `defaults` is the settings `launch` object; undefined gives the built-in
// defaults.
export function createForm(defaults) {
  const form = $state({
    target: '',
    enabled: [],
    advanced: false,
    headers: '',
    scopeAllow: '',
    scopeDeny: '',
    client: '',
    engagement: '',
    verifyTLS: false,
    noOAST: false,
    noEvidence: false,
    evidenceUnredacted: false,
    noSubsCache: false,
    ipintelOffline: false,
    allowPrivate: false,
    allowPublic: false,
    refreshIPIntel: false,
    ...settingsFields(defaults),
  });
  return form;
}

// Resets the settings-backed fields to `defaults`. Target, stages, headers,
// scope, client and engagement are left alone. A preset change does not touch
// `enabled` here: the caller (LaunchForm) re-applies the preset's stages, as
// it does when the user picks a preset.
export function applyDefaults(form, defaults) {
  Object.assign(form, settingsFields(defaults));
}

// Input problems the form can see before asking the backend.
export function localErrors(form) {
  const errors = {};
  if (classifyTarget(form.target).kind === 'invalid') errors.target = 'Not a valid domain, IP, or CIDR.';
  const rate = parseRate(form.rateLimit).error;
  if (rate) errors.rateLimit = rate;
  const timeout = parseCount(form.timeout, 'Timeout').error;
  if (timeout) errors.timeout = timeout;
  const threads = parseCount(form.threads, 'Threads').error;
  if (threads) errors.threads = threads;
  for (const [key, label] of [
    ['dnsRate', 'DNS rate'],
    ['maxHosts', 'Max hosts'],
    ['nucleiC', 'Nuclei concurrency'],
    ['nucleiTimeout', 'Nuclei timeout'],
    ['maxParamURLs', 'Max param URLs'],
    ['evidenceMaxBody', 'Evidence max body'],
  ]) {
    const e = parseCount(form[key], label).error;
    if (e) errors[key] = e;
  }
  const retries = parseRetries(form.retries).error;
  if (retries) errors.retries = retries;
  if (form.enabled.length === 0) errors.stages = 'Select at least one stage.';
  return errors;
}

// The catalog.Request the backend previews and starts. Option keys are the
// engine.Options Go field names.
export function buildRequest(form) {
  return {
    options: {
      Target: form.target.trim(),
      Intensity: form.intensity,
      Proxy: form.proxy.trim(),
      Headers: lines(form.headers),
      ScopeAllow: lines(form.scopeAllow),
      ScopeDeny: lines(form.scopeDeny),
      RateLimit: parseRate(form.rateLimit).value,
      UserAgent: form.userAgent.trim(),
      Client: form.client.trim(),
      Engagement: form.engagement.trim(),
      PreparedBy: form.preparedBy.trim(),
      Timeout: parseCount(form.timeout).value,
      Threads: parseCount(form.threads).value,
      VerifyTLS: form.verifyTLS,
      NoOAST: form.noOAST,
      NoEvidence: form.noEvidence,
      EvidenceUnredacted: form.evidenceUnredacted,
      NoSubsCache: form.noSubsCache,
      IPIntelOffline: form.ipintelOffline,
      AllowPrivate: form.allowPrivate,
      AllowPublic: form.allowPublic,
      Wordlist: form.wordlist.trim(),
      Resolvers: form.resolvers.trim(),
      DNSRate: parseCount(form.dnsRate).value,
      MaxHosts: parseCount(form.maxHosts).value,
      NucleiSeverity: form.nucleiSeverity.trim(),
      NucleiC: parseCount(form.nucleiC).value,
      NucleiTimeout: parseCount(form.nucleiTimeout).value,
      MaxParamURLs: parseCount(form.maxParamURLs).value,
      Retries: parseRetries(form.retries).value,
      EvidenceMaxBody: parseCount(form.evidenceMaxBody).value,
      NoTrack: form.noTrack,
      Team: form.team.trim(),
      RefreshIPIntel: form.refreshIPIntel,
    },
    stages: [...form.enabled],
  };
}

// Writes the changes of a policy patch (catalog.Change) into the form. The
// result is only a filled form: it is previewed and launched as usual.
export function applyChanges(form, changes) {
  for (const { field, after } of changes) {
    if (field === 'program') form.client = after[0] ?? '';
    else if (field === 'scopeAllow' || field === 'scopeDeny' || field === 'headers') form[field] = after.join('\n');
    else if (field === 'rateLimit') form.rateLimit = after[0];
    else if (field === 'intensity') form.intensity = after[0];
    else if (field === 'stages') {
      form.enabled = [...after];
      form.preset = 'custom';
    }
  }
}

// The ids a preset enables, limited to what this engine offers.
export function presetSelection(presets, id, known) {
  const preset = presets.find((p) => p.id === id);
  return preset ? preset.stages.filter((s) => known.includes(s)) : null;
}

// Display-only shell quoting for the argv preview.
export function shellQuote(arg) {
  return /^[A-Za-z0-9_./,:=@%+-]+$/.test(arg) ? arg : `'${arg.replaceAll("'", `'\\''`)}'`;
}
