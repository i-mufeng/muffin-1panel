<template>
    <div class="muffin-fleet" :class="{ solo: standalone }">
        <header v-if="standalone" class="brand">
            <div>
                <img :src="logo" alt="1Panel" width="120" height="33" />
                <span>集群管理</span>
                <small>K3s</small>
                <i></i>
                <small>只读访问</small>
            </div>
        </header>
        <main>
            <div class="titlebar">
                <div>
                    <h1>节点总览</h1>
                    <p v-if="data">采集于 {{ local(data.stamp) }} · 每分钟刷新</p>
                </div>
                <button class="refresh" :disabled="loading" @click="refresh">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
                        <path d="M20 11a8 8 0 1 0-2 6M20 4v7h-7" />
                    </svg>
                    {{ loading ? '读取中' : '刷新' }}
                </button>
            </div>
            <div role="alert" class="notice" v-if="problem || stale || data?.warnings.length">
                {{ problem || (stale ? '采集已超过 3 分钟，以下为上次记录' : '部分数据缺失，请检查采集任务') }}
                <span v-if="data?.warnings.length">· {{ data.warnings.join('、') }}</span>
            </div>
            <slot v-if="!standalone" name="controls" />
            <template v-if="data">
                <div class="summary">
                    <div v-for="item in stats" :key="item[0]">
                        <p>{{ item[0] }}</p>
                        <strong>{{ item[1] }}</strong>
                        <small>{{ item[2] }}</small>
                    </div>
                </div>
                <div class="nodes">
                    <article v-for="n in data.nodes" :key="n.name" class="node" :class="{ chosen: node === n.name }">
                        <button class="node-view" :aria-pressed="node === n.name" @click="choose(n.name)">
                            <span class="line">
                                <svg
                                    class="server"
                                    viewBox="0 0 30 30"
                                    width="35"
                                    height="35"
                                    stroke="currentColor"
                                    stroke-width="1.65"
                                    fill="none"
                                >
                                    <rect x="4" y="5" width="22" height="8" rx="2" />
                                    <rect x="4" y="17" width="22" height="8" rx="2" />
                                    <path d="M8 9h3m-3 12h3M17 9h5m-5 12h5" />
                                </svg>
                                <span class="name">
                                    <b>{{ n.name }}</b>
                                    <small>{{ n.ip }} · {{ n.role }}</small>
                                </span>
                                <span class="tag" :class="{ bad: !n.ready || !n.scheduling }">
                                    {{ !n.ready ? '未就绪' : n.scheduling ? '就绪' : '暂停调度' }}
                                </span>
                            </span>
                            <span class="metrics">
                                <span v-for="m in meters(n)" :key="m[0]" class="meter">
                                    <span class="line">
                                        <span>{{ m[0] }}</span>
                                        <small>{{ m[2] }}</small>
                                        <b>{{ m[1] == null ? '—' : m[1] + '%' }}</b>
                                    </span>
                                    <span class="track">
                                        <span
                                            v-if="m[1] != null"
                                            :class="{ warn: Number(m[1]) >= 80 }"
                                            :style="{ width: Math.min(100, Number(m[1])) + '%' }"
                                        ></span>
                                    </span>
                                </span>
                            </span>
                            <span class="footer">
                                {{ n.version }}
                                <i></i>
                                <span>{{ data.work.filter((w) => w.at.includes(n.name)).length }} 项工作负载 ›</span>
                            </span>
                        </button>
                        <slot v-if="!standalone" name="node" :item="n" :work="data.work" />
                    </article>
                </div>
                <section>
                    <nav aria-label="管理视图">
                        <button v-for="(tab, i) in tabs" :key="tab" :aria-pressed="view === i" @click="openTab(i)">
                            {{ tab }}
                        </button>
                    </nav>
                    <template v-if="view < 3">
                        <div class="tools">
                            <select v-if="view === 0" v-model="node" aria-label="选择节点">
                                <option value="">全部节点</option>
                                <option v-for="n in data.nodes" :value="n.name" :key="n.name">{{ n.name }}</option>
                            </select>
                            <input
                                v-model.trim="q"
                                type="search"
                                :placeholder="
                                    ['筛选应用、镜像或命名空间', '筛选卷名或命名空间', '筛选站点或域名'][view]
                                "
                            />
                            <label>
                                <input v-model="problemsOnly" type="checkbox" />
                                仅看异常
                            </label>
                            <i></i>
                            <small>共 {{ rows.length }} 项</small>
                        </div>
                        <p v-if="view === 2 && !data.checked" class="hint">尚无完整的入口检查记录。</p>
                        <p v-else-if="view === 2" class="hint">
                            内部实测于 {{ local(data.checked) }}。状态码和预期逐项比较，401 表示按预期拒绝未登录请求。
                        </p>
                        <div class="scroll">
                            <table>
                                <thead>
                                    <tr>
                                        <th v-for="name in heads[view]" :key="name">{{ name }}</th>
                                        <th v-if="!standalone && view === 0">操作</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    <tr v-for="r in rows" :key="r.id">
                                        <td v-for="(t, i) in r.cells" :key="i">
                                            <span v-if="i === r.cells.length - 1" class="tag" :class="{ bad: !r.ok }">
                                                {{ t }}
                                            </span>
                                            <template v-else>{{ t }}</template>
                                        </td>
                                        <td v-if="!standalone && r.workload">
                                            <slot name="application" :item="r.workload" :work="data.work" />
                                        </td>
                                    </tr>
                                    <tr v-if="!rows.length">
                                        <td class="empty" :colspan="!standalone && view === 0 ? 7 : 6">
                                            没有符合条件的记录
                                        </td>
                                    </tr>
                                </tbody>
                            </table>
                        </div>
                    </template>
                    <div v-else-if="view === 3" class="details">
                        <h2>备份记录</h2>
                        <dl>
                            <template v-for="r in backupRows" :key="r[0]">
                                <dt>{{ r[0] }}</dt>
                                <dd>{{ r[1] }}</dd>
                            </template>
                        </dl>
                        <p>副本编号相同只表示两端存在同批目录。业务数据覆盖范围及恢复能力须另行核验。</p>
                    </div>
                    <div v-else class="details">
                        <h2>维护影响预览</h2>
                        <p>选择计划维护的节点，查看可能受影响的工作负载。此操作不会改变调度或重启节点。</p>
                        <select v-model="node" aria-label="待维护节点">
                            <option value="">请选择节点</option>
                            <option v-for="n in data.nodes" :value="n.name" :key="n.name">{{ n.name }}</option>
                        </select>
                        <template v-if="selected">
                            <p>{{ selected.os }} · {{ selected.version }} · {{ selected.ip }}</p>
                            <p
                                class="notice"
                                v-if="
                                    selected.role === '控制节点' &&
                                    data.nodes.filter((n) => n.role === '控制节点').length === 1
                                "
                            >
                                唯一控制节点停机期间，集群 API 和新调度将不可用。
                            </p>
                            <p v-if="selected.disks.length > 1" class="notice">
                                本机挂载了数据盘，需先确认本地卷的备份和恢复路径。驱逐 Pod 无法自动搬移本地数据。
                            </p>
                            <p>
                                当前有 {{ affected.length }} 个工作负载在本机运行，其中
                                {{ affected.filter((w) => w.at.length === 1).length }} 个仅部署于本机。
                            </p>
                            <button class="refresh" @click="selectTab(0)">查看受影响的工作负载</button>
                        </template>
                    </div>
                </section>
            </template>
            <p v-else-if="loading" class="empty">正在读取集群数据…</p>
        </main>
    </div>
