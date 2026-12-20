<template>
    <dialog ref="dialog" aria-labelledby="action-label" aria-describedby="action-impact" @cancel.prevent="cancel">
        <form @submit.prevent="confirmAction">
            <h2 id="action-label">{{ caption(intent.action) }}</h2>
            <div class="target">{{ identity(intent) }}</div>
            <template v-if="'workloads' in intent">
                <p>当前节点承载 {{ intent.workloads }} 项工作负载，其中 {{ intent.singleNode }} 项只部署在本机。</p>
                <p id="action-impact" class="impact">
                    {{
                        intent.action === 'cordon'
                            ? '调度器将停止向此节点分配新的普通 Pod。现有 Pod 继续运行。使用本地卷的应用重建时可能一直等待调度。'
                            : '此节点将重新接收调度。调度器仍会检查节点状态、资源和调度限制，现有 Pod 不会自动迁回。'
                    }}
                </p>
            </template>
            <template v-else>
                <p>当前目标为 {{ intent.target.replicas }} 个副本，最近快照中有 {{ intent.ready }} 个就绪。</p>
                <p v-if="intent.nodes.length">所在节点为 {{ intent.nodes.join('、') }}。</p>
                <template v-if="intent.action === 'scale'">
                    <label for="replicas">新的副本数</label>
                    <select id="replicas" v-model="replicas" required :disabled="busy" @change="confirmation = ''">
                        <option disabled :value="null">请选择</option>
                        <option v-for="n in choices" :key="n" :value="n">{{ n }} 个副本</option>
                    </select>
                    <p id="action-impact" class="impact">{{ scaleImpact }}</p>
                </template>
                <p v-else id="action-impact" class="impact">
                    将按此 Deployment 的更新策略替换 Pod。滚动更新会逐步替换，Recreate 会先停止旧副本再启动新副本。
                    单副本或先停后启时服务可能短暂中断，请先确认没有未完成的任务。
                </p>
            </template>
            <label for="confirm-target">输入完整{{ 'workloads' in intent ? '节点名' : '命名空间和应用名' }}确认</label>
            <code>{{ identity(intent) }}</code>
            <input
                id="confirm-target"
                v-model="confirmation"
                :disabled="busy || (intent.action === 'scale' && replicas === null)"
                autocomplete="off"
                autocapitalize="off"
                :spellcheck="false"
                required
            />
            <p v-if="confirmation && confirmation !== identity(intent)" class="mismatch">名称不一致，请逐字核对。</p>
            <p v-if="!valid && !busy" role="alert" class="mismatch">可操作状态已更新或失效。请取消后重新选择目标。</p>
            <footer>
                <button type="button" :disabled="busy" @click="cancel">取消</button>
                <button type="submit" class="submit" :disabled="!canSubmit">
                    {{ busy ? '提交中…' : '确认' + caption(intent.action) }}
                </button>
            </footer>
        </form>
    </dialog>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { caption, identity, scaleChoices, type Intent } from './actions';

const props = defineProps<{ intent: Intent; busy: boolean; valid: boolean }>();
const emit = defineEmits<{
    (event: 'cancel'): void;
    (event: 'confirm', text: string, replicas?: number): void;
}>();
const dialog = ref<HTMLDialogElement>();
const confirmation = ref('');
const replicas = ref<number | null>(null);
const choices = computed(() => ('ready' in props.intent ? scaleChoices(props.intent.target) : []));
const canSubmit = computed(
    () =>
        props.valid &&
        !props.busy &&
        confirmation.value === identity(props.intent) &&
        (props.intent.action !== 'scale' || choices.value.includes(replicas.value)),
);
const scaleImpact = computed(() => {
    const intent = props.intent;
    if (!('ready' in intent) || replicas.value === null) return '扩容需要额外资源，缩容会终止部分 Pod。';
    const delta = replicas.value - intent.target.replicas;
    return delta > 0
        ? '将增加 ' + delta + ' 个副本。资源不足时，新副本可能持续等待调度。'
        : '将减少 ' + Math.abs(delta) + ' 个副本。部分连接或正在执行的任务可能中断。';
});
function cancel() {
    if (!props.busy) emit('cancel');
}
function confirmAction() {
    if (canSubmit.value) emit('confirm', confirmation.value, replicas.value ?? undefined);
}
onMounted(() => dialog.value?.showModal());
</script>
<style scoped>
dialog {
    width: min(460px, calc(100% - 32px));
    max-height: 90vh;
    margin: auto;
    padding: 0;
    border: 0;
    background: var(--el-bg-color, white);
    color: var(--el-text-color-primary, #182d49);
    border-radius: 12px;
    box-shadow: 0 15px 48px #0f244933;
    font: inherit;
    font-size: 14px;
}
dialog::backdrop {
    background: rgb(11 27 49 / 45%);
}
form {
    padding: 24px;
    line-height: 1.65;
}
h2 {
    font-size: 20px;
    margin: 0;
}
.target,
code,
p {
    overflow-wrap: anywhere;
}
.target {
    color: var(--el-text-color-secondary, #61728b);
    margin-bottom: 16px;
}
p {
    margin: 6px 0;
}
.impact {
    background: #fff2dc;
    color: #78400f;
    border-radius: 6px;
    margin: 16px 0;
    padding: 10px 14px;
}
label,
code {
    display: block;
    font-weight: 600;
}
label {
    margin-top: 14px;
}
code {
    font-size: 14px;
}
input,
select,
button {
    font: inherit;
    color: inherit;
    border-radius: 6px;
    background: inherit;
    padding: 7px 12px;
    border: 1px solid var(--el-border-color, #cad5e5);
}
input,
select {
    box-sizing: border-box;
    width: 100%;
    margin-top: 7px;
    background: var(--el-bg-color, #fff);
}
button {
    cursor: pointer;
}
button:disabled {
    cursor: not-allowed;
    opacity: 0.5;
}
.submit {
    color: white;
    background: #125de7;
    border-color: transparent;
}
.mismatch {
    color: var(--el-color-danger, #ba3327);
}
footer {
    display: flex;
    justify-content: flex-end;
    gap: 12px;
    margin-top: 22px;
}
</style>
