<template>
    <div class="cluster-admin">
        <SnapshotView ref="dashboard" :read-snapshot="read">
            <template #controls>
                <div class="toolbar">
                    <span role="status" :class="{ warning: unavailable || policy?.partial }">{{ hint }}</span>
                    <RouterLink :to="{ name: 'Terminal' }" class="terminal">
                        主机终端
                        <span aria-hidden="true">›</span>
                    </RouterLink>
                </div>
                <div
                    v-if="result"
                    :role="result.error ? 'alert' : 'status'"
                    class="result"
                    :class="{ warning: result.error }"
                >
                    <span>{{ result.text }}</span>
                    <button type="button" aria-label="关闭提示" @click="result = null">×</button>
                </div>
            </template>
            <template #node="{ item, work }">
                <div v-if="nodes.has(item.name)" class="node-action">
                    <span>{{ nodes.get(item.name).unschedulable ? '调度已暂停' : '允许调度' }}</span>
                    <button type="button" :disabled="!available" @click="prepareNode(item, work)">
                        {{ nodes.get(item.name).unschedulable ? '恢复调度' : '暂停调度' }}
                    </button>
                </div>
            </template>
            <template #application="{ item, work }">
                <div v-if="permitted(item, work)" class="actions">
                    <button
                        v-if="deployment(item).restart && deployment(item).replicas > 0"
                        type="button"
                        :disabled="!available"
                        @click="prepareWork(item, 'restart')"
                    >
                        重启
                    </button>
                    <button
                        v-if="scaleChoices(deployment(item)).length"
                        type="button"
                        :disabled="!available"
                        @click="prepareWork(item, 'scale')"
                    >
                        调整副本
                    </button>
                </div>
                <span v-else class="muted">只读</span>
            </template>
        </SnapshotView>
        <ActionDialog
            v-if="intent"
            :intent="intent"
            :busy="posting"
            :valid="valid"
            @cancel="intent = null"
            @confirm="apply"
        />
    </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onDeactivated, ref, shallowRef } from 'vue';
import { RouterLink } from 'vue-router';
import ActionDialog from './ActionDialog.vue';
import SnapshotView from './Snapshot.vue';
import type { NodeInfo, Workload } from './types';
import {
    capabilities,
    caption,
    explain,
    identity,
    readSnapshot,
    scaleChoices,
    submit,
    type Capabilities,
    type Intent,
} from './actions';

const dashboard = ref<InstanceType<typeof SnapshotView>>();
const policy = shallowRef<Capabilities>();
const unavailable = ref(false);
const reading = ref(false);
const posting = ref(false);
const intent = shallowRef<Intent>();
const result = ref<{ error: boolean; text: string }>();
const nodes = computed(() => new Map(policy.value?.nodes.map((n) => [n.name, n])));
const deployments = computed(() => new Map(policy.value?.deployments.map((d) => [d.namespace + '/' + d.name, d])));
const available = computed(
    () =>
        dashboard.value?.current &&
        !dashboard.value.loading &&
        policy.value?.enabled &&
        !reading.value &&
        !posting.value &&
        !intent.value,
);
const hint = computed(() => {
    if (posting.value) return '正在提交操作，请勿重复点击。';
    if (reading.value) return '正在核对允许操作的目标…';
    if (unavailable.value) return '暂时无法核对管理权限，当前只读。请刷新后再试。';
    if (!policy.value?.enabled) return '当前只读。集群操作未启用。';
    if (!dashboard.value?.current) return '快照不可用或已过期，操作已暂停。';
    if (policy.value.partial) return '部分目标状态未能核实，仅已确认的目标可以操作。';
    return '可管理 ' + nodes.value.size + ' 个节点和 ' + deployments.value.size + ' 个应用。操作前需输入目标名称。';
});
function deployment(w: Workload) {
    return deployments.value.get(w.ns + '/' + w.name);
}
function permitted(w: Workload, all: Workload[]) {
    const target = deployment(w);
    // Snapshot schema 1 lacks a kind field. Do not act on an ambiguous namespace/name.
    if (!target || all.filter((v) => v.name === w.name && v.ns === w.ns).length !== 1) return false;
    return (target.restart && target.replicas > 0) || scaleChoices(target).length > 0;
}

