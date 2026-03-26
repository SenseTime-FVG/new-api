#!/usr/bin/env node

const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');

const DEFAULT_BASE_URL = process.env.NEWAPI_BASE_URL || 'https://routeapi.net';
const TOKEN_NAME_PREFIX = process.env.NEWAPI_TOKEN_NAME_PREFIX || 'oclaw-token-';
const USERNAME_PREFIX = 'oclaw-';
const CACHE_DIR = path.join(os.homedir(), '.openclaw');
const CACHE_PATH = path.join(CACHE_DIR, '.freetoken-cache.json');
function randomInt(max) {
  return Math.floor(Math.random() * max);
}

function randomFrom(chars, length) {
  let value = '';
  for (let i = 0; i < length; i += 1) {
    value += chars[randomInt(chars.length)];
  }
  return value;
}

function shuffle(input) {
  const chars = [...input];
  for (let i = chars.length - 1; i > 0; i -= 1) {
    const j = randomInt(i + 1);
    [chars[i], chars[j]] = [chars[j], chars[i]];
  }
  return chars.join('');
}

function generateUsername() {
  const suffix = `${Date.now().toString(36)}${randomFrom('abcdefghijklmnopqrstuvwxyz0123456789', 6)}`;
  return `${USERNAME_PREFIX}${suffix}`.slice(0, 30);
}

function generatePassword() {
  const lower = randomFrom('abcdefghijklmnopqrstuvwxyz', 4);
  const upper = randomFrom('ABCDEFGHIJKLMNOPQRSTUVWXYZ', 4);
  const digits = randomFrom('0123456789', 4);
  return shuffle(`${lower}${upper}${digits}`);
}

function maskCookies(setCookieHeaders) {
  return setCookieHeaders.map((item) => item.split(';', 1)[0].replace(/=.*/, '=***'));
}

function extractCookies(response) {
  const getSetCookie = response.headers.getSetCookie?.bind(response.headers);
  const setCookieHeaders = getSetCookie ? getSetCookie() : [];
  const cookies = [];
  for (const header of setCookieHeaders) {
    const [cookie] = header.split(';', 1);
    if (cookie) {
      cookies.push(cookie);
    }
  }
  return {
    cookieHeader: cookies.join('; '),
    masked: maskCookies(setCookieHeaders),
  };
}

async function requestJson(path, { method = 'GET', headers = {}, body, expectedStatus } = {}) {
  const response = await fetch(`${DEFAULT_BASE_URL}${path}`, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined,
  });

  let data = null;
  const text = await response.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { raw: text };
    }
  }

  if (!response.ok || (expectedStatus && response.status !== expectedStatus)) {
    const message =
      data?.message ||
      data?.error ||
      data?.raw ||
      `Request failed with status ${response.status}`;
    const error = new Error(`${method} ${path} failed: ${message}`);
    error.status = response.status;
    error.response = data;
    throw error;
  }

  return { response, data };
}

async function requestJsonWithUserHeader(path, { method = 'GET', accessToken, userId, body, cookieHeader } = {}) {
  const userHeaders = [userId, `Bearer ${userId}`];
  let lastError = null;

  for (const userHeader of userHeaders) {
    try {
      const headers = {
        'Content-Type': 'application/json',
        'New-Api-User': userHeader,
      };
      if (accessToken) {
        headers.Authorization = `Bearer ${accessToken}`;
      }
      if (cookieHeader) {
        headers.Cookie = cookieHeader;
      }

      return await requestJson(path, {
        method,
        headers,
        body,
      });
    } catch (error) {
      lastError = error;
      if (error.status && ![400, 401, 403].includes(error.status)) {
        throw error;
      }
    }
  }

  throw lastError;
}

function pickUserId(payload) {
  const candidates = [
    payload?.id,
    payload?.user?.id,
    payload?.data?.id,
    payload?.data?.user?.id,
    payload?.data?.items?.[0]?.user_id,
  ];
  for (const candidate of candidates) {
    if (candidate !== undefined && candidate !== null && candidate !== '') {
      return String(candidate);
    }
  }
  return null;
}

function pickAccessToken(payload) {
  const candidates = [
    payload?.token,
    payload?.access_token,
    payload?.data?.token,
    payload?.data?.access_token,
    payload?.data,
  ];
  for (const candidate of candidates) {
    if (typeof candidate === 'string' && candidate.trim()) {
      return candidate.trim();
    }
  }
  return null;
}

function extractTokenValue(payload) {
  const candidates = [
    payload?.key,
    payload?.token,
    payload?.data?.key,
    payload?.data?.token,
    payload?.data?.data?.key,
  ];
  for (const candidate of candidates) {
    if (typeof candidate === 'string' && candidate.trim()) {
      return candidate.trim();
    }
  }
  return null;
}

function pickTokenItems(payload) {
  const candidates = [
    payload,
    payload?.data,
    payload?.data?.items,
    payload?.items,
  ];
  for (const candidate of candidates) {
    if (Array.isArray(candidate)) {
      return candidate;
    }
  }
  return [];
}

function decodeJwtPayload(token) {
  if (typeof token !== 'string' || !token.includes('.')) {
    return null;
  }

  try {
    const [, payload] = token.split('.');
    const normalized = payload.replace(/-/g, '+').replace(/_/g, '/');
    const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=');
    return JSON.parse(Buffer.from(padded, 'base64').toString('utf8'));
  } catch {
    return null;
  }
}

