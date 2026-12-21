import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';

function panel(extension, enterprise = false) {
    const calls = [];
    const store = {
        isEnterprise: enterprise,
        isMasterProductPro: true,
        isProductPro: true,
        productProExpires: 100,
        currentNode: 'previous-node',
        themeConfig: {},
    };
    const document = { querySelector: () => ({}) };
    const request = async (url) => {
        calls.push(url);
        if (url === '/core/settings/search/base') {
            return { data: { panelName: 'Operations', securityEntrance: 'entry', menuTabs: 'Enable' } };
        }
        return { data: {} };
    };
    const dependencies = {
        '@/api': { __esModule: true, default: { get: request, post: request } },
        '@/store': { GlobalStore: () => store },
        '@/utils/panel-cache': { applyPanelCacheSettings() {} },
        '@/global/use-theme': { useTheme: () => ({ switchTheme() {} }) },
    };
    const glob = (path) => (extension && path.startsWith('@/' + extension + '/') ? { [path]: {} } : {});
    for (const name of ['extensions/xpack', 'api/modules/setting', 'utils/node', 'utils/xpack']) {
        const path = new URL('../src/' + name + '.ts', import.meta.url);
        const source = readFileSync(path, 'utf8').replaceAll('import.meta.glob', 'glob');
        const { outputText } = ts.transpileModule(source, {
            compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
        });
        const exports = {};
        new Function('require', 'exports', 'glob', 'document', outputText)(
            (id) => dependencies[id] ?? {},
            exports,
            glob,
            document,
        );
        dependencies['@/' + name] = exports;
    }
    return {
        api: dependencies['@/api/modules/setting'],
        license: dependencies['@/utils/xpack'],
        nodes: dependencies['@/utils/node'],
        store,
        document,
        calls,
    };
}

test('community startup uses local settings and never requests commercial status or node lists', async () => {
    const { api, license, nodes, store, document, calls } = panel();
    await license.loadMasterProductProFromDB({ requireStatus: true });
    await license.loadProductProFromDB();
    assert.equal(store.currentNode, 'local');
    assert.equal(store.currentNodeAddr, '127.0.0.1');
    assert.equal(store.isEnterpriseLicensed, false);
    assert.equal(store.isMasterProductPro, false);
    assert.equal(store.isProductPro, false);
    assert.equal(store.productProExpires, 0);
    assert.equal(store.entrance, 'entry');
    assert.equal(store.openMenuTabs, true);
    assert.equal(store.themeConfig.panelName, 'Operations');
    assert.equal(document.title, 'Operations');
    await nodes.changeToLocal();
    assert.deepEqual((await api.listNodeOptions('all')).data, []);
    assert.deepEqual((await api.listAllSimpleNodes()).data, []);
    assert.deepEqual(calls, ['/core/settings/search/base']);
});

for (const extension of ['xpack', 'enterprise']) {
    test(extension + ' keeps the original APIs and rejects a missing required license status', async () => {
        const enterprise = extension === 'enterprise';
        const { api, license, calls } = panel(extension, enterprise);
        await assert.rejects(license.loadMasterProductProFromDB({ requireStatus: true }), /status is unavailable/);
        await license.loadProductProFromDB();
        await api.listNodeOptions('all');
        await api.listAllSimpleNodes();
        assert.deepEqual(calls, [
            enterprise ? '/core/enterprise/licenses/status' : '/core/licenses/master/status',
            enterprise ? '/core/enterprise/licenses/status' : '/core/licenses/status',
            '/core/nodes/list',
            '/core/nodes/simple/all',
        ]);
    });
}

test('community startup surfaces real base-settings errors', async () => {
    const { api, license } = panel();
    api.getSettingBaseInfo = async () => {
        throw new Error('settings failed');
    };
    await assert.rejects(license.loadMasterProductProFromDB({ requireStatus: true }), /settings failed/);
});