</template>
<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import logo from '@/assets/images/1panel-logo.svg?url';
import type { NodeInfo, Snapshot, Workload } from './types';
const props = defineProps<{
    standalone?: boolean;
    readSnapshot?: (signal: AbortSignal) => Promise<Snapshot>;
}>();
const data = ref<Snapshot>(),
    problem = ref(''),
    loading = ref(false),
    view = ref(0),
    node = ref(''),
    q = ref(''),
    problemsOnly = ref(false),
    now = ref(Date.now());
const tabs = ['工作负载', '持久卷', '入口验收', '备份', '维护预览'];
const heads = [
    ['应用', '命名空间', '所在节点', '重启次数', '可用副本', '状态'],
    ['卷名', '命名空间', '申领名称', '容量', '存储类', '状态'],
    ['业务', '主域名', '版本', '预期', '实测', '结果'],
];
const local = (s: number) => new Date(s * 1000).toLocaleString('zh-CN', { hour12: false });
const stale = computed(() => data.value && now.value / 1000 - data.value.stamp > 180);
const selected = computed(() => data.value?.nodes.find((n) => n.name === node.value));
const affected = computed(() => data.value?.work.filter((w) => w.at.includes(node.value)) || []);
const timed = (id?: string) =>
    id && /^\d{8}T\d{6}Z$/.test(id)
        ? local(Date.parse(id.replace(/(....)(..)(..)T(..)(..)(..)Z/, '$1-$2-$3T$4:$5:$6Z')) / 1000)
        : '暂无记录';
