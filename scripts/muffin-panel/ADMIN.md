# 社区版主机与集群管理

「终端 → 主机」使用已有 SSH 授权进入主机。「系统 → 三节点管理」调用本机 kubectl，操作范围由管理员显式配置。「系统 → Office 引擎」集中查看集群内各应用的 Office 和 OCR 状态。请妥善保护面板管理员身份。

## Office 引擎

管理员登录后进入 `/hosts/muffin-office`。选择环境或搜索业务、节点、版本。点选实例看趋势、镜像、资源限制和副本。CPU 的 m 为毫核。计算、读取的排队数只统计已采集副本，缺失值显示为横线。快照超过 90 秒会提示过期。状态页无法启动、重启或变更引擎。

1. 使用生产构建，将前端随 Core 发布。接口 `GET /api/v2/muffin-cluster/office` 只接受面板管理员的同源交互会话，读取本机快照，不接受自定义 URL、命令或参数。
2. 仅在控制节点安装 [采集器](office_collect.py) 至 `/usr/local/share/muffin-panel/office_collect.py`，属主 root，权限 0600。先核对本机 kubectl、Pod 网段和引擎名单。将同目录的 `muffin-office-monitor.service` 和 `muffin-office-monitor.timer` 安装到 `/etc/systemd/system/`，执行 `systemctl daemon-reload` 和 `systemctl enable --now muffin-office-monitor.timer`。
3. 每 30 秒采集 K3s 工作负载和资源指标。只有 `PROBE_TARGETS` 内符合条件的容器才会读取 Pod 的 `/readyz`。不采集文档、正文、用户或令牌。新业务先核实容器名称、版本及访问边界，不为了显示队列打开端口。
4. 核对 timer 已启动，service 最近结果为 success，`/run/muffin-office-monitor/office.json` 更新时间推进。快照仅 root 可读，保留最近两小时内最多 240 个点，主机重启后重新累计。停用采集可执行 `systemctl disable --now muffin-office-monitor.timer`，回退程序时恢复上一版 Core，保留业务数据和登录设置。

### 本机配置

将显示名称、生产命名空间和就绪探测名单保存在控制节点的 `/etc/muffin-panel/office-targets.json`，属主 root，权限 0600。仓库只保留示例。每次采集重新读取。没有此文件时仍采集 K3s 资源和就绪状态，不主动探测 Pod。配置不合法时保留上一份快照。

```json
{
  "names": {"demo-dev": "开发站", "suite": "文档服务"},
  "production": ["suite"],
  "probes": [["demo-dev", "web"]]
}
```

`probes` 中每项为命名空间和 Deployment 名称，只能使用明确名称。读取固定 Pod 网段内的就绪接口。上线前核实权限与应用归属。

在仓库根目录运行 `python3 -B -m unittest discover -s scripts/muffin-panel -p test_office_collect.py` 和 `node --test frontend/tests/muffin-office.test.mjs`。前端测试需支持直接加载 TypeScript 的 Node.js。Linux 下在 core 目录对 `./internal/muffincluster`、`./init/router` 与 `./utils/menutree` 运行 Office、菜单和路由测试。

## 构建和部署

1. 按 [前端与采集器说明](README.md) 安装前端依赖，执行生产构建并配置快照。独立回环预览可选。
2. 在干净的 Linux amd64 构建环境使用仓库 go.mod 要求的工具链和 Python 3.9 以上，从仓库根目录执行下面的命令。构建脚本在临时副本将嵌入配置设为 stable，构建两个 Linux 程序。上游 VM 助手由仓库脚本获取，请核对来源。
3. 使用同一版上游 CE 软件包中的 1pctl、语言文件、GeoIP 和 systemd 单元。部署时用构建出的两个文件作为 `/usr/local/bin/1panel-core` 和 `/usr/local/bin/1panel-agent`，检查单元的 ExecStart 与软链接。首次启动前准备 1pctl 中的安装目录、版本、入口、端口和独立的管理员凭据，限制文件权限。已有安装先备份程序与配置数据库，再停服务替换程序。不要重跑初始化覆盖既有数据。

```bash
(cd frontend && VITE_REPORT=false npm run build:pro)
bash agent/utils/vm/helper/prepare.sh
python3 scripts/muffin-panel/build-linux.py ./build
```

新装会写入菜单。旧面板如果自定义过菜单，先以管理员登录并尝试直接打开 `/hosts/muffin-cluster`，保留原菜单配置。上游面板自带的升级功能会替换定制程序，升级应先合并上游稳定版并复测。

