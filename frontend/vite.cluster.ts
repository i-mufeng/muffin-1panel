import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import { resolve } from 'node:path';

export default defineConfig({
    base: '/',
    plugins: [vue()],
    resolve: { alias: { '@': resolve(__dirname, './src') } },
    build: {
        outDir: 'dist-cluster',
        copyPublicDir: false,
        rollupOptions: { input: resolve(__dirname, 'cluster.html') },
    },
});
