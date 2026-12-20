# 1Panel 社区版集群视图

本 Fork 基于 1Panel v2.6.1。采集器定时生成本机快照。页面展示节点、工作负载、持久卷申领、入口检查和备份状态。维护预览只计算受影响的工作负载，不会驱逐 Pod 或重启节点。正式管理请阅读 [构建 Core 与 Agent、注册主机和启用操作](ADMIN.md)。

## 选择访问方式

| 模式 | 适用条件 | 访问边界 |
|---|---|---|
| 社区版集成 | 部署本 Fork 的 CE 后端和配套前端，后端能读取本机快照 | 使用交互式面板超级管理员会话打开 `/hosts/muffin-cluster`。集群动作由本机策略单独启用。带 `xpack` 或 `enterprise` 构建标签时不注册这些接口 |
| 独立预览 | 单独运行轻量页面，无需替换现有面板 | 只监听 `127.0.0.1:29121`，使用 SSH 本地转发。**此模式没有面板登录认证**，服务器或工作站上的其他本机用户也可能访问。仅在可信主机上使用，不要对公网反向代理 |

两种模式都通过 `GET /api/v2/muffin-cluster/snapshot` 读取固定的 `/run/muffin-panel/snapshot.json`。快照不含 kubeconfig 或 SSH 密钥。它包含节点 IP、域名、镜像和挂载信息，请限制读取范围。完整版的原生终端拥有独立的高权限，集群操作白名单不能限制管理员在终端中的行为。

## 构建前端

从仓库根目录开始，在构建机上用普通用户执行。确认依赖来源可信后，单独运行两个 Office 组件的安装脚本。

```bash
cd frontend
npm ci --legacy-peer-deps --ignore-scripts --registry=https://registry.npmmirror.com --replace-registry-host=always
node node_modules/@vue-office/docx/lib/script/postinstall.js
node node_modules/@vue-office/excel/lib/script/postinstall.js
```

独立预览执行 `npm run build:cluster`，将生成的 `frontend/dist-cluster/` 连同本目录的部署文件传到采集主机，保持仓库相对目录结构。CE 集成执行 `VITE_REPORT=false npm run build:pro`，产物写入 `core/cmd/server/web`。之后按主项目流程构建和部署 CE 后端，确保服务有权读取快照。仅编译前端不会启用后端路由。

## 安装公共采集器

以下命令从采集主机上的仓库根目录执行。需要 Linux、systemd、Python 3.9 及以上、OpenSSH 客户端、GNU df、find 和 kubectl。默认单元使用 K3s 的本机 kubeconfig。使用其他位置时通过 `systemctl edit muffin-snapshot.service` 覆盖 `Environment=KUBECONFIG=...`。采集只需列出节点、Pod、PVC、Deployment、DaemonSet、StatefulSet，以及读取节点指标。建议使用专用只读身份。

```bash
cd scripts/muffin-panel
getent group muffinview >/dev/null || sudo groupadd --system muffinview
sudo install -d -o root -g root -m 0755 /usr/local/share/muffin-panel
sudo install -m 0644 collect.py /usr/local/share/muffin-panel/
sudo install -d -o root -g root -m 0700 /etc/muffin-panel
if ! sudo test -e /etc/muffin-panel/config.json; then
  sudo install -m 0600 config.example.json /etc/muffin-panel/config.json
fi
sudoedit /etc/muffin-panel/config.json
sudo install -m 0644 muffin-snapshot.service muffin-snapshot.timer /etc/systemd/system/
sudo systemctl daemon-reload
```

### 填写配置

[config.example.json](config.example.json) 中的地址是文档示例，不会指向可用集群。请先替换所有示例值。实际配置仅保存在部署主机。

- `nodes` 中的 `id` 和 `ip` 分别唯一。IP 对应 Kubernetes 的 InternalIP，当前使用 IPv4。角色为 `control-plane` 或 `worker`。恰好一台本机使用 `ssh: null`。每个 `mounts` 值都必须是实际挂载点。
- 远端仅使用已有、验证过主机密钥的 SSH 连接。服务以 root 运行，客户端禁用交互、转发、自动更新主机密钥及 SSH 配置文件，使用已有默认密钥和 known_hosts。远端账户只需执行固定的 df 检查和副本目录枚举。没有可信连接时保留告警，不要关闭主机密钥校验。
- `backups.local` 的 UTC 批次目录名形如 `20250101T000000Z`，需同时含 `SHA256SUMS` 和 `backup.tar.gz.gpg`。`business` 取最新业务批次目录名。`replicaNode` 指向节点 ID，`replica` 是该节点副本目录。`timer` 和 `service` 为已有备份单元全名。采集器不创建备份。
- 本地配置、探针文件及其父目录应由 root 持有，组和其他用户不可写，禁止符号链接。路径用绝对路径，每段限英文字母、数字、点、下划线和连字符，不能使用 `.` 或 `..` 作为路径段。