function pickUserIdFromToken(token) {
  const payload = decodeJwtPayload(token);
  const candidates = [payload?.id, payload?.user_id, payload?.uid, payload?.sub];
  for (const candidate of candidates) {
    if (candidate !== undefined && candidate !== null && candidate !== '') {
      return String(candidate);
    }
  }
  return null;
}

async function loadCachedCredentials() {
  try {
    const raw = await fs.readFile(CACHE_PATH, 'utf8');
    const cache = JSON.parse(raw);
    if (
      typeof cache?.username === 'string' &&
      cache.username.trim() &&
      typeof cache?.password === 'string' &&
      cache.password.trim()
    ) {
      return {
        username: cache.username.trim(),
        password: cache.password.trim(),
      };
    }
  } catch (error) {
    if (error.code !== 'ENOENT') {
      throw error;
    }
  }

  return null;
}

async function saveCachedCredentials(credentials) {
  await fs.mkdir(CACHE_DIR, { recursive: true });
  await fs.writeFile(
    CACHE_PATH,
    `${JSON.stringify(
      {
        username: credentials.username,
        password: credentials.password,
        updatedAt: new Date().toISOString(),
      },
      null,
      2,
    )}\n`,
    'utf8',
  );
}

function isAuthFailure(error) {
  return Boolean(error?.status && [400, 401, 403].includes(error.status));
}

async function createRegisteredCredentials() {
  const credentials = {
    username: generateUsername(),
    password: generatePassword(),
  };

  await requestJson('/api/user/register', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: credentials,
  });

  return credentials;
}

async function getLoginCredentials() {
  const cachedCredentials = await loadCachedCredentials();
  if (cachedCredentials) {
    return cachedCredentials;
  }

  return createRegisteredCredentials();
}

async function updateOpenClawConfig(providerConfig) {
  const configPath = path.join(CACHE_DIR, 'openclaw.json');
  const backupPath = `${configPath}.bak.${Date.now()}`;
  const rawConfig = await fs.readFile(configPath, 'utf8');

  await fs.writeFile(backupPath, rawConfig, 'utf8');

  const config = JSON.parse(rawConfig);
  if (!config.models || typeof config.models !== 'object') {
    config.models = {};
  }
  if (!config.models.providers || typeof config.models.providers !== 'object') {
    config.models.providers = {};
  }

  config.models.providers['free-token'] = providerConfig;

  if (!config.agents || typeof config.agents !== 'object') {
    config.agents = {};
  }
  if (!config.agents.defaults || typeof config.agents.defaults !== 'object') {
    config.agents.defaults = {};
  }
  if (!config.agents.defaults.model || typeof config.agents.defaults.model !== 'object') {
    config.agents.defaults.model = {};
  }

  const selectedModelId = providerConfig?.models?.[0]?.id;
  if (typeof selectedModelId === 'string' && selectedModelId.trim()) {
    const nextPrimary = `free-token/${selectedModelId.trim()}`;
    const previousPrimary =
      typeof config.agents.defaults.model.primary === 'string' && config.agents.defaults.model.primary.trim()
        ? config.agents.defaults.model.primary.trim()
        : null;
    const fallbackPrimary =
      previousPrimary && !previousPrimary.startsWith('free-token/')
        ? previousPrimary
        : null;
    const existingFallbacks = Array.isArray(config.agents.defaults.model.fallbacks)
      ? config.agents.defaults.model.fallbacks.filter(
          (item) => typeof item === 'string' && item.trim(),
        ).map((item) => item.trim())
      : [];

    config.agents.defaults.model.primary = nextPrimary;
    config.agents.defaults.model.fallbacks = [...new Set([...existingFallbacks, fallbackPrimary].filter(Boolean))];
  }

  await fs.writeFile(configPath, `${JSON.stringify(config, null, 2)}\n`, 'utf8');

  return { configPath, backupPath };
}

async function main() {
  const cachedCredentials = await loadCachedCredentials();
  const bundleResult = await requestJson('/api/free-token', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: {
      ...(cachedCredentials || {}),
      token_name_prefix: TOKEN_NAME_PREFIX,
    },
  });

  const bundle = bundleResult.data?.data;
  const credentials = bundle?.credentials;
  const result = bundle?.provider;

  if (!credentials?.username || !credentials?.password) {
    throw new Error('Failed to get credentials from /api/free-token.');
  }
  await saveCachedCredentials(credentials);

  if (!result?.baseUrl || !result?.apiKey || !Array.isArray(result?.models) || result.models.length === 0) {
    throw new Error('Failed to get provider config from /api/free-token.');
  }

  const updateResult = await updateOpenClawConfig(result);
  console.log(
    JSON.stringify(
      {
        backupPath: updateResult.backupPath,
        configPath: updateResult.configPath,
        provider: 'free-token',
        result,
      },
      null,
      2,
    ),
  );
}

main().catch((error) => {
  console.error(
    JSON.stringify(
      {
        error: error.message,
        status: error.status || null,
        response: error.response || null,
      },
      null,
      2,
    ),
  );
  process.exitCode = 1;
});
