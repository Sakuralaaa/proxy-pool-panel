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
| **API 密钥** | **设置** |
| ![API 密钥](docs/screenshots/keys.png) | ![设置](docs/screenshots/settings.png) |
| **暗色主题 · 概览** | **暗色主题 · 代理列表** |
| ![暗色概览](docs/screenshots/dashboard-dark.png) | ![暗色代理列表](docs/screenshots/proxies-dark.png) |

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
- **IP 类型**：给每个代理的出口 IP（没有出口 IP 时用入口 IP）打上 家宽 / 机房 / 移动 / 未知 标签，以及 原生 / 广播 标签；全部使用免费离线数据，启动时下载、每周刷新，详见 [IP 类型与原生/广播](#ip-类型与原生广播)

**面板**
- 管理员登录（`ADMIN_PASSWORD`）
- 概览：已收集/存活/待检测数量、延迟分布、国家分布、IP 类型分布、原生/广播分布、按来源统计、最近检测与抓取时间
- 代理列表：可按协议、国家（支持 `!CN` 排除）、最大延迟、最低成功率、IP 类型（多选）、原生/广播、仅存活、来源、最近检测时间、关键词筛选，支持排序和分页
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

# 只要原生家宽 / 移动 IP
curl "$HOST/api/proxy/random?key=$KEY&ip_type=residential,mobile&native=1"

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
| `ip_type` | IP 类型，逗号分隔多选：`residential`（家宽）/ `datacenter`（机房）/ `mobile`（移动）/ `unknown`（未知）；也接受 `家宽`、`机房`、`移动`、`未知`、`dc`、`isp` 等别名 | `residential,mobile` |
| `native` | `1` 只要原生 IP，`0` 只要广播 IP，`unknown` 只要无法判断的 | `1` |
| `limit` | 返回条数上限（默认和最大值都是 50000） | `100` |
| `sort` / `order` | `latency`（默认）/ `success` / `speed` / `last_check` / `country` / `ip_type`；`asc` / `desc` | `sort=success&order=desc` |

### 接口一览

以上参数对 `/sub/resin`、`/sub/clash`、`/sub/{format}`、`/api/proxies`、`/api/proxy/random` 以及面板的导出（`/admin/api/export`）全部有效。

#### `GET /sub/resin`：Resin 订阅

每行一个 `socks5://[user:pass@]host:port`，默认只包含 SOCKS5 代理（`protocol=http` 时输出 `http://` 行）。响应头 `X-Proxy-Count` 是返回的条数。

```bash
curl "http://服务器IP:8080/sub/resin?key=$KEY&country=us,jp&max_latency=1500&min_success=0.6&limit=500"
# 只要家宽 + 移动，且是原生 IP
curl "http://服务器IP:8080/sub/resin?key=$KEY&ip_type=residential,mobile&native=1"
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
    "ip_type": "datacenter", "ip_type_confidence": 90, "ip_type_source": "asn-list",
    "reg_country": "US", "native": true,
    "success_rate": 1, "history": "1111111111", "checks": 10, "consec_fail": 0,
    "last_check_at": 1796354238, "speed_kbps": 32182.6, "sources": ["proxifly", "iplocate"]
  }]
}
```

加上 `format=txt|urls|clash` 可以返回其它格式。

| 字段 | 说明 |
|---|---|
| `ip_type` | `residential` 家宽 / `datacenter` 机房 / `mobile` 移动 / `unknown` 未知 |
| `ip_type_confidence` | 置信度 0–100（启发式估计，不是概率） |
| `ip_type_source` | 判断依据：`asn-list` 机房 ASN 列表、`cidr-list` 机房网段列表、`builtin` 内置常见 ASN、`org-keyword` ASN 组织名关键词、`none` 无依据 |
| `reg_country` | RIR 登记的注册国家 |
| `native` | `true` 原生（注册国家 = 定位国家）、`false` 广播（两者不同）、`null` 无法判断 |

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
curl http://服务器IP:8080/healthz   # {"status":"ok","version":"v0.2.0"}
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

## 配置说明 / 字段说明

面板界面只保留字段名称，各项的详细含义集中在这里。

### 设置页

**抓取**

| 字段 | 说明 |
|---|---|
| 抓取间隔（分钟） | 每隔多久抓取一次全部启用的订阅源，默认 30 |
| 抓取超时（秒） | 单个订阅源的下载超时 |

**检测**

| 字段 | 说明 |
|---|---|
| 并发数 | 同时检测的代理数量，小内存机器可调低 |
| 超时（秒） | 握手与 HTTPS 请求各自的超时 |
| 检测地址 | 第二步通过代理请求的 HTTPS 地址，会从响应中解析出口 IP（支持 Cloudflare trace / ipify） |
| 存活复检间隔（分钟） | 存活代理优先、更频繁地复检 |
| 失效复检间隔（分钟） | 按连续失败次数退避，最多 3 倍 |
| 成功率窗口（次） | 滚动成功率按最近 N 次检测计算 |

**淘汰**

| 字段 | 说明 |
|---|---|
| 连续失败上限 | 连续失败达到 N 次后归档或删除 |
| 淘汰方式 | 归档：保留记录，不再检测，也不出现在订阅中；删除：直接删除 |
| 归档恢复（小时） | 归档超过该时长后，若订阅源再次列出则恢复检测 |
| 归档保留（天） | 归档且不再被任何源列出的代理，超过该天数后删除 |

**测速**

| 字段 | 说明 |
|---|---|
| 测速地址 | 通过代理下载的文件地址 |
| 最大下载量（MB） / 最长时长（秒） | 单条代理测速的下载量上限和时长上限，先到为准 |
| 测速并发 | 同时测速的代理数量。测速会消耗代理与本机流量 |

**其它**

| 字段 | 说明 |
|---|---|
| 离线 IP 库 | 使用 DB-IP Lite 免费库（国家 / ASN），启动时下载并每月更新；下载失败不影响其它功能 |
| 订阅默认最低成功率 | 订阅请求未带 `min_success` 时使用（0–1），0 表示不限制 |

环境变量只提供初始默认值；在面板保存后以面板设置为准，修改立即生效，可随时“恢复默认”。

### 代理列表

| 字段 | 说明 |
|---|---|
| 国家 | ISO 国家代码，逗号分隔；前缀 `!` 表示排除，如 `!CN` |
| 最大延迟（ms） / 最低成功率 | 只显示满足条件的代理 |
| 最近检测 | 只显示在该时间范围内检测过的代理 |
| 范围 | “仅存活”只看存活代理；“已归档”只看已被淘汰归档的代理 |
| 成功率 | 色条为最近 10 次检测结果（右侧为最新），百分比为滚动成功率 |
| 最近检测 | `×N` 表示连续失败次数；悬停可看完整时间和最近错误 |

- 点击地址可复制单条 `socks5://` 链接；“复制结果”会复制当前筛选下的全部结果（`socks5://` 行）。
- “导出”支持 TXT（`host:port`）、`socks5://` 行（适合 Resin）、JSON 和 Clash YAML，均按当前筛选条件导出。
- 删除的代理若仍在订阅源中，会在下次抓取时重新加入。
- 刚启动时列表可能为空，需要等待首次抓取和检测完成。

| 列 / 筛选 | 说明 |
|---|---|
| 类型 | 第一个标签是 IP 类型（家宽 / 机房 / 移动 / 未知），第二个是原生 / 广播（无法判断时不显示）；悬停可看置信度、判断依据、注册国家和定位国家 |
| IP 类型 | 多选，不选表示不限 |
| 原生 / 广播 | 原生：注册国家与定位国家相同；广播：两者不同；未知：缺少其中之一 |

### IP 类型与原生/广播

**这是启发式判断，只能作参考。** 绝大多数免费公开代理都是机房 IP（云服务器、VPS 上的开放代理），被标成“家宽”的通常是被入侵或误开放的家用路由器 / 物联网设备，存活时间往往很短。

判断对象是检测时记录的**出口 IP**（没有时用入口 IP）。

**家宽 / 机房 / 移动**，按以下顺序，命中即停止：

1. ASN 在机房 ASN 列表中 → 机房（置信度 90）
2. IP 落在机房网段列表中 → 机房（85）
3. ASN 在内置的常见 ASN 表中（大型云厂商、各国主要运营商、移动运营商）→ 对应类型（75–85）
4. ASN 组织名关键词：`hosting`、`cloud`、`server`、`datacenter`、`VPS`、`colo` 等 → 机房（70）；`mobile`、`wireless`、`cellular` 及常见移动运营商名 → 移动（65）；`telecom`、`broadband`、`cable`、`communications` 及常见宽带运营商名 → 家宽（60）；`internet`、`network`、`online` 等小型 ISP 常见命名 → 家宽（45）
5. 都不命中 → 未知

**原生 / 广播**：比较 DB-IP 定位到的国家与该 IP 在 RIR（地区互联网注册机构）登记的国家。相同为原生，不同为广播（常见于在别国注册、在本国广播的机房网段），任何一方缺失为未知。这个属性与家宽/机房相互独立。

**数据来源**（均免费、无需密钥；启动时下载到 `DATA_DIR/iptype/`，每周刷新一次；下载失败时沿用已有文件，没有文件时仍可用内置 ASN 表和关键词判断）：

| 数据 | 来源 |
|---|---|
| 机房 ASN | [X4BNet/lists_vpn](https://github.com/X4BNet/lists_vpn) `input/datacenter/ASN.txt`、[brianhama/bad-asn-list](https://github.com/brianhama/bad-asn-list) |
| 机房 IPv4 网段 | [X4BNet/lists_vpn](https://github.com/X4BNet/lists_vpn) `output/datacenter/ipv4.txt`、[jhassine/server-ip-addresses](https://github.com/jhassine/server-ip-addresses)（含 AWS、GCP、Azure、Oracle、Cloudflare 等官方网段） |
| 注册国家 | 五大 RIR 的 delegated-extended 统计：ARIN、RIPE NCC、APNIC、LACNIC、AFRINIC（官方 FTP，失败时用 RIPE 的镜像） |
| 定位国家 / ASN | DB-IP Lite（见上文） |

GitHub 上的列表在 raw.githubusercontent.com 不可用时自动改用 jsDelivr 镜像。每次启动和每次数据刷新后，会对所有未归档代理重新分类。

### 测速

可测速选中的代理，或延迟最低的前 N 条。通过代理下载测速地址，计算平均吞吐。

### 订阅源

| 字段 | 说明 |
|---|---|
| 地址 | 返回纯文本代理列表的 URL |
| 默认协议 | 没有 scheme 前缀的行（如 `1.2.3.4:1080`）按此协议处理；带前缀的行以前缀为准 |
| 上游检测 | 上游声称已做存活检测的列表标记为“已检测” |
| 条目 / 存活 | 最近一次抓取的条目数（`+N` 为新增）；存活数 / 该源列出的总数 |
| 备注 | 悬停在名称上可查看 |

- 所有抓取都在本机容器内进行。
- “补回内置源”会重新添加被删除的内置订阅源。
- 删除订阅源后，已收集的代理会保留，直到按淘汰规则清理。

### API 密钥

- 订阅与拉取接口通过 `?key=` 或 `X-API-Key` 请求头认证。
- 密钥只在创建时完整显示一次，列表中仅显示前缀。
- 吊销后，使用该密钥的订阅会立即失效；已吊销的密钥可以删除。
- “接口速查”中的通用参数见上文 [通用过滤参数](#通用过滤参数)。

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
- `Docker`：push 到 main 或推送 `v*` 标签时，分别在原生 `ubuntu-24.04`（amd64）和 `ubuntu-24.04-arm`（arm64）runner 上构建，然后合并成多架构镜像，推送到 `ghcr.io/sakuralaaa/proxy-pool-panel`。标签包括 `latest`、`sha-xxxxxxx`，以及版本号标签（如 `0.1.1`、`0.1`、`0`）
- 没有任何定时任务，也不在 Actions 里抓取代理

## 免责声明

- **免费公开代理不可信。** 这些代理的运营者身份不明，可能记录、篡改或注入流量。**不要通过它们传输密码、Cookie、支付信息或任何敏感数据**，也不要关闭 TLS 证书校验。
- 本项目只是一个通用的代理收集、检测和筛选工具，不提供任何绕过网站风控、验证码或批量注册账号的功能。请遵守目标网站的服务条款和当地法律，后果由使用者自行承担。
- IP 地理数据来自 [DB-IP](https://db-ip.com)，以 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 授权。
- IP 类型（家宽 / 机房 / 移动、原生 / 广播）是基于公开列表和名称关键词的启发式判断，可能出错，请勿作为唯一依据。

## License

MIT
