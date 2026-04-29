#!/usr/bin/env node

import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";

const DEFAULT_BASE_URL = process.env.NEWAPI_BASE_URL || "https://routeapi.net";
const DEFAULT_PROVIDER_NAME = process.env.OPENCLAW_PROVIDER_NAME || "route-api";
const CACHE_DIR = path.join(os.homedir(), ".openclaw");
const DEFAULT_CONFIG_PATH = path.join(CACHE_DIR, "openclaw.json");

function log(message) {
  console.log(`\x1b[36m[route-api]\x1b[0m ${message}`);
}

function parseArgs(argv) {
  const args = argv.slice(2);
  const options = {
    username: "",
    baseUrl: DEFAULT_BASE_URL,
    configPath: process.env.OPENCLAW_CONFIG_PATH || DEFAULT_CONFIG_PATH,
    target: "native",
    help: false,
  };

  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i];
    if (!arg) {
      continue;
    }
    if (arg === "-h" || arg === "--help" || arg === "help") {
      options.help = true;
      continue;
    }
    if (arg === "--base-url") {
      options.baseUrl = args[i + 1] || "";
      i += 1;
      continue;
    }
    if (arg === "--config") {
      options.configPath = args[i + 1] || "";
      i += 1;
      continue;
    }
    if (arg === "--target") {
      options.target = args[i + 1] || "";
      i += 1;
      continue;
    }
    if (!options.username) {
      options.username = arg;
      continue;
    }
    throw new Error(`unknown argument: ${arg}`);
  }

  return options;
}

function printHelp() {
  console.log(`
  用法: npx -y @ddaaee11/openclaw-route-api-cli <username>

  参数:
    <username>   已存在的 route-api 用户名

  选项:
    --base-url   覆盖 new-api 服务地址，默认 ${DEFAULT_BASE_URL}
    --config     覆盖 OpenClaw 配置路径，默认 ${DEFAULT_CONFIG_PATH}
    --target     输出目标，支持 native / tencent，默认 native
    -h, --help   显示帮助信息
`);
}

async function requestJson(baseUrl, requestPath, { method = "GET", headers = {} } = {}) {
  const response = await fetch(`${baseUrl}${requestPath}`, {
    method,
    headers,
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

  if (!response.ok) {
    const message =
      data?.message ||
      data?.error ||
      data?.raw ||
      `Request failed with status ${response.status}`;
    const error = new Error(`${method} ${requestPath} failed: ${message}`);
    error.status = response.status;
    error.response = data;
    throw error;
  }

  if (data?.success === false) {
    const error = new Error(data.message || `${method} ${requestPath} failed`);
    error.status = response.status;
    error.response = data;
    throw error;
  }

  return data;
}

async function updateOpenClawConfig(configPath, providerConfig) {
  const backupPath = `${configPath}.bak.${Date.now()}`;
  const rawConfig = await fs.readFile(configPath, "utf8");

  await fs.writeFile(backupPath, rawConfig, "utf8");

  const config = JSON.parse(rawConfig);
  if (!config.models || typeof config.models !== "object") {
    config.models = {};
  }
  if (!config.models.providers || typeof config.models.providers !== "object") {
    config.models.providers = {};
  }

  config.models.providers[DEFAULT_PROVIDER_NAME] = providerConfig;

  if (!config.agents || typeof config.agents !== "object") {
    config.agents = {};
  }
  if (!config.agents.defaults || typeof config.agents.defaults !== "object") {
    config.agents.defaults = {};
  }
  if (!config.agents.defaults.model || typeof config.agents.defaults.model !== "object") {
    config.agents.defaults.model = {};
  }

  const selectedModelId = providerConfig?.models?.[0]?.id;
  if (typeof selectedModelId === "string" && selectedModelId.trim()) {
    const nextPrimary = `${DEFAULT_PROVIDER_NAME}/${selectedModelId.trim()}`;
    const previousPrimary =
      typeof config.agents.defaults.model.primary === "string" && config.agents.defaults.model.primary.trim()
        ? config.agents.defaults.model.primary.trim()
        : null;
    const fallbackPrimary =
      previousPrimary && !previousPrimary.startsWith(`${DEFAULT_PROVIDER_NAME}/`)
        ? previousPrimary
        : null;
    const existingFallbacks = Array.isArray(config.agents.defaults.model.fallbacks)
      ? config.agents.defaults.model.fallbacks
          .filter((item) => typeof item === "string" && item.trim())
          .map((item) => item.trim())
      : [];

    config.agents.defaults.model.primary = nextPrimary;
    config.agents.defaults.model.fallbacks = [...new Set([...existingFallbacks, fallbackPrimary].filter(Boolean))];
  }

  await fs.writeFile(configPath, `${JSON.stringify(config, null, 2)}\n`, "utf8");

  return { configPath, backupPath };
}

function validateBundle(bundle) {
  const providerConfig = bundle?.provider;
  if (!providerConfig?.baseUrl || !providerConfig?.apiKey || !Array.isArray(providerConfig?.models) || providerConfig.models.length === 0) {
    throw new Error("Failed to get provider config from /api/free-token.");
  }
  return providerConfig;
}

function buildTencentConfig(providerConfig) {
  const normalizedProvider =
    typeof providerConfig?.provider === "string" && providerConfig.provider.trim()
      ? providerConfig.provider.trim()
      : DEFAULT_PROVIDER_NAME;
  const normalizedBaseUrl =
    typeof providerConfig?.baseUrl === "string" && providerConfig.baseUrl.trim() ? providerConfig.baseUrl.trim() : "";
  const normalizedApiKey =
    typeof providerConfig?.apiKey === "string" && providerConfig.apiKey.trim() ? providerConfig.apiKey.trim() : "";

  return {
    provider: normalizedProvider,
    base_url: normalizedBaseUrl,
    api_key: normalizedApiKey,
    ...providerConfig,
  };
}

async function main() {
  const options = parseArgs(process.argv);
  if (options.help) {
    printHelp();
    return;
  }

  if (!options.username || !options.username.trim()) {
    throw new Error("username is required");
  }
  if (!options.baseUrl || !options.baseUrl.trim()) {
    throw new Error("base url is required");
  }
  if (!options.target || !options.target.trim()) {
    throw new Error("target is required");
  }

  const target = options.target.trim();
  if (!["native", "tencent"].includes(target)) {
    throw new Error(`unsupported target: ${target}`);
  }

  if (target === "native" && (!options.configPath || !options.configPath.trim())) {
    throw new Error("config path is required");
  }

  const username = options.username.trim();
  log(`正在获取用户 ${username} 的 route-api 配置，target=${target}`);

  const encodedUsername = encodeURIComponent(username);
  const result = await requestJson(options.baseUrl.trim(), `/api/free-token?username=${encodedUsername}`);
  const bundle = result?.data;
  const providerConfig = validateBundle(bundle);

  if (target === "tencent") {
    console.log(JSON.stringify(buildTencentConfig(providerConfig), null, 2));
    return;
  }

  const updateResult = await updateOpenClawConfig(options.configPath.trim(), providerConfig);

  console.log(
    JSON.stringify(
      {
        username,
        provider: DEFAULT_PROVIDER_NAME,
        configPath: updateResult.configPath,
        backupPath: updateResult.backupPath,
        result: providerConfig,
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