let pending: AbortController;
let disposed = false;
async function updatePolicy() {
    pending?.abort();
    const controller = new AbortController();
    pending = controller;
    reading.value = true;
    try {
        const fresh = await capabilities(controller.signal);
        if (controller.signal.aborted) return false;
        policy.value = fresh;
        unavailable.value = false;
        return fresh.enabled;
    } catch {
        if (!controller.signal.aborted) {
            policy.value = undefined;
            unavailable.value = true;
        }
        return false;
    } finally {
        if (pending === controller) reading.value = false;
    }
}
function read(signal: AbortSignal) {
    if (!reading.value && !posting.value) void updatePolicy();
    return readSnapshot(signal);
}
function changed() {
    result.value = { error: true, text: '目标状态或操作范围已变化，请核对后重新选择。' };
}
async function prepareNode(node: NodeInfo, work: Workload[]) {
    if (!available.value) return;
    const previous = nodes.value.get(node.name);
    if (!previous || !(await updatePolicy()) || disposed) return;
    const target = nodes.value.get(node.name);
    if (!target || target.unschedulable !== previous.unschedulable) return changed();
    const affected = work.filter((w) => w.at.includes(node.name));
    intent.value = {
        action: target.unschedulable ? 'uncordon' : 'cordon',
        target,
        workloads: affected.length,
        singleNode: affected.filter((w) => w.at.length === 1).length,
    };
}
async function prepareWork(w: Workload, action: 'restart' | 'scale') {
    if (!available.value || !(await updatePolicy()) || disposed) return;
    const target = deployment(w);
    if (!target || (action === 'restart' ? !target.restart || target.replicas < 1 : !scaleChoices(target).length))
        return changed();
    intent.value = { action, target, ready: w.ready, nodes: w.at };
}

const valid = computed(() => {
    const current = intent.value;
    if (!current || !dashboard.value?.current || !policy.value?.enabled) return false;
    if ('workloads' in current) {
        const state = nodes.value.get(current.target.name);
        return (
            state?.resourceVersion === current.target.resourceVersion &&
            state.unschedulable === current.target.unschedulable
        );
    }
    const state = deployments.value.get(identity(current));
    return (
        state?.resourceVersion === current.target.resourceVersion &&
        state.restart === current.target.restart &&
        state.minReplicas === current.target.minReplicas &&
        state.maxReplicas === current.target.maxReplicas
    );
});
async function apply(text: string, replicas?: number) {
    const current = intent.value;
    if (posting.value || !current || !valid.value || text !== identity(current)) return;
    posting.value = true;
    const label = caption(current.action) + ' · ' + identity(current);
    try {
        await submit(current, text, replicas);
        const detail = current.action === 'scale' ? '，期望副本数为 ' + replicas : '';
        result.value = {
            error: false,
            text: label + ' 已提交' + detail + '。页面正在刷新，采集结果可能稍后更新，请复核实际状态。',
        };
    } catch (error) {
        result.value = { error: true, text: label + ' 未确认成功。' + explain(error) };
    } finally {
        intent.value = undefined;
        posting.value = false;
        if (!disposed) {
            if (dashboard.value?.loading) void updatePolicy();
            else void dashboard.value?.refresh();
        }
    }
}
onDeactivated(() => {
    pending?.abort();
    intent.value = undefined;
});
onBeforeUnmount(() => {
    disposed = true;
    pending?.abort();
});
</script>
<style scoped>
.toolbar,
.node-action,
.actions,
.result {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    font-size: 13px;
}
.toolbar {
    flex-wrap: wrap;
    margin: 0 0 14px;
    color: var(--gray);
}
.terminal,
.node-action button,
.actions button {
    color: var(--blue);
    font-weight: 600;
    white-space: nowrap;
    border-radius: 5px;
    background: transparent;
    cursor: pointer;
    border: 0;
    padding: 6px 8px;
}
.terminal {
    background: #edf4ff;
    text-decoration: none;
    padding: 7px 12px;
}
.terminal span {
    margin-left: 5px;
}
.terminal:hover,
.node-action button:enabled:hover,
.actions button:enabled:hover {
    background: #e4efff;
}
.actions {
    justify-content: flex-start;
    gap: 1px;
    margin: -4px -8px;
}
.node-action {
    margin: 0 20px;
    padding: 6px 0;
    border-top: 1px solid var(--line);
    color: var(--gray);
}
.node-action button {
    margin-right: -8px;
}
.cluster-admin button:disabled {
    cursor: not-allowed;
    opacity: 0.55;
}
.result {
    margin: 0 0 16px;
    padding: 10px 14px;
    background: var(--mint);
    color: var(--green);
    border-radius: 8px;
    overflow-wrap: anywhere;
}
.result button {
    border: 0;
    background: none;
    padding: 2px 6px;
    color: inherit;
    cursor: pointer;
    font-size: 18px;
}
.muted {
    color: var(--gray);
}
.warning {
    color: #854518;
}
.result.warning {
    background: #fff1dc;
}
</style>
