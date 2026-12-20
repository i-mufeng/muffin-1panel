export type NodeInfo = {
    name: string;
    ip: string;
    ready: boolean;
    role: string;
    version: string;
    os: string;
    scheduling: boolean;
    load?: { cpu: number; memory: number; percent: number; maxMem: number };
    disks: { path: string; gb: number; free: number; percent: number }[];
};
export type Snapshot = {
    schema: number;
    stamp: number;
    checked: number;
    warnings: string[];
    nodes: NodeInfo[];
    podCount: number;
    work: {
        name: string;
        ns: string;
        at: string[];
        target: number;
        ready: number;
        restarts: number;
        images: string[];
    }[];
    volumes: { name: string; ns: string; vol: string; size: string; storage: string; status: string }[];
    checks: {
        name: string;
        domain: string;
        ns: string;
        app: string;
        version: string;
        want: number;
        code: number | null;
    }[];
    backup: { timer: string; result: string; last: string | null; copied: boolean; business: string | null };
};

export type Workload = Snapshot['work'][number];