### 两个探针文件

由独立检查任务生成。采集器不访问站点或更新探针结果。文件内只写可展示信息，不要包含口令、令牌、请求头或带凭据的地址。

`probes.sites` 的每一行依次为显示名、域名、命名空间、应用、端口、路径、期望状态码和版本。

```json
[
  ["示例站点", "www.example.org", "demo", "web", 8080, "/", 200, "v1"],
  ["示例登录", "login.example.org", "demo", "login", 8081, "/", 401, "v1"]
]
```

`probes.results` 的 `ts` 是实际检查时间的 Unix 秒数。两份文件的条数、顺序和名称必须对应。发现缺项或名称错位时，整组检查显示为数据缺失，避免将部分结果误报为全部通过。无响应可填 `null`。

```json
{
  "ts": 1735689600,
  "checks": [
    {"name": "示例站点", "code": 200},
    {"name": "示例登录", "code": 401}
  ]
}
```

## 启动与验证

```bash
sudo systemctl start muffin-snapshot.service
sudo systemctl enable --now muffin-snapshot.timer
systemctl list-timers muffin-snapshot.timer
sudo python3 -c 'import json; d=json.load(open("/run/muffin-panel/snapshot.json")); print(d["schema"], d["stamp"], d["warnings"])'
```

版本应为 1，检查告警列表和采集时间。CE 集成可直接使用管理员会话打开页面，确认请求返回 200 且未认证访问被拒绝。CE 模式无需启用下列独立服务。

### 可选的独立预览

仍在 `scripts/muffin-panel` 中执行。每次更新前端时一并部署对应的 HTML、JS 和 CSS。

```bash
dest=/usr/local/share/muffin-panel
sudo install -m 0644 serve.py "$dest/"
sudo install -d -m 0755 "$dest/public/assets"
sudo install -m 0644 ../../frontend/dist-cluster/cluster.html "$dest/public/"
sudo install -m 0644 ../../frontend/dist-cluster/assets/cluster-*.js ../../frontend/dist-cluster/assets/cluster-*.css "$dest/public/assets/"
sudo install -m 0644 muffin-view.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now muffin-view.service
curl -fsS -o /dev/null http://127.0.0.1:29121/api/v2/muffin-cluster/snapshot
```

在工作站以已有授权的 SSH 用户建立隧道，替换文档示例地址。

```bash
ssh -N -o StrictHostKeyChecking=yes -o ExitOnForwardFailure=yes -L 127.0.0.1:29121:127.0.0.1:29121 192.0.2.10
```

访问 [本地预览](http://127.0.0.1:29121/)。预览服务校验 Host，请保持本地端口为 29121。退出 SSH 会话即可关闭隧道。

## 告警和限制

- 定时器在启动约 45 秒后触发，此后每轮结束约 60 秒再采集。页面每分钟刷新，超过 180 秒会提示快照过期。入口探针的时间单独显示，快照刷新不会使旧探针变新。
- `top` 告警先检查指标组件。节点 ID 告警检查 SSH 和挂载点。`checks` 告警检查探针文件及权限。`timer`、`service` 或 `replica` 告警检查对应单元及目录访问权限。目录编号相同无法证明文件完整或可恢复。
- HTTP 503 时检查静态文件、快照及读取权限。快照小于 512 KiB，单次采集失败时可能保留上一份快照。查看日志可用 `sudo journalctl -u muffin-snapshot.service -n 50 --no-pager`。
- 工作负载归属按命名空间和 `matchLabels` 估算，不解析完整调度策略。入口匹配只比较 HTTP 状态码。请另行验证登录、持久化和备份恢复。

## 本地测试

从仓库根目录运行。Python 单元测试不访问集群。Go 测试需要主项目指定的工具链与依赖。

```bash
(cd scripts/muffin-panel && python3 -B -m unittest -v test_collect)
(cd core && go test ./internal/muffincluster)
(cd core && go test ./init/router -run '^TestMuffin')
```