## 可选的 systemd 设置

在对应服务的 drop-in 文件内添加所需环境变量。执行 `systemctl daemon-reload` 后在维护窗口启动对应单元。首次安装建议先确认 Core 仅监听预定地址，再启动 Agent。

```ini
# 1panel-core.service.d/muffin.conf
[Service]
Environment=MUFFIN_LOOPBACK_ONLY=1
```

此选项强制 Core 只监听 IPv4 回环。可用 SSH 本地转发访问面板。对外提供服务前需要另外规划认证边界和 TLS。

```ini
# 1panel-agent.service.d/muffin.conf
[Service]
Environment=MUFFIN_SSH_KNOWN_HOSTS=/root/.ssh/known_hosts
Environment=MUFFIN_EXTERNAL_FIREWALL=1
```

第一项要求主机终端客户端使用已核验的 OpenSSH 主机指纹。第二项适用于防火墙由集群或主机另行管理的环境，跳过 Agent 启动时的防火墙规则同步。它不限制管理员之后手动操作防火墙。

## 登记已信任的主机

用面板原生「终端 → 主机」逐台新增，已有授权时选择免密，首次认证留空。也可以在已初始化的 Linux CE 管理机以 root 运行下列命令。仅支持验证已有免密连接，不创建密钥、不覆盖冲突记录，匹配时返回原记录的编号。请将文档示例地址换成授权管理的主机。

```bash
MUFFIN_SSH_KNOWN_HOSTS=/root/.ssh/known_hosts 1panel-agent muffin-host \
  --name worker-a --address 192.0.2.11 --user operator --port 22
```

CLI 和面板服务需使用同一份已核验主机指纹。主机记录只保存用户名、地址及连接方式，实际权限来自所用的 SSH 账号。禁止将私钥或含有实际资产信息的清单提交到公共仓库。

## 开放指定的操作

在面板主机单独创建 `/etc/muffin-panel/actions.json`，目录和文件均由 root 持有，建议权限分别为 0700 和 0600。下例只授权三台示例主机和一个可横向扩展的应用。无配置、禁用或校验失败时，集群写操作关闭。

```json
{
  "enabled": true,
  "nodes": ["control", "worker-a", "worker-b"],
  "deployments": [
    {"namespace":"demo","name":"web","restart":true,"minReplicas":1,"maxReplicas":3}
  ]
}
```

- 最多 3 个节点与 24 个 Deployment。节点名必须与 Kubernetes 完全相同。暂停调度只阻止常规新 Pod 调度到该节点，已运行的 Pod 继续运行。恢复调度不会主动迁回工作负载。
- 重启按 Deployment 的更新策略执行。Recreate、单副本、独占卷的服务可能中断。省略副本范围即不允许调整。只给已确认可并行运行的服务设置 1 至 3 的副本范围，禁止数据库和系统组件。默认命名空间仅允许名为 nginx-test 的探针。
- 管理接口要求已登录的 CE 超管。页面读取 `GET /api/v2/muffin-cluster/capabilities` 后再次核对目标。输入完整目标名确认，再通过带 CSRF 的同源 POST 提交到 `/api/v2/muffin-cluster/action`。系统检查白名单和资源版本并在 Kubernetes 端原子核验 UID 和版本。提交成功后仍要检查副本就绪和实际业务。核心日志可搜索 `muffin_cluster`。
- 默认命令路径为 `/usr/local/bin/kubectl` 和 `/etc/rancher/k3s/k3s.yaml`。管理员可通过主机终端执行更高权限操作，集群管理页面的限制仅覆盖这里新增的接口。独立预览没有这些操作。
- 若要停用集群操作，将策略中的 enabled 设为 false。停用终端访问需单独处理面板主机记录和原 SSH 授权。

## 验证

在相应 Go 模块执行测试。启用实机检查前先完成策略复核。最后两行需要在已部署策略的目标机执行，探测会发出 Kubernetes 服务端 dry-run 请求，不持久化变更。

```bash
(cd agent && go test ./cmd/server/cmd -run '^TestMuffinHost')
(cd core && go test ./internal/muffincluster ./init/router -run 'Muffin|Snapshot')
(cd core && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o ../verify-k3s ./internal/muffincluster)
# 将 verify-k3s 传至管理机，核对哈希后执行
chmod 700 verify-k3s
MUFFIN_VERIFY_DRY_RUN=1 ./verify-k3s -test.run '^TestMuffinLiveDryRun$' -test.v
```
