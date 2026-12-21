<template>
    <main class="office" :aria-busy="loading">
        <header class="head">
            <div class="heading">
                <span class="brand">
                    <el-icon :size="23"><Document /></el-icon>
                </span>
                <div>
                    <h1>Office 引擎</h1>
                    <span class="muted">集群监控</span>
                </div>
            </div>
            <div class="actions">
                <span v-if="doc" role="status" class="stamp" :class="{ warn: stale }">
                    {{ stale ? '上次采集' : '采集于' }} {{ timeLabel(doc.at, true) }}
                </span>
                <el-switch
                    v-model="auto"
                    inline-prompt
                    active-text="自动"
                    inactive-text="暂停"
                    aria-label="每 30 秒自动刷新"
                />
                <el-button :loading="loading" :icon="Refresh" @click="refresh">刷新</el-button>
            </div>
        </header>
        <el-alert
            v-if="issue || stale"
            :title="issue || '快照已过期，请检查采集服务或设备时间。'"
            type="warning"
            show-icon
            :closable="false"
        />
        <el-alert
            v-else-if="doc && !doc.metrics && doc.items.length"
            title="暂时无法获取资源指标，下方保留就绪状态和重启次数。"
            type="info"
            show-icon
            :closable="false"
        />
        <template v-if="doc">
            <div class="kpis">
                <section v-for="tile in tiles" :key="tile.title" class="panel tile">
                    <div>
                        <span class="muted">{{ tile.title }}</span>
                        <strong>{{ tile.value }}</strong>
                        <small>{{ tile.note }}</small>
                    </div>
                    <span class="glyph" :style="{ color: tile.color }">
                        <el-icon :size="21"><component :is="tile.icon" /></el-icon>
                    </span>
                </section>
            </div>
            <div class="workspace">
                <section class="panel list">
                    <div class="filters">
                        <div class="envs" role="group" aria-label="环境">
                            <button
                                v-for="tab in tabs"
                                :key="tab.id"
                                type="button"
                                :aria-pressed="env === tab.id"
                                @click="env = tab.id"
                            >
                                {{ tab.name }}
                                <span>{{ tab.count }}</span>
                            </button>
                        </div>
                        <el-input
                            v-model="query"
                            clearable
                            :prefix-icon="Search"
                            placeholder="搜索业务、节点或版本"
                            aria-label="搜索实例"
                        />
                    </div>
                    <div v-if="visible.length" class="scroll">
                        <table>
                            <thead>
                                <tr>
                                    <th>业务 / 实例</th>
                                    <th>就绪</th>
                                    <th>CPU</th>
                                    <th>内存</th>
                                    <th>计算槽</th>
                                    <th>重启</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr
                                    v-for="item in visible"
                                    :key="item.id"
                                    :class="{ selected: current?.id === item.id }"
                                    @click="select(item)"
                                >
                                    <td>
                                        <button
                                            type="button"
                                            :aria-pressed="current?.id === item.id"
                                            :aria-label="item.name + ' ' + item.id"
                                            @click.stop="select(item)"
                                        >
                                            <span class="line">
                                                <b>{{ item.name }}{{ item.role === 'ocr' ? ' · OCR' : '' }}</b>
                                                <em v-if="item.env !== 'prod'" :class="item.env">
                                                    {{ environments[item.env] }}
                                                </em>
                                            </span>
                                            <small>{{ item.namespace }}/{{ item.workload }}</small>
                                        </button>
                                    </td>
                                    <td>
                                        <span class="health" :class="statusClass(item)" :title="status(item)">
                                            <i />
                                            {{ item.ready }}/{{ item.desired }}
                                        </span>
                                    </td>
                                    <td>{{ formatMetric(item.cpu, 'cpu') }}</td>
                                    <td>{{ formatMetric(item.memory, 'memory') }}</td>
                                    <td :class="{ warn: busy(item.pods) }">{{ usage(item) }}</td>
                                    <td>{{ item.restarts }}</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                    <el-empty
                        v-else
                        :description="all.length ? '没有匹配的实例' : '当前没有运行中的 Office 工作负载'"
                    />
                    <footer>
                        <span>显示 {{ visible.length }} / {{ all.length }} 组</span>
                        <span>计算槽为执行中 / 上限，— 表示未采集</span>
                    </footer>
                </section>
                <section v-if="current" ref="detail" class="panel detail" aria-label="实例详情">
                    <div class="titlebar">
                        <h2>{{ current.name }}{{ current.role === 'ocr' ? ' · OCR' : '' }}</h2>
                        <span class="health" :class="statusClass(current)">
                            <i />
                            {{ status(current) }}
                        </span>
                    </div>
                    <p class="identity">
                        {{ environments[current.env] }} · {{ current.version }} · {{ current.container }}
                    </p>
                    <Trend :engine="current" :at="doc.at" :interval="doc.interval" />
                    <div class="separated">
                        <h3>处理并发</h3>
                        <table v-if="lanes.some((l) => l.data)" class="lanes">
                            <thead>
                                <tr>
                                    <th>类型</th>
                                    <th>使用 / 上限</th>
                                    <th>排队 / 容量</th>
                                    <th>累计拒绝</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="lane in lanes" :key="lane.name">
                                    <td>{{ lane.name }}</td>
                                    <template v-if="lane.data">
                                        <td>{{ lane.data.running }} / {{ lane.data.limit }}</td>
                                        <td :class="{ warn: lane.data.queued > 0 }">
                                            {{ lane.data.queued }} / {{ lane.data.queueDepth }}
                                        </td>
                                        <td>{{ lane.data.rejected }}</td>
                                    </template>
                                    <td v-else colspan="3">未采集</td>
                                </tr>
                            </tbody>
                        </table>
                        <p v-else class="muted">此实例未提供完整槽位数据</p>
                    </div>
                    <div class="separated">
                        <div class="titlebar">
                            <h3>运行副本</h3>
                            <small>共 {{ current.pods.length }} 个</small>
                        </div>
                        <div v-for="p in current.pods" :key="p.name" class="pod">
                            <span class="line">
                                <i :class="stale ? 'old' : p.ready ? 'ok' : 'bad'" />
                                <b>{{ p.node || '等待调度' }}</b>
                                <small>{{ p.state }} · 重启 {{ p.restarts }} 次</small>
                            </span>
                            <code>{{ p.name }}</code>
                            <small v-if="p.started">
                                启动于 {{ new Date(p.started * 1000).toLocaleString('zh-CN', { hour12: false }) }}
                            </small>
                            <small v-if="current.pods.length > 1">
                                {{ formatMetric(p.cpu, 'cpu') }} · {{ formatMetric(p.memory, 'memory') }}
                            </small>
                        </div>
                        <div v-if="!current.pods.length" class="muted">暂无运行副本</div>
                        <details>
                            <summary>镜像与资源限制</summary>
                            <code>{{ current.image }}</code>
                            <small>
                                每个容器上限　CPU {{ formatMetric(current.cpuLimit, 'cpu') }} · 内存
                                {{ formatMetric(current.memoryLimit, 'memory') }}
                            </small>
                        </details>
                    </div>
                </section>
            </div>
        </template>
        <el-skeleton v-else-if="loading" animated :rows="8" />
        <el-empty v-else description="未取得 Office 引擎监控数据">
            <el-button @click="refresh">重试</el-button>
        </el-empty>
    </main>