const stats = computed(() => {
    const d = data.value,
        pct = (xs: any[], check: (v: any) => boolean) => xs.filter(check).length + ' / ' + xs.length;
    return [
        ['就绪节点', pct(d.nodes, (n) => n.ready), '台'],
        ['可用工作负载', pct(d.work, (w) => w.ready === w.target), '项'],
        ['已绑定卷', pct(d.volumes, (v) => v.status === 'Bound'), '个'],
        ['入口检查', pct(d.checks, (c) => c.code === c.want), '项'],
    ];
});
const backupRows = computed(() => {
    const b = data.value.backup;
    return [
        ['每日计划', b.timer === 'active' ? '运行中' : '请核实'],
        ['上次服务执行', b.result === 'success' && b.last ? '成功' : '请核实'],
        ['最近本机备份', timed(b.last)],
        ['跨机副本', b.copied ? '同批目录已找到' : '尚未确认'],
        ['业务检查点', timed(b.business)],
    ];
});
function meters(n: NodeInfo): [string, number | null, string][] {
    return [
        ['CPU', n.load?.cpu ?? null, ''],
        ['内存', n.load?.percent ?? null, n.load ? n.load.memory + ' / ' + n.load.maxMem + ' GiB' : ''],
        ...n.disks.map(
            (d) =>
                [d.path === '/' ? '系统盘' : '数据盘', d.percent, '可用 ' + d.free + ' GiB'] as [
                    string,
                    number,
                    string,
                ],
        ),
    ];
}
function selectTab(i: number) {
    view.value = i;
    q.value = '';
    problemsOnly.value = false;
}
function openTab(i: number) {
    if (i === 0) node.value = '';
    selectTab(i);
}
function choose(n: string) {
    node.value = node.value === n ? '' : n;
    selectTab(0);
}
const rows = computed(() => {
    const d = data.value;
    function row(cells: (string | number)[], ok: boolean, extra = '', workload?: Workload) {
        return {
            id: cells.slice(0, 3).join('/'),
            cells,
            ok,
            keywords: (cells.join(' ') + extra).toLowerCase(),
            workload,
        };
    }
    const list =
        view.value === 0
            ? d.work
                  .filter((w) => !node.value || w.at.includes(node.value))
                  .map((w) =>
                      row(
                          [
                              w.name,
                              w.ns,
                              w.at.join('、') || '—',
                              w.restarts,
                              w.ready + ' / ' + w.target,
                              w.ready !== w.target ? '待检查' : w.target ? '就绪' : '已暂停',
                          ],
                          w.ready === w.target,
                          w.images.join(' '),
                          w,
                      ),
                  )
            : view.value === 1
              ? d.volumes.map((v) =>
                    row(
                        [v.vol, v.ns, v.name, v.size, v.storage, v.status === 'Bound' ? '已绑定' : v.status],
                        v.status === 'Bound',
                    ),
                )
              : d.checks.map((c) =>
                    row(
                        [
                            c.name,
                            c.domain,
                            c.version,
                            c.want,
                            c.code ?? '无响应',
                            c.code === c.want ? '符合预期' : '待检查',
                        ],
                        c.code === c.want,
                    ),
                );
    return list
        .map((item, i) => ({ ...item, id: item.id + ':' + i }))
        .filter((r) => (!q.value || r.keywords.includes(q.value.toLowerCase())) && (!problemsOnly.value || !r.ok));
});
async function preview(signal: AbortSignal): Promise<Snapshot> {
    const response = await fetch('/api/v2/muffin-cluster/snapshot', {
        cache: 'no-store',
        credentials: 'same-origin',
        signal,
    });
    if (!response.ok) throw Error();
    return response.json();
}
let clock: number;
let abort: AbortController;
async function refresh() {
    if (loading.value) return;
    loading.value = true;
    abort = new AbortController();
    const deadline = window.setTimeout(() => abort.abort(), 12000);
    try {
        const s = await (props.standalone ? preview : props.readSnapshot)(abort.signal);
        if (s.schema !== 1 || !Array.isArray(s.nodes) || !s.backup || !s.stamp) throw Error();
        data.value = s;
        problem.value = '';
    } catch {
        problem.value = '当前未能取得集群快照，请检查会话与采集服务。';
    } finally {
        loading.value = false;
        window.clearTimeout(deadline);
        now.value = Date.now();
    }
}
defineExpose({
    refresh,
    loading,
    current: computed(() => Boolean(data.value && !stale.value && !problem.value)),
});
onMounted(() => {
    refresh();
    clock = window.setInterval(refresh, 60000);
});
onUnmounted(() => {
    window.clearInterval(clock);
    abort?.abort();
});
</script>
<style scoped>
.muffin-fleet {
    --blue: #125de7;
    --ink: #182d49;
    --gray: #61728b;
    --line: #e2e9f1;
    --green: #087954;
    --mint: #e1f8ef;
    --card: #fff;
    color: var(--ink);
    font:
        14px/1.5 -apple-system,
        BlinkMacSystemFont,
        'Segoe UI',
        'Microsoft YaHei',
        sans-serif;
    text-align: left;
    font-variant-numeric: tabular-nums;
}
.solo {
    background: #f3f6fa;
    min-height: 100vh;
}
.muffin-fleet * {
    box-sizing: border-box;
}
h1,
p,
h2 {
    margin: 0;
}
button,
input,
select {
    font: inherit;
    color: inherit;
}
button,
select {
    cursor: pointer;
}
button:disabled {
    cursor: progress;
}
button {
    border: 0;
    background: none;
}
button:focus-visible,
select:focus-visible,
input:focus-visible {
    outline: 3px solid #70a6ff;
    outline-offset: 2px;
}
.brand {
    background: #fff;
    border-bottom: 1px solid var(--line);
}
.brand > div,
.line,
.footer,
.tools,
nav,
.titlebar,
.refresh,
.summary,
.metrics {
    display: flex;
    align-items: center;
}
.brand > div,
main {
    max-width: 1420px;
    margin: auto;
    padding: 0 4vw;
}
main {
    padding: 24px 0;
}
.solo main {
    padding: 25px 4vw 48px;
}
.brand > div {
    height: 66px;
    gap: 16px;
    color: #283f60;
    font-weight: 600;
    font-size: 16px;
}
.brand img {
    object-fit: contain;
}
.brand span {
    padding-left: 18px;
    border-left: 1px solid #d5dfec;
}
.brand small {
    font-size: 13px;
    color: #536a8b;
}
.brand small:last-child {
    border: 1px solid #d7e2f3;
    padding: 3px 10px;
    border-radius: 6px;
}
i {
    flex: 1;
}
.titlebar {
    justify-content: space-between;
    margin-bottom: 20px;
}
.titlebar p {
    color: var(--gray);
    font-size: 13px;
    margin-top: 4px;
}
h1 {
    font-size: 26px;
    letter-spacing: 0.01em;
    line-height: 1.4;
}
h2 {
    font-size: 18px;
}
.refresh {
    background: var(--blue);
    color: #fff;
    padding: 9px 16px;
    gap: 7px;
    border-radius: 7px;
    font-weight: 500;
}
.summary,
.node,
section {
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 12px;
    box-shadow: 0 2px 6px #0e417305;
}
.summary {
    padding: 17px 0;
    flex-wrap: wrap;
}
.summary > div {
    width: 25%;
    padding: 0 24px;
}
.summary > div + div {
    border-left: 1px solid var(--line);
}
.summary p {
    color: var(--gray);
    font-size: 13px;
}
.summary strong {
    font-size: 24px;
    font-weight: 650;
    margin-right: 7px;
}
small {
    font-size: 12px;
    color: var(--gray);
}
.nodes {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 16px;
    margin: 17px 0;
}
.node {
    min-width: 0;
    display: flex;
    flex-direction: column;
    transition: border-color 0.2s;
}
.node-view {
    width: 100%;
    display: flex;
    flex: 1;
    align-items: stretch;
    flex-direction: column;
    text-align: left;
    padding: 19px 20px 0;
    border-radius: 12px;
}
.node:hover,
.node.chosen {
    border-color: var(--blue);
}
.node.chosen {
    box-shadow: 0 0 0 1px var(--blue);
}
.node-view > * {
    width: 100%;
}
.server {
    flex-shrink: 0;
    padding: 3px;
    border-radius: 9px;
    background: #e9f1ff;
    color: var(--blue);
    margin-right: 10px;
}
.name {
    flex: 1;
    min-width: 0;
}
.name b {
    display: block;
    overflow-wrap: anywhere;
    font-size: 16px;
}
.name small {
    display: block;
    margin-top: 1px;
}
.tag {
    display: inline-flex;
    align-items: center;
    color: var(--green);
    background: var(--mint);
    padding: 3px 9px;
    font-weight: 500;
    border-radius: 6px;
    font-size: 12px;
    white-space: nowrap;
}
.tag::before {
    content: '';
    background: currentColor;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    margin-right: 6px;
}
.bad,
.notice {
    background: #fff1dc;
    color: #854518;
}
.metrics {
    flex-direction: column;
    margin: 18px 0;
    gap: 12px;
    flex: 1;
}
.meter {
    display: block;
    width: 100%;
    font-size: 13px;
}
.meter .line small {
    margin-left: auto;
}
.meter b {
    text-align: right;
    min-width: 50px;
}
.track,
.track span {
    display: block;
    border-radius: 8px;
}
.track {
    height: 6px;
    margin-top: 5px;
    background: #e7edf5;
    overflow: hidden;
}
.track span {
    height: 100%;
    background: #4785f3;
}
.track .warn {
    background: #f09a32;
}
.footer {
    font-size: 12px;
    color: var(--gray);
    border-top: 1px solid var(--line);
    padding: 12px 0;
}
.footer span {
    color: var(--blue);
}
nav {
    gap: 24px;
    padding: 0 22px;
    border-bottom: 1px solid var(--line);
    overflow: auto;
}
nav button {
    white-space: nowrap;
    height: 52px;
    font-weight: 600;
    border-bottom: 3px solid transparent;
    padding: 3px 0 0;
}
nav button[aria-pressed='true'] {
    color: var(--blue);
    border-color: var(--blue);
}
.tools {
    gap: 14px;
    flex-wrap: wrap;
    padding: 16px 22px;
}
.tools label {
    display: flex;
    gap: 6px;
    color: var(--gray);
    align-items: center;
}
select,
input[type='search'] {
    border: 1px solid #d5dfec;
    border-radius: 6px;
    padding: 7px 11px;
    background: var(--card);
    max-width: 100%;
}
input[type='search'] {
    width: 285px;
}
input[type='checkbox'] {
    accent-color: var(--blue);
}
.scroll {
    overflow: auto;
    padding: 0 22px 12px;
}
table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
    white-space: nowrap;
    text-align: left;
}
th {
    background: #f3f7fc;
    color: #586e89;
    font-weight: 500;
}
th,
td {
    padding: 12px 14px;
}
td {
    border-bottom: 1px solid var(--line);
}
td:first-child {
    font-weight: 600;
}
tr:hover td {
    background: #f6faff;
}
.empty {
    padding: 36px;
    text-align: center;
    color: var(--gray);
}
.details {
    padding: 24px;
}
dl {
    display: grid;
    grid-template-columns: 155px 1fr;
    gap: 12px;
}
dt,
.details p,
.hint {
    color: var(--gray);
}
dd {
    margin: 0;
    font-weight: 600;
}
.hint {
    padding: 0 22px 16px;
    font-size: 13px;
}
.details p {
    margin: 14px 0;
}
.notice,
.details .notice {
    padding: 12px 16px;
    border-radius: 8px;
    margin-bottom: 16px;
    color: #854518;
}
@media (max-width: 1080px) {
    .nodes {
        gap: 10px;
    }
    .node-view {
        padding: 14px 12px 0;
    }
    .name b {
        font-size: 14px;
    }
    .server {
        display: none;
    }
    .summary > div {
        padding: 0 15px;
    }
    .name small {
        font-size: 11px;
    }
}
@media (max-width: 840px) {
    .nodes {
        grid-template-columns: 1fr;
    }
    .server {
        display: block;
    }
    .summary > div {
        width: 50%;
        padding: 6px 15px;
    }
    .summary > div:nth-child(3) {
        border-left: none;
    }
    .summary {
        padding: 7px 0;
    }
    .metrics {
        display: grid;
        grid-template-columns: 1fr 1fr;
    }
    .meter {
        grid-column: 1/-1;
    }
    nav {
        gap: 18px;
    }
    .brand > div {
        gap: 10px;
    }
    .brand small:first-of-type {
        display: none;
    }
    .tools {
        gap: 9px;
    }
    .tools,
    .scroll,
    nav {
        padding-left: 14px;
        padding-right: 14px;
    }
    .metrics {
        display: flex;
    }
    .brand img {
        width: 95px;
    }
}
</style>
