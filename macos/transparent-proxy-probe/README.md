# macOS 透明代理 PID 探针

探针只观察出站 TCP 443。它在统一日志里记录指定 PID，并把所有连接交还 macOS。GNet 可以保持开启。探针用于确认本机能否识别来源 PID，IPWO 转发要等这项验证通过后再接入。

## 构建

```sh
xcodegen generate
xcodebuild -scheme MihomoProxyProbe -destination 'platform=macOS' \
  -derivedDataPath build CODE_SIGNING_ALLOWED=NO build
```

无签名构建用于验证编译和打包。本机测试用 Apple Development 签名，两个目标都使用 `app-proxy-provider` 权限。用同一个 Apple Developer 团队签名宿主和扩展，并使用该团队可注册的 `PROBE_BUNDLE_ID`。两个目标的 bundle ID 分别是该值及其加上 `.provider` 后缀。可以在 Xcode 的 Signing & Capabilities 中为两个目标启用自动签名，或分别安装匹配的 Mac App Development provisioning profile。

把签名后的 `MihomoProxyProbe.app` 放入 `/Applications`，再激活扩展。macOS 可能要求在系统设置中批准扩展或代理配置。参见 [Apple 开发签名说明](https://developer.apple.com/help/account/provisioning-profiles/create-a-development-provisioning-profile)和 [Network Extension 调试说明](https://developer.apple.com/forums/thread/725805)。

## 验证两个进程的来源 PID

保持 GNet 现有配置。另开一个终端观察日志。

```sh
log stream --predicate 'subsystem == "one.metacubex.mihomo.proxyprobe"'
```

在原终端激活扩展。准备两个暂时挂起的进程，等探针启动后再让它们执行请求。每个 shell 都用 `exec` 运行 `curl`，因此请求保留原 PID。

```sh
probe=/Applications/MihomoProxyProbe.app/Contents/MacOS/MihomoProxyProbe
"$probe" install

sh -c 'kill -STOP "$$"; exec /usr/bin/curl -fsS --noproxy "*" https://ipinfo.io/ip' &
pid_a=$!
sh -c 'kill -STOP "$$"; exec /usr/bin/curl -fsS --noproxy "*" https://example.com/ -o /dev/null' &
pid_b=$!
"$probe" start "$pid_a" "$pid_b"
```

看到 `probe ready; watching 2 PID(s)` 后，恢复两个进程。

```sh
kill -CONT "$pid_a" "$pid_b"
wait "$pid_a"
wait "$pid_b"
```

两次请求都应成功，日志里应分别出现两个 PID 的 `passed through`。如果代理未能启动，先恢复这两个进程，以免它们继续挂起。测试完成或中止时先移除代理配置，再卸载扩展。

```sh
"$probe" stop
"$probe" uninstall
```
