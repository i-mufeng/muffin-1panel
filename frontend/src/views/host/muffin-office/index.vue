<template>
    <Monitor :read="read" />
</template>
<script setup lang="ts">
import http, { type RequestConfig } from '@/api';
import Monitor from './Monitor.vue';
import type { OfficeSample } from './model';

function read(signal: AbortSignal) {
    const config: RequestConfig = {
        signal,
        timeout: 10000,
        headers: { CurrentNode: 'local' },
        errorMessageMode: 'manual',
    };
    return http.service.get<OfficeSample, OfficeSample>('/muffin-cluster/office', config);
}
</script>
