// Loads pkg/topo (Go, compiled to WebAssembly by `make headlamp-wasm`) once per page.
// The module is inlined as gzip + base64 so it works wherever Headlamp serves the plugin.
import './generated/wasm_exec.js'; // defines globalThis.Go
import wasmB64 from './generated/topo.wasm.gz.b64?raw';

export interface Topo {
  /** Builds the graph from objects and keeps it; returns JSON {graph, check} or {error}. */
  load(objectsJSON: string, optionsJSON: string): string;
  /** Impact analysis on the kept graph; returns JSON ImpactResult or {error}. */
  impact(id: string, action: string, depth: number): string;
}

let ready: Promise<Topo> | null = null;

export function topo(): Promise<Topo> {
  if (!ready) {
    ready = (async () => {
      const gz = Uint8Array.from(atob(wasmB64), c => c.charCodeAt(0));
      const stream = new Blob([gz]).stream().pipeThrough(new DecompressionStream('gzip'));
      const bytes = await new Response(stream).arrayBuffer();
      const go = new (globalThis as any).Go();
      const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
      go.run(instance); // never resolves: the Go side keeps running to serve calls
      return (globalThis as any).topoImpact as Topo;
    })();
    ready.catch(() => (ready = null)); // let a later call retry
  }
  return ready;
}

/** Calls into Go and turns its {error} reply into an exception. */
export function call<T>(json: string): T {
  const v = JSON.parse(json);
  if (v && typeof v === 'object' && 'error' in v && Object.keys(v).length === 1) {
    throw new Error(v.error);
  }
  return v as T;
}
