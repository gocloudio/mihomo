# macOS PID 路由 API

Mihomo 的本地控制器提供按进程 PID 和 TUN 来源 IP 绑定代理节点、设置 IPWO 粘性会话，以及删除绑定的接口。来源 IP 绑定适用于虚拟机或其他没有宿主机进程 PID 的 TUN 客户端。

## 调用前准备

- 在 macOS 上运行 `pid-routing-macos` 分支的 Mihomo，开启 TUN 并使用 `mode: rule`。接口只影响进入该实例 TUN 的流量。安装和配置见[构建、配置与运行](BUILD_AND_RUN.md)。
- 请求发往 `external-controller` 配置的地址。若配置了 `secret`，请求须携带 `Authorization: Bearer <secret>`。两个 `PUT` 请求都使用 `Content-Type: application/json`。
- 路径中的 `{pid}` 是实际发起连接的进程 ID，范围为 `1` 到 `2147483647`。如果应用有独立的网络子进程，使用子进程的 PID。可用 `pgrep -fl '进程名'` 查找。

## 接口一览

| 方法与路径 | 请求体 | 作用 |
| --- | --- | --- |
| `PUT /pid-routes/{pid}` | `{"proxy":"node-a"}` | 绑定或更换代理节点。 |
| `PUT /pid-routes/{pid}/ipwo` | `{"sid":"01234567","time":30}` | 为已绑定的 PID 设置 IPWO 会话。 |
| `DELETE /pid-routes/{pid}` | 无 | 删除绑定和会话设置。 |
| `PUT /source-routes/{source}` | `{"proxy":"node-a"}` | 绑定或更换 TUN 来源 IP 的代理节点。 |
| `PUT /source-routes/{source}/ipwo` | `{"sid":"01234567","time":30}` | 为已绑定的来源 IP 设置 IPWO 会话。 |
| `DELETE /source-routes/{source}` | 无 | 删除来源 IP 绑定和会话设置。 |

这些接口成功时均返回 `204 No Content`，响应体为空。绑定和会话设置保存在内存中。Mihomo 或应用重启后，需要为当前 PID 或来源 IP 重新登记。当前没有查询绑定的 `GET` 接口。

## 调用示例

先把下面的值换成当前环境的控制器地址、密钥和实际 PID。未配置 `secret` 时，可省略示例中的 `Authorization` 请求头。

```sh
controller=http://127.0.0.1:9097
secret='replace-with-controller-secret'
pid=12345
```

### 1. 绑定节点

```sh
curl --noproxy '*' -sS -i -X PUT "$controller/pid-routes/$pid" \
  -H "Authorization: Bearer $secret" -H 'Content-Type: application/json' \
  --data '{"proxy":"node-a"}'
```

`proxy` 必须是已加载的具体节点名。代理组和 `DIRECT` 等内置动作不适用。与订阅节点同名时，优先使用配置文件中的节点。否则，订阅中的节点名必须唯一。可通过控制器的 `GET /proxies` 和 `GET /providers/proxies` 查找节点。

对同一个 PID 再次调用绑定接口会覆盖原绑定，并清除该 PID 的 IPWO 会话设置。已有 TCP 连接仍使用原出站。UDP 需要出站节点支持 UDP，并使用已连接的 UDP 套接字。

#### 给绑定节点配置规则

```yaml
pid-rules:
  - DOMAIN-SUFFIX,tiktok.com,ipwo
  - DOMAIN-SUFFIX,tiktokv.com,ipwo
  - DOMAIN-SUFFIX,example.com,node-b
  - MATCH,DIRECT

rules:
  - MATCH,DIRECT
```

绑定到 `ipwo` 的 PID 按配置顺序匹配目标为 `ipwo` 或 `DIRECT` 的规则，跳过 `node-b` 的规则。没有匹配时直连。可用 `DST-PORT,53,DIRECT` 等规则保留指定直连流量；把 `MATCH,ipwo` 放到兜底位置，可让绑定到 `ipwo` 的 PID 默认使用该节点。

如果 `pid-rules:` 中没有任何一条规则的目标是绑定节点，该 PID 的连接默认全部走绑定节点。其他节点的规则和单独存在的 `MATCH,DIRECT` 都不会开启该节点的过滤。未绑定的连接照常匹配 `rules:`。域名规则需要 Mihomo 已获取目标域名，例如通过 TUN 的 DNS 映射或嗅探。

