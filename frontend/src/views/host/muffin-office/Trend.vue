<template>
    <div class="trend">
        <div class="tools">
            <strong>资源趋势</strong>
            <el-select v-model="minutes" size="small" aria-label="趋势时间范围" style="width: 104px">
                <el-option
                    v-for="m in [15, 60, 120]"
                    :key="m"
                    :value="m"
                    :label="'近 ' + (m === 15 ? '15 分钟' : m / 60 + ' 小时')"
                />
            </el-select>
        </div>
        <div class="series" role="group" aria-label="趋势指标">
            <button v-for="(metric, k) in series" :key="k" type="button" :aria-pressed="field === k" @click="field = k">
                {{ metric.title }}
                <b>{{ k === 'ready' ? engine.ready + '/' + engine.desired : formatMetric(engine[k], k) }}</b>
            </button>
        </div>
        <div ref="plot" role="img" :aria-label="series[field].title + '，近' + minutes + '分钟'" class="plot" />
        <small v-if="!available">该时段暂无采样</small>
    </div>
</template>
<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount, watch } from 'vue';
import * as echarts from 'echarts';
import { formatMetric, points, timeLabel, type Engine } from './model';

const props = defineProps<{ engine: Engine; at: number; interval: number }>();
const plot = ref<HTMLElement>();
const minutes = ref(15);
const series = {
    cpu: { title: 'CPU', unit: 'm', color: '#3876e9' },
    memory: { title: '内存', unit: 'MiB', color: '#078f83' },
    ready: { title: '就绪', unit: '副本', color: '#8253d2' },
};
const field = ref<keyof typeof series>('memory');
const data = computed(() => points(props.engine, field.value, props.at, minutes.value, props.interval));
const available = computed(() => data.value.some((entry) => entry[1] != null));
let chart: echarts.ECharts | undefined;
let resize: ResizeObserver | undefined;
function render() {
    if (!chart) return;
    const spec = series[field.value];
    const count = data.value.filter((v) => v[1] != null).length;
    chart.setOption(
        {
            animation: false,
            grid: { left: 5, right: 19, top: 24, bottom: 6, containLabel: true },
            tooltip: {
                trigger: 'axis',
                confine: true,
                renderMode: 'richText',
                valueFormatter: (n: number) => (n == null ? '—' : n + ' ' + spec.unit),
            },
            xAxis: {
                type: 'time',
                min: (props.at - minutes.value * 60) * 1000,
                max: props.at * 1000,
                splitNumber: 4,
                axisLabel: {
                    color: '#8493a9',
                    fontSize: 10,
                    hideOverlap: true,
                    formatter: (v: number) => timeLabel(v / 1000),
                },
                axisTick: { show: false },
                axisLine: { show: false },
            },
            yAxis: {
                type: 'value',
                name: spec.unit,
                nameGap: 10,
                splitNumber: 3,
                minInterval: field.value === 'ready' ? 1 : 0.01,
                nameTextStyle: { color: '#8493a9', fontSize: 10 },
                axisLabel: { color: '#8493a9', fontSize: 10 },
                splitLine: { lineStyle: { type: 'dashed', color: 'rgba(134,153,178,.22)' } },
            },
            series: [
                {
                    data: data.value,
                    type: 'line',
                    name: spec.title,
                    connectNulls: false,
                    showSymbol: count < 7,
                    symbol: 'circle',
                    symbolSize: 5,
                    itemStyle: { color: spec.color },
                    lineStyle: { width: 2 },
                    areaStyle: {
                        color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                            { offset: 0, color: spec.color + '43' },
                            { offset: 1, color: spec.color + '04' },
                        ]),
                    },
                },
            ],
        },
        { notMerge: true },
    );
}
onMounted(() => {
    chart = echarts.init(plot.value, undefined, { renderer: 'svg' });
    resize = new ResizeObserver(() => chart?.resize());
    resize.observe(plot.value);
    render();
});
watch([field, data, minutes], render);
onBeforeUnmount(() => {
    resize?.disconnect();
    chart?.dispose();
    chart = undefined;
});
</script>
<style scoped>
.trend {
    position: relative;
}
.tools,
.series {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
}
.tools {
    margin-bottom: 12px;
    font-size: 14px;
}
.series button {
    display: grid;
    flex: 1;
    gap: 4px;
    font-size: 12px;
    padding: 7px 9px;
    border-radius: 6px;
    border: 1px solid transparent;
    text-align: left;
    background: var(--el-fill-color-light);
    color: var(--el-text-color-secondary);
    cursor: pointer;
}
.series button[aria-pressed='true'] {
    color: var(--el-color-primary);
    border-color: var(--el-color-primary-light-5);
    background: var(--el-color-primary-light-9);
}
.series b {
    font-size: 13px;
    white-space: nowrap;
    color: var(--el-text-color-primary);
}
.plot {
    height: 176px;
}
small {
    position: absolute;
    bottom: 80px;
    left: 35%;
    color: var(--el-text-color-secondary);
}
</style>