</template>
<script setup lang="ts">
import {
    computed,
    ref,
    shallowRef,
    onMounted,
    onBeforeUnmount,
    onActivated,
    onDeactivated,
    nextTick,
    watch,
} from 'vue';
import { Document, Refresh, Search, Cpu, CircleCheck, Coin, Timer } from '@element-plus/icons-vue';
import Trend from './Trend.vue';
import {
    type OfficeSample,
    type Engine,
    aggregate,
    busy,
    counter,
    environments,
    formatMetric,
    healthy,
    isStale,
    order,
    timeLabel,
} from './model';

const props = defineProps<{ read: (signal: AbortSignal) => Promise<OfficeSample> }>();
const doc = shallowRef<OfficeSample>();
const detail = ref<HTMLElement>();
const loading = ref(false);
const auto = ref(true);
const issue = ref('');
const env = ref('all');
const query = ref('');
const selected = ref('');
const clock = ref(Date.now() / 1000);
const stale = computed(() => !!doc.value && (!!issue.value || isStale(doc.value, clock.value)));
const all = computed(() => (doc.value?.items || []).slice().sort(order));
const tabs = computed(() => [
    { id: 'all', name: '全部', count: all.value.length },
    ...Object.entries(environments)
        .map(([id, name]) => ({ id, name, count: all.value.filter((e) => e.env === id).length }))
        .filter((t) => t.count || t.id === env.value),
]);
const visible = computed(() =>
    all.value.filter(
        (e) =>
            (env.value === 'all' || e.env === env.value) &&
            [e.id, e.name, e.version, ...e.pods.map((p) => p.node)]
                .join(' ')
                .toLowerCase()
                .includes(query.value.trim().toLowerCase()),
    ),
);
const current = computed(() => visible.value.find((e) => e.id === selected.value) || visible.value[0]);
const lanes = computed(() => [
    { name: '计算', data: counter(current.value?.pods || [], 'slots') },
    { name: '读取', data: counter(current.value?.pods || [], 'reads') },
]);
const tiles = computed(() => {
    const items = visible.value;
    const pods = items.flatMap((e) => e.pods);
    const ready = pods.filter((p) => p.ready).length;
    const desired = items.reduce((n, e) => n + e.desired, 0);
    const missed = items.filter((e) => !healthy(e)).length;
    const cpu = aggregate(items, 'cpu');
    const mem = aggregate(items, 'memory');
    const observed = pods.filter((p) => p.slots != null);
    const slots = counter(observed, 'slots');
    return [
        {
            title: stale.value ? '上次就绪' : '就绪副本',
            value: ready + ' / ' + desired,
            note: missed ? missed + ' 组未完全就绪' : items.length + ' 组引擎',
            icon: CircleCheck,
            color: stale.value ? '#8795a8' : missed ? '#df642a' : '#0c9b75',
        },
        {
            title: 'CPU 用量',
            value: formatMetric(cpu, 'cpu'),
            note: cpu == null ? '无完整采样' : '容器合计 · m 为毫核',
            icon: Cpu,
            color: '#437de1',
        },
        {
            title: '内存用量',
            value: formatMetric(mem, 'memory'),
            note:
                mem == null
                    ? '无完整采样'
                    : '分布在 ' + new Set(pods.map((p) => p.node).filter(Boolean)).size + ' 个节点',
            icon: Coin,
            color: '#8762d7',
        },
        {
            title: '计算排队',
            value: slots ? String(slots.queued) : '—',
            note: '已采集 ' + observed.length + ' / ' + pods.length + ' 个副本',
            icon: Timer,
            color: slots?.queued ? '#d86920' : '#2383b7',
        },
    ];
});
function status(e: Engine) {
    return stale.value ? '待更新' : !healthy(e) ? '未就绪' : busy(e.pods) ? '排队中' : '就绪';
}
function statusClass(e: Engine) {
    return stale.value ? 'old' : !healthy(e) ? 'bad' : busy(e.pods) ? 'warn' : 'ok';
}
function usage(e: Engine) {
    const s = counter(e.pods, 'slots');
    return s ? s.running + ' / ' + s.limit : '—';
}
async function select(e: Engine) {
    selected.value = e.id;
    await nextTick();
    if (detail.value && detail.value.getBoundingClientRect().top > window.innerHeight * 0.7)
        detail.value.scrollIntoView({ block: 'start' });
}
let request: AbortController | undefined;
async function refresh() {
    if (loading.value) return;
    const controller = new AbortController();
    request = controller;
    loading.value = true;
    try {
        const next = await props.read(controller.signal);
        if (controller.signal.aborted) return;
        if (
            next?.version !== 1 ||
            !Number.isFinite(next.at) ||
            next.interval !== 30 ||
            !Array.isArray(next.items) ||
            !next.items.every((e) => Array.isArray(e.pods) && Array.isArray(e.history) && e.env in environments)
        )
            throw Error();
        doc.value = next;
        if (!selected.value) selected.value = visible.value[0]?.id || '';
        issue.value = '';
    } catch (error) {
        if (controller.signal.aborted) return;
        const code = (error as { response?: { status?: number } })?.response?.status;
        if (code === 401 || code === 403) doc.value = undefined;
        issue.value =
            code === 401 || code === 403
                ? '请使用 1Panel 管理员账号重新登录。'
                : '读取失败，请检查面板会话和采集服务。';
    } finally {
        if (request === controller) {
            clock.value = Date.now() / 1000;
            loading.value = false;
        }
    }
}
let timer: number | undefined;
function onVisible() {
    if (auto.value && !document.hidden) refresh();
}
function start() {
    if (timer != null) return;
    refresh();
    timer = window.setInterval(() => {
        clock.value = Date.now() / 1000;
        onVisible();
    }, 30000);
    document.addEventListener('visibilitychange', onVisible);
}
function stop() {
    window.clearInterval(timer);
    timer = undefined;
    document.removeEventListener('visibilitychange', onVisible);
    request?.abort();
    request = undefined;
    loading.value = false;
}
watch(auto, (active) => {
    if (active) refresh();
});
onMounted(start);
onActivated(start);
onDeactivated(stop);
onBeforeUnmount(stop);
</script>
<style scoped src="./monitor.css"></style>