### 2. 设置 IPWO 粘性会话

此步骤用于已绑定到 IPWO 账密 HTTP 或 SOCKS5 节点的 PID。普通节点可跳过。

```sh
curl --noproxy '*' -sS -i -X PUT "$controller/pid-routes/$pid/ipwo" \
  -H "Authorization: Bearer $secret" -H 'Content-Type: application/json' \
  --data '{"sid":"01234567","time":30}'
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `sid` | 字符串 | 必填，8 位数字。用字符串保留前导零。 |
| `time` | 整数 | 必填，粘性时长，单位为分钟，范围为 1 到 180。 |

设置成功后，Mihomo 在该 PID 后续向上游拨号时使用新的 `sid` 和 `time`，继续使用原节点和网关。每个 PID 同时只有一套会话设置。顺序切换账号时，先调用此接口，收到 `204` 后关闭旧连接或清空旧连接池，再发起新登录。已有 TCP 连接和 SOCKS5 UDP 会话继续使用原凭据。

`204` 表示 Mihomo 接受设置。IPWO 在后续连接认证时分配出口 IP。可让目标进程建立新连接并访问 IP 查询服务来确认出口。参见 [IPWO 粘性 IP 文档](https://docs.ipwo.net/huo-qu-yu-pei-zhi-dai-li/nian-xing-ip)。

### 3. 删除绑定

```sh
curl --noproxy '*' -sS -i -X DELETE "$controller/pid-routes/$pid" \
  -H "Authorization: Bearer $secret"
```

PID 没有绑定时，删除也返回 `204`。后续新连接恢复按普通规则分流，已有 TCP 连接继续使用原出站。

### 4. 按 TUN 来源 IP 绑定和设置会话

把 `source` 换成虚拟机或其他 TUN 客户端的实际来源地址，例如 `192.168.64.5`：

```sh
source=192.168.64.5
curl --noproxy '*' -sS -i -X PUT "$controller/source-routes/$source" \
  -H "Authorization: Bearer $secret" -H 'Content-Type: application/json' \
  --data '{"proxy":"ipwo"}'
curl --noproxy '*' -sS -i -X PUT "$controller/source-routes/$source/ipwo" \
  -H "Authorization: Bearer $secret" -H 'Content-Type: application/json' \
  --data '{"sid":"01234567","time":30}'
```

来源绑定仅影响 `mode: rule` 下进入该实例 TUN 的连接。PID 匹配优先于来源 IP 匹配，未命中时继续使用普通 `rules:`。来源绑定与 PID 绑定共用 `pid-rules:` 的节点选择和 `DIRECT` 规则语义，因此可以只让指定域名走代理，或用 `MATCH,ipwo` 作为兜底并保留 DNS 等指定直连流量。重复绑定同一来源会清除其旧会话；已有 TCP 连接和 UDP 会话继续使用原出站。删除接口为 `DELETE /source-routes/{source}`。

## 常见错误

失败时读取 JSON 响应里的 `message`。应用应根据 HTTP 状态码和当前步骤处理错误。下表中的 PID 和节点名仅为示例。

| 状态码 | `message` 示例 | 排查方式 |
| --- | --- | --- |
| `400` | `Invalid PID` | 检查路径中的 PID 是否为有效整数。 |
| `400` | `Body invalid` | 检查 JSON 格式，以及 `proxy`、`sid`、`time` 的类型。 |
| `400` | `expected a unique proxy node, got "missing"` | 检查节点是否已加载，以及订阅节点是否同名。 |
| `400` | `cannot read process 12345: ...` 或 `PID 12345 no longer matches its proxy binding` | 检查进程是否仍在运行，并为当前 PID 重新绑定。 |
| `400` | `PID 12345 has no proxy binding` | 先绑定节点，再设置会话。 |
| `400` | `IPWO sid must be an 8-digit string` 或 `IPWO time must be between 1 and 180 minutes` | 检查会话字段取值。 |
| `400` | `IPWO session requires an HTTP or SOCKS5 node with username and password` | 检查节点协议和账密。 |
| `401` | `Unauthorized` | 检查控制器的 Bearer 密钥。 |
| `404` | — | 检查路径、运行平台和二进制版本。这些路径只在 macOS 上注册。 |

接口返回成功但流量没有命中时，检查 TUN、规则模式和实际发起连接的 PID。可在 Mihomo 日志中查找 `match PID(12345) using node-a` 确认路由。
