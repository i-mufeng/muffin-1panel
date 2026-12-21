export type Counters = { limit: number; running: number; queued: number; queueDepth: number; rejected: number };
export type Metrics = { cpu: number | null; memory: number | null; restarts: number };
export type Pod = Metrics & {
    name: string;
    node: string;
    state: string;
    ready: boolean;
    started: number | null;
    slots: Counters | null;
    reads: Counters | null;
};
export const environments = { prod: '生产', dev: '开发', check: '验收', other: '其他' };
export type Engine = Metrics & {
    id: string;
    name: string;
    namespace: string;
    workload: string;
    container: string;
    env: keyof typeof environments;
    role: 'office' | 'ocr';
    version: string;
    image: string;
    desired: number;
    ready: number;
    cpuLimit: number | null;
    memoryLimit: number | null;
    pods: Pod[];
    history: [number, number | null, number | null, number][];
};
export type OfficeSample = { version: 1; at: number; interval: number; metrics: boolean; items: Engine[] };

export const timeLabel = (at: number, full = false) =>
    new Date(at * 1000).toLocaleTimeString('zh-CN', {
        hour: '2-digit',
        minute: '2-digit',
        ...(full ? { second: '2-digit' } : {}),
        hour12: false,
    });
export function formatMetric(n: number | null, key: 'cpu' | 'memory') {
    if (n == null || !Number.isFinite(n)) return '—';
    if (key === 'cpu') return n >= 1000 ? (n / 1000).toFixed(2) + ' 核' : Number(n.toFixed(2)) + ' m';
    return n >= 1024 ? (n / 1024).toFixed(2) + ' GiB' : Number(n.toFixed(1)) + ' MiB';
}
export function aggregate(items: Engine[], key: 'cpu' | 'memory') {
    if (!items.length || items.some((e) => e[key] == null)) return null;
    return items.reduce((n, e) => n + e[key], 0);
}
export function counter(pods: Pod[], key: 'slots' | 'reads'): Counters | null {
    if (!pods.length || !pods.every((p) => p[key] != null)) return null;
    const sum = { limit: 0, running: 0, queued: 0, queueDepth: 0, rejected: 0 };
    for (const p of pods) {
        for (const k of Object.keys(sum) as (keyof Counters)[]) sum[k] += p[key][k];
    }
    return sum;
}
export function busy(pods: Pod[]) {
    return pods.some((p) => (p.slots?.queued || 0) + (p.reads?.queued || 0) > 0);
}
export function healthy(e: Engine) {
    return e.desired > 0 && e.ready >= e.desired && e.pods.every((p) => p.ready);
}
export function order(a: Engine, b: Engine) {
    const rank = { prod: 0, dev: 1, check: 2, other: 3 };
    return (
        Number(healthy(a)) - Number(healthy(b)) ||
        Number(busy(b.pods)) - Number(busy(a.pods)) ||
        rank[a.env] - rank[b.env] ||
        a.name.localeCompare(b.name, 'zh-CN') ||
        a.role.localeCompare(b.role)
    );
}
export function isStale(doc: OfficeSample, now: number) {
    return now - doc.at > Math.max(90, doc.interval * 3) || doc.at > now + 60;
}
export function points(engine: Engine, field: 'cpu' | 'memory' | 'ready', at: number, minutes: number, step: number) {
    const result: [number, number | null][] = [];
    const idx = { cpu: 1, memory: 2, ready: 3 }[field];
    for (const item of engine.history) {
        const stamp = item[0];
        if (stamp < at - minutes * 60 || stamp > at) continue;
        const last = result.at(-1);
        if (last && stamp * 1000 - last[0] > step * 2000) result.push([last[0] + step * 1000, null]);
        result.push([stamp * 1000, item[idx]]);
    }
    return result;
}
