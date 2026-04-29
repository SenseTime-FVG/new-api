# @ddaaee11/openclaw-route-api-cli

通过用户名调用 `GET /api/free-token?username=...`。

- `--target native` 时，把返回的 provider 配置写入 OpenClaw 配置文件
- `--target tencent` 时，不修改配置文件，直接输出 provider 配置 JSON

## 用法

```bash
npx -y @ddaaee11/openclaw-route-api-cli <username>
```

也可以覆盖基础地址和配置文件路径：

```bash
npx -y @ddaaee11/openclaw-route-api-cli <username> \
  --base-url https://routeapi.net \
  --config ~/.openclaw/openclaw.json
```

输出腾讯侧需要的 JSON：

```bash
npx -y @ddaaee11/openclaw-route-api-cli <username> --target tencent
```

## 环境变量

- `NEWAPI_BASE_URL`: new-api 服务地址
- `OPENCLAW_CONFIG_PATH`: OpenClaw 配置文件路径
- `OPENCLAW_PROVIDER_NAME`: 写入到 `models.providers` 下的 provider 名称，默认 `route-api`

## 行为

- 调用 `GET /api/free-token?username=<username>`
- `target=native` 时：
- 读取现有 OpenClaw 配置文件
- 先备份为 `openclaw.json.bak.<timestamp>`
- 写入 `models.providers.route-api`
- 将 `agents.defaults.model.primary` 更新为 `route-api/<modelId>`
- `target=tencent` 时：
- 不读写本地配置文件
- 直接输出 provider JSON，格式例如：

```json
{
  "provider": "route-api",
  "baseUrl": "http://routeapi.net/v1",
  "apiKey": "sk-oHSsrldoXROascxxxdxxxl",
  "api": "openai-completions",
  "models": [
    {
      "id": "gpt-4o-mini",
      "name": "gpt-4o-mini",
      "contextWindow": 128000,
      "maxTokens": 8096
    },
    {
      "id": "gpt-5.4",
      "name": "gpt-5.4"
    }
  ]
}
```

## 开发

```bash
node cli.mjs <username>
```
