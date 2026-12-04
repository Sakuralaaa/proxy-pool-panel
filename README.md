# proxy-pool-panel · 公开代理池面板

一个可以用 Docker 一键部署的**公开免费 SOCKS5 代理池**：自动从 30 多个公开列表收集代理，在你自己的服务器上持续检测、打分、筛选，并通过带密钥的订阅接口输出。它能直接作为 [Resin](https://github.com/Resinat/Resin) 的远程订阅源使用。

- 单个 Go 静态二进制，内存占用低，并发检测
- 纯 Go SQLite（`modernc.org/sqlite`）保存状态，不需要外部数据库
- 内置 Web 面板（go:embed，无前端构建），明暗主题
- 镜像支持 `linux/amd64` 和 `linux/arm64`，非 root 运行

> **所有抓取和检测都在你自己的容器里进行。** GitHub Actions 只负责测试、构建和发布镜像，不包含任何定时抓取任务。

![概览](docs/screenshots/dashboard.png)

<details>
<summary>更多截图</summary>

| 代理列表 | 订阅源 |
|---|---|
| ![代理列表](docs/screenshots/proxies.png) | ![订阅源](docs/screenshots/sources.png) |
| **API 密钥** | **暗色主题** |
| ![API 密钥](docs/screenshots/keys.png) | ![暗色](docs/screenshots/dashboard-dark.png) |

</details>

## 功能

**订阅源**
- 内置 31 个公开列表（27 个 SOCKS5，4 个可选的 SOCKS4/HTTP 默认关闭），每个都标明“上游已检测/未检测”
- 面板中可以添加、编辑、启用/停用、删除订阅源，手动触发抓取，并查看每个源的最近抓取时间、条目数、新增数、存活数和错误
- 抓取间隔可配置（默认 30 分钟）
- 能识别各种格式：`host:port`、`socks5://`、`socks5h://`、`socks4a://`、`http(s)://`、`user:pass@host:port`、`host:port:user:pass`，以及夹杂其它文字的行
- 跨源去重，并记录每个代理被哪些源列出；内网和回环地址会被自动丢弃

**检测（核心）**
- 两步检测：① 代理握手（SOCKS5 支持无认证和用户名/密码认证；也支持 SOCKS4/4a 和 HTTP CONNECT）；② 通过代理向检测地址发起一次真实的 HTTPS 请求（默认 `https://www.cloudflare.com/cdn-cgi/trace`）
- 记录延迟（ms）、出口 IP、成功/失败和失败阶段
- 滚动成功率（默认取最近 10 次）和连续失败次数
- 连续失败 N 次（默认 5）后归档或删除；归档超过一定时长后，如果订阅源再次列出它，会自动恢复检测
- 存活代理优先检测、检测更频繁（默认 10 分钟一次），失效代理按退避间隔检测（默认 60 分钟 × 失败次数，最多 3 倍）
- 并发数、超时、各类间隔都可以在面板里修改，立即生效
- 按需测速：对选中的代理或延迟最低的前 N 个，通过代理下载测速文件来计算吞吐
- 国家和 ASN 信息来自 DB-IP Lite 离线库（CC BY 4.0，无需许可证密钥），启动时下载、每月更新；下载失败不影响其它功能

**面板**
- 管理员登录（`ADMIN_PASSWORD`）
- 概览：已收集/存活/待检测数量、延迟分布、国家分布、按来源统计、最近检测与抓取时间
- 代理列表：可按协议、国家（支持 `!CN` 排除）、最大延迟、最低成功率、仅存活、来源、最近检测时间、关键词筛选，支持排序和分页
- 可一键复制筛选结果，也可导出为 TXT、`socks5://` 行、JSON 或 Clash YAML
- 订阅源管理、设置、API 密钥（多个密钥，支持备注、吊销、删除，并统计调用次数）

## 快速开始

### docker run

```bash
docker run -d --name proxy-pool-panel --restart unless-stopped \
  -p 8080:8080 \
  -v proxy-pool-data:/data \
  -e ADMIN_PASSWORD='换成你的强密码' \
  -e API_KEY='ppk_换成一串足够长的随机字符' \
  ghcr.io/sakuralaaa/proxy-pool-panel:latest
```

打开 `http://服务器IP:8080` 并登录。启动约 2 秒后会开始首次抓取，随后持续检测。第一批存活代理通常在一两分钟内出现，几万条全部检测一遍大约需要 20–40 分钟，具体取决于并发数和网络。

> 如果没有设置 `ADMIN_PASSWORD`，程序会自动生成一个密码，并在每次启动时打印到日志（`docker logs proxy-pool-panel`）。

### docker compose（推荐：面板 + Resin）

仓库自带 [`docker-compose.yml`](docker-compose.yml)：

```bash
# 只运行面板
docker compose up -d
# 面板 + Resin 网关
docker compose --profile resin up -d
```

建议在同目录新建 `.env`，把各项密钥换成随机值：

```env
ADMIN_PASSWORD=换成你的强密码
API_KEY=ppk_一串足够长的随机字符
RESIN_ADMIN_TOKEN=resin-管理密码
RESIN_PROXY_TOKEN=resin-代理密码
```

## 配合 Resin 使用（推荐）

[Resin](https://github.com/Resinat/Resin) 能把大量节点汇聚成**一个稳定的代理入口**，并支持粘性会话。本项目负责“找代理、测代理”，Resin 负责“用代理”，分工如下：

```
公开列表 ──抓取──▶ proxy-pool-panel ──/sub/resin──▶ Resin ──socks5h://:2260──▶ 你的爬虫
                   (检测 / 打分 / 筛选)              (统一入口 / 粘性 / 自动切换)
```

1. 用上面的 compose 一起启动两个服务（`--profile resin`）。
2. 打开 Resin 管理页 `http://服务器IP:2260`，用 `RESIN_ADMIN_TOKEN` 登录，在 **订阅管理** 中添加一个远程订阅：
   ```
   http://panel:8080/sub/resin?key=<API_KEY>&max_latency=3000&min_success=0.6
   ```
   `panel` 是 compose 内部的服务名。如果 Resin 部署在其他机器上，请换成面板的公网地址。
3. 爬虫统一连接 Resin 入口：
   ```bash
   # 普通轮换（每个请求由 Resin 选择节点）
   curl --proxy socks5h://服务器IP:2260 -U "Default:<RESIN_PROXY_TOKEN>" https://api.ipify.org

   # 需要稳定出口 IP（如登录态会话）：使用粘性账号 Default.<账号名>
   curl --proxy socks5h://服务器IP:2260 -U "Default.job42:<RESIN_PROXY_TOKEN>" https://api.ipify.org
   ```
   同一个 `Default.<账号名>` 会尽量复用同一个出口 IP；节点失效时，Resin 会自动切换。

> 订阅参数决定了 Resin 拿到的代理质量。可以根据需要调整 `max_latency`、`min_success`、`country` 等，例如只要美国和日本：`&country=us,jp`。

## 直接拉取（不用 Resin）

除了作为订阅源，也可以让脚本直接通过 API 密钥拉取代理：

```bash
KEY=ppk_xxx
HOST=http://服务器IP:8080

# 随机拿一条（默认只返回存活代理）
curl "$HOST/api/proxy/random?key=$KEY&country=us"
# → socks5://1.2.3.4:1080

# 在 Python 里用（需要 pip install "requests[socks]"）
# proxy = requests.get(f"{HOST}/api/proxy/random?key={KEY}&max_latency=2000").text.strip()
# requests.get(url, proxies={"http": proxy.replace("socks5://","socks5h://"), "https": proxy.replace("socks5://","socks5h://")})
```

## API

### 认证

| 类型 | 方式 |
|---|---|
| 订阅 / 拉取接口 | API 密钥：查询参数 `?key=…`，或请求头 `X-API-Key: …`（也接受 `Authorization: Bearer …`）。密钥在面板的“API 密钥”页创建，只在创建时显示一次。也可以用 `API_KEY` 环境变量预置一个。 |
| 管理接口 `/admin/api/*` | 面板登录后的会话 Cookie；修改类请求还需要带请求头 `X-Requested-With: ppp` |

### 通用过滤参数

| 参数 | 说明 | 示例 |
|---|---|---|
| `protocol` | `socks5` / `socks4` / `http`，可用逗号分隔多个 | `socks5` |
| `country` | ISO 国家代码，逗号分隔；前缀 `!` 表示排除 | `us,jp` 或 `!cn` |
| `max_latency` | 最大延迟（ms） | `1500` |
| `min_success` | 最低滚动成功率，0–1（写 60 也会按 60% 处理） | `0.6` |
| `min_speed` | 最低测速结果（KB/s，只对测过速的代理有效） | `500` |
| `alive` | 默认 `1` 只返回存活代理；`0` 返回全部未归档代理 | `1` |
| `source` | 来源的 ID 或名称，逗号分隔 | `monosans` |
| `checked_within` | 只要在多久之内检测过的代理（`30m`、`2h`、`1d` 或秒数） | `30m` |
| `limit` | 返回条数上限（默认和最大值都是 50000） | `100` |
| `sort` / `order` | `latency`（默认）/ `success` / `speed` / `last_check` / `country`；`asc` / `desc` | `sort=success&order=desc` |

### 接口一览

#### `GET /sub/resin`：Resin 订阅

每行一个 `socks5://[user:pass@]host:port`，默认只包含 SOCKS5 代理（`protocol=http` 时输出 `http://` 行）。响应头 `X-Proxy-Count` 是返回的条数。

```bash
curl "http://服务器IP:8080/sub/resin?key=$KEY&country=us,jp&max_latency=1500&min_success=0.6&limit=500"
```

#### `GET /api/proxies`：JSON 列表

```bash
curl -H "X-API-Key: $KEY" "http://服务器IP:8080/api/proxies?country=us&limit=20"
```

```json
{
  "count": 1,
  "items": [{
    "id": 843, "protocol": "socks5", "host": "138.68.60.8", "port": 1080,
    "url": "socks5://138.68.60.8:1080", "alive": true, "latency_ms": 106,
    "exit_ip": "138.68.60.8", "country": "US", "asn": 14061, "as_org": "DigitalOcean, LLC",
    "success_rate": 1, "history": "1111111111", "checks": 10, "consec_fail": 0,
    "last_check_at": 1796354238, "speed_kbps": 32182.6, "sources": ["proxifly", "iplocate"]
  }]
}
```

加上 `format=txt|urls|clash` 可以返回其它格式。

#### `GET /api/proxy/random`：随机一条

默认返回 `socks5://host:port` 纯文本；`format=json` 返回 JSON 对象，`format=txt` 返回 `host:port`。没有符合条件的代理时返回 404。

```bash
curl "http://服务器IP:8080/api/proxy/random?key=$KEY&max_latency=2000"
curl "http://服务器IP:8080/api/proxy/random?key=$KEY&format=json"
```

#### `GET /sub/clash`：Clash / Mihomo YAML

包含 `proxies`、一个名为 `proxy-pool` 的 `url-test` 分组和 `MATCH` 规则。Clash 不支持 SOCKS4，所以 SOCKS4 代理会被跳过。

```bash
curl "http://服务器IP:8080/sub/clash?key=$KEY&limit=100" -o proxies.yaml
```

另外，`/sub/txt` 和 `/sub/json` 也可以直接使用。

#### `GET /healthz`：健康检查（无需认证）

```bash
curl http://服务器IP:8080/healthz   # {"status":"ok","version":"v0.1.0"}
```

#### 管理接口（会话）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/admin/api/login` | `{"password":"…"}`，成功后返回会话 Cookie |
| POST | `/admin/api/logout` | 退出 |
| GET | `/admin/api/stats` | 概览统计和运行状态 |
| GET | `/admin/api/proxies` | 代理列表（通用过滤参数，另加 `page`、`page_size`、`archived=only`、`q`） |
| GET | `/admin/api/export?format=txt\|urls\|json\|clash` | 导出当前筛选结果（加 `download=1` 会作为附件下载） |
| POST | `/admin/api/proxies/recheck` | `{"ids":[…]}` 或 `{"all":true}`，立即重新检测 |
| POST | `/admin/api/proxies/delete` | `{"ids":[…]}` |
| GET / POST | `/admin/api/sources` | 列出 / 新增订阅源 |
| PUT / DELETE | `/admin/api/sources/{id}` | 修改（支持只改部分字段，如 `{"enabled":false}`）/ 删除 |
| POST | `/admin/api/sources/{id}/fetch` | 立即抓取单个源（同步返回结果） |
| POST | `/admin/api/sources/fetch-all` | 后台抓取全部启用的源 |
| POST | `/admin/api/sources/restore-defaults` | 补回被删除的内置源 |
| GET / PUT | `/admin/api/settings` | 读取 / 保存设置 |
| POST | `/admin/api/settings/reset` | 恢复为环境变量和内置默认值 |
| GET / POST | `/admin/api/keys` | 列出 / 创建 API 密钥（`{"label":"resin"}`） |
| PUT | `/admin/api/keys/{id}` | 修改备注 |
| POST | `/admin/api/keys/{id}/revoke` | 吊销 |
| DELETE | `/admin/api/keys/{id}` | 删除 |
| POST / GET | `/admin/api/speedtest` | 启动测速（`{"ids":[…]}` 或 `{"top":10}`）/ 查看进度 |

```bash
curl -c cj -H 'Content-Type: application/json' -d '{"password":"你的密码"}' http://服务器IP:8080/admin/api/login
curl -b cj http://服务器IP:8080/admin/api/stats
curl -b cj -H 'X-Requested-With: ppp' -H 'Content-Type: application/json' \
     -d '{"label":"爬虫A"}' http://服务器IP:8080/admin/api/keys
```

## 配置

配置来自两处：**环境变量**提供初始默认值；在面板“设置”页保存后，以面板中的设置为准（保存在 SQLite 里）。可以随时“恢复默认”。

### 只能通过环境变量设置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `ADMIN_PASSWORD` | 自动生成（打印在日志里） | 管理员密码 |
| `API_KEY` | 空 | 启动时确保这个 API 密钥存在且有效，便于 compose 中给 Resin 预置订阅 |
| `PORT` / `LISTEN_ADDR` | `8080` / `:8080` | 监听端口或地址 |
| `DATA_DIR` | `/data` | 数据目录（SQLite 数据库和离线 IP 库） |
| `SESSION_SECRET` | 自动生成 | 会话签名密钥 |
| `GEOIP_COUNTRY_URL` / `GEOIP_ASN_URL` | DB-IP 官方地址 | 自定义离线库下载地址（`.mmdb` 或 `.mmdb.gz`） |
| `DISABLE_BUILTIN_SOURCES` | `false` | 首次启动时不写入内置订阅源 |
| `TZ` | — | 时区（只影响日志） |

### 面板设置（环境变量提供初始值）

| 变量 | 默认值 | 说明 |
|---|---|---|
| `FETCH_INTERVAL_MIN` | `30` | 抓取间隔（分钟） |
| `FETCH_TIMEOUT_SEC` | `30` | 单个源的下载超时 |
| `CHECK_CONCURRENCY` | `200` | 检测并发数 |
| `CHECK_TIMEOUT_SEC` | `10` | 检测超时（秒） |
| `CHECK_URL` | `https://www.cloudflare.com/cdn-cgi/trace` | 检测用的 HTTPS 地址（也可以用 `https://api.ipify.org`） |
| `RECHECK_ALIVE_MIN` | `10` | 存活代理的复检间隔（分钟） |
| `RECHECK_DEAD_MIN` | `60` | 失效代理的复检间隔（按失败次数退避，最多 3 倍） |
| `HISTORY_SIZE` | `10` | 成功率窗口（次数） |
| `MAX_CONSEC_FAIL` | `5` | 连续失败多少次后淘汰 |
| `DROP_MODE` | `archive` | `archive` 归档 / `delete` 删除 |
| `ARCHIVE_RETRY_HOURS` | `24` | 归档超过该时长后，若订阅源再次列出则恢复检测 |
| `ARCHIVE_KEEP_DAYS` | `7` | 归档且不再被任何源列出的代理，超过该天数后删除 |
| `SPEEDTEST_URL` | `https://speed.cloudflare.com/__down?bytes=10000000` | 测速文件地址 |
| `SPEEDTEST_MAX_MB` / `SPEEDTEST_SECONDS` / `SPEEDTEST_CONCURRENCY` | `5` / `15` / `4` | 测速的下载量上限、时长上限和并发数 |
| `GEOIP_ENABLED` | `true` | 是否启用离线 IP 库 |
| `DEFAULT_MIN_SUCCESS` | `0` | 订阅请求没有带 `min_success` 时使用的默认值 |

## 内置订阅源

所有地址都在 2026-12-04 验证过可访问并能返回数据。“已检测”表示上游声称已经做过存活检测；“未检测”的列表量大，但存活率通常较低。

| 名称 | 协议 | 上游 | 默认 |
|---|---|---|---|
| monosans、proxifly（jsDelivr）、ProxyScrape（GitHub 与官方 API）、proxmint、proxio-io、hproxy-com、iplocate、litportnet、fmw86、Skillter ProxyGather、gproxynet、hookzof、elliottophellia | socks5 | 已检测 | 启用 |
| TheSpeedX、vakhov、roosterkid、zloi-user、sunny9577、ALIILAPRO、mmpx12、dpangestuw、Anonym0usWork1221、databay-labs、Zaeem20、proxy-list.download | socks5 | 未检测 | 启用 |
| ErcinDedeoglu（3 万多条，更新较慢） | socks5 | 未检测 | 关闭 |
| monosans socks4 / http、TheSpeedX socks4 / http | socks4 / http | 混合 | 关闭 |

完整地址见 [`internal/store/defaults.go`](internal/store/defaults.go)，也可以在面板中直接查看和修改。

## 从源码构建

```bash
go build -o proxy-pool-panel .
DATA_DIR=./data ADMIN_PASSWORD=test ./proxy-pool-panel
# 测试
go vet ./... && go test ./...
```

## CI / 镜像

- `CI`：push 或 PR 时运行 `go vet`、`go test -race` 和构建
- `Docker`：push 到 main 或推送 `v*` 标签时，分别在原生 `ubuntu-24.04`（amd64）和 `ubuntu-24.04-arm`（arm64）runner 上构建，然后合并成多架构镜像，推送到 `ghcr.io/sakuralaaa/proxy-pool-panel`。标签包括 `latest`、`sha-xxxxxxx`、`0.1.0`、`0.1`、`0`
- 没有任何定时任务，也不在 Actions 里抓取代理

## 免责声明

- **免费公开代理不可信。** 这些代理的运营者身份不明，可能记录、篡改或注入流量。**不要通过它们传输密码、Cookie、支付信息或任何敏感数据**，也不要关闭 TLS 证书校验。
- 本项目只是一个通用的代理收集、检测和筛选工具，不提供任何绕过网站风控、验证码或批量注册账号的功能。请遵守目标网站的服务条款和当地法律，后果由使用者自行承担。
- IP 地理数据来自 [DB-IP](https://db-ip.com)，以 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 授权。

## License

MIT
