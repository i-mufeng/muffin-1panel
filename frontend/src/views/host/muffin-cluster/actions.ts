// Loaded only through the CE route. The standalone preview has no panel HTTP client.
import http, { type RequestConfig } from '@/api';
import type { Snapshot } from './types';

export type NodeCapability = {
    name: string;
    unschedulable: boolean;
    resourceVersion: string;
};
export type DeploymentCapability = {
    namespace: string;
    name: string;
    replicas: number;
    restart: boolean;
    minReplicas: number;
    maxReplicas: number;
    resourceVersion: string;
};
export type Capabilities = {
    enabled: boolean;
    partial: boolean;
    nodes: NodeCapability[];
    deployments: DeploymentCapability[];
};
export type Intent =
    | { action: 'cordon' | 'uncordon'; target: NodeCapability; workloads: number; singleNode: number }
    | { action: 'restart' | 'scale'; target: DeploymentCapability; ready: number; nodes: string[] };

type Submission = {
    action: Intent['action'];
    namespace?: string;
    name: string;
    status: 'submitted';
};

const root = '/muffin-cluster';
const options: RequestConfig = {
    headers: { CurrentNode: 'local' },
    timeout: 12000,
    errorMessageMode: 'manual',
};

export function readSnapshot(signal: AbortSignal) {
    // The snapshot endpoint returns the document itself, unlike the wrapped management endpoints.
    return http.service.get<Snapshot, Snapshot>(root + '/snapshot', { ...options, signal });
}

export async function capabilities(signal: AbortSignal) {
    const result = await http.get<Capabilities>(root + '/capabilities', undefined, { ...options, signal });
    if (result?.code !== 200 || typeof result.data?.enabled !== 'boolean') throw Error();
    const { enabled, partial, nodes, deployments } = result.data;
    return {
        enabled,
        partial,
        nodes:
            enabled && Array.isArray(nodes)
                ? nodes.filter((n) => n.resourceVersion && typeof n.unschedulable === 'boolean')
                : [],
        deployments:
            enabled && Array.isArray(deployments)
                ? deployments.filter((d) => d.resourceVersion && Number.isInteger(d.replicas))
                : [],
    };
}

export function scaleChoices(target: DeploymentCapability) {
    if (!target || !Number.isInteger(target.minReplicas) || !Number.isInteger(target.maxReplicas)) return [];
    return [1, 2, 3].filter((n) => n >= target.minReplicas && n <= target.maxReplicas && n !== target.replicas);
}

export function identity(intent: Intent): string {
    const { target } = intent;
    return 'namespace' in target ? target.namespace + '/' + target.name : target.name;
}

export function caption(action: Intent['action']) {
    return { cordon: '暂停调度', uncordon: '恢复调度', restart: '重启应用', scale: '调整副本数' }[action];
}

export async function submit(intent: Intent, confirm: string, replicas?: number) {
    const { action, target } = intent;
    if (confirm !== identity(intent)) throw Error();
    const body = { action, name: target.name, resourceVersion: target.resourceVersion, confirm };
    const deployment = 'namespace' in target;
    if (action === 'scale' && (!deployment || !scaleChoices(target).includes(replicas))) throw Error();
    if (action === 'restart' && (!deployment || !target.restart)) throw Error();
    const request = {
        ...body,
        ...(deployment ? { namespace: target.namespace } : {}),
        ...(action === 'scale' ? { replicas } : {}),
    };
    const result = await http.postLocalNode<Submission>(root + '/action', request, 30000, {
        errorMessageMode: 'manual',
        headers: { 'Content-Type': 'application/json' },
    });
    const response = result?.data;
    if (
        result?.code !== 200 ||
        response?.status !== 'submitted' ||
        response.action !== action ||
        response.name !== target.name ||
        (deployment && response.namespace !== target.namespace)
    )
        throw Error();
}

export function explain(error: unknown): string {
    // Never render command output, request details or raw upstream errors.
    const failure = error as { response?: { status?: number; data?: { code?: number } }; code?: number };
    const code = failure?.response?.data?.code ?? failure?.response?.status ?? failure?.code;
    switch (code) {
        case 400:
        case 422:
            return '目标或副本数未通过校验，请刷新后重新选择。';
        case 401:
        case 403:
        case 412:
            return '操作未获授权。请核对管理员会话和允许操作的范围。';
        case 409:
            return '目标状态已变化，请查看最新状态并重新确认。';
        case 404:
            return '未找到这个目标或管理接口，请刷新后核对。';
        case 429:
            return '操作过于频繁，请稍后刷新。';
        default:
            return '暂时无法确认提交结果。请先刷新并核对目标状态，避免重复操作。';
    }
}
