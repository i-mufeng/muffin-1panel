import assert from 'node:assert/strict';
import test from 'node:test';
import { aggregate, busy, counter, healthy, isStale, order, points } from '../src/views/host/muffin-office/model.ts';

const slots = { limit: 2, running: 1, queued: 0, queueDepth: 8, rejected: 1 };
const up = { name: 'Office', env: 'prod', role: 'office', ready: 1, desired: 1, pods: [{ ready: true, slots }] };

test('missing metrics and partial counters do not become zero', () => {
    assert.equal(aggregate([], 'memory'), null);
    assert.equal(aggregate([{ cpu: 1 }, { cpu: null }], 'cpu'), null);
    assert.equal(aggregate([{ cpu: 0 }, { cpu: 2 }], 'cpu'), 2);
    assert.equal(counter([], 'slots'), null);
    assert.equal(counter([...up.pods, { slots: null }], 'slots'), null);
    assert.deepEqual(counter([...up.pods, ...up.pods], 'slots'), {
        limit: 4, running: 2, queued: 0, queueDepth: 16, rejected: 2,
    });
});

test('unready deployments sort first, then waiting reads or conversions', () => {
    const waiting = { ...up, env: 'dev', pods: [{ ready: true, reads: { ...slots, queued: 2 } }] };
    const down = { ...up, env: 'check', ready: 0, desired: 0, pods: [] };
    assert.ok(!healthy(down));
    assert.ok(!healthy({ ...up, pods: [{ ready: false }] }));
    assert.ok(busy(waiting.pods));
    assert.deepEqual([up, waiting, down].sort(order), [down, waiting, up]);
});

test('stale and future snapshots are marked, timeline leaves gaps', () => {
    const sample = { interval: 30, at: 1000 };
    assert.ok(!isStale(sample, 1090));
    assert.ok(isStale(sample, 1091));
    assert.ok(isStale(sample, 939));
    const engine = { history: [[0, 1, 1, 1], [880, 0, null, 0], [970, 3, 14, 1], [1030, 7, 30, 1]] };
    assert.deepEqual(points(engine, 'cpu', 1000, 15, 30), [[880000, 0], [910000, null], [970000, 3]]);
    assert.deepEqual(points(engine, 'ready', 1000, 1, 30), [[970000, 1]]);
});
