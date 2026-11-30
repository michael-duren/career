// Sample visual objects, shaped as the reveal API sends them, with values from the prototype's
// generators. The /dev/ui gallery draws them and the component tests render them.
import type {
  CapacitySketch,
  CharsVisual,
  DuelVisual,
  FanVisual,
  MeterVisual,
  NodesVisual,
  PipeVisual,
  RequestPath,
  ScaleVisual,
  StackVisual,
} from './visuals';

/** Fixture visuals by component, with the states each one draws. */
export const NAPKIN_FIXTURES = {
  scale: {
    close: { type: 'scale', value: 1400, truth: 1157, full: 1.3, zero: 10, unit: 'rate' },
    high: { type: 'scale', value: 2.8e10, truth: 3.5e9, full: 1.3, zero: 10, unit: 'bitrate' },
    clipped: { type: 'scale', value: 3, truth: 105, full: 1.6, zero: 5, unit: 'ms' },
  },
  stack: {
    path: {
      type: 'stack',
      hops: [
        { label: 'hop to Kafka', ms: 0.5, icon: 'server' },
        { label: 'Kafka publish → consume', ms: 3, icon: 'queue' },
        { label: 'hop to socket', ms: 0.5, icon: 'connection' },
      ],
    },
    under: {
      type: 'stack',
      target: 200,
      hops: [
        { label: 'user ↔ your region', ms: 100, icon: 'globe' },
        { label: 'cache read', ms: 1, icon: 'cache' },
        { label: '2 disk reads', ms: 30, icon: 'database' },
      ],
    },
    over: {
      type: 'stack',
      target: 50,
      hops: [
        { label: 'commit', ms: 10, icon: 'database' },
        { label: 'cross-region round trip', ms: 100, icon: 'globe' },
      ],
    },
  },
  fan: {
    parallel: { type: 'fan', shards: 12, latency: 8, parallel: true },
    sequential: { type: 'fan', shards: 5, latency: 15, parallel: false },
  },
  meter: {
    light: { type: 'meter', value: 3500, warn: 1e4, max: 2e4, unit: 'rate', label: 'writes vs one primary' },
    near: { type: 'meter', value: 45000, warn: 4e4, max: 5e4, unit: 'rate', label: 'reads vs one DB node' },
    over: { type: 'meter', value: 5e5, warn: 1e4, max: 2e4, unit: 'rate', label: 'vs one DB primary' },
    tiny: { type: 'meter', value: 5e8, warn: 8e11, max: 1e12, unit: 'bytes', label: 'vs one cache node (~1 TB)' },
  },
  nodes: {
    few: { type: 'nodes', count: 6, icon: 'cache', label: 'cache nodes at 100k ops/s' },
    many: { type: 'nodes', count: 57, icon: 'server', label: 'app servers at 70% CPU' },
  },
  duel: {
    ops: {
      type: 'duel',
      constraints: [
        { label: 'memory', nodes: 1, icon: 'cache' },
        { label: 'ops/s', nodes: 9, icon: 'rate' },
      ],
    },
  },
  chars: {
    base62: { type: 'chars', length: 7, base: 62 },
    bits: { type: 'chars', length: 40, base: 2 },
  },
  pipe: {
    nic: { type: 'pipe', gbps: 25, size: 1e6 },
  },
  path: {
    cacheHit: {
      type: 'path',
      hops: [
        { label: 'load balancer → app', icon: 'server' },
        { label: 'read from the cache', icon: 'cache' },
      ],
    },
    chat: {
      type: 'path',
      hops: [
        { label: "sender's connection server", icon: 'connection' },
        { label: 'Kafka', icon: 'queue' },
        { label: "recipient's connection server", icon: 'connection' },
      ],
    },
  },
  sketch: {
    urlShortener: {
      type: 'sketch',
      components: [
        { name: 'App tier', count: '12 servers', reason: 'CPU-bound', icon: 'server' },
        { name: 'Cache', count: '4 nodes', reason: 'ops/s, not memory', icon: 'cache' },
        { name: 'Database', count: '1 primary + replicas', reason: '3.5k/s writes is light', icon: 'database' },
        { name: 'Queue', count: 'none', reason: 'nothing to buffer', icon: 'queue' },
      ],
    },
  },
} satisfies {
  scale: Record<string, ScaleVisual>;
  stack: Record<string, StackVisual>;
  fan: Record<string, FanVisual>;
  meter: Record<string, MeterVisual>;
  nodes: Record<string, NodesVisual>;
  duel: Record<string, DuelVisual>;
  chars: Record<string, CharsVisual>;
  pipe: Record<string, PipeVisual>;
  path: Record<string, RequestPath>;
  sketch: Record<string, CapacitySketch>;
};
